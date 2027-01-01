// Package scheduler is the refresh and Auto. Every refresh, and whenever a slot frees, it reads every repo's queue
// from GitHub (the page shows that read) and, for each repo with Auto on, fills the repo's free slots (its sessions
// at once) from it, each job on the machine placement picks (placement.go: by the repo's
// Where jobs run, the first kind of machine with one that can take it). It starts nothing while the global Pause is on, while every machine is held back, or
// while a repo's Auto is paused.
//
// A memory pause is per machine (memory.go) and never stored on a repo: a machine whose memory pressure is critical
// takes no new Auto jobs, and the others carry on. Each pass reads every machine's pressure, and reads the Mac's
// again before each start; a machine's pause lifts on its first reading below critical. A slow Mac is passed over in the
// same way, and asked about at the same times. Starts by hand don't ask.
//
// A repo's pauses are a list (state.Auto.Pauses), each of a kind: the failed-jobs rule here adds and clears its
// own; the usage cap and the login check (accounts.go) add theirs with Pause and lift them with Resume.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Pause kinds. Turning Auto on clears the ones you lift by hand; the others lift themselves (Resume).
const (
	PauseFailedJobs = "failed-jobs" // two failed jobs in a row in the repo: lifted by turning Auto on again
	PauseUsageCap   = "usage-cap"   // the repo's account is at the usage cap: lifts itself when usage drops back
	PauseLogin      = "login"       // the repo's account's login ended: lifts itself once it is signed in again
	PauseSetup      = "setup"       // the repo's account hasn't finished claude's first-run setup: lifts itself once it has
)

// FailedInARow is how many failed jobs in a row pause a repo's Auto.
const FailedInARow = 2

// Scheduler is Auto for every repo in the config.
type Scheduler struct {
	Cfg   *config.Config
	Store *state.Store
	Jobs  *jobs.Manager
	// Accounts checks each account's login and usage on every pass; nil: no usage cap or login pause.
	Accounts *accounts.Watcher
	// Pressure reads the Mac's memory pressure (resources.Pressure): critical is a memory pause. nil: no
	// memory pause.
	Pressure func() (string, error)
	// WorkerPressure reads a worker's memory pressure and figures over its connection (resources.Remotes.Pressure);
	// nil: no worker is ever memory-paused.
	WorkerPressure func(ctx context.Context, alias string) (resources.Reading, error)
	// Placement says why a machine takes no job from Auto, no job started by hand and no blank terminal (Machines), as the
	// jobs module's does; its MemoryPaused is the scheduler's own, whatever it has. nil: no worker is ready.
	Placement *placement.Checker
	// CheckWorker runs a worker's readiness check now (workers.Monitor.Check), for an account no check has looked at
	// (startOnAMachine); nil: the start's own check is the only one.
	CheckWorker func(ctx context.Context, alias string)

	fill sync.Mutex // one pass at a time, or one start whose clone is made (startCloning)
	// started counts the passes begun, and done is the number of the last one that ran to its end (written under
	// fill), so Refresh can tell whether a whole pass began after it was asked for; queuesRead is when the last pass
	// that read every repo's queue finished (a time.Time).
	started, done atomic.Uint64
	queuesRead    atomic.Value
	// passBody is one pass's work; nil: pass. Tests fake it.
	passBody func(ctx context.Context)
	held     map[string]string // each repo's reason Auto last held it back for, logged once (under fill)
	// unreadable: the last pressure read failed, and that was logged (under fill).
	unreadable bool
	// mem is each machine's memory pause ("" the Mac, else a worker's alias), and memUnreadable the workers
	// whose failed pressure read was logged; both under memMu, as the server reads them (Machines) while a pass runs.
	memMu         sync.Mutex
	mem           map[string]bool
	memUnreadable map[string]bool
	// heldWhy is why every machine is held back from Auto, "" when one isn't (settleHold). Under memMu.
	heldWhy string
	// failedStamps is, by job id, the stamp (tracker.Item.Stamp) of a job's item as the first pass after it failed
	// with no pull request read it, or heldAfterFailing when that read held it: Auto starts that item again only once
	// its stamp differs. Kept in memory only: after a restart the first pass records it again, so Auto waits rather
	// than retry. waitLogged is, by job id, the failed jobs whose wait was logged. Both under stamps, as the server
	// reads failedStamps (WaitsOn) while a pass runs; only the pass writes them.
	stamps       sync.Mutex
	failedStamps map[string]string
	waitLogged   map[string]bool
	// failedComments is, by job id, how many comments each issue of the job's item had (tracker.Item.Comments) when
	// failedStamps took its stamp, or when a pass last looked at who commented since; trustedSince is the jobs whose
	// item a trusted author commented on since they failed (noteComments). Under stamps too, as failedStamps.
	failedComments map[string]map[int]int
	trustedSince   map[string]bool
	// refusedStarts is, for each repo, the machines ("" the Mac) that refused a start of its last pass, and why
	// (noteRefusals). Under refusals.
	refusals      sync.Mutex
	refusedStarts map[string]map[string]placement.Reason
	// startItem starts a queue item's job on the worker ("" the Mac); nil: Jobs.StartForAuto. Tests fake it.
	startItem func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error)
	// cloning is the repos with a start of Auto's under way that makes, or waits for, their own clone on the Mac
	// (startCloning), under cloningMu.
	cloningMu sync.Mutex
	cloning   map[string]bool
	// readQueue reads repo's queue from GitHub; nil: Jobs.RefreshQueue. Tests fake it.
	readQueue func(ctx context.Context, repo config.Repo) (tracker.Queue, error)
	once      sync.Once
	kick      chan struct{}
}

