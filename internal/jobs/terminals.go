package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// UnknownRepo is a repo name the config doesn't have.
type UnknownRepo struct{ Name string }

func (e UnknownRepo) Error() string { return "no repo " + e.Name + " in the config" }

// BadKind is a blank terminal kind that is neither shell nor claude.
type BadKind struct{ Kind string }

func (e BadKind) Error() string {
	return fmt.Sprintf("a blank terminal is %q or %q, not %q", state.TermShell, state.TermClaude, e.Kind)
}

// BadTriage is a triage terminal asked for wrongly: a negative issue number, or a shell (a triage terminal is claude).
type BadTriage struct {
	Issue int
	Kind  string
}

func (e BadTriage) Error() string {
	if e.Issue < 0 {
		return fmt.Sprintf("no issue #%d: a triage terminal's issue is a positive number", e.Issue)
	}
	return fmt.Sprintf("a %s terminal can't be a triage terminal: triage runs in a %s terminal", e.Kind, state.TermClaude)
}

// NoTerminal is a blank terminal id the state file doesn't have.
type NoTerminal struct{ ID string }

func (e NoTerminal) Error() string { return "no blank terminal " + e.ID }

// TerminalOpening is a blank terminal to open: its repo, its kind (state.TermShell or state.TermClaude) and the worker it
// opens on ("" the Mac), with the issue of a triage terminal, or the pull request of a review terminal
// and whether that one also fixes what it finds (Review & fix).
type TerminalOpening struct {
	Repo, Kind, Worker string
	Issue, PullRequest int
	Fix                bool
}

