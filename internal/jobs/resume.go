package jobs

// Resume: a failed or stopped job goes on in its own session. It is a start (jobs.go) of a job that is there already:
// the same gate, claims and window, with the worktree, branch, session and account it had, and claude continuing its
// conversation. Until its window is open the job stays as it was, so whatever goes wrong before that leaves a finished
// job behind, never a second failure.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// ResumeLine is the first line a resumed session gets.
const ResumeLine = "Your session ended and was resumed. Anything you had running in the background, subagents included, is gone. " +
	"First check the state of your branch and its worktree, then carry on where you left off."

// hold takes the issues numbers of repo for a start or a resume (doing: "started" or "resumed"), so that no two act on
// one at once: Refused while another has any of them. The caller releases them once its job is live, or it gave up.
func (m *Manager) hold(repo string, numbers []int, doing string) (release func(), err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.holdLocked(repo, numbers, doing)
}

// holdLocked is hold for a caller that has m.mu.
func (m *Manager) holdLocked(repo string, numbers []int, doing string) (release func(), err error) {
	key := func(n int) string { return fmt.Sprintf("%s#%d", repo, n) }
	for _, n := range numbers {
		if by := m.starting[key(n)]; by != "" {
			return nil, Refused{fmt.Sprintf("%s is being %s already", refs([]int{n}), by)}
		}
	}
	if m.starting == nil {
		m.starting = map[string]string{}
	}
	for _, n := range numbers {
		m.starting[key(n)] = doing
	}
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, n := range numbers {
			delete(m.starting, key(n))
		}
	}, nil
}

// cantResume refuses to resume j as its record stands, or is nil.
func cantResume(j state.Job) error {
	switch {
	case j.Status != state.Failed && j.Status != state.Stopped:
		return Refused{fmt.Sprintf("job %s can't be resumed: it's %s", j.Name, j.Status)}
	case j.Dismissed:
		return Refused{fmt.Sprintf("job %s can't be resumed: it was dismissed", j.Name)}
	case !j.CanResume():
		return Refused{fmt.Sprintf("job %s can't be resumed: it ended before its session started", j.Name)}
	case j.KillOnReach != "":
		return Refused{fmt.Sprintf("job %s can't be resumed yet: its old window on %s is still to be ended", j.Name, j.Worker)}
	}
	return nil
}

