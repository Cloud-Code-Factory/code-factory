// Package jobs starts and keeps jobs: a queue item claimed and run in its own session. The API's Start and the
// scheduler's Auto call it. It keeps every job in the state file.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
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
	// Readiness is a worker's last readiness check (workers.Monitor.Last): a worker's usage for an account is taken in
	// only while it is signed in there as here. nil: no worker's usage is taken in.
	Readiness func(alias string) (workers.Readiness, bool)
	// Placement says whether a machine can take a job or a blank terminal: asked before every start (refusedBy). nil: one
	// that knows only the config, the state file and the capacity tests, so no cloud worker takes a job.
	Placement *placement.Checker
	// Grants gives the jobs on a cloud worker their GitHub access (grant.go); nil: none has one.
	Grants Grants
	// OnChange is called after every status change (move, watch.go), with the job before and after; a new job's
	// first status comes from the zero Job. The scheduler hangs on it.
	OnChange func(before, after state.Job)

	mu       sync.Mutex
	starting map[string]bool // repo#number of items a Start holds right now
	// starts counts, by worker alias ("" the Mac), the starts under way on it (machine.Begin): an asleep Fly Sprite isn't
	// asleep while one is. It keeps them off a machine that is held (HoldWorker).
	starts machine.Starts
	queues tracker.Cache // each repo's last queue read
	idle   idleClock     // how long each busy job's screen has read idle (idle.go)
	server serverWatch   // the Mac's tmux server's pid, as the screen check last read it (server.go)

	// serversMu guards what the round trips to the workers read of their tmux servers (server.go): each one's pid,
	// the windows of code-factory's session there, and the workers whose jobs the restart check left until they are
	// back (recoverOnReach).
	serversMu      sync.Mutex
	servers        map[string]*serverWatch
	workerWindows  map[string][]tmux.Window
	endedWindows   map[string]map[string]bool // by alias, the windows code-factory ended there (forgetWorkerWindow)
	recoverOnReach map[string]map[string]bool // by alias, the ids of the jobs the restart check left there

	// wholeMu guards wholeParts: by job id, the jobs whose spool's last read was cut short inside a line by a part
	// shrunk to share a collect (worker.go): their next collect asks for a full part (machine.Spool.Whole).
	wholeMu    sync.Mutex
	wholeParts map[string]bool

	openMu  sync.Mutex
	opening map[string]int // names of blank terminals' windows made and not yet on the state file's list, and how many of each
	// itemMu guards itemLocks: an issue's triage terminal and a pull request's review terminal each open under its own
	// lock there (itemLock), so it has at most one, and one opening on a slow worker holds up no other's.
	itemMu    sync.Mutex
	itemLocks map[string]*itemLock
	// pullMu guards pullReads: how many reads of its pull request a review terminal's idle session has under way
	// (readReview), by terminal id.
	pullMu    sync.Mutex
	pullReads map[string]int
	// endMu guards ending: the blank terminals ending now, each with what closes once it has (claimEnd).
	endMu  sync.Mutex
	ending map[string]chan struct{}
	// termChecks are the machines (a worker's alias, "" for the Mac) whose terminals' screens are being read.
	termChecks sync.Map

	// settleMu guards settling, by startSettle's key: the hooks whose busy screen is being read again (settleStop),
	// and the jobs the flow is typing a step into (typing).
	settleMu sync.Mutex
	settling map[string]bool

	// keepMu guards keepLeft: by worker alias, how many removals under way may still put it back (KeepLeft).
	keepMu   sync.Mutex
	keepLeft map[string]int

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

// LastQueue is repo's queue as last read from GitHub, and false when it was never read: unlike PeekQueue, it starts no
// read (the wall display's summary starts no work).
func (m *Manager) LastQueue(repo string) (tracker.Queue, bool) { return m.queues.Last(repo) }

// RefreshQueue reads repo's queue from GitHub now and keeps it: the refresh, and after a change to the queue.
func (m *Manager) RefreshQueue(ctx context.Context, repo config.Repo) (tracker.Queue, error) {
	return m.queues.Refresh(ctx, repo, m.Store.Skipped(repo.Name))
}

// ForgetQueue drops repo's last queue read: the repo was taken out of the config.
func (m *Manager) ForgetQueue(repo string) { m.queues.Forget(repo) }

// Refused is a Start refused before anything reached GitHub: the item isn't in the queue, or is being started.
type Refused struct{ Msg string }

func (e Refused) Error() string { return e.Msg }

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
	return m.startItem(ctx, repoName, kind, numbers, account, worker, queued)
}

