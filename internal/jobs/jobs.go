// Package jobs starts and keeps jobs: a queue item claimed and run in its own session. The API's Start and the
// scheduler's Auto call it. It keeps every job in the state file.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Manager starts jobs and keeps them.
type Manager struct {
	Cfg       *config.Config
	Store     *state.Store
	Tmux      *tmux.Tmux
	Self      string          // this binary: the windows run `Self launch <file>`, the status line `Self statusline <file>`
	Dir       string          // code-factory's folder: launch files and usage files go under it
	PluginDir string          // code-factory's plugin, passed with --plugin-dir
	HookBase  string          // http://127.0.0.1:<port>: hooks post to HookBase/hook/<job id>
	Env       []string        // the environment jobs start from (CleanEnv takes the forbidden variables out)
	Notify    notify.Notifier // tells you when a job starts waiting on you (watch.go); nil: no notifications
	// Workers reaches the workers a job may run on (worker.go, ADR 0007); nil: none. WorkerSocket is the tmux
	// server (tmux -L) the jobs' windows are on there, and WorkerBin finds code-factory's binary for a worker's OS
	// and CPU (nil: workerbin.Path).
	Workers      *workers.SSH
	WorkerSocket string
	WorkerBin    func(goos, goarch string) (string, error)
	// Reach is whether each worker can be reached: its jobs' commands there note it, and a job on a worker
	// that can't be reached is kept, shown unreachable, and caught up with once it is back (unreachable.go).
	Reach *workers.Reach
	// Holds are the renewals of Fly Sprites' refused keep-awake tokens, which the reads of their jobs start (renewHold);
	// nil: none is renewed but by a job's start.
	Holds *workers.HoldRenewals
	// Readiness is a worker's last readiness check (workers.Monitor.Last): a worker's usage for an account is taken in
	// only while it is signed in there as here. nil: no worker's usage is taken in.
	Readiness func(alias string) (workers.Readiness, bool)
	// Uses is asked for the machine before every start (machine.Begin); nil: every start gets it.
	Uses *uses.Uses
	// Placement says whether a machine can take a job or a blank terminal: asked before every start (refusedBy). nil: one
	// that knows only the config, the state file and the capacity tests, so no cloud worker takes a job.
	Placement *placement.Checker
	// Grants gives the jobs on a cloud worker their GitHub access (grant.go); nil: none has one.
	Grants Grants
	// OnChange is called after every status change (move, watch.go), with the job before and after; a new job's
	// first status comes from the zero Job. The scheduler hangs on it.
	OnChange func(before, after state.Job)

	mu       sync.Mutex
	starting map[string]string // repo#number of the issues a Start or a Resume holds right now, and which ("started", "resumed")
	queues   tracker.Cache     // each repo's last queue read
	idle     idleClock         // how long each busy job's screen has read idle (idle.go)
	server   serverWatch       // the Mac's tmux server's pid, as the screen check last read it (server.go)
	mac      macTmux           // the Mac's windows and panes, as last read (mactmux.go)

	// serversMu guards what the round trips to the workers read of their tmux servers (server.go): each one's pid,
	// the windows of code-factory's session there, and the workers whose jobs the restart check left until they are
	// back (recoverOnReach).
	serversMu      sync.Mutex
	servers        map[string]*serverWatch
	workerWindows  map[string][]tmux.Window
	workerPIDs     map[string]map[string]int  // each worker's live panes' root processes, as last read (noteWorkerPIDs)
	endedWindows   map[string]map[string]bool // by alias, the windows code-factory ended there (forgetWorkerWindow)
	recoverOnReach map[string]map[string]bool // by alias, the ids of the jobs the restart check left there

	// wholeMu guards wholeParts: by job id, the jobs whose spool's last read was cut short inside a line by a part
	// shrunk to share a collect (worker.go): their next collect asks for a full part (machine.Spool.Whole).
	wholeMu    sync.Mutex
	wholeParts map[string]bool

	// startsMu guards starts: the starts of jobs and blank terminals under way (starts.go), and quitting, once they are
	// stopped (StopStarts).
	startsMu sync.Mutex
	starts   map[*starting]bool
	quitting bool

	openMu  sync.Mutex
	opening map[string]int // names of blank terminals' windows made and not yet on the state file's list, and how many of each
	// itemMu guards itemLocks: an issue's triage or explain terminal and a pull request's review terminal each open under its own
	// lock there (itemLock), so it has at most one, and one opening on a slow worker holds up no other's.
	itemMu    sync.Mutex
	itemLocks map[string]*itemLock
	// pullMu guards pullReads: how many reads of its pull request a review terminal's idle session has under way
	// (readReview), by terminal id.
	pullMu    sync.Mutex
	pullReads map[string]int
	// grantMu guards grantEnds: by job id, the last end of its grant under way (endGrantSoon), closed once it is over.
	grantMu   sync.Mutex
	grantEnds map[string]chan struct{}
	// endMu guards ending: the blank terminals ending now, each with what closes once it has (claimEnd). It guards ended
	// too: the terminals whose session was seen to have ended, still on the state file (noteEnded).
	endMu  sync.Mutex
	ending map[string]chan struct{}
	ended  map[string]bool
	// termChecks are the machines (a worker's alias, "" for the Mac) whose terminals' screens are being read.
	termChecks sync.Map
	// screens is when each session's screen was last read, and which can't be read now (unread.go).
	screens screenReads

	// settleMu guards settling, by startSettle's key: the hooks whose busy screen is being read again (settleStop),
	// and the jobs the flow is typing a step into (typing).
	settleMu sync.Mutex
	settling map[string]bool

	renewing sync.WaitGroup // the renewals of Holds under way

	removals window.Removals // the removals of workers under way that may still put theirs back (KeepLeft)

	mergeMu   sync.Mutex // one worker's usage is taken in at a time (takeUsage)
	usageMu   sync.Mutex
	usageLeft map[string]bool // worker\x00account pairs whose usage is being left out, logged once (sameLogin)
}