func (s *Scheduler) kicks() chan struct{} {
	s.once.Do(func() { s.kick = make(chan struct{}, 1) })
	return s.kick
}

// Kick asks for a pass now (a slot freed, Auto turned on, Pause lifted), without waiting for the refresh.
func (s *Scheduler) Kick() {
	select {
	case s.kicks() <- struct{}{}:
	default:
	}
}

// Run makes a pass now, then every refresh, on every Kick and once GitHub may be read again after its rate limit, until ctx
// ends.
func (s *Scheduler) Run(ctx context.Context, refresh time.Duration) {
	t := time.NewTicker(refresh)
	defer t.Stop()
	defer github.OnRateLimitEnd(s.Kick)() // a pass under way then may have found reads held back: another follows it
	for {
		s.Fill(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kicks():
		}
	}
}

// OnChange is the jobs manager's seam: a job that let go of its slot, or failed, asks for a pass. What was
// kept of how it ended goes once it is resumed.
func (s *Scheduler) OnChange(before, after state.Job) {
	if before.Status.Finished() && after.Status.Live() {
		s.forgetEnd(after.ID)
	}
	if before.Status.HoldsSlot() != after.Status.HoldsSlot() || after.Status.CountsAsFailed() {
		s.Kick()
	}
}

// Fill is one pass, the refresh: pull requests merged outside their sessions finish their jobs, every repo's queue is
// read from GitHub, and every repo with Auto on and nothing pausing it gets its free slots filled from it.
func (s *Scheduler) Fill(ctx context.Context) {
	s.fill.Lock()
	defer s.fill.Unlock()
	s.runPass(ctx)
}

// Refresh is the console's refresh icon: it returns once a pass that began no earlier than the call has run to its
// end. A pass under way when it is called is waited for, and another made after it; callers at once share that next
// pass, and passes never overlap (fill). A pass cut short (its ctx ended) doesn't count: Refresh makes its own. When
// ctx ends, Refresh's own pass is cut short too, and it returns ctx's error.
func (s *Scheduler) Refresh(ctx context.Context) error {
	want := s.started.Load() + 1 // any pass numbered this or later began after the call
	s.fill.Lock()
	defer s.fill.Unlock()
	if s.done.Load() >= want {
		return nil
	}
	s.runPass(ctx)
	return ctx.Err()
}

// QueuesReadAt is when the last pass finished reading every repo's queue from GitHub; zero before the first one.
func (s *Scheduler) QueuesReadAt() time.Time {
	t, _ := s.queuesRead.Load().(time.Time)
	return t
}

// runPass makes one pass, counted in started, and in done only when it ran to its end (ctx didn't end); the caller
// holds fill.
func (s *Scheduler) runPass(ctx context.Context) {
	n := s.started.Add(1)
	if s.passBody != nil {
		s.passBody(ctx)
	} else {
		s.pass(ctx)
	}
	if ctx.Err() == nil {
		s.done.Store(n)
	}
}