// OpenTerminal opens a blank terminal on the Mac (worker "") or on the worker with that alias, through its
// machine (internal/machine): Begin's gate, then the shell in the repo's checkout (no worktree, no branch), or claude
// without the job hooks, with no prompt and Remote Control on under its window name (a triage terminal's aside,
// and a review terminal's, below), in a worktree of its own: term-<id4> on the branch code-factory/term-<id4>, from the machine's base
// (terminalDir), then Open, through code-factory's launcher. A gate that refuses (on this Mac, a repo folder that is
// missing; on a worker, its readiness check) or a worktree that can't be made is Refused, with nothing opened; when
// it ends, endTerminal removes the worktree. Both run on the repo's account's environment, without the forbidden
// variables. No slot is held, here or on a worker. A machine that
// can't take one (placement: the repo's Where jobs run is The Mac only, it is being set up, or it runs a capacity test) is
// a WorkerNotReady. On a cloud worker it reaches GitHub through a grant of its own, as a job does:
// placed before its checkout or worktree, and revoked, with its folder removed, when it ends or fails to open.
//
// With an issue (above 0) it is a triage terminal: claude, whose first prompt is /triage <issue>. An issue has at most
// one open, on any machine: while one runs, it is returned and nothing new opens. Its name (terminalName) may be
// another's too: a terminal is told apart by its id, never by its name.
//
// With a pull request (above 0) it is a review terminal, one at a time in the same way: the pull request is read again
// (readForReview, which refuses what can't be reviewed), and its worktree has the pull request's own branch checked out
// (machine.BranchWorktree), or it is Refused. A fix is Refused too while the open one only reviews: returning it would
// pass for one that fixes. A fork's is never checked out: its worktree is any Claude terminal's. Its first prompt is firstPrompt's.
func (m *Manager) OpenTerminal(ctx context.Context, o TerminalOpening) (state.Terminal, error) {
	kind, issue, worker := o.Kind, o.Issue, o.Worker
	repo, ok := m.Cfg.Repo(o.Repo)
	if !ok {
		return state.Terminal{}, UnknownRepo{o.Repo}
	}
	if kind != state.TermShell && kind != state.TermClaude {
		return state.Terminal{}, BadKind{kind}
	}
	if issue < 0 || (issue > 0 && kind != state.TermClaude) {
		return state.Terminal{}, BadTriage{Issue: issue, Kind: kind}
	}
	if o.PullRequest < 0 || (o.PullRequest > 0 && (kind != state.TermClaude || issue > 0)) || (o.Fix && o.PullRequest == 0) {
		return state.Terminal{}, BadReview{PullRequest: o.PullRequest, Issue: issue, Kind: kind, Fix: o.Fix}
	}
	if err := m.knownWorker(worker); err != nil {
		return state.Terminal{}, err
	}
	if issue > 0 {
		// One at a time for the issue, so two Start triage clicks at once can't both find none open; other issues' open
		// alongside.
		defer m.itemLock(repo.Name, issue)()
		if t, ok := m.TriageTerminal(ctx, repo.Name, issue); ok {
			return t, nil
		}
	}
	id := newID()
	t := state.Terminal{ID: id, Repo: repo.Name, Kind: kind, Created: time.Now().UTC(), Issue: issue, PullRequest: o.PullRequest, Fix: o.Fix, Worker: worker}
	t.Name = terminalName(t)
	if o.PullRequest > 0 {
		// One at a time for the pull request, as for an issue's triage.
		defer m.itemLock(repo.Name, o.PullRequest)()
		if open, ok := m.ReviewTerminal(ctx, repo.Name, o.PullRequest); ok {
			if o.Fix && open.Fork {
				return state.Terminal{}, noForkFix(o.PullRequest)
			}
			if o.Fix && !open.Fix {
				return state.Terminal{}, Refused{fmt.Sprintf("no review terminal opened: %s is open already on #%d, to review it only: ask for the fixes there", open.Name, o.PullRequest)}
			}
			return open, nil
		}
	}
	if err := m.refusedBy(ctx, repo, worker, placement.Terminal); err != nil {
		return state.Terminal{}, err
	}
	if o.PullRequest > 0 {
		m.awaitReviewEnds(ctx, repo.Name, o.PullRequest, worker)
		pr, err := m.readForReview(ctx, repo.Name, o.PullRequest, o.Fix)
		if err != nil {
			return state.Terminal{}, err
		}
		// A fork's is only marked: naming no branch gives it a worktree from the default branch, as any Claude terminal's.
		if t.Fork = pr.Fork; !t.Fork {
			t.Branch, t.Mergeable = pr.Branch, mergeable(pr, pr.Branch)
		}
	}
	acct, ok := m.Cfg.Account(repo.Account)
	if !ok {
		return state.Terminal{}, Refused{fmt.Sprintf("no account named %q in the config", repo.Account)}
	}
	st, err := m.startOn(ctx, uses.Terminal, worker)
	if err != nil {
		return state.Terminal{}, err
	}
	defer st.end()
	begun, dir, err := m.terminalDir(st.ctx, repo, acct, &t)
	if err != nil {
		return state.Terminal{}, st.refused(err)
	}
	defer begun.Done()
	// Until it is on the list, its window is opening, so a state read in between doesn't list it as unknown.
	m.markOpening(t.Name, true)
	defer m.markOpening(t.Name, false)
	opened, err := begun.Open(ctx, machine.Opening{Name: t.Name, Dir: dir, Terminal: t.ID, Prompt: firstPrompt(t), Plugin: t.PullRequest > 0 && !t.Fork}) // the plugin is for Merge, which a fork's never has
	if err != nil {
		m.discardTerminal(ctx, t)
		if st.gone() {
			_, _ = m.Store.RemoveTerminal(t.ID) // kept for once its worker is back, which it won't be
			return state.Terminal{}, noWorker(worker)
		}
		if errors.Is(err, machine.ErrUnreachable) {
			return state.Terminal{}, terminalUnreachable(t.Worker, err)
		}
		return state.Terminal{}, err
	}
	t.PluginDir = opened.PluginDir
	return m.keepTerminal(ctx, st, t, opened.Window)
}

