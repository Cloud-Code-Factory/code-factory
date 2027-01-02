package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// UnknownRepo is a repo name the config doesn't have.
type UnknownRepo struct{ Name string }

func (e UnknownRepo) Error() string { return "no repo " + e.Name + " in the config" }

// BadKind is a blank terminal kind that is neither shell nor claude.
type BadKind struct{ Kind string }

func (e BadKind) Error() string {
	return fmt.Sprintf("a blank terminal is %q or %q, not %q", state.TermShell, state.TermClaude, e.Kind)
}

// BadIssueTerminal is a triage or explain terminal asked for wrongly: a negative issue number, a shell (either is
// claude), or to explain no issue, or one that is neither human nor waiting.
type BadIssueTerminal struct {
	Issue         int
	Kind, Explain string
}

func (e BadIssueTerminal) Error() string {
	switch {
	case !canExplain(e.Explain):
		return fmt.Sprintf("an explain terminal is for a %s or %s issue, not %q", config.AsideHuman, config.AsideWaiting, e.Explain)
	case e.Issue < 0:
		return fmt.Sprintf("no issue #%d: a terminal's issue is a positive number", e.Issue)
	case e.Explain != "" && e.Issue == 0:
		return "an explain terminal needs an issue"
	case e.Explain != "":
		return fmt.Sprintf("a %s terminal can't be an explain terminal: that is a %s terminal", e.Kind, state.TermClaude)
	}
	return fmt.Sprintf("a %s terminal can't be a triage terminal: triage runs in a %s terminal", e.Kind, state.TermClaude)
}

// canExplain is whether explain is one a terminal can have (state.Terminal's Explain), "" included.
func canExplain(explain string) bool {
	return explain == "" || explain == config.AsideHuman || explain == config.AsideWaiting
}

// NoTerminal is a blank terminal id the state file doesn't have.
type NoTerminal struct{ ID string }

func (e NoTerminal) Error() string { return "no blank terminal " + e.ID }

// TerminalOpening is a blank terminal to open: its repo, its kind (state.TermShell or state.TermClaude) and the worker it
// opens on ("" the Mac), with the issue of a triage terminal, or of an explain terminal and the
// list it is opened from (state.Terminal's Explain), or the pull request of a review terminal
// and whether that one also fixes what it finds (Review & fix).
type TerminalOpening struct {
	Repo, Kind, Worker string
	Issue, PullRequest int
	Explain            string
	Fix                bool
}