// Queue is repo's queue as last read from GitHub (read now if it never was): what the page shows.
func (m *Manager) Queue(ctx context.Context, repo config.Repo) (tracker.Queue, error) {
	return m.queues.Get(ctx, repo, m.Store.Skipped(repo.Name))
}

// PeekQueue is repo's queue as last read from GitHub, without waiting on GitHub: read is false when it was never
// read, and a read is then under way in the background (started now, or one already started).
func (m *Manager) PeekQueue(ctx context.Context, repo config.Repo) (q tracker.Queue, read bool, err error) {
	return m.queues.Peek(ctx, repo, m.Store.Skipped(repo.Name))
}

// LastQueue is repo's queue as last read from GitHub, and read is false when it was never read: unlike PeekQueue, it
// starts no read (the wall display's summary starts no work).
func (m *Manager) LastQueue(repo string) (q tracker.Queue, read bool, err error) {
	return m.queues.Last(repo, m.Store.Skipped(repo))
}

// RefreshQueue reads repo's queue from GitHub now and keeps it: the refresh, and after a change to the queue.
func (m *Manager) RefreshQueue(ctx context.Context, repo config.Repo) (tracker.Queue, error) {
	return m.queues.Refresh(ctx, repo, m.Store.Skipped(repo.Name))
}

// LabelMade notes that GitHub has the label named name in repo now, which the last queue read may not say.
func (m *Manager) LabelMade(repo, name string) { m.queues.LabelMade(repo, name) }

// claim is claims.Claim, after which no queue read before it offers the issues: GitHub may not be read again for a while.
func (m *Manager) claim(ctx context.Context, repo config.Repo, numbers []int, name string) error {
	m.queues.Claimed(repo.Name, numbers)
	defer m.queues.Claimed(repo.Name, numbers) // for a read begun meanwhile too
	return claims.Claim(ctx, repo, numbers, name)
}

// ForgetQueue drops repo's last queue read: the repo was taken out of the config.
func (m *Manager) ForgetQueue(repo string) { m.queues.Forget(repo) }

// Refused is a Start refused before anything reached GitHub: the item isn't in the queue, or is being started.
type Refused struct{ Msg string }

func (e Refused) Error() string { return e.Msg }

