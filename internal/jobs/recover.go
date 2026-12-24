package jobs

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// Recover is the restart check: it matches the state file's running jobs against the live tmux windows of their
// machines, the Mac's and each worker's it can reach. A job whose window is gone, or whose session in it has ended,
// becomes a failed job and its claims are released; a job whose session is alive keeps running, and its window is set
// to follow its latest client again (window-size latest), as a window code-factory makes is: one made by an older
// code-factory, or whose option was lost, would follow tmux's own. Windows it doesn't know about are never touched
// (Unknown lists them). The server runs it once, before it serves. It logs the Mac's tmux server's pid
// (noteServer). When code-factory's tmux session on a machine is gone altogether, the tmux server there (or the
// session) went while code-factory wasn't running: its jobs failed for that, and don't count towards the failed-jobs
// pause (ServerLost). The jobs on a worker that can't be reached are left as they are, and gone over once it answers
// again (recoverWorker).
func (m *Manager) Recover(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.noteServer(ctx)
	ws, err := m.Tmux.Windows(ctx, sessions.TmuxSession)
	if err != nil {
		return err // can't tell which are alive: leave every job as it is
	}
	type read struct {
		ws []tmux.Window
		ok bool
	}
	reads := map[string]read{"": {ws, true}}
	readOf := func(alias string) read {
		r, done := reads[alias]
		if !done {
			r.ws, r.ok = m.terminalWindows(ctx, alias)
			reads[alias] = r
		}
		return r
	}
	var errs []error
	for _, j := range m.Store.Jobs() {
		if !Running(j) {
			continue
		}
		r := readOf(j.Worker)
		if !r.ok {
			m.recoverLater(j.Worker, j.ID) // its worker can't be reached: gone over once it is back
			continue
		}
		failed, err := m.recoverJob(ctx, j, r.ws)
		errs = append(errs, err)
		if failed == nil {
			continue
		}
		// through the entry, as any failure: it notifies you, one notification per job, and asks Auto for a pass
		if _, _, err := m.changeFrom(ctx, j.ID, j.Status, func(x *state.Job) { failedAs(x, *failed) }); err != nil {
			errs = append(errs, err)
		}
	}
	// A blank terminal whose window is gone comes off the list now, before tmux can give its window id to another
	// window (a job's), which the list would then take for it. A window with its id that isn't marked as its own is
	// already another's (ownsWindow). One on a worker is matched against the worker's windows; while they can't be
	// read (the worker unreachable), it is kept, and shows its worker unreachable. One closed while its worker was
	// away waits for the worker (closeOnReach).
	for _, t := range m.Store.Terminals() {
		if t.KillOnReach != "" {
			continue
		}
		r := readOf(t.Worker)
		if !r.ok || slices.ContainsFunc(r.ws, func(w tmux.Window) bool { return ownsWindow(t, w) }) {
			continue
		}
		if closeRule(t) == machine.RemoveIfPushed {
			// Its worktree has the pull request's branch checked out, which would keep a new Review from it: it is
			// ended as when its window goes, in the background. Its window is always marked, so none is taken for it.
			if err := m.dropEnded(ctx, t); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if _, err := m.Store.RemoveTerminal(t.ID); err != nil {
			errs = append(errs, err)
			continue
		}
		if t.Worker != "" {
			// Its grant on a cloud worker is revoked and its folder goes, as when one ends; m.mu isn't held for it.
			go m.endGrant(context.WithoutCancel(ctx), t.Worker, t.ID)
		}
	}
	return errors.Join(errs...)
}

// recoverJob is the restart check of running job j against ws, the windows of code-factory's session on its
// machine: j failed (its window or session gone), or nil when its session is alive, its window then set to follow its
// latest client again. An error is a part of that which failed, the job being taken back regardless.
func (m *Manager) recoverJob(ctx context.Context, j state.Job, ws []tmux.Window) (*state.Job, error) {
	on := ""
	if j.Worker != "" {
		on = " on " + j.Worker
	}
	i := slices.IndexFunc(ws, func(w tmux.Window) bool { return w.ID == j.Window })
	switch {
	case i < 0 && len(ws) == 0:
		j.Window, j.Pane = "", "" // nothing to kill
		j = m.fail(ctx, j, "its tmux server or session"+on+" was gone when Code Factory restarted")
		j.ServerLost = true
	case i < 0:
		j.Window, j.Pane = "", "" // nothing to kill
		j = m.fail(ctx, j, "its tmux window"+on+" was gone when Code Factory restarted")
	case ws[i].Dead:
		j = m.fail(ctx, j, "its session had ended when Code Factory restarted")
	default:
		if err := m.TmuxOf(j).SizeToLatest(ctx, j.Window); err != nil {
			slog.Warn("recover: window-size latest", "job", j.ID, "error", err)
		}
		if j.RepoConfig == nil { // recorded before jobs kept their repo's settings: it keeps them from now on
			if repo, ok := m.Cfg.Repo(j.Repo); ok {
				if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.RepoConfig = &repo; return true }); err != nil {
					return nil, err
				}
			}
		}
		return nil, nil
	}
	return &j, nil
}