// pass is a pass's work (Fill).
func (s *Scheduler) pass(ctx context.Context) {
	// The queues count as read only when the pass ran to its end and every repo's read succeeded (no repos is
	// success): otherwise the time stays the last whole read's.
	failed := 0
	defer func() {
		if ctx.Err() == nil && failed == 0 {
			s.queuesRead.Store(time.Now())
		}
	}()
	s.Jobs.CheckPRs(ctx) // a pull request merged outside its session
	var acs []accounts.Status
	if s.Accounts != nil {
		acs = s.Accounts.Check(ctx)
	}
	s.checkAllMemory(ctx)
	s.refreshCloud(ctx)
	for _, repo := range s.Cfg.RepoList() {
		if err := s.checkAccount(repo, acs); err != nil {
			slog.Warn("Auto: account check", "repo", repo.Name, "error", err)
		}
		q, err := s.refreshQueue(ctx, repo)
		if q.PullsErr != nil { // the queue is read all the same, and Auto carries on
			slog.Warn("reading the open pull requests", "repo", repo.Name, "error", q.PullsErr)
		}
		if err != nil {
			failed++
			if !github.IsRateLimit(err) { // logged once, for every repo
				slog.Warn("reading the queue", "repo", repo.Name, "error", err)
			}
			continue
		}
		// Reading the queue takes a while: Auto goes by the settings as they are now, a new Where jobs run too.
		repo, ok := s.Cfg.Repo(repo.Name)
		if !ok {
			continue // removed meanwhile
		}
		if err := s.fillRepo(ctx, repo, q); err != nil {
			slog.Warn("Auto", "repo", repo.Name, "error", err)
		}
	}
}