// terminalName is the name blank terminal t is given: <repo>-<kind>-<id4>, for a triage terminal
// <repo>-triage-<issue>, or for a review terminal <repo>-review-<pull request>, with the repo shortened when the whole
// is too long for a window name.
func terminalName(t state.Terminal) string {
	switch {
	case t.Issue > 0:
		return tmux.WindowNameEnding(shortName(t.Repo), fmt.Sprintf("-triage-%d", t.Issue))
	case t.PullRequest > 0:
		return tmux.WindowNameEnding(shortName(t.Repo), fmt.Sprintf("-review-%d", t.PullRequest))
	}
	return tmux.WindowName(fmt.Sprintf("%s-%s-%s", shortName(t.Repo), t.Kind, t.ID[:4]))
}

// keepTerminal puts t, which st opened in window w, on the state file's list; when it can't, or its worker was removed
// meanwhile, its window and worktree go.
func (m *Manager) keepTerminal(ctx context.Context, st *starting, t state.Terminal, w tmux.Window) (state.Terminal, error) {
	t.Window, t.Pane = w.ID, w.Pane
	var err error
	if !m.Uses.Keep(st.on, func() { err = m.Store.PutTerminal(t) }) {
		err = noWorker(t.Worker)
	}
	if err != nil {
		if eerr := m.endTerminal(context.WithoutCancel(ctx), t, w.ID, closeRule(t)); eerr != nil {
			slog.Warn("blank terminal not kept", "terminal", t.ID, "worker", t.Worker, "error", eerr)
		}
		return state.Terminal{}, err
	}
	return t, nil
}

// terminalDir passes blank terminal t's gate on its machine (machine.Begin) and gives the start and where t works
// there: a shell in the repo's checkout, prepared (on a worker, the clone, made on first use and fetched first), and
// Claude in a worktree of its own, term-<id4> on the branch code-factory/term-<id4>, from the machine's base, or
// on the branch t already names (a review terminal's), which it records on t. A gate that refuses, a machine that can't be reached and a failed first clone (with what gh and git
// said) are refused; nothing is opened.
func (m *Manager) terminalDir(ctx context.Context, repo config.Repo, acct config.Account, t *state.Terminal) (*machine.Start, string, error) {
	what, where := "shell", "in "+repo.Folder
	if t.Kind == state.TermClaude {
		what = "Claude terminal"
	}
	if t.PullRequest > 0 {
		what = "review terminal"
	}
	if t.Worker != "" {
		where = "on " + t.Worker
	}
	refused := func(err error) error {
		var cf machine.CloneFailed
		switch {
		case errors.As(err, new(config.NotFound)):
			return noWorker(t.Worker)
		case errors.Is(err, machine.ErrNotReady):
			return WorkerNotReady{Worker: t.Worker, Msg: err.Error() + ": no terminal opened"}
		case errors.Is(err, machine.ErrUnreachable):
			return terminalUnreachable(t.Worker, err)
		case errors.As(err, &cf):
			return Refused{fmt.Sprintf("no %s opened: %v", what, cf)}
		case t.Kind == state.TermClaude:
			return Refused{fmt.Sprintf("no %s opened: couldn't make its worktree %s: %v", what, where, err)}
		}
		return fmt.Errorf("no shell opened: %w", err)
	}
	begun, err := m.machineFor(t.Worker).Begin(ctx, machine.What{Kind: machine.KindOf(t.Kind), Repo: repo, Account: acct,
		Model: m.Cfg.ModelFor(repo), Triage: t.Issue > 0})
	if err != nil {
		return nil, "", refused(err)
	}
	// On a cloud worker, it reaches GitHub through a grant of its own, its id as the job, placed before its
	// clone or worktree needs it; a grant that can't be had refuses it (WorkerNotReady).
	granted, err := m.useGrant(ctx, begun, t.Worker, repo.Name, t.ID, "terminal")
	if err != nil {
		begun.Done()
		var nr WorkerNotReady
		if errors.As(err, &nr) {
			nr.Msg += ": no terminal opened"
			return nil, "", nr
		}
		return nil, "", err
	}
	failed := func(err error) (*machine.Start, string, error) {
		if granted {
			m.endGrant(context.WithoutCancel(ctx), t.Worker, t.ID)
		}
		begun.Done()
		return nil, "", refused(err)
	}
	if t.Kind == state.TermShell {
		dir, err := begun.Checkout(ctx)
		if err != nil {
			return failed(err)
		}
		return begun, dir, nil
	}
	var wt machine.Worktree
	if name := "term-" + t.ID[:4]; t.Branch != "" {
		wt, err = begun.BranchWorktree(ctx, name, t.Branch)
	} else {
		wt, err = begun.Worktree(ctx, name)
	}
	if err != nil {
		return failed(err)
	}
	t.Worktree, t.Branch, t.Base, t.Notice, t.HadBranch = wt.Path, wt.Branch, wt.Base, wt.Notice, wt.HadBranch
	return begun, wt.Path, nil
}