// OpenTerminal opens a blank terminal on the Mac (worker "") or on the worker with that alias, through its
// machine (internal/machine): Begin's gate, then the shell in the repo's checkout (no worktree, no branch), or claude
// without the job hooks, with no prompt and Remote Control on under its window name (a triage or explain terminal's aside,
// and a review terminal's, below), in a worktree of its own: term-<id4> on the branch code-factory/term-<id4>, from the machine's base
// (terminalDir), then Open, through code-factory's launcher. A gate that refuses (on this Mac, a repo folder that is
// missing; on a worker, its readiness check) or a worktree that can't be made is Refused, with nothing opened; when
// it ends, endTerminal removes the worktree. Both run on the repo's account's environment, without the forbidden
// variables. No slot is held, here or on a worker. A machine that
// can't take one (placement: the repo's Never use workers is on, it is being set up, or it runs a capacity test) is
// a WorkerNotReady. On a cloud worker it reaches GitHub through a grant of its own, as a job does:
// placed before its checkout or worktree, and revoked, with its folder removed, when it ends or fails to open.
//
// With an issue (above 0) it is a triage terminal: claude, whose first prompt is /triage <issue>; or, with Explain too, an
// explain terminal, whose first prompt is code-factory's own explain-issue. An issue has at most one of the two
// open, on any machine: while one runs, it is returned and nothing new opens. Its name (window.TerminalName) may be
// another's too: a terminal is told apart by its id, never by its name. In a repo set to "only assigned to me", an issue
// that is nobody's is assigned to you once its triage terminal is open (assignTriaged); an explain terminal assigns nobody.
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
	if issue < 0 || (issue > 0 && kind != state.TermClaude) || !canExplain(o.Explain) || (o.Explain != "" && issue == 0) {
		return state.Terminal{}, BadIssueTerminal{Issue: issue, Kind: kind, Explain: o.Explain}
	}
	if o.PullRequest < 0 || (o.PullRequest > 0 && (kind != state.TermClaude || issue > 0)) || (o.Fix && o.PullRequest == 0) {
		return state.Terminal{}, BadReview{PullRequest: o.PullRequest, Issue: issue, Kind: kind, Fix: o.Fix}
	}
	if err := m.knownWorker(worker); err != nil {
		return state.Terminal{}, err
	}
	if issue > 0 {
		// One at a time for the issue, so two clicks at once, Explain and Start triage too, can't both find none open; other issues' open
		// alongside.
		defer m.itemLock(repo.Name, issue)()
		if t, ok := m.IssueTerminal(ctx, repo.Name, issue); ok {
			return t, nil
		}
	}
	id := newID()
	t := state.Terminal{ID: id, Repo: repo.Name, Kind: kind, Created: time.Now().UTC(), Issue: issue, Explain: o.Explain, PullRequest: o.PullRequest, Fix: o.Fix, Worker: worker}
	t.Name = window.TerminalName(t)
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
	t, err := m.openNew(ctx, repo, t)
	if err != nil || issue == 0 || o.Explain != "" || !repo.OnlyAssignedToMe {
		return t, err
	}
	return m.assignTriaged(ctx, repo, t), nil
}

// assignTimeout is the longest Start triage waits for GitHub to assign its issue, its terminal open already.
const assignTimeout = 15 * time.Second

// assignTriaged assigns the issue of triage terminal t, just opened in a repo set to "only assigned to me", to the
// Mac's gh login when it is nobody's, wherever t runs: until it is assigned, the queue holds it out. A failure is
// logged and said in t's notice, and t stays open.
func (m *Manager) assignTriaged(ctx context.Context, repo config.Repo, t state.Terminal) state.Terminal {
	ctx, cancel := context.WithTimeout(ctx, assignTimeout)
	defer cancel()
	err := claims.AssignIfNobodys(ctx, repo, t.Issue, github.LoginOfGh)
	if err == nil {
		return t
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("GitHub didn't answer within %v", assignTimeout)
	}
	if github.IsRateLimit(err) {
		err = errors.New(github.Limiting) // the notice stays, and has no time zone to say until when in
	}
	slog.Warn("a triaged issue wasn't assigned to you", "repo", repo.Name, "issue", t.Issue, "terminal", t.ID, "error", err)
	says := fmt.Sprintf("#%d wasn't assigned to you: %v", t.Issue, err)
	add := func(x *state.Terminal) { x.Notice = strings.TrimSpace(x.Notice + " " + says) }
	add(&t)
	if _, err := m.Store.UpdateTerminal(t.ID, add); err != nil {
		slog.Warn("saving a triage terminal's notice", "terminal", t.ID, "error", err)
	}
	return t
}