// Limited is what a click was refused with because it needs a read while GitHub limits requests: nothing was claimed or
// typed. It is a Refused too.
type Limited struct{ github.RateLimit }

func (e Limited) Unwrap() []error { return []error{Refused{e.Error()}, e.RateLimit} }

// refusedRead refuses a click for a read that failed with err: with why, in the words of format and args, or as Limited.
func refusedRead(err error, format string, args ...any) error {
	if e, ok := errors.AsType[github.RateLimit](err); ok {
		return Limited{e}
	}
	return Refused{fmt.Sprintf(format, args...) + ": " + err.Error()}
}

// warnUnread logs a read that failed with err. One that GitHub's rate limit stopped says nothing: the limit is logged once
// for every read it holds back (internal/github).
func warnUnread(err error, msg string, args ...any) {
	if !github.IsRateLimit(err) {
		slog.Warn(msg, append(args, "error", err)...)
	}
}

// WorkerNotReady is a start refused because of its machine (Worker, "" the Mac), which can't take it, isn't ready or
// can't be reached: a job never fails for that. Nothing is recorded or claimed, and the item stays in the queue, for
// another machine. It is a Refused too.
type WorkerNotReady struct {
	Worker, Msg string
	Reason      placement.Reason // why, as Auto shows it: placement's, or StartRefused. A blank terminal's may have only Msg.
}

// RefusedBy is a start that the machine worker ("" the Mac) refused once placement had let it go ahead, at its gate or
// for want of a grant. name is what its message calls the machine, "" when it names none.
func RefusedBy(worker, name string, why workers.Clause) WorkerNotReady {
	r := placement.Refused(name, why)
	return WorkerNotReady{Worker: worker, Msg: r.String(), Reason: r}
}

func (e WorkerNotReady) Error() string { return e.Msg }
func (e WorkerNotReady) Unwrap() error { return Refused{e.Msg} }

// Failed is a Start that failed: the job is recorded as a failed job (Job), with nothing left claimed.
type Failed struct {
	Job state.Job
	Err error
}

func (e Failed) Error() string { return e.Err.Error() }
func (e Failed) Unwrap() error { return e.Err }

// MissingClaimLabel is why nothing starts in repo while GitHub hasn't got its claim label.
func MissingClaimLabel(repo config.Repo) string {
	return fmt.Sprintf("%s has no %q label on GitHub to claim work with: create it in the repo's panel", repo.Name, repo.Labels.InProgress)
}

// SignInRefused marks the sign-in check's refusal inside a Failed (machine.ErrSignInRefused).
var SignInRefused = machine.ErrSignInRefused

// Start claims the spec numbered number in repo and starts its job, as StartItem does.
func (m *Manager) Start(ctx context.Context, repoName string, number int) (state.Job, error) {
	return m.StartItem(ctx, repoName, tracker.Spec, []int{number})
}

// StartItem claims a queue item (a spec, or an issue group by its numbers) in repo and starts its job: the sign-in
// check first (a refusal leaves no claim, and a failed job), then the worktree, the claim on each of its issues
// (in-progress and a comment naming the worktree) and the session's tmux window. The returned job is working.
func (m *Manager) StartItem(ctx context.Context, repoName, kind string, numbers []int) (state.Job, error) {
	return m.StartItemAs(ctx, repoName, kind, numbers, nil)
}

// StartItemAs is StartItem on the account named *account ("" is the default account) instead of the repo's: a
// start by hand that picks the account for this job alone. nil is the repo's account. The job keeps the account
// it started on, whatever the repo's account becomes later.
func (m *Manager) StartItemAs(ctx context.Context, repoName, kind string, numbers []int, account *string) (state.Job, error) {
	return m.StartItemOn(ctx, repoName, kind, numbers, account, "")
}

// StartItemOn is StartItemAs with the job's session on the worker named by its alias, or on the Mac for ""
// (worker.go): the worker's readiness check (its tools and the account's sign-in there) stands in for the sign-in
// check, and the worktree is made in the repo's clone on the worker.
func (m *Manager) StartItemOn(ctx context.Context, repoName, kind string, numbers []int, account *string, worker string) (state.Job, error) {
	return m.startItem(ctx, repoName, kind, numbers, account, worker, nil, queued)
}