// terminalUnreachable is a blank terminal refused because its worker couldn't be reached (err), as one that isn't
// ready is.
func terminalUnreachable(worker string, err error) error {
	return WorkerNotReady{Worker: worker, Msg: fmt.Sprintf("worker %s is unreachable: no terminal opened: %v", worker, err)}
}

// TriageTerminal is the triage terminal running for repo's issue, if one is.
func (m *Manager) TriageTerminal(ctx context.Context, repo string, issue int) (state.Terminal, bool) {
	ts := m.Terminals(ctx)
	i := slices.IndexFunc(ts, func(t state.Terminal) bool { return t.Repo == repo && t.Issue == issue })
	if i < 0 {
		return state.Terminal{}, false
	}
	return ts[i], true
}

// itemLock is the lock of one issue's triage terminal or one pull request's review terminal, with how many hold it or wait for it.
type itemLock struct {
	mu sync.Mutex
	n  int
}

// itemLock takes the lock of repo's issue or pull request n (GitHub numbers the two together), waiting while another
// triage or review terminal for it opens, and returns what lets it go. itemMu is held only to find the lock, never
// across the opening (a worker's clone, fetch and readiness check over ssh), so a terminal for another opens meanwhile.
func (m *Manager) itemLock(repo string, n int) (unlock func()) {
	key := fmt.Sprintf("%s#%d", repo, n)
	m.itemMu.Lock()
	if m.itemLocks == nil {
		m.itemLocks = map[string]*itemLock{}
	}
	l := m.itemLocks[key]
	if l == nil {
		l = &itemLock{}
		m.itemLocks[key] = l
	}
	l.n++
	m.itemMu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		m.itemMu.Lock()
		if l.n--; l.n == 0 {
			delete(m.itemLocks, key)
		}
		m.itemMu.Unlock()
	}
}

// markOpening marks a blank terminal's window name as opening, or no longer. It counts them: two triage or review
// terminals of one name can open at once, and the first one done leaves the other's mark.
func (m *Manager) markOpening(name string, on bool) {
	m.openMu.Lock()
	defer m.openMu.Unlock()
	if !on {
		if m.opening[name]--; m.opening[name] <= 0 {
			delete(m.opening, name)
		}
		return
	}
	if m.opening == nil {
		m.opening = map[string]int{}
	}
	m.opening[name]++
}

// openingNow is the names of the blank terminals' windows opening now, with how many of each.
func (m *Manager) openingNow() map[string]int {
	m.openMu.Lock()
	defer m.openMu.Unlock()
	return maps.Clone(m.opening)
}