// Resume has the failed or stopped job id go on in its own session, on its own machine, worktree, branch and account: its
// issues are claimed again, and a window opens as for a start. The returned job is working. One that can't be resumed is
// Refused, with why, and stays as it was: no claim or window is left behind.
func (m *Manager) Resume(ctx context.Context, id string) (state.Job, error) {
	// Under m.mu, so an ending under way has finished with the job first, and no start takes its issues from here on.
	m.mu.Lock()
	j, ok := m.Store.Job(id)
	if !ok {
		m.mu.Unlock()
		return state.Job{}, NotFound{id}
	}
	if err := cantResume(j); err != nil {
		m.mu.Unlock()
		return j, err
	}
	release, err := m.holdLocked(j.Repo, j.Numbers, "resumed")
	m.mu.Unlock()
	if err != nil {
		return j, err
	}
	defer release()

	refuse := func(why string) (state.Job, error) {
		return j, Refused{fmt.Sprintf("job %s can't be resumed: %s", j.Name, why)}
	}
	if held, ok := m.Store.LiveJobOn(j.Repo, j.Numbers); ok {
		return refuse(fmt.Sprintf("job %s has %s now", held.Name, refs(shared(held.Numbers, j.Numbers))))
	}
	if err := m.knownWorker(j.Worker); err != nil {
		return j, err
	}
	live, ok := m.Cfg.Repo(j.Repo)
	if !ok {
		return refuse("no repo " + j.Repo + " in the config")
	}
	repo, _ := m.repoOf(j)
	if j.RepoConfig == nil {
		j.RepoConfig = &live
	}
	acct, ok := m.Cfg.Account(j.Account)
	if !ok {
		return refuse(fmt.Sprintf("no account named %q in the config", j.Account))
	}
	if err := m.refusedBy(ctx, live, j.Worker, placement.ByHand); err != nil {
		return j, err
	}
	st, err := m.startOn(ctx, uses.Job, j.Worker)
	if err != nil {
		return j, err
	}
	defer st.end()
	begun, err := m.machineFor(j.Worker).Begin(st.ctx, machine.What{Kind: machine.Job, Repo: repo, Account: acct, Model: m.Cfg.ModelFor(repo)})
	switch {
	case errors.Is(err, machine.ErrNotReady):
		name, why := machine.Why(err)
		return j, st.refused(RefusedBy(j.Worker, name, why))
	case errors.As(err, new(config.NotFound)):
		return j, noWorker(j.Worker)
	case err != nil:
		return j, m.resumeRefused(st, j, err)
	}
	defer begun.Done()

	kept, err := m.machineFor(j.Worker).Kept(st.ctx, m.session(j), j.Spool)
	if err != nil {
		return j, m.resumeRefused(st, j, err)
	}
	tm := m.TmuxOf(j.Worker)
	ws, err := tm.Windows(st.ctx, sessions.TmuxSession)
	if tm.Unreachable(err) {
		err = fmt.Errorf("%w: %w", machine.ErrUnreachable, m.Workers.Unreachable(j.Worker, err))
	}
	if err != nil {
		return j, m.resumeRefused(st, j, fmt.Errorf("couldn't look for its old window: %w", err))
	}
	if slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.Terminal == "" && w.Name == tmux.WindowName(j.Name) }) {
		return refuse("its old window is still there")
	}
	claim, err := m.toClaim(ctx, repo, j)
	if err != nil {
		return j, err
	}
	m.awaitGrantEnd(st.ctx, j.ID) // the old one's, or it would take the new one with it
	granted, err := m.useGrant(st.ctx, begun, j.Worker, repo.Name, j.ID, "job")
	if err != nil {
		return j, st.refused(err)
	}
	if granted {
		defer func() {
			if now, ok := m.Store.Job(j.ID); !ok || !now.Status.Live() {
				m.endGrant(context.WithoutCancel(ctx), j.Worker, j.ID)
			}
		}()
	}

	// stillClaimed records the claims just put on that why says may still be there, so that they show, and are known for
	// this job's. Its other issues aren't: one claimed by something else later is refused (toClaim).
	stillClaimed := func(why error) error {
		on := claims.StillOn(why)
		if len(on) == 0 {
			return nil
		}
		_, _, err := m.Store.Update(j.ID, func(x *state.Job) bool {
			x.Released = slices.DeleteFunc(slices.Clone(x.Numbers), func(n int) bool {
				return slices.Contains(on, n) || x.Claimed && !slices.Contains(x.Released, n)
			})
			x.Claimed = true
			return true
		})
		return err
	}
	if len(claim) > 0 {
		err = claims.Claim(ctx, repo, claim, j.Name)
		m.refreshAfterChange(ctx, repo)
		if err != nil {
			err = errors.Join(err, stillClaimed(err))
			now, _ := m.Store.Job(j.ID)
			return now, fmt.Errorf("claiming: %w", err)
		}
	}
	giveUp := func(err error) (state.Job, error) {
		rerr := claims.Release(context.WithoutCancel(ctx), repo, claim, j.Name, "couldn't be resumed")
		m.refreshAfterChange(ctx, repo)
		if rerr != nil {
			// Not Refused, whatever err is: the page would show only that, and not that a claim may be left.
			err = fmt.Errorf("%v; releasing its claims: %w", err, errors.Join(rerr, stillClaimed(rerr)))
		}
		now, _ := m.Store.Job(j.ID)
		return now, err
	}
	if st.gone() {
		return giveUp(noWorker(j.Worker))
	}
	started, token := time.Now().UTC(), newID()+newID() // stamped before its window opens, as a start's
	opened, err := begun.Open(ctx, machine.Opening{Name: j.Name, Dir: j.Worktree, JobID: j.ID, SessionID: j.SessionID, Resume: true,
		Prompt: ResumeLine, HookToken: token})
	if err != nil {
		return giveUp(fmt.Errorf("resuming its session: %w", err))
	}

	var before, after state.Job
	var refused error
	saved := m.Uses.Keep(st.on, func() {
		after, _, err = m.Store.Update(j.ID, func(x *state.Job) bool {
			before = *x
			if refused = cantResume(*x); refused != nil { // dismissed meanwhile
				return false
			}
			x.EarlierRuns = append(slices.Clone(x.EarlierRuns), state.Run{From: x.Started, To: x.EndedAt()})
			x.Started, x.Since = started, time.Now().UTC()
			x.Status, x.Claimed, x.SessionOpened, x.RepoConfig = state.Working, true, true, j.RepoConfig
			x.Window, x.Pane, x.PluginDir, x.HookToken = opened.Window.ID, opened.Window.Pane, opened.PluginDir, token
			x.Spool, x.SpoolRead, x.TranscriptFrom = opened.Spool, kept.Spool, kept.Transcript
			x.NodeNotice = opened.Notice
			// What its last ending, and the turns before it, left.
			x.Error, x.Note, x.Waiting, x.WaitKind, x.Step, x.LastLine = "", "", "", "", "", ""
			x.Background, x.Hooked, x.ServerLost, x.NothingToBuild, x.Unclaiming = false, false, false, false, false
			x.Built, x.Commented, x.Closed, x.Released = nil, nil, nil, nil
			return true
		})
	})
	if !saved || refused != nil {
		j.Window, j.Pane = opened.Window.ID, opened.Window.Pane
		left, _, eerr := m.endWindow(context.WithoutCancel(ctx), j, machine.Keep)
		if eerr == nil && left.KillOnReach != "" {
			_, _, eerr = m.Store.Update(j.ID, func(x *state.Job) bool { x.KillOnReach = left.KillOnReach; return saved })
		}
		if eerr != nil {
			slog.Warn("a session left behind as its job couldn't be resumed", "job", j.Name, "worker", j.Worker, "error", eerr)
		}
		if refused == nil {
			refused = noWorker(j.Worker)
		}
		return giveUp(refused)
	}
	m.idle.forget(j.ID)
	m.afterChange(ctx, before, after)
	return after, err
}