// StartForAuto is StartItemOn on the repo's account for Auto, which leaves a spec alone while its tickets settle: the
// queue is read again as it starts, and may show a ticket created since Auto's pass read it. still, unless nil, is asked
// once the machine's gate let it through, which can take minutes (CloneDue): false gives the start up.
func (m *Manager) StartForAuto(ctx context.Context, repoName, kind string, numbers []int, worker string, still func() bool) (state.Job, error) {
	return m.startItem(ctx, repoName, kind, numbers, nil, worker, still, func(q tracker.Queue, repo, kind string, numbers []int) error {
		it, err := inQueue(q, repo, kind, numbers)
		if err == nil && it.Settling(time.Now()) {
			return Refused{fmt.Sprintf("%s waits for its tickets to settle", refs(numbers))}
		}
		return err
	})
}

// StartAnyway is StartItemOn for a spec with no tickets yet, which is held out of the queue (tracker.Held.StartAnyway):
// it starts whole, as an issue job of its own. Only ever by hand.
func (m *Manager) StartAnyway(ctx context.Context, repoName, kind string, numbers []int, account *string, worker string) (state.Job, error) {
	return m.startItem(ctx, repoName, kind, numbers, account, worker, nil, func(q tracker.Queue, repo, kind string, numbers []int) error {
		if kind != tracker.Issues || !slices.ContainsFunc(q.Held, func(h tracker.Held) bool {
			return h.StartAnyway && slices.Equal([]int{h.Number}, numbers)
		}) {
			return Refused{fmt.Sprintf("%s can't start as a spec with no tickets yet in %s: it changed, or it's blocked, claimed or skipped",
				refs(numbers), repo)}
		}
		return nil
	})
}

// startable says why an item can't start, from its repo's queue as just read, or is nil when it can.
type startable func(q tracker.Queue, repo, kind string, numbers []int) error

// queued is the startable of a queue item.
func queued(q tracker.Queue, repo, kind string, numbers []int) error {
	_, err := inQueue(q, repo, kind, numbers)
	return err
}

// inQueue is the item of repo's queue q with this kind and these numbers, or a Refused when it has none.
func inQueue(q tracker.Queue, repo, kind string, numbers []int) (tracker.Item, error) {
	i := slices.IndexFunc(q.Items, func(it tracker.Item) bool { return it.Kind == kind && slices.Equal(it.Numbers(), numbers) })
	if i < 0 {
		what := "a ready spec"
		if kind == tracker.Issues {
			what = "one of its issue groups"
		}
		return tracker.Item{}, Refused{fmt.Sprintf("%s isn't in %s's queue: it isn't %s, or it's claimed or skipped", refs(numbers), repo, what)}
	}
	return q.Items[i], nil
}

// refusedBy asks placement whether worker ("" the Mac) can take repo's work, about to start: a WorkerNotReady with why
// not, or nil.
func (m *Manager) refusedBy(ctx context.Context, repo config.Repo, worker string, work placement.Work) error {
	p := m.Placement
	if p == nil {
		p = &placement.Checker{Cfg: m.Cfg, Store: m.Store, Testing: m.Uses.Testing}
	}
	if why := p.Refuses(ctx, repo, worker, work); why.Kind != placement.None {
		return WorkerNotReady{Worker: worker, Msg: why.Refusal(work, repo.Name, worker), Reason: why}
	}
	return nil
}

// knownWorker refuses a worker the config hasn't got, or any with no way to reach one; "" is the Mac.
func (m *Manager) knownWorker(worker string) error {
	if worker == "" {
		return nil
	}
	if _, ok := m.Cfg.Worker(worker); !ok {
		return noWorker(worker)
	}
	if m.Workers == nil {
		return RefusedBy(worker, "", workers.Says(errNoWorkers.Error()))
	}
	return nil
}