// endTerminal ends blank terminal t through its machine (machine.End): it kills window (an id; "" none) while it is
// still t's own (ownsWindow's rule), then applies rule to t's worktree, and logs what it kept. A shell, or a terminal
// from before worktrees, has no worktree to touch. An error is the window not ended (a machine that can't be reached
// is machine.ErrUnreachable), and then its worktree is left as it is.
func (m *Manager) endTerminal(ctx context.Context, t state.Terminal, window string, rule machine.Rule) error {
	e := machine.Ending{Worktree: t.Worktree, Rule: rule, Branch: t.Branch, Base: t.Base, KeepBranch: t.HadBranch, Images: t.ID}
	if window != "" {
		e.Window = machine.Window{ID: window, Terminal: t.ID}
		if !sharedName(t) {
			e.Window.Name = t.Name
		}
	}
	// Its grant on a cloud worker is revoked whatever happens to its window; its folder goes with the window.
	m.revokeGrant(ctx, t.Worker, t.ID)
	ended, err := m.end(ctx, t.Worker, e)
	if err == nil && ended.Unpushed {
		// Its remote-tracking ref can be gone with its branch, deleted by the merge: GitHub still knows what was pushed.
		if e.Pushed = m.pushedCommits(ctx, t); len(e.Pushed) > 0 {
			ended, err = m.end(ctx, t.Worker, e)
		}
	}
	if err == nil {
		m.dropGrant(ctx, t.Worker, t.ID)
	}
	if err != nil || t.Worktree == "" {
		return err
	}
	if ended.Note == "worktree and branch removed" || ended.Note == machine.NoteBranchKept || ended.Note == "" {
		slog.Info("blank terminal ended", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree, "note", ended.Note)
		return nil
	}
	slog.Warn("blank terminal ended", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree, "note", ended.Note)
	return nil
}

// claimEnd makes the caller the one that ends blank terminal id: Close, a state read and the screen check can each see
// to one whose window goes, and two at once would trip over each other removing its worktree and branch. done lets it
// go; it is nil while another has it, and then busy closes once that one is through. Whoever claims it reads its record
// again: another may have ended it before.
func (m *Manager) claimEnd(id string) (done func(), busy <-chan struct{}) {
	m.endMu.Lock()
	defer m.endMu.Unlock()
	if c, ok := m.ending[id]; ok {
		return nil, c
	}
	if m.ending == nil {
		m.ending = map[string]chan struct{}{}
	}
	c := make(chan struct{})
	m.ending[id] = c
	return func() {
		m.endMu.Lock()
		defer m.endMu.Unlock()
		delete(m.ending, id)
		close(c)
	}, nil
}

// awaitEnd is claimEnd, waiting while another has it.
func (m *Manager) awaitEnd(id string) (done func()) {
	for {
		done, busy := m.claimEnd(id)
		if done != nil {
			return done
		}
		<-busy
	}
}

// unopened is the KillOnReach of a blank terminal whose window never opened, on a worker that couldn't be reached
// to discard its worktree: there is no window to kill, and its worktree and branch go once the worker is back
// (closeOnReach).
const unopened = "unopened"

// discardTerminal gives up on blank terminal t, whose window never opened: its worktree and branch go, whatever is in
// them (machine.Discard). On a worker that can't be reached, t goes on the state file as closed (KillOnReach
// unopened), and they go once it is back.
func (m *Manager) discardTerminal(ctx context.Context, t state.Terminal) {
	err := m.endTerminal(context.WithoutCancel(ctx), t, "", machine.Discard)
	if err == nil {
		return
	}
	if errors.Is(err, machine.ErrUnreachable) && t.Worktree != "" {
		t.Window, t.Pane, t.KillOnReach = "", "", unopened
		perr := m.Store.PutTerminal(t)
		if perr == nil {
			slog.Info("blank terminal not opened: its worktree goes once its worker is back", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree)
			return
		}
		err = errors.Join(err, perr)
	}
	slog.Warn("blank terminal not opened: its worktree is kept", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree, "error", err)
}

// TmuxOfTerminal is the tmux server t's window is on: the Mac's, or its worker's (as TmuxOf is for a job).
func (m *Manager) TmuxOfTerminal(t state.Terminal) *tmux.Tmux {
	if t.Worker == "" || m.Workers == nil {
		return m.Tmux
	}
	return m.workerTmux(t.Worker)
}

// TerminalUnreachable is since when the worker blank terminal t runs on can't be reached; false for one on
// the Mac, or whose worker answers.
func (m *Manager) TerminalUnreachable(t state.Terminal) (time.Time, bool) {
	if t.Worker == "" {
		return time.Time{}, false
	}
	since, _, down := m.Reach.Down(t.Worker)
	return since, down
}

// termReadTimeout bounds a read of a worker's windows for its blank terminals: a state read waits on it.
const termReadTimeout = 5 * time.Second