// recoverLater notes that the restart check left job id on worker alias, which it couldn't reach, until it is back:
// a job started there after that isn't the restart check's. Jobs are named by id, not by when they started: a wall
// clock stepped back would pass a job started since for one the restart check left.
func (m *Manager) recoverLater(alias, id string) {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if m.recoverOnReach == nil {
		m.recoverOnReach = map[string]map[string]bool{}
	}
	if m.recoverOnReach[alias] == nil {
		m.recoverOnReach[alias] = map[string]bool{}
	}
	m.recoverOnReach[alias][id] = true
}

// recoveringOnReach says whether the jobs on worker alias wait for the restart check's pass over them (recoverWorker):
// until then the screen check leaves them alone, so a job there fails once, by one route.
func (m *Manager) recoveringOnReach(alias string) bool {
	if alias == "" {
		return false
	}
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	_, ok := m.recoverOnReach[alias]
	return ok
}

// recoverWorker is the restart check's pass over the jobs on worker alias, left while it couldn't be reached, now it
// answered with ws, the windows of code-factory's session there (read on that round trip). A job that fails here is
// moved as the screen check would move it, so you are told. A job started there since the restart check isn't its:
// its window may have opened after ws was read.
func (m *Manager) recoverWorker(ctx context.Context, alias string, ws []tmux.Window) {
	m.serversMu.Lock()
	left, ok := m.recoverOnReach[alias]
	m.serversMu.Unlock()
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.Store.Jobs() {
		if j.Worker != alias || !Running(j) || !left[j.ID] {
			continue
		}
		failed, err := m.recoverJob(ctx, j, ws)
		if err != nil {
			slog.Error("the restart check, once a worker was back", "job", j.Name, "worker", alias, "error", err)
		}
		if failed == nil {
			continue
		}
		window := j.Window
		if err := m.move(ctx, j.ID, func(x *state.Job) bool {
			if !x.Status.Live() || x.Window != window {
				return false
			}
			*x = *failed
			return true
		}); err != nil {
			slog.Error("the restart check, once a worker was back", "job", j.Name, "worker", alias, "error", err)
		}
	}
	m.endRecoverOnReach(alias, "")
}

// endRecoverOnReach ends the restart check's wait on worker alias (recoveringOnReach): its pass over the jobs left
// there is done, or can't be made (why: the worker answered without its tmux server's pid), and the screen check takes
// them from now on.
func (m *Manager) endRecoverOnReach(alias, why string) {
	m.serversMu.Lock()
	_, ok := m.recoverOnReach[alias]
	delete(m.recoverOnReach, alias)
	m.serversMu.Unlock()
	switch {
	case !ok:
	case why == "":
		slog.Info("the restart check, once a worker was back", "worker", alias)
	default:
		slog.Warn("the restart check, once a worker was back: its jobs are left to the screen check", "worker", alias, "why", why)
	}
}

// UnknownWindow is a window no running job or blank terminal owns, and the worker it is on ("": the Mac).
type UnknownWindow struct {
	tmux.Window
	Worker string
}

// Unknown is every window in code-factory's tmux session, on the Mac and on each worker, that no running job or blank
// terminal there owns (its "home" window aside): a window someone made by hand, or one a job's record lost. They are
// shown, never touched. A worker's are those the last round trip to it read (ReadSpools): reading them makes none, and
// a worker with nothing on it isn't asked, so its windows aren't listed. An error is the Mac's tmux that couldn't be
// read.
func (m *Manager) Unknown(ctx context.Context) ([]UnknownWindow, error) {
	ws, err := m.Tmux.Windows(ctx, sessions.TmuxSession)
	if err != nil {
		return nil, err
	}
	// Opening before the list: a terminal no longer opening is on the list by then (OpenTerminal puts it first).
	opening := m.openingNow()
	jobs, terms := m.Store.Jobs(), m.Store.Terminals()
	unknown := func(worker string, ws []tmux.Window) []UnknownWindow {
		var out []UnknownWindow
		for _, w := range ws {
			if w.Name == "home" || opening[w.Name] > 0 ||
				slices.ContainsFunc(jobs, func(j state.Job) bool {
					return j.Worker == worker && (Running(j) && j.Window == w.ID || j.KillOnReach == w.ID)
				}) ||
				slices.ContainsFunc(terms, func(t state.Terminal) bool {
					// A window with no mark yet: a worker's windows may have been read while it was being made. Here it
					// is only listed or not, so its id and name are enough even for a name others can have (sharedName).
					unmarked := w.Terminal == "" && w.ID == t.Window && w.Name == t.Name
					return t.Worker == worker && (ownsWindow(t, w) || unmarked || t.KillOnReach == w.ID)
				}) {
				continue
			}
			out = append(out, UnknownWindow{Window: w, Worker: worker})
		}
		return out
	}
	out := unknown("", ws)
	theirs := m.lastWorkerWindows()
	for _, alias := range slices.Sorted(maps.Keys(theirs)) {
		out = append(out, unknown(alias, theirs[alias])...)
	}
	return out, nil
}