// startItem is StartItemOn for whatever may lets start, given the queue as read just before, with StartForAuto's still.
func (m *Manager) startItem(ctx context.Context, repoName, kind string, numbers []int, account *string, worker string, still func() bool, may startable) (state.Job, error) {
	if err := m.knownWorker(worker); err != nil {
		return state.Job{}, err
	}
	repo, ok := m.Cfg.Repo(repoName)
	if !ok {
		return state.Job{}, Refused{"no repo " + repoName + " in the config"}
	}
	// Auto's starts too: what stops a job by hand stops every job.
	if err := m.refusedBy(ctx, repo, worker, placement.ByHand); err != nil {
		return state.Job{}, err
	}
	accountName := repo.Account
	if account != nil {
		accountName = *account
	}
	acct, ok := m.Cfg.Account(accountName)
	if !ok {
		return state.Job{}, Refused{fmt.Sprintf("no account named %q in the config", accountName)}
	}
	if len(numbers) == 0 {
		return state.Job{}, Refused{"no numbers to start"}
	}
	release, err := m.hold(repoName, numbers, "started")
	if err != nil {
		return state.Job{}, err
	}
	defer release()

	// The queue is the truth: the item must still be ready and unclaimed in GitHub, and not skipped.
	q, err := m.RefreshQueue(ctx, repo)
	if err != nil {
		return state.Job{}, refusedRead(err, "couldn't read the queue")
	}
	if q.Missing(repo.Labels.InProgress) {
		return state.Job{}, Refused{MissingClaimLabel(repo)}
	}
	if err := may(q, repoName, kind, numbers); err != nil {
		return state.Job{}, err
	}
	// A Close or End job refused halfway puts issues back in the queue while their job still lives.
	if held, ok := m.Store.LiveJobOn(repoName, numbers); ok {
		return state.Job{}, Refused{fmt.Sprintf("job %s still has %s: end it first", held.Name, refs(numbers))}
	}
	// The placed machine's implementers at once: how many implementer subagents the session runs together.
	implementers := m.Cfg.ImplementersOn(worker)
	label := fmt.Sprintf("%s-spec-%d", shortName(repo.Name), numbers[0])
	if kind == tracker.Issues {
		label = fmt.Sprintf("%s-issues-%d", shortName(repo.Name), numbers[0])
	}
	j := state.Job{
		ID: newID(), Repo: repo.Name, Kind: kind, Numbers: slices.Clone(numbers), Account: acct.Name,
		Name: tmux.WindowName(label), Worker: worker,
		SessionID: sessions.NewSessionID(), HookToken: newID() + newID(), Started: time.Now().UTC(), Implementers: implementers,
		RepoConfig: &repo, Title: q.Title(kind, numbers),
	}
	st, err := m.startOn(ctx, uses.Job, worker)
	if err != nil {
		return state.Job{}, err
	}
	defer st.end()
	// With its worker removed, there is no failed job to look into.
	fail := func(err error) (state.Job, error) {
		j.Status, j.Error = state.Failed, err.Error()
		var perr error
		if j.Claimed { // kept whatever became of its worker, so that the claim shows
			j, perr = m.add(ctx, j)
		} else {
			j.Since = time.Now().UTC()
			if !m.Uses.Keep(st.on, func() { perr = m.Store.Put(j) }) {
				return state.Job{}, noWorker(worker)
			}
			m.afterChange(ctx, state.Job{}, j)
		}
		if perr != nil {
			return j, errors.Join(err, perr)
		}
		return j, Failed{Job: j, Err: err}
	}

	cloned := worker == "" && m.CloneDue(repo)
	// The gate (machine.Begin): the rule for a refusal is about its kind, not about the machine.
	begun, err := m.machineFor(worker).Begin(st.ctx, machine.What{Kind: machine.Job, Repo: repo, Account: acct, Model: m.Cfg.ModelFor(repo)})
	switch {
	case err != nil && st.stopped():
		return state.Job{}, errStopped
	case errors.Is(err, machine.ErrSignInRefused):
		return fail(err)
	case errors.Is(err, machine.ErrNotReady):
		name, why := machine.Why(err)
		return state.Job{}, st.refused(RefusedBy(worker, name, why))
	case errors.As(err, new(config.NotFound)):
		return state.Job{}, noWorker(worker)
	case err != nil:
		return m.failBeforeClaim(st, err, fail)
	}
	defer begun.Done()
	if still != nil && !still() {
		return state.Job{}, Refused{"Auto no longer starts it: that changed while its repo was being cloned"}
	}
	if cloned { // for minutes maybe: the settings and the queue read before it say little of now
		now, ok := m.Cfg.Repo(repoName)
		if !ok {
			return state.Job{}, Refused{"no repo " + repoName + " in the config"}
		}
		now.Folder, now.Account = repo.Folder, repo.Account                         // the gate passed for these, and the job works there
		repo = now                                                                  // j.RepoConfig too
		if err := m.refusedBy(st.ctx, repo, worker, placement.ByHand); err != nil { // the Mac may be full by now
			return state.Job{}, err
		}
		q, err := m.RefreshQueue(st.ctx, repo)
		switch {
		case st.stopped():
			return state.Job{}, errStopped
		case err != nil:
			return state.Job{}, refusedRead(err, "couldn't read the queue")
		case q.Missing(repo.Labels.InProgress):
			return state.Job{}, Refused{MissingClaimLabel(repo)}
		}
		if err := may(q, repoName, kind, numbers); err != nil {
			return state.Job{}, err
		}
	}
	prompt := specPrompt(numbers[0], repo.Labels, implementers)
	if kind == tracker.Issues {
		prompt = issuesPrompt(numbers, implementers)
	}
	// A cloud worker's job reaches GitHub through a grant of its own, placed before its clone needs it; a
	// start that doesn't end with the job running revokes it.
	granted, err := m.useGrant(st.ctx, begun, worker, repo.Name, j.ID, "job")
	if err != nil {
		return state.Job{}, st.refused(err)
	}
	if granted {
		defer func() {
			if now, ok := m.Store.Job(j.ID); !ok || !now.Status.Live() {
				m.endGrant(context.WithoutCancel(ctx), worker, j.ID)
			}
		}()
	}
	wt, err := begun.Worktree(st.ctx, j.Name)
	if err != nil {
		return m.failBeforeClaim(st, err, fail)
	}
	j.Worktree, j.Branch, j.Name, j.Notice = wt.Path, wt.Branch, wt.Name, wt.Notice
	err = m.claim(ctx, repo, j.Numbers, j.Name)
	m.refreshAfterChange(ctx, repo)
	if err != nil {
		return fail(fmt.Errorf("claiming: %w", err))
	}
	j.Claimed = true
	unclaim := func(err error, why string) (state.Job, error) {
		rerr := claims.Release(context.WithoutCancel(ctx), repo, j.Numbers, j.Name, why)
		j.Claimed = rerr != nil
		m.refreshAfterChange(ctx, repo)
		return fail(errors.Join(fmt.Errorf("starting its session: %w", err), rerr))
	}
	if st.gone() { // removed while it was claimed: no session opens there
		return unclaim(noWorker(worker), "had its worker removed as it started")
	}
	// Started is when its session starts, stamped before its window opens: a tmux server lost while the job was being
	// set up (lostWith) isn't the one its session runs on, and a server seen running after this stamp (a screen check
	// beside the start) is the one its window opened on.
	j.Started = time.Now().UTC()
	opened, err := begun.Open(ctx, machine.Opening{Name: j.Name, Dir: j.Worktree, JobID: j.ID, SessionID: j.SessionID,
		Prompt: prompt, HookToken: j.HookToken})
	j.PluginDir, j.Spool, j.NodeNotice = opened.PluginDir, opened.Spool, opened.Notice
	if err != nil {
		return unclaim(err, "failed to start its session")
	}
	j.Window, j.Pane, j.Status, j.SessionOpened = opened.Window.ID, opened.Window.Pane, state.Working, true
	j.Since = time.Now().UTC()
	if !m.Uses.Keep(st.on, func() { err = m.Store.Put(j) }) {
		left, _, eerr := m.endWindow(context.WithoutCancel(ctx), j, machine.Keep)
		if left.KillOnReach != "" { // it won't be back
			eerr = machine.ErrUnreachable
		}
		if eerr != nil {
			slog.Warn("a job's session left on a removed worker", "job", j.Name, "worker", worker, "error", eerr)
		}
		j.Window, j.Pane, j.KillOnReach = "", "", ""
		return unclaim(noWorker(worker), "had its worker removed as it started")
	}
	m.afterChange(ctx, state.Job{}, j)
	return j, err
}