// openNew opens t, a blank terminal OpenTerminal has checked and found no open one for.
func (m *Manager) openNew(ctx context.Context, repo config.Repo, t state.Terminal) (state.Terminal, error) {
	worker := t.Worker
	if err := m.refusedBy(ctx, repo, worker, placement.Terminal); err != nil {
		return state.Terminal{}, err
	}
	if t.PullRequest > 0 {
		m.awaitReviewEnds(ctx, repo.Name, t.PullRequest, worker)
		pr, err := m.readForReview(ctx, repo.Name, t.PullRequest, t.Fix)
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
	if err != nil && st.stopped() {
		return state.Terminal{}, errStopped
	}
	if err != nil {
		return state.Terminal{}, st.refused(err)
	}
	defer begun.Done()
	// Until it is on the list, its window is opening, so a state read in between doesn't list it as unknown.
	m.markOpening(t.Name, true)
	defer m.markOpening(t.Name, false)
	opened, err := begun.Open(ctx, machine.Opening{Name: t.Name, Dir: dir, Terminal: t.ID, Prompt: firstPrompt(t), Plugin: needsPlugin(t)})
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

// needsPlugin is whether t's session gets a command of code-factory's own plugin typed: an explain terminal's first
// prompt, or Merge in a review terminal, which a fork's and one that is Apart don't have.
func needsPlugin(t state.Terminal) bool {
	return t.Explain != "" || t.PullRequest > 0 && !t.Fork && !t.Apart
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
		ended, eerr := m.endTerminal(ctx, t, window.CloseRule(t))
		if eerr = errors.Join(eerr, ended.Unreachable()); eerr != nil {
			slog.Warn("blank terminal not kept", "terminal", t.ID, "worker", t.Worker, "error", eerr)
		}
		return state.Terminal{}, err
	}
	return t, nil
}

// terminalDir passes blank terminal t's gate on its machine (machine.Begin) and gives the start and where t works
// there: a shell in the repo's checkout, prepared (on a worker, the clone, made on first use and fetched first), and
// Claude in a worktree of its own, term-<id4> on the branch code-factory/term-<id4>, from the machine's base, or
// on the branch t already names (a review terminal's), or at its commit when that is in use and t only reviews (Apart), which it records on t. A gate that refuses, a machine that can't be reached and a failed first clone (with what gh and git
// said) are refused; nothing is opened.
func (m *Manager) terminalDir(ctx context.Context, repo config.Repo, acct config.Account, t *state.Terminal) (*machine.Start, string, error) {
	what, where := "shell", "in "+repo.MacFolder(m.home())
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
		switch {
		case errors.As(err, new(config.NotFound)):
			return noWorker(t.Worker)
		case errors.Is(err, machine.ErrNotReady):
			return WorkerNotReady{Worker: t.Worker, Msg: err.Error() + ": no terminal opened"}
		case errors.Is(err, machine.ErrUnreachable):
			return terminalUnreachable(t.Worker, err)
		case errors.As(err, new(machine.CloneFailed)), errors.As(err, new(machine.CloneBlocked)):
			return Refused{fmt.Sprintf("no %s opened: %v", what, err)}
		case t.Fix && errors.As(err, new(machine.BranchInUse)):
			return Refused{fmt.Sprintf("no %s opened: %v. Review & fix pushes to that branch, so it needs it: switch that worktree to another branch, or remove it once nothing in it is needed, and try again. Review works without it", what, err)}
		case t.Kind == state.TermClaude:
			return Refused{fmt.Sprintf("no %s opened: couldn't make its worktree %s: %v", what, where, err)}
		}
		return fmt.Errorf("no shell opened: %w", err)
	}
	begun, err := m.machineFor(t.Worker).Begin(ctx, machine.What{Kind: machine.KindOf(t.Kind), Repo: repo, Account: acct,
		Model: m.Cfg.ModelFor(repo), Triage: t.Issue > 0 && t.Explain == ""})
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
	switch name := "term-" + t.ID[:4]; {
	case t.Branch == "":
		wt, err = begun.Worktree(ctx, name)
	case t.Fix: // it pushes to the branch, so it has to have it
		wt, err = begun.BranchWorktree(ctx, name, t.Branch)
	default:
		wt, err = begun.WorktreeAtBranch(ctx, name, t.Branch)
	}
	if err != nil {
		return failed(err)
	}
	if wt.InUse != "" {
		t.Apart, t.Mergeable = true, false
		wt.Notice = fmt.Sprintf("The branch %s is checked out in another worktree, %s, so this review is on a branch of its own at the pull request's newest commit on GitHub, with no Merge.", t.Branch, wt.InUse)
	}
	t.Worktree, t.Branch, t.Base, t.Notice, t.HadBranch = wt.Path, wt.Branch, wt.Base, wt.Notice, wt.HadBranch
	return begun, wt.Path, nil
}