func (s *Scheduler) fillRepo(ctx context.Context, repo config.Repo, q tracker.Queue) error {
	refusedBy := map[string]placement.Reason{} // machines ("" the Mac) that refused a start this pass (jobs.WorkerNotReady), and why
	defer func() { s.noteRefusals(repo.Name, refusedBy) }()
	if err := s.checkFailed(repo.Name); err != nil {
		return err
	}
	s.noteHeld(repo.Name, q)
	s.noteStamps(ctx, repo.Name, q)
	if !s.Store.AutoOf(repo.Name).On {
		s.hold(repo.Name, "")
		return nil
	}
	free := repo.SessionsAtOnce - SlotsHeld(s.Store.Jobs(), repo.Name)
	why := s.holdReason(repo, q, free)
	if why == "" && s.isCloning(repo.Name) {
		why = "its last start is cloning it on the Mac"
	}
	s.hold(repo.Name, why)
	if why != "" {
		return nil
	}
	for _, it := range q.Items {
		if free <= 0 || ctx.Err() != nil || !s.canStart(repo.Name) {
			return nil
		}
		if s.stillHeld(repo.Name, it) || s.waitsForChange(repo.Name, it, q.Started) || it.Settling(time.Now()) {
			continue
		}
		ok, err := s.startOnAMachine(ctx, repo, it, refusedBy)
		if !ok {
			return nil
		}
		var refused jobs.Refused
		switch {
		case err == nil:
			free--
		case github.IsRateLimit(err):
			return nil // no other start would get further: the pass once the wait is over goes on
		case errors.As(err, &refused):
			// gone from the queue meanwhile, or started by hand: the next item
			slog.Info("Auto start refused", "repo", repo.Name, "numbers", fmt.Sprint(it.Numbers()), "why", refused.Msg)
		default:
			slog.Warn("Auto start failed", "repo", repo.Name, "numbers", fmt.Sprint(it.Numbers()), "error", err)
			if err := s.checkFailed(repo.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// startOnAMachine starts it on the machine pick chooses. A machine that refuses the start (jobs.WorkerNotReady: placement
// or its gate says it can't take it, as it filled up, went down or stopped being ready since) is noted in refusedBy
// and takes nothing more this pass, and the item goes to another machine. ok is false when no machine can take it (the
// repo is held for that), or Auto may start nothing more here: once a worker was checked, or while a start clones the repo
// on the Mac, which the pass doesn't wait for (startCloning). A worker no check has looked at for the repo's account, such as an asleep Fly Sprite when a repo
// is first allowed on workers, is checked before the start and placed again: the start's own check doesn't know the Mac's
// login for the account, so it can't tell that the worker has another.
func (s *Scheduler) startOnAMachine(ctx context.Context, repo config.Repo, it tracker.Item, refusedBy map[string]placement.Reason) (bool, error) {
	checked := map[string]bool{}
	for {
		if s.Cfg != nil { // each start takes a while: Where jobs run saved during the pass decides the next one
			now, ok := s.Cfg.Repo(repo.Name)
			if !ok {
				return false, nil // removed meanwhile
			}
			repo = now
		}
		ms := s.Machines(repo)
		for i := range ms {
			// The Mac's own why, such as its capacity test's, says it better than its refusal.
			if why, refused := refusedBy[ms[i].Worker]; refused && (ms[i].Worker != "" || ms[i].why.Kind == placement.None) {
				ms[i] = ms[i].passedOver(why)
			}
		}
		m, ok := pick(repo, ms)
		if !ok {
			s.hold(repo.Name, noMachine(repo, ms))
			return false, nil
		}
		if !checked[m.Worker] && s.accountUnchecked(m.Worker, repo.Account) {
			checked[m.Worker] = true
			s.CheckWorker(ctx, m.Worker)
			if ctx.Err() != nil || !s.canStart(repo.Name) { // the check takes a while: Auto may be off or paused since
				return false, nil
			}
			continue
		}
		args := []any{"repo", repo.Name, "kind", it.Kind, "numbers", fmt.Sprint(it.Numbers())}
		if m.Worker != "" {
			args = append(args, "worker", m.Worker)
		}
		slog.Info("Auto starting", args...)
		if m.Worker == "" && s.needsClone(repo) {
			s.startCloning(ctx, repo.Name, it)
			return false, nil
		}
		_, err := s.start(ctx, repo.Name, it.Kind, it.Numbers(), m.Worker, nil)
		var notReady jobs.WorkerNotReady
		if !errors.As(err, &notReady) {
			return true, err
		}
		slog.Info("Auto start refused by its machine", append(args, "why", notReady.Msg)...)
		why := notReady.Reason
		if why.Kind == placement.None { // it must have one, or the machine would be tried again and again
			why = placement.Refused("", workers.Says(notReady.Msg))
		}
		refusedBy[m.Worker] = why
	}
}

// needsClone says whether a start of repo on the Mac would first clone it.
func (s *Scheduler) needsClone(repo config.Repo) bool {
	return s.Jobs != nil && s.Jobs.CloneDue(repo)
}

func (s *Scheduler) isCloning(repo string) bool {
	s.cloningMu.Lock()
	defer s.cloningMu.Unlock()
	return s.cloning[repo]
}

// startCloning starts it on the Mac beside the pass, as its repo is cloned first, for minutes maybe: the other repos'
// queues and starts don't wait for that. Auto starts nothing more in the repo until it is over, and then asks for a pass,
// unless the clone is still to be made and no job says why: the next refresh tries again.
func (s *Scheduler) startCloning(ctx context.Context, repo string, it tracker.Item) {
	s.cloningMu.Lock()
	if s.cloning == nil {
		s.cloning = map[string]bool{}
	}
	s.cloning[repo] = true
	s.cloningMu.Unlock()
	go func() {
		// Once the clone is there the start goes on as one in a pass: with none under way, so that no other start of Auto's
		// takes the slot it saw free before its job holds it.
		filling := false
		_, err := s.start(ctx, repo, it.Kind, it.Numbers(), "", func() bool {
			s.fill.Lock()
			filling = true
			return s.stillStarts(repo)
		})
		if filling {
			s.fill.Unlock()
		}
		if err != nil {
			slog.Warn("Auto start failed", "repo", repo, "numbers", fmt.Sprint(it.Numbers()), "error", err)
		}
		s.cloningMu.Lock()
		delete(s.cloning, repo)
		s.cloningMu.Unlock()
		now, ok := s.Cfg.Repo(repo)
		if err == nil || errors.As(err, new(jobs.Failed)) || ok && !s.needsClone(now) {
			s.Kick()
		}
	}()
}

// stillStarts says whether Auto would still start a job of repo on the Mac, once its clone was made: Auto may be off or
// paused since, or the slots taken.
func (s *Scheduler) stillStarts(name string) bool {
	repo, ok := s.Cfg.Repo(name)
	if a := s.Store.AutoOf(name); !ok || !a.On || len(a.Pauses) > 0 || s.Store.Paused() || s.Store.MachinesHeld() {
		return false
	}
	mac := s.Machines(repo)[0]
	return mac.why.Kind == placement.None && mac.free() > 0 && SlotsHeld(s.Store.Jobs(), name) < repo.SessionsAtOnce
}

// stillHeld says whether a live job of repo has one of the item's issues, whatever GitHub says of its claim: a Close or
// End job under way or refused halfway takes the label off before the job ends (state.Job.Released misses an issue whose
// label came off but whose comment was refused), and the session can be set working again after that. Such an issue can be
// back in the queue, but isn't free until the job ends.
func (s *Scheduler) stillHeld(repo string, it tracker.Item) bool {
	_, held := s.Store.LiveJobOn(repo, it.Numbers())
	return held
}

// waitsLine is what the log says the first time Auto passes over an item for its job ending with no pull request.
const waitsLine = "Auto waits for a change to an item whose job ended with no pull request"

// lastWithNoPR is the last job for exactly this item in repo when it ended with no pull request (its session couldn't
// build it, so another would end the same way), and false otherwise. A start by hand is a newer job, and lifts it.
func (s *Scheduler) lastWithNoPR(repo string, it tracker.Item) (state.Job, bool) {
	var last state.Job
	for _, j := range s.Store.Jobs() {
		if j.Repo == repo && j.Kind == it.Kind && isItemOf(j, it) && !j.Started.Before(last.Started) {
			last = j
		}
	}
	return last, last.ID != "" && endedWithNoPR(last)
}

// isItemOf says whether it is the item j was for or, once its Close closed some of the group's issues, what is left of it.
func isItemOf(j state.Job, it tracker.Item) bool {
	if slices.Equal(j.Numbers, it.Numbers()) {
		return true
	}
	left := slices.DeleteFunc(slices.Clone(j.Numbers), func(n int) bool { return slices.Contains(j.Closed, n) })
	return j.NothingToBuild && slices.Equal(left, it.Numbers())
}

// endedWithNoPR says whether a job ended with no pull request because its session couldn't build its item: it failed for
// that, or it ended from nothing to build (by you, or as its session went).
func endedWithNoPR(j state.Job) bool {
	return j.Status == state.Failed && j.PR == 0 && strings.HasPrefix(j.Error, jobs.NoPullRequest) ||
		(j.Status == state.Stopped || j.Status == state.Failed) && j.NothingToBuild
}

// waits is Auto's rule for an item whose last job ended with no pull request, given what failedStamps has for that
// job: it waits until a pass took the item's stamp and that stamp has changed since. A job no pass took a stamp for
// yet (none since a restart, or only reads from before it failed), or one whose item was out of that first read for no
// reason of its own (outAfterFailing), waits; one held for blockers outside it (heldAfterFailing) doesn't.
func waits(stamp string, seen bool, it tracker.Item) bool {
	return !seen || stamp == outAfterFailing || stamp == it.Stamp
}

// WaitsOn names the job Auto waits on before it starts this item of repo again, or is "" when Auto doesn't
// wait on it: the console marks the item with it. The same rule as Auto's pass (waits, which waitsForChange applies
// too), but it takes no stamp and logs nothing, so asking changes nothing Auto decides.
func (s *Scheduler) WaitsOn(repo string, it tracker.Item) string {
	last, ok := s.lastWithNoPR(repo, it)
	if !ok {
		return ""
	}
	s.stamps.Lock()
	stamp, seen := s.failedStamps[last.ID]
	trusted := s.trustedSince[last.ID]
	s.stamps.Unlock()
	if trusted || !waits(stamp, seen, it) {
		return ""
	}
	return last.Name
}

// waitsForChange says whether Auto's pass leaves it alone because its last job ended with no pull request and none of
// its issues has changed since: labels or sub-issues (tracker.Item.Stamp), a trusted author's comment (noteComments),
// or it was held for blockers outside it at the first read after (noteHeld). The stamp to wait on is taken from a queue read that began after the
// job failed (read), so after its claims came off. The first time it passes the item over for a job, it says so.
func (s *Scheduler) waitsForChange(repo string, it tracker.Item, read time.Time) bool {
	last, ok := s.lastWithNoPR(repo, it)
	if !ok {
		return false
	}
	s.stamps.Lock()
	defer s.stamps.Unlock()
	stamp, seen := s.takeStamp(last, it, read)
	if s.trustedSince[last.ID] || !waits(stamp, seen, it) {
		return false
	}
	if !s.waitLogged[last.ID] {
		if s.waitLogged == nil {
			s.waitLogged = map[string]bool{}
		}
		s.waitLogged[last.ID] = true
		slog.Info(waitsLine, "repo", repo, "numbers", fmt.Sprint(it.Numbers()), "job", last.Name)
	}
	return true
}

// takeStamp records it.Stamp for its failed job last, the first time a queue read that began after the job failed
// (read) has it (or the first after it was out of one, outAfterFailing), and is what failedStamps has for the job then.
// A read from before its release isn't one to wait on: the next is. Called under stamps.
func (s *Scheduler) takeStamp(last state.Job, it tracker.Item, read time.Time) (string, bool) {
	stamp, seen := s.failedStamps[last.ID]
	if (!seen && !read.Before(last.Since)) || (seen && stamp == outAfterFailing) {
		s.keepStamp(last.ID, it.Stamp, it.Comments)
		stamp, seen = it.Stamp, true
	}
	return stamp, seen
}

// keepStamp records the stamp to wait on for a failed job, and its item's comment counts then. Called under stamps.
func (s *Scheduler) keepStamp(id, stamp string, comments map[int]int) {
	if s.failedStamps == nil {
		s.failedStamps, s.failedComments = map[string]string{}, map[string]map[int]int{}
	}
	s.failedStamps[id], s.failedComments[id] = stamp, maps.Clone(comments)
}

// forgetEnd drops what is kept of how job id last ended with no pull request: it was resumed, and the next time it ends
// is another.
func (s *Scheduler) forgetEnd(id string) {
	s.stamps.Lock()
	defer s.stamps.Unlock()
	delete(s.failedStamps, id)
	delete(s.failedComments, id)
	delete(s.trustedSince, id)
	delete(s.waitLogged, id)
}

// noteStamps takes the stamp to wait on for every item of q whose last job failed with no pull request, whether or
// not this pass gets to it: with Auto off, or its slots full, a change made before the pass reaches the item still
// counts as one, as the console's waiting for a change badge says. Then it looks at who commented (noteComments).
func (s *Scheduler) noteStamps(ctx context.Context, repo string, q tracker.Queue) {
	for _, it := range q.Items {
		last, ok := s.lastWithNoPR(repo, it)
		if !ok {
			continue
		}
		s.stamps.Lock()
		stamp, seen := s.takeStamp(last, it, q.Started)
		s.stamps.Unlock()
		if waits(stamp, seen, it) {
			s.noteComments(ctx, repo, last, it)
		}
	}
}

// noteComments records whether a trusted author commented on an item since its job last failed with no pull request.
// GitHub is asked only about the issues whose comment count moved since a pass last looked, so a queue read with no
// failed item, or no new comment on one, costs nothing more. One that can't be read is looked at again next pass.
func (s *Scheduler) noteComments(ctx context.Context, repo string, last state.Job, it tracker.Item) {
	s.stamps.Lock()
	had, seen := s.failedComments[last.ID]
	had, trusted := maps.Clone(had), s.trustedSince[last.ID]
	s.stamps.Unlock()
	if !seen || trusted {
		return
	}
	for n, count := range it.Comments {
		before, known := had[n]
		if known && before == count {
			continue
		}
		if !known {
			before = -1
		}
		found, err := tracker.TrustedCommentSince(ctx, repo, n, before, last.Since)
		if github.IsRateLimit(err) {
			return
		}
		if err != nil {
			slog.Warn("reading who commented on a failed item", "repo", repo, "number", n, "job", last.Name, "error", err)
			continue
		}
		s.stamps.Lock()
		counts, still := s.failedComments[last.ID]
		if !still { // resumed meanwhile (forgetEnd)
			s.stamps.Unlock()
			return
		}
		counts[n] = count
		if found {
			if s.trustedSince == nil {
				s.trustedSince = map[string]bool{}
			}
			s.trustedSince[last.ID] = true
		}
		s.stamps.Unlock()
		if found {
			return
		}
	}
}

// heldAfterFailing is failedStamps' mark for a job whose spec was held for blockers outside it at the first queue read
// after it failed: no stamp equals it. outAfterFailing marks one whose spec was out of that read for any other reason (still
// claimed, skipped, say): waitsForChange takes its stamp when it is back, and waits for a change from there.
const (
	heldAfterFailing = "\x00held"
	outAfterFailing  = "\x00out"
)

// noteHeld records, for each spec job of the repo that failed with no pull request, what the first read since it
// failed (q) says of its spec, whether or not Auto goes on to look at it: its stamp when it is in q; heldAfterFailing
// when q holds it because none of its ready tickets can start and one waits on a blocker outside it
// (Held.WaitsOutside), so its failure isn't counted against it, and Auto starts it again when it comes back, though
// nothing of its own changed; or outAfterFailing when it is out for any other reason (a blocker cycle, a claim left on
// it, a skip), which is no sign that what failed it changed. Only specs: an issue group out of q may just have been
// made up differently (an issue joined or left it), which is no sign either.
func (s *Scheduler) noteHeld(repo string, q tracker.Queue) {
	s.stamps.Lock()
	defer s.stamps.Unlock()
	for _, j := range s.Store.Jobs() {
		if j.Repo != repo || j.Kind != tracker.Spec || !endedWithNoPR(j) || q.Started.Before(j.Since) {
			continue
		}
		if _, seen := s.failedStamps[j.ID]; seen {
			continue
		}
		mark := outAfterFailing
		var comments map[int]int
		if i := slices.IndexFunc(q.Items, func(it tracker.Item) bool {
			return it.Kind == j.Kind && slices.Equal(it.Numbers(), j.Numbers)
		}); i >= 0 {
			mark, comments = q.Items[i].Stamp, q.Items[i].Comments
		} else if slices.ContainsFunc(q.Held, func(h tracker.Held) bool {
			return slices.Equal([]int{h.Number}, j.Numbers) && h.WaitsOutside
		}) {
			mark = heldAfterFailing
		}
		s.keepStamp(j.ID, mark, comments)
	}
}

func (s *Scheduler) refreshQueue(ctx context.Context, repo config.Repo) (tracker.Queue, error) {
	if s.readQueue != nil {
		return s.readQueue(ctx, repo)
	}
	return s.Jobs.RefreshQueue(ctx, repo)
}

func (s *Scheduler) start(ctx context.Context, repo, kind string, numbers []int, worker string, still func() bool) (state.Job, error) {
	if s.startItem != nil {
		return s.startItem(ctx, repo, kind, numbers, worker)
	}
	return s.Jobs.StartForAuto(ctx, repo, kind, numbers, worker, still)
}

// holdReason is why Auto, on in repo, starts nothing there now, or "": the global Pause, every machine held back, the repo's pauses, a
// missing claim label (the repo's panel offers to create it), or no free slot.
func (s *Scheduler) holdReason(repo config.Repo, q tracker.Queue, free int) string {
	if s.Store.Paused() {
		return "the global Pause is on"
	}
	if why := s.machinesHeldWhy(); why != "" {
		return why
	}
	if ps := s.Store.AutoOf(repo.Name).Pauses; len(ps) > 0 {
		var whys []string
		for _, p := range ps {
			whys = append(whys, p.Kind+": "+p.Reason)
		}
		return strings.Join(whys, "; ")
	}
	if q.Missing(repo.Labels.InProgress) {
		return jobs.MissingClaimLabel(repo)
	}
	if free <= 0 && len(q.Items) > 0 {
		return fmt.Sprintf("no free slot: %d of %d sessions in use", repo.SessionsAtOnce-free, repo.SessionsAtOnce)
	}
	return ""
}

// hold logs why Auto holds repo back when the reason changes; "" is nothing holding it back (not logged).
func (s *Scheduler) hold(repo, why string) {
	if s.held == nil {
		s.held = map[string]string{}
	}
	if s.held[repo] == why {
		return
	}
	s.held[repo] = why
	if why != "" {
		slog.Info("Auto holding back", "repo", repo, "why", why)
	}
}

// canStart: Auto is on in repo, nothing pauses it, the global Pause is off, and not every machine is held back,
// with the Mac's pressure read again, and its slowness asked again, now.
func (s *Scheduler) canStart(repo string) bool {
	a := s.Store.AutoOf(repo)
	if !a.On || len(a.Pauses) > 0 || s.Store.Paused() {
		return false
	}
	s.checkMemory()
	return !s.Store.MachinesHeld()
}

// checkFailed pauses repo's Auto when its last FailedInARow jobs to end (since Auto was turned on) all failed:
// failed, or a stuck merge (state.Status.CountsAsFailed). A merged job breaks the run; a stopped one doesn't count,
// nor does one that failed only because its tmux server went (ServerLost).
func (s *Scheduler) checkFailed(repo string) error {
	a := s.Store.AutoOf(repo)
	if !a.On || slices.ContainsFunc(a.Pauses, func(p state.Pause) bool { return p.Kind == PauseFailedJobs }) {
		return nil
	}
	var ended []state.Job
	for _, j := range s.Store.Jobs() {
		if j.Repo == repo && !j.ServerLost && (j.Status.CountsAsFailed() || j.Status == state.Merged) && j.EndedAt().After(a.Since) {
			ended = append(ended, j)
		}
	}
	if len(ended) < FailedInARow {
		return nil
	}
	slices.SortStableFunc(ended, func(x, y state.Job) int { return x.EndedAt().Compare(y.EndedAt()) })
	last := ended[len(ended)-FailedInARow:]
	if slices.ContainsFunc(last, func(j state.Job) bool { return !j.Status.CountsAsFailed() }) {
		return nil
	}
	var whys []string
	for _, j := range last {
		whys = append(whys, fmt.Sprintf("%s (%s)", j.Name, j.Error))
	}
	return s.Pause(repo, PauseFailedJobs, fmt.Sprintf("%d failed jobs in a row: %s", FailedInARow, strings.Join(whys, "; ")))
}

// Pause holds repo's Auto back for this kind of reason (replacing an earlier pause of the same kind).
func (s *Scheduler) Pause(repo, kind, reason string) error {
	_, err := s.Store.UpdateAuto(repo, func(a *state.Auto) bool {
		a.Pauses = slices.DeleteFunc(a.Pauses, func(p state.Pause) bool { return p.Kind == kind })
		a.Pauses = append(a.Pauses, state.Pause{Kind: kind, Reason: reason, Since: time.Now().UTC()})
		return true
	})
	return err
}

// Resume lifts repo's pause of this kind, if there is one, and asks for a pass.
func (s *Scheduler) Resume(repo, kind string) error {
	_, err := s.Store.UpdateAuto(repo, func(a *state.Auto) bool {
		n := len(a.Pauses)
		a.Pauses = slices.DeleteFunc(a.Pauses, func(p state.Pause) bool { return p.Kind == kind })
		return len(a.Pauses) != n
	})
	s.Kick()
	return err
}

// SetAuto turns repo's Auto on or off. Turning it on lifts the pauses you lift by hand (two failed jobs in a row),
// and only jobs that end from now on count towards the next one.
func (s *Scheduler) SetAuto(repo string, on bool) (state.Auto, error) {
	a, err := s.Store.UpdateAuto(repo, func(a *state.Auto) bool {
		if on {
			a.Since = time.Now().UTC()
			a.Pauses = slices.DeleteFunc(a.Pauses, func(p state.Pause) bool { return p.Kind == PauseFailedJobs })
		}
		a.On = on
		return true
	})
	s.Kick()
	return a, err
}

// SetPaused turns the global Pause on (nothing starts by itself; running jobs carry on) or off.
func (s *Scheduler) SetPaused(on bool) error {
	err := s.Store.SetPaused(on)
	s.Kick()
	return err
}