// failBeforeClaim is a start that went wrong before anything was claimed: refused when its machine can't be reached
// (WorkerNotReady) or it was stopped, so the queue item stays queued, and a failed job otherwise.
func (m *Manager) failBeforeClaim(st *starting, err error, fail func(error) (state.Job, error)) (state.Job, error) {
	if st.stopped() {
		return state.Job{}, errStopped
	}
	worker := st.on.Alias
	if errors.Is(err, machine.ErrUnreachable) {
		return state.Job{}, st.refused(RefusedBy(worker, "worker "+worker, workers.It(fmt.Sprintf("is unreachable: %v", err))))
	}
	return fail(err)
}

// CloneDue says whether a start of repo on the Mac would first make its own clone, or wait for the one under way, which
// can take minutes.
func (m *Manager) CloneDue(repo config.Repo) bool {
	if !repo.OwnClone() {
		return false
	}
	_, err := os.Lstat(repo.MacFolder(m.home()))
	return errors.Is(err, fs.ErrNotExist)
}

// Cloning says whether a start on the Mac is making repo's own clone now.
func (m *Manager) Cloning(repo config.Repo) bool {
	return repo.OwnClone() && machine.Cloning(repo.MacFolder(m.home()))
}

// machineFor is the machine a job or a blank terminal names by its worker: none is this Mac (ADR 0010).
func (m *Manager) machineFor(worker string) machine.Machine {
	return machine.Machines{Dir: m.Dir, Home: m.home(), Env: m.Env, Claude: m.Cfg.ClaudeBin(), Self: m.Self, PluginDir: m.PluginDir,
		HookBase: m.HookBase, SSH: m.Workers, Reach: m.Reach, WorkerBin: m.WorkerBin, Uses: m.Uses, Tmux: m.Tmux,
		WorkerSocket: m.WorkerSocket}.For(worker)
}