// terminalUnreachable is a blank terminal refused because its worker couldn't be reached (err), as one that isn't
// ready is.
func terminalUnreachable(worker string, err error) error {
	return WorkerNotReady{Worker: worker, Msg: fmt.Sprintf("worker %s is unreachable: no terminal opened: %v", worker, err)}
}

// IssueTerminal is the triage or explain terminal running for repo's issue, if one is.
func (m *Manager) IssueTerminal(ctx context.Context, repo string, issue int) (state.Terminal, bool) {
	ts := m.Terminals(ctx)
	i := slices.IndexFunc(ts, func(t state.Terminal) bool { return t.Repo == repo && t.Issue == issue })
	if i < 0 {
		return state.Terminal{}, false
	}
	return ts[i], true
}

// itemLock is the lock of one issue's triage or explain terminal or one pull request's review terminal, with how many hold it or wait for it.
type itemLock struct {
	mu sync.Mutex
	n  int
}

// itemLock takes the lock of repo's issue or pull request n (GitHub numbers the two together), waiting while another
// terminal for it opens, and returns what lets it go. itemMu is held only to find the lock, never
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

// markOpening marks a blank terminal's window name as opening, or no longer. It counts them: two triage, explain or review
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

// endTerminal ends blank terminal t through its machine (window.Windows.End): it kills its window while that is still t's
// own, then applies rule to t's worktree. A shell, or a terminal from before worktrees, has no worktree to touch. An
// error is the window not ended, and then its worktree is left as it is. On a worker that can't be reached it is Later,
// and Record is for t's entry in the state file: it is ended once the worker is back (catchUp).
func (m *Manager) endTerminal(ctx context.Context, t state.Terminal, rule machine.Rule) (window.Ended, error) {
	ctx = context.WithoutCancel(ctx)
	return m.windows().End(ctx, window.OfTerminal(t), rule, m.aroundTerminal(ctx, t))
}

// aroundTerminal is what blank terminal t does around the end of its window, now or once its worker is back: its grant
// goes, commits only GitHub still has count as pushed, and what was kept is logged.
func (m *Manager) aroundTerminal(ctx context.Context, t state.Terminal) window.Round {
	return func(end window.Step) (machine.Ended, error) {
		// Its grant on a cloud worker is revoked whatever happens to its window, at Code Factory Cloud, which doesn't need
		// the worker; its folder goes with the window.
		m.revokeGrant(ctx, t.Worker, t.ID)
		ended, err := end()
		if err == nil && ended.Unpushed {
			// Its remote-tracking ref can be gone with its branch, deleted by the merge: GitHub still knows what was pushed.
			if pushed := m.pushedCommits(ctx, t); len(pushed) > 0 {
				ended, err = end(pushed...)
			}
		}
		if err != nil {
			return ended, err
		}
		m.dropGrant(ctx, t.Worker, t.ID)
		if t.Worktree == "" {
			return ended, nil
		}
		log := slog.Warn
		if ended.Note == "worktree and branch removed" || ended.Note == machine.NoteBranchKept || ended.Note == "" {
			log = slog.Info
		}
		log("blank terminal ended", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree, "note", ended.Note)
		return ended, nil
	}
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
		delete(m.ended, id) // it is off the state file, or its end failed and it is listed again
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

// discardTerminal gives up on blank terminal t, whose window never opened: its worktree and branch go, whatever is in
// them (machine.Discard). On a worker that can't be reached, t goes on the state file as closed, and they go once it is
// back.
func (m *Manager) discardTerminal(ctx context.Context, t state.Terminal) {
	ended, err := m.endTerminal(ctx, t, machine.Discard)
	if err = errors.Join(err, ended.Unreachable()); err == nil {
		return
	}
	if ended.Later {
		if t.WindowRecord = ended.Record; window.OfTerminal(t).Left() {
			perr := m.Store.PutTerminal(t)
			if perr == nil {
				slog.Info("blank terminal not opened: its worktree goes once its worker is back", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree)
				return
			}
			err = errors.Join(err, perr)
		}
	}
	slog.Warn("blank terminal not opened: its worktree is kept", "terminal", t.ID, "worker", t.Worker, "worktree", t.Worktree, "error", err)
}

// termReadTimeout bounds a read of a worker's windows for its blank terminals: a state read waits on it.
const termReadTimeout = 5 * time.Second

// terminalWindows is the windows of code-factory's tmux session on the machine alias ("" the Mac) for its blank
// terminals; false when they can't be read: tmux failed, or the worker can't be reached (noted in Reach; one known
// to be unreachable is tried again only once its backoff is over, Reach.Due, and noted back when it answers). A
// terminal on a machine whose windows can't be read is kept as it is.
func (m *Manager) terminalWindows(ctx context.Context, alias string) ([]tmux.Window, bool) {
	if alias == "" {
		ws, err := m.macWindows(ctx)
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
			m.Reach.Note(alias, m.Workers.Unreachable(alias, err))
		}
		return nil, false
	}
	if down {
		m.Reach.Note(alias, nil) // back
	}
	return ws, true
}