// resumeRefused is what a resume that went wrong before anything was claimed is refused with: the job stays as it was,
// whatever the reason.
func (m *Manager) resumeRefused(st *starting, j state.Job, err error) error {
	if errors.Is(err, machine.ErrUnreachable) {
		return st.refused(RefusedBy(j.Worker, "worker "+j.Worker, workers.It(fmt.Sprintf("is unreachable: %v", err))))
	}
	return st.refused(Refused{fmt.Sprintf("job %s can't be resumed: %v", j.Name, err)})
}

// toClaim is the issues of j that a resume is to claim, as GitHub has them now: all of them but those whose claim never
// came off as j ended. A job recorded before jobs kept which those were (nor SessionOpened, kept since then too) counts as
// having none. Refused when one is closed, or claimed by something else.
func (m *Manager) toClaim(ctx context.Context, repo config.Repo, j state.Job) ([]int, error) {
	var claim []int
	for _, n := range j.Numbers {
		is, err := claims.Look(ctx, repo, n)
		if err != nil {
			return nil, Refused{fmt.Sprintf("job %s can't be resumed: couldn't read #%d: %v", j.Name, n, err)}
		}
		ours := j.Claimed && j.SessionOpened && !slices.Contains(j.Released, n)
		switch {
		case is.Closed:
			return nil, Refused{fmt.Sprintf("job %s can't be resumed: #%d is closed", j.Name, n)}
		case is.Claimed && !ours:
			return nil, Refused{fmt.Sprintf("job %s can't be resumed: #%d is claimed by something else (it has the %q label)", j.Name, n, repo.Labels.InProgress)}
		case !is.Claimed:
			claim = append(claim, n)
		}
	}
	return claim, nil
}

// shared is the numbers of a that b has too.
func shared(a, b []int) []int {
	return slices.DeleteFunc(slices.Clone(a), func(n int) bool { return !slices.Contains(b, n) })
}