// repoOf is the repo settings the job started with (state.Job.RepoConfig); a job recorded before jobs kept them
// takes its repo's from the config. The flow reads Merge live instead (mergeOf).
func (m *Manager) repoOf(j state.Job) (config.Repo, bool) {
	if j.RepoConfig != nil {
		return *j.RepoConfig, true
	}
	return m.Cfg.Repo(j.Repo)
}

// refreshAfterChange reads repo's queue again after code-factory changed it in GitHub (a claim, a release); a
// failure is kept as the queue's error, for the page.
func (m *Manager) refreshAfterChange(ctx context.Context, repo config.Repo) {
	_, _ = m.RefreshQueue(context.WithoutCancel(ctx), repo)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// refs is #1, #2 and #3 as "#1 #2 #3".
func refs(numbers []int) string {
	var b strings.Builder
	for i, n := range numbers {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "#%d", n)
	}
	return b.String()
}

func shortName(repo string) string {
	_, n, _ := strings.Cut(repo, "/")
	return n
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// specPrompt is a spec job's first prompt: the spec, the ready label (the only tickets implement-spec builds), the
// human and waiting labels (the tickets it leaves out all the same, as the queue does: config.Labels.Aside), and the machine's implementers at once (--implementers, how many implementer subagents it runs together).
func specPrompt(spec int, l config.Labels, implementers int) string {
	quoted := func(label string) string {
		if strings.ContainsAny(label, " \t\"'") {
			return strconv.Quote(label)
		}
		return label
	}
	return fmt.Sprintf("/code-factory:implement-spec %d --ready %s --human %s --waiting %s --implementers %d", spec,
		quoted(l.Ready), quoted(l.Human), quoted(l.Waiting), implementers)
}

// issuesPrompt is an issue group's first prompt: its numbers, and the machine's implementers at once.
func issuesPrompt(numbers []int, implementers int) string {
	return fmt.Sprintf("/code-factory:implement-issues %s --implementers %d", strings.Trim(fmt.Sprint(numbers), "[]"), implementers)
}