// terminalWindows is the windows of code-factory's tmux session on the machine alias ("" the Mac) for its blank
// terminals; false when they can't be read: tmux failed, or the worker can't be reached (noted in Reach; one known
// to be unreachable is tried again only once its backoff is over, Reach.Due, and noted back when it answers). A
// terminal on a machine whose windows can't be read is kept as it is.
func (m *Manager) terminalWindows(ctx context.Context, alias string) ([]tmux.Window, bool) {
	if alias == "" {
		ws, err := m.Tmux.Windows(ctx, sessions.TmuxSession)
		return ws, err == nil
	}
	if m.Workers == nil {
		return nil, false
	}
	_, _, down := m.Reach.Down(alias)
	if down && !m.Reach.Due(alias) {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, termReadTimeout)
	defer cancel()
	tm := m.workerTmux(alias)
	ws, err := tm.Windows(ctx, sessions.TmuxSession)
	if err != nil {
		if tm.Unreachable(err) {
			m.Reach.Note(alias, workers.UnreachableError{Msg: err.Error()})
		}
		return nil, false
	}
	if down {
		m.Reach.Note(alias, nil) // back
	}
	return ws, true
}

// CloseTerminal kills a blank terminal's window and takes it off the list, and then its worktree goes when nothing
// was done in it (endTerminal). A window that isn't its own any more (see ownsWindow) is never killed: the record
// just comes off the list. One on a worker that can't be reached comes off the list now, and its window is killed
// and its worktree seen to once the worker is back (closeOnReach).
func (m *Manager) CloseTerminal(ctx context.Context, id string) error {
	defer m.awaitEnd(id)()
	t, ok := m.Store.Terminal(id)
	if !ok || t.KillOnReach != "" {
		return NoTerminal{id}
	}
	if t.Worker != "" && m.Workers == nil {
		return errNoWorkers
	}
	if _, down := m.TerminalUnreachable(t); down {
		return m.closeLater(ctx, t)
	}
	if err := m.endTerminal(context.WithoutCancel(ctx), t, t.Window, closeRule(t)); err != nil {
		if errors.Is(err, machine.ErrUnreachable) {
			return m.closeLater(ctx, t)
		}
		return err
	}
	_, err := m.Store.RemoveTerminal(id)
	return err
}

// closeLater is Close for t, whose worker can't be reached: it comes off the list now, and its window is noted to
// kill once the worker is back (closeOnReach).
func (m *Manager) closeLater(ctx context.Context, t state.Terminal) error {
	// Its grant on a cloud worker is revoked now, at Code Factory Cloud, which doesn't need the worker; its
	// folder goes once the worker is back (endTerminal).
	m.revokeGrant(context.WithoutCancel(ctx), t.Worker, t.ID)
	if _, err := m.Store.UpdateTerminal(t.ID, func(x *state.Terminal) {
		x.KillOnReach, x.Window, x.Pane = t.Window, "", ""
		x.Waiting, x.WaitKind, x.WaitSince = "", "", time.Time{}
	}); err != nil {
		return err
	}
	slog.Info("blank terminal closed while its worker can't be reached: its window goes once the worker is back", "terminal", t.Name, "worker", t.Worker)
	return nil
}

// closeOnReach kills the windows on worker alias of the blank terminals closed while it couldn't be reached
// (KillOnReach), only while each is still the terminal's own (ownsWindow), and sees to their worktrees (endTerminal),
// then takes them off the state file. One whose window never opened (unopened) has its worktree discarded.
func (m *Manager) closeOnReach(ctx context.Context, alias string) {
	var closed []state.Terminal
	for _, t := range m.Store.Terminals() {
		if t.Worker == alias && t.KillOnReach != "" {
			closed = append(closed, t)
		}
	}
	for _, t := range closed {
		done, _ := m.claimEnd(t.ID)
		if done == nil {
			continue // a new Review is seeing to it (awaitReviewEnds)
		}
		err := m.endClosed(ctx, t.ID)
		done()
		if errors.Is(err, machine.ErrUnreachable) {
			return
		}
	}
}