// StartForAuto is StartItemOn on the repo's account for Auto, which leaves a spec alone while its tickets settle: the
// queue is read again as it starts, and may show a ticket created since Auto's pass read it.
func (m *Manager) StartForAuto(ctx context.Context, repoName, kind string, numbers []int, worker string) (state.Job, error) {
	return m.startItem(ctx, repoName, kind, numbers, nil, worker, func(q tracker.Queue, repo, kind string, numbers []int) error {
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
	return m.startItem(ctx, repoName, kind, numbers, account, worker, func(q tracker.Queue, repo, kind string, numbers []int) error {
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
		p = &placement.Checker{Cfg: m.Cfg, Store: m.Store, Testing: m.WorkerHeld}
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
		return RefusedBy(worker, "", workers.Says(fmt.Sprintf("no worker named %q in the config", worker)))
	}
	if m.Workers == nil {
		return RefusedBy(worker, "", workers.Says(errNoWorkers.Error()))
	}
	return nil
}

// startItem is StartItemOn for whatever may lets start, given the queue as read just before.
func (m *Manager) startItem(ctx context.Context, repoName, kind string, numbers []int, account *string, worker string, may startable) (state.Job, error) {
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
	key := fmt.Sprintf("%s#%d", repoName, numbers[0])
	m.mu.Lock()
	if m.starting == nil {
		m.starting = map[string]bool{}
	}
	if m.starting[key] {
		m.mu.Unlock()
		return state.Job{}, Refused{fmt.Sprintf("%s is being started already", refs(numbers))}
	}
	m.starting[key] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.starting, key)
		m.mu.Unlock()
	}()

	// The queue is the truth: the item must still be ready and unclaimed in GitHub, and not skipped.
	q, err := m.RefreshQueue(ctx, repo)
	if err != nil {
		return state.Job{}, Refused{"couldn't read the queue: " + err.Error()}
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
	label, prompt := fmt.Sprintf("%s-spec-%d", shortName(repo.Name), numbers[0]), specPrompt(numbers[0], repo.Labels.Ready, implementers)
	if kind == tracker.Issues {
		label = fmt.Sprintf("%s-issues-%d", shortName(repo.Name), numbers[0])
		prompt = issuesPrompt(numbers, implementers)
	}
	j := state.Job{
		ID: newID(), Repo: repo.Name, Kind: kind, Numbers: slices.Clone(numbers), Account: acct.Name,
		Name: tmux.WindowName(label), Worker: worker,
		SessionID: sessions.NewSessionID(), HookToken: newID() + newID(), Started: time.Now().UTC(), Implementers: implementers,
		RepoConfig: &repo, Title: q.Title(kind, numbers),
	}
	fail := func(err error) (state.Job, error) {
		j.Status, j.Error = state.Failed, err.Error()
		j, perr := m.add(ctx, j)
		if perr != nil {
			return j, errors.Join(err, perr)
		}
		return j, Failed{Job: j, Err: err}
	}

	// The gate (machine.Begin): the rule for a refusal is about its kind, not about the machine.
	begun, err := m.machineFor(worker).Begin(ctx, machine.What{Kind: machine.Job, Repo: repo, Account: acct, Model: m.Cfg.ModelFor(repo)})
	switch {
	case errors.Is(err, machine.ErrSignInRefused):
		return fail(err)
	case errors.Is(err, machine.ErrNotReady):
		name, why := machine.Why(err)
		return state.Job{}, RefusedBy(worker, name, why)
	case err != nil:
		return m.failBeforeClaim(worker, err, fail)
	}
	defer begun.Done()
	// A cloud worker's job reaches GitHub through a grant of its own, placed before its clone needs it; a
	// start that doesn't end with the job running revokes it.
	granted, err := m.useGrant(ctx, begun, worker, repo.Name, j.ID, "job")
	if err != nil {
		return state.Job{}, err
	}
	if granted {
		defer func() {
			if now, ok := m.Store.Job(j.ID); !ok || !now.Status.Live() {
				m.endGrant(context.WithoutCancel(ctx), worker, j.ID)
			}
		}()
	}
	wt, err := begun.Worktree(ctx, j.Name)
	if err != nil {
		return m.failBeforeClaim(worker, err, fail)
	}
	j.Worktree, j.Branch, j.Name, j.Notice = wt.Path, wt.Branch, wt.Name, wt.Notice
	err = claims.Claim(ctx, repo, j.Numbers, j.Name)
	m.refreshAfterChange(ctx, repo)
	if err != nil {
		return fail(fmt.Errorf("claiming: %w", err))
	}
	j.Claimed = true
	// Started is when its session starts, stamped before its window opens: a tmux server lost while the job was being
	// set up (lostWith) isn't the one its session runs on, and a server seen running after this stamp (a screen check
	// beside the start) is the one its window opened on.
	j.Started = time.Now().UTC()
	opened, err := begun.Open(ctx, machine.Opening{Name: j.Name, Dir: j.Worktree, JobID: j.ID, SessionID: j.SessionID,
		Prompt: prompt, HookToken: j.HookToken})
	j.PluginDir, j.Spool = opened.PluginDir, opened.Spool
	w := opened.Window
	if err != nil {
		rerr := claims.Release(context.WithoutCancel(ctx), repo, j.Numbers, j.Name, "failed to start its session")
		j.Claimed = rerr != nil
		m.refreshAfterChange(ctx, repo)
		return fail(errors.Join(fmt.Errorf("starting its session: %w", err), rerr))
	}
	j.Window, j.Pane, j.Status = w.ID, w.Pane, state.Working
	return m.add(ctx, j)
}

// failBeforeClaim is a start that went wrong before anything was claimed: refused when its machine can't be reached
// (WorkerNotReady), so the queue item stays queued, and a failed job otherwise.
func (m *Manager) failBeforeClaim(worker string, err error, fail func(error) (state.Job, error)) (state.Job, error) {
	if errors.Is(err, machine.ErrUnreachable) {
		return state.Job{}, RefusedBy(worker, "worker "+worker, workers.It(fmt.Sprintf("is unreachable: %v", err)))
	}
	return fail(err)
}

// machineFor is the machine a job or a blank terminal names by its worker: none is this Mac (ADR 0010).
func (m *Manager) machineFor(worker string) machine.Machine {
	return machine.Machines{Dir: m.Dir, Home: m.home(), Env: m.Env, Claude: m.Cfg.ClaudeBin(), Self: m.Self, PluginDir: m.PluginDir,
		HookBase: m.HookBase, SSH: m.Workers, Reach: m.Reach, WorkerBin: m.WorkerBin, Starts: &m.starts, Tmux: m.Tmux,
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

// specPrompt is a spec job's first prompt: the spec, the ready label (the only tickets implement-spec builds), and
// the machine's implementers at once (--implementers, how many implementer subagents it runs together).
func specPrompt(spec int, ready string, implementers int) string {
	if strings.ContainsAny(ready, " \t\"'") {
		ready = strconv.Quote(ready)
	}
	return fmt.Sprintf("/code-factory:implement-spec %d --ready %s --implementers %d", spec, ready, implementers)
}

// issuesPrompt is an issue group's first prompt: its numbers, and the machine's implementers at once.
func issuesPrompt(numbers []int, implementers int) string {
	return fmt.Sprintf("/code-factory:implement-issues %s --implementers %d", strings.Trim(fmt.Sprint(numbers), "[]"), implementers)
}

// InUse is what keeps the worker alias from being removed: its live jobs and open blank terminals, named (workers.InUse),
// and those starting there, which have no name yet.
func (m *Manager) InUse(alias string) []string {
	// The starts first: one counts until what it started is on the state file.
	starting := m.starts.On(alias)
	uses := workers.InUse(m.Store.Jobs(), m.Store.Terminals(), alias)
	if len(uses) == 0 && starting > 0 {
		uses = append(uses, "one is starting")
	}
	return uses
}

// HoldWorker keeps jobs and terminals off the worker alias ("" the Mac) until release is called, for a capacity test; an error when it
// has some, or one is starting. No start can begin between that look and the hold.
func (m *Manager) HoldWorker(alias string) (release func(), err error) {
	var uses []string
	release, ok := m.starts.Hold(alias, func() bool {
		uses = workers.InUse(m.Store.Jobs(), m.Store.Terminals(), alias)
		return len(uses) == 0
	})
	name := "worker " + alias
	if alias == "" {
		name = "the Mac"
	}
	switch {
	case ok:
		return release, nil
	case len(uses) > 0:
		return nil, Refused{fmt.Sprintf("%s is in use, so its capacity can't be tested now: %s", name, strings.Join(uses, ", "))}
	}
	return nil, Refused{fmt.Sprintf("a job or a terminal is starting on %s, or an earlier capacity test is being cleaned up there: try again in a moment", name)}
}

// WorkerHeld says whether the worker alias ("" the Mac) is held from jobs (HoldWorker).
func (m *Manager) WorkerHeld(alias string) bool { return m.starts.Held(alias) }

// Busy says whether the worker alias has jobs (workers.JobsOn), one starting on it, or an open blank terminal on it: a
// Fly Sprite without is asleep, and its shared connection, which a terminal's view is attached over, is closed.
// A job that ended or a terminal closed while the worker was unreachable (KillOnReach) doesn't keep it awake, as
// workers.InUse doesn't count it either: its window is killed when the worker is next reached.
func (m *Manager) Busy(alias string) bool {
	return m.starts.On(alias) > 0 || len(workers.JobsOn(m.Store.Jobs(), alias)) > 0 ||
		slices.ContainsFunc(m.Store.Terminals(), func(t state.Terminal) bool { return t.Worker == alias && t.KillOnReach == "" })
}