// CloseTerminal kills a blank terminal's window and takes it off the list, and then its worktree goes when nothing
// was done in it (endTerminal). A window that isn't its own any more is never killed: the record just comes off the
// list. One on a worker that can't be reached comes off the list now, and its window is killed and its worktree seen to
// once the worker is back (catchUp).
func (m *Manager) CloseTerminal(ctx context.Context, id string) error {
	defer m.awaitEnd(id)()
	t, ok := m.Store.Terminal(id)
	if !ok || !window.OfTerminal(t).Open() {
		return NoTerminal{id}
	}
	if t.Worker != "" && m.Workers == nil {
		return errNoWorkers
	}
	ended, err := m.endTerminal(ctx, t, window.CloseRule(t))
	if err != nil {
		return err
	}
	return m.takeOff(t, ended)
}

// takeOff takes blank terminal t, ended as endTerminal says, off the list. Its entry goes off the state file, or stays
// as closed until its worker is back.
func (m *Manager) takeOff(t state.Terminal, ended window.Ended) error {
	if !ended.Later {
		_, err := m.Store.RemoveTerminal(t.ID)
		return err
	}
	if _, err := m.Store.UpdateTerminal(t.ID, func(x *state.Terminal) {
		x.WindowRecord = ended.Record
		x.Waiting, x.WaitKind, x.WaitSince = "", "", time.Time{}
	}); err != nil {
		return err
	}
	slog.Info("blank terminal closed while its worker can't be reached: its window goes once the worker is back", "terminal", t.Name, "worker", t.Worker)
	return nil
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
// when its shell or claude exits; a window with its id that isn't marked as its own is another's, see window.Window.Is, and
// is left alone), or whose pane is dead (a window opened before that; it is killed then), drops off the list, and its
// worktree goes as on Close (endTerminal; on a worker, or for a review terminal, in the background, so a state read doesn't wait on ssh or GitHub). When a machine's tmux can't be read, its terminals are listed as the state
// file has them: one on a worker that can't be reached is kept, and shown unreachable (Away). One
// closed while its worker couldn't be reached isn't listed.
func (m *Manager) Terminals(ctx context.Context) []state.Terminal {
	all := m.openTerminals()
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

// LastTerminals is Terminals without waiting on any tmux, for the state: one that ended by itself comes off the list with
// the next background read (ReadMacTmux, or on a worker WatchWorkers), also while its worktree is still being seen to (dropEnded).
func (m *Manager) LastTerminals() []state.Terminal {
	m.endMu.Lock()
	ended := maps.Clone(m.ended) // before the state file is read: one that comes off both meanwhile isn't listed
	m.endMu.Unlock()
	return slices.DeleteFunc(m.openTerminals(), func(t state.Terminal) bool { return ended[t.ID] })
}

// noteEnded notes that t was seen to have ended, so the state leaves it out until whoever claims its end is
// through (claimEnd): a dropEnded of it must follow. It is false when that was noted already.
func (m *Manager) noteEnded(t state.Terminal) bool {
	m.endMu.Lock()
	defer m.endMu.Unlock()
	if m.ended[t.ID] {
		return false
	}
	if m.ended == nil {
		m.ended = map[string]bool{}
	}
	m.ended[t.ID] = true
	return true
}

// openTerminals is the state file's terminals that weren't closed.
func (m *Manager) openTerminals() []state.Terminal {
	return slices.DeleteFunc(m.Store.Terminals(), func(t state.Terminal) bool { return !window.OfTerminal(t).Open() })
}

// stillRunning is those of ts, all on the machine whose windows ws are, that still run; the others have ended, and
// come off the list as Terminals says.
func (m *Manager) stillRunning(ctx context.Context, ts []state.Terminal, ws []tmux.Window) []state.Terminal {
	out, gone := whichRun(ts, ws)
	for _, t := range gone {
		m.noteEnded(t) // all of them first: dropping one can wait on its worktree
	}
	m.dropAll(ctx, gone)
	return out
}

// whichRun is those of ts, all on the machine whose windows ws are, that still run, and those that have ended.
func whichRun(ts []state.Terminal, ws []tmux.Window) (run, gone []state.Terminal) {
	for _, t := range ts {
		if i := slices.IndexFunc(ws, window.OfTerminal(t).Is); i >= 0 && !ws[i].Dead {
			run = append(run, t)
		} else {
			gone = append(gone, t)
		}
	}
	return run, gone
}

// dropAll drops the ended terminals gone, one after another (dropEnded).
func (m *Manager) dropAll(ctx context.Context, gone []state.Terminal) {
	var errs []error
	for _, t := range gone {
		if err := m.dropEnded(ctx, t); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		slog.Warn("blank terminals: dropping the ended ones", "error", err)
	}
}

// dropEnded takes t, which has ended, off the state file: its window, dead, is killed while it is still its own, and
// its worktree seen to. One that is being ended already (Close, another read) is left to that: on the Mac this waits
// for it, so a terminal off the list has had its worktree seen to; on a worker it doesn't, as that is over ssh, nor for
// a review terminal on its pull request's branch, as that may read GitHub (endTerminal). That review terminal stays on
// the state file, claimed (claimEnd), until its worktree has been seen to: a new Review of the branch waits for it
// (awaitReviewEnds), and one code-factory stopped in the middle of is ended when it starts again. When its worker can't be
// reached to end it, it stays there as closed (takeOff), and is ended once the worker is back.
func (m *Manager) dropEnded(ctx context.Context, t state.Terminal) error {
	m.noteEnded(t) // before the claim: Close may have it, and be seeing to its worktree
	var done func()
	onBranch := window.CloseRule(t) == machine.RemoveIfPushed
	wait := t.Worker == "" && !onBranch
	if wait {
		done = m.awaitEnd(t.ID)
	} else if done, _ = m.claimEnd(t.ID); done == nil {
		return nil
	}
	if now, ok := m.Store.Terminal(t.ID); !ok || !window.OfTerminal(now).Open() {
		done()
		return nil // ended, or closed, since its machine's windows were read
	}
	m.noteEnded(t) // again: one that had the claim until now, and couldn't end it, took the note with it
	endThenRemove := func() error {
		defer done()
		ended, err := m.endTerminal(ctx, t, window.CloseRule(t))
		return errors.Join(err, m.takeOff(t, ended))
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
		background = func() error {
			ended, err := m.endTerminal(ctx, t, window.CloseRule(t))
			return errors.Join(err, ended.Unreachable())
		}
	}
	// Over ssh, or GitHub's answer, and the state read doesn't wait on either.
	go func() {
		if err := background(); err != nil {
			slog.Warn("blank terminals: ending an ended one", "terminal", t.Name, "worker", t.Worker, "error", err)
		}
	}()
	return nil
}