// endClosed is closeOnReach for the terminal id, which the caller has claimed (claimEnd). Nothing for one that is off the
// state file, or isn't closed. What went wrong is logged, and returned.
func (m *Manager) endClosed(ctx context.Context, id string) error {
	t, ok := m.Store.Terminal(id)
	if !ok || t.KillOnReach == "" {
		return nil
	}
	window, rule := t.KillOnReach, closeRule(t)
	if window == unopened {
		window, rule = "", machine.Discard
	}
	if err := m.endTerminal(context.WithoutCancel(ctx), t, window, rule); err != nil {
		slog.Warn("ending a blank terminal closed while its worker was away", "terminal", t.Name, "worker", t.Worker, "error", err)
		return err
	}
	if _, err := m.Store.RemoveTerminal(t.ID); err != nil {
		slog.Error("taking a closed blank terminal off", "terminal", t.Name, "error", err)
		return err
	}
	slog.Info("closed blank terminal's window killed now its worker is back", "terminal", t.Name, "worker", t.Worker)
	return nil
}

// DropClosedTerminals takes off the state file the blank terminals on worker alias closed while it couldn't be
// reached (KillOnReach): the worker was removed, so their windows can't be killed or their worktrees seen to here.
func (m *Manager) DropClosedTerminals(alias string) {
	for _, t := range m.Store.Terminals() {
		if t.Worker != alias || t.KillOnReach == "" {
			continue
		}
		if _, err := m.Store.RemoveTerminal(t.ID); err != nil {
			slog.Error("taking a closed blank terminal of a removed worker off", "terminal", t.Name, "worker", alias, "error", err)
			continue
		}
		slog.Info("closed blank terminal dropped with its removed worker: its window and worktree there are left as they are", "terminal", t.Name, "worker", alias)
	}
}

// ownsWindow is whether w is t's window: its id matches, and it carries t's id in its tmux.TerminalOption. The id
// alone isn't enough: once the tmux server that held it exits (a blank terminal's exit can close the session's last
// window), a later server can give the id to another window, a job's, which has no such option. The option, unlike
// the name, survives a rename by hand. A window opened before code-factory set the option has none: it is t's while
// its name is still t's, as before (renamed, it can't be told from another window, and the record drops), unless that
// name can be another's (sharedName). w must be on t's machine's tmux server.
func ownsWindow(t state.Terminal, w tmux.Window) bool {
	if w.ID != t.Window {
		return false
	}
	if w.Terminal == "" {
		return !sharedName(t) && w.Name == t.Name
	}
	return w.Terminal == t.ID
}

// sharedName is whether t's name can be another terminal's too: a triage or review terminal named
// for its issue or pull request, not its id. An
// unmarked window of that name is never taken for t's: windows of such terminals are always marked, and one just made
// for a later terminal has no mark yet (tmux.NewWindow).
func sharedName(t state.Terminal) bool {
	return (t.Issue > 0 || t.PullRequest > 0) && t.Name == terminalName(t)
}

// Terminal is the blank terminal id when it is still running (as Terminals lists it).
func (m *Manager) Terminal(ctx context.Context, id string) (state.Terminal, bool) {
	ts := m.Terminals(ctx)
	i := slices.IndexFunc(ts, func(t state.Terminal) bool { return t.ID == id })
	if i < 0 {
		return state.Terminal{}, false
	}
	return ts[i], true
}

// Terminals is every blank terminal still running, on the Mac and on workers. One whose window is gone (it goes
// when its shell or claude exits; a window with its id that isn't marked as its own is another's, see ownsWindow, and
// is left alone), or whose pane is dead (a window opened before that; it is killed then), drops off the list, and its
// worktree goes as on Close (endTerminal; on a worker, or for a review terminal, in the background, so a state read doesn't wait on ssh or GitHub). When a machine's tmux can't be read, its terminals are listed as the state
// file has them: one on a worker that can't be reached is kept, and shown unreachable (TerminalUnreachable). One
// closed while its worker couldn't be reached isn't listed.
func (m *Manager) Terminals(ctx context.Context) []state.Terminal {
	var all []state.Terminal
	for _, t := range m.Store.Terminals() {
		if t.KillOnReach == "" {
			all = append(all, t)
		}
	}
	if len(all) == 0 {
		return all
	}
	type read struct {
		ws []tmux.Window
		ok bool
	}
	// Each machine's windows are read at once, so a slow worker holds a state read up for one termReadTimeout, not one
	// for each worker.
	var aliases []string
	for _, t := range all {
		if !slices.Contains(aliases, t.Worker) {
			aliases = append(aliases, t.Worker)
		}
	}
	got := make([]read, len(aliases))
	var wg sync.WaitGroup
	for i, alias := range aliases {
		wg.Go(func() {
			ws, ok := m.terminalWindows(ctx, alias)
			got[i] = read{ws, ok}
		})
	}
	wg.Wait()
	reads := make(map[string]read, len(aliases))
	for i, alias := range aliases {
		reads[alias] = got[i]
	}
	var out []state.Terminal
	for _, t := range all {
		if r := reads[t.Worker]; r.ok {
			out = append(out, m.stillRunning(ctx, []state.Terminal{t}, r.ws)...)
		} else {
			out = append(out, t)
		}
	}
	return out
}

// stillRunning is those of ts, all on the machine whose windows ws are, that still run; the others have ended, and
// come off the list as Terminals says.
func (m *Manager) stillRunning(ctx context.Context, ts []state.Terminal, ws []tmux.Window) []state.Terminal {
	var out []state.Terminal
	var errs []error
	for _, t := range ts {
		i := slices.IndexFunc(ws, func(w tmux.Window) bool { return ownsWindow(t, w) })
		if i >= 0 && !ws[i].Dead {
			out = append(out, t)
			continue
		}
		if err := m.dropEnded(ctx, t); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		slog.Warn("blank terminals: dropping the ended ones", "error", err)
	}
	return out
}

// dropEnded takes t, which has ended, off the state file: its window, dead, is killed while it is still its own, and
// its worktree seen to. One that is being ended already (Close, another read) is left to that: on the Mac this waits
// for it, so a terminal off the list has had its worktree seen to; on a worker it doesn't, as that is over ssh, nor for
// a review terminal on its pull request's branch, as that may read GitHub (endTerminal). That review terminal stays on
// the state file, claimed (claimEnd), until its worktree has been seen to: a new Review of the branch waits for it
// (awaitReviewEnds), and one code-factory stopped in the middle of is ended when it starts again. When its worker can't be
// reached to end it, it stays there as closed (closeLater), and is ended once the worker is back.
func (m *Manager) dropEnded(ctx context.Context, t state.Terminal) error {
	var done func()
	onBranch := closeRule(t) == machine.RemoveIfPushed
	wait := t.Worker == "" && !onBranch
	if wait {
		done = m.awaitEnd(t.ID)
	} else if done, _ = m.claimEnd(t.ID); done == nil {
		return nil
	}
	if now, ok := m.Store.Terminal(t.ID); !ok || now.KillOnReach != "" {
		done()
		return nil // ended, or closed, since its machine's windows were read
	}
	end := func() error {
		return m.endTerminal(context.WithoutCancel(ctx), t, t.Window, closeRule(t))
	}
	endThenRemove := func() error {
		defer done()
		err := end()
		if errors.Is(err, machine.ErrUnreachable) {
			return m.closeLater(ctx, t)
		}
		_, rerr := m.Store.RemoveTerminal(t.ID)
		return errors.Join(err, rerr)
	}
	if wait {
		return endThenRemove()
	}
	background := endThenRemove
	if !onBranch {
		_, err := m.Store.RemoveTerminal(t.ID)
		done()
		if err != nil {
			return err
		}
		background = end
	}
	// Over ssh, or GitHub's answer, and the state read doesn't wait on either.
	go func() {
		if err := background(); err != nil {
			slog.Warn("blank terminals: ending an ended one", "terminal", t.Name, "worker", t.Worker, "error", err)
		}
	}()
	return nil
}
