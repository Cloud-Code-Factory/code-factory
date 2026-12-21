package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// memoryWorld is a scheduler with Auto on in two repos of 3 sessions at once each, 3 items in each queue, a faked
// memory pressure, and a faked start that records each job as working.
type memoryWorld struct {
	t        *testing.T
	s        *Scheduler
	store    *state.Store
	repos    []config.Repo
	q        tracker.Queue
	pressure string // "" reads as a failed read (unknown)
	started  []string
	// afterStart runs after each start, as when pressure changes in the middle of a pass.
	afterStart func()
}

func newMemoryWorld(t *testing.T) *memoryWorld {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	w := &memoryWorld{t: t, store: store, pressure: resources.PressureNormal,
		q: tracker.Queue{Items: []tracker.Item{{Kind: tracker.Spec, Number: 3}, {Kind: tracker.Spec, Number: 5}, {Kind: tracker.Spec, Number: 7}}}}
	for _, name := range []string{"acme/widgets", "acme/gadgets"} {
		w.repos = append(w.repos, config.Repo{Name: name, SessionsAtOnce: 3, Labels: config.Labels{InProgress: "in-progress"}})
	}
	w.s = &Scheduler{Store: store,
		Pressure: func() (string, error) {
			if w.pressure == "" {
				return "", errors.New("the sysctl failed")
			}
			return w.pressure, nil
		},
		startItem: func(_ context.Context, repo, kind string, numbers []int, _ string) (state.Job, error) {
			name := fmt.Sprintf("%s#%d", repo, numbers[0])
			j := state.Job{ID: name, Repo: repo, Kind: kind, Numbers: numbers, Name: name, Status: state.Working}
			if err := store.Put(j); err != nil {
				return state.Job{}, err
			}
			w.started = append(w.started, name)
			if w.afterStart != nil {
				w.afterStart()
			}
			return j, nil
		}}
	for _, r := range w.repos {
		if _, err := w.s.SetAuto(r.Name, true); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// pass is one scheduler pass over both repos, as Fill makes it once the queues are read.
func (w *memoryWorld) pass() {
	w.t.Helper()
	w.s.checkMemory()
	for _, r := range w.repos {
		if err := w.s.fillRepo(context.Background(), r, w.q); err != nil {
			w.t.Fatal(err)
		}
	}
}

// startedNow returns the jobs started since the last call.
func (w *memoryWorld) startedNow() []string {
	s := w.started
	w.started = nil
	return s
}

// While memory pressure is critical Auto starts nothing in any repo, running jobs carry on untouched, and nothing
// is stored on a repo for it; the first pass that reads it below critical lifts the pause and fills the free slots.
func TestAMemoryPauseHoldsAutoInEveryRepoUntilPressureDrops(t *testing.T) {
	logs := logtest.Capture(t)
	w := newMemoryWorld(t)
	running := state.Job{ID: "run", Repo: "acme/widgets", Name: "widgets-spec-1", Numbers: []int{1}, Kind: tracker.Spec, Status: state.Working}
	if err := w.store.Put(running); err != nil {
		t.Fatal(err)
	}

	w.pressure = resources.PressureCritical
	w.pass()
	w.pass()
	if got := w.startedNow(); len(got) != 0 {
		t.Fatalf("started %v under critical pressure", got)
	}
	if !w.store.MemoryPaused() {
		t.Error("no memory pause on under critical pressure")
	}
	for _, r := range w.repos {
		if a := w.store.AutoOf(r.Name); len(a.Pauses) != 0 || !a.On {
			t.Errorf("%s: %+v, want Auto on with no pause stored", r.Name, a)
		}
	}
	if j, _ := w.store.Job("run"); j.Status != state.Working {
		t.Errorf("the running job is %s, want it working", j.Status)
	}
	holds := logs.Find("Auto holding back")
	if len(holds) != 2 {
		t.Fatalf("%d hold lines, want one per repo: %v", len(holds), holds)
	}
	for _, h := range holds {
		if h.Attrs["why"] != "the Mac's memory pressure is critical" {
			t.Errorf("hold line %v", h)
		}
	}

	w.pressure = resources.PressureNormal
	w.pass()
	if got := w.startedNow(); len(got) != 5 { // 2 free slots in widgets (1 running), 3 in gadgets
		t.Errorf("started %v once pressure dropped, want 5 jobs", got)
	}
	if w.store.MemoryPaused() {
		t.Error("the memory pause didn't lift")
	}
}

// Warn pressure doesn't pause Auto.
func TestWarnPressureDoesNotPauseAuto(t *testing.T) {
	w := newMemoryWorld(t)
	w.pressure = resources.PressureWarn
	w.pass()
	if got := w.startedNow(); len(got) != 6 {
		t.Errorf("started %v under warn pressure, want 6 jobs", got)
	}
	if w.store.MemoryPaused() {
		t.Error("a memory pause under warn pressure")
	}
}

// Pressure is read again before each start: a pass that turns critical after its first start starts no more.
func TestPressureTurningCriticalStopsThePass(t *testing.T) {
	w := newMemoryWorld(t)
	w.afterStart = func() { w.pressure = resources.PressureCritical }
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("started %v, want only the first start before pressure turned critical", got)
	}
	if !w.store.MemoryPaused() {
		t.Error("no memory pause after pressure turned critical in the pass")
	}
}

// Pressure that can't be read pauses nothing; the failed read is logged once, not on every pass.
func TestUnknownPressureDoesNotPauseAndIsLoggedOnce(t *testing.T) {
	logs := logtest.Capture(t)
	w := newMemoryWorld(t)
	w.pressure = ""
	w.pass()
	w.pass()
	if got := w.startedNow(); len(got) != 6 {
		t.Errorf("started %v with pressure unknown, want 6 jobs", got)
	}
	if w.store.MemoryPaused() {
		t.Error("a memory pause with pressure unknown")
	}
	if got := logs.Find("Auto: memory pressure can't be read"); len(got) != 1 {
		t.Errorf("%d failed-read lines, want 1: %v", len(got), got)
	}
}

// A platform with no pressure source at all (not macOS, or no cgo) is expected and lasting, not a failure: it is
// logged once, at Info, not Warn.
func TestNoPressureSourceIsLoggedOnceAtInfo(t *testing.T) {
	logs := logtest.Capture(t)
	w := newMemoryWorld(t)
	w.s.Pressure = func() (string, error) { return "", resources.ErrNoPressure }
	w.pass()
	w.pass()
	if got := w.startedNow(); len(got) != 6 {
		t.Errorf("started %v with no pressure source, want 6 jobs", got)
	}
	if got := logs.Find("Auto: memory pressure can't be read"); len(got) != 0 {
		t.Errorf("a failed-read warning with no pressure source: %v", got)
	}
	got := logs.Find("Auto: no memory pressure on this platform, so no memory pause")
	if len(got) != 1 || got[0].Level != slog.LevelInfo {
		t.Errorf("%d no-source lines, want 1 at Info: %v", len(got), got)
	}
}

// A scheduler with no pressure reader (none wired) never pauses for memory.
func TestNoPressureReaderNeverPauses(t *testing.T) {
	w := newMemoryWorld(t)
	w.s.Pressure = nil
	w.pass()
	if got := w.startedNow(); len(got) != 6 {
		t.Errorf("started %v, want 6 jobs", got)
	}
}

// A job that failed with no pull request isn't started again on Auto's next pass: its session couldn't build the
// item, and another would fail the same way. Auto waits until one of its issues changes (its stamp), or until it is
// started by hand.
func TestAnItemWhoseJobFailedWithNoPullRequestWaitsForAChange(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	w.q = tracker.Queue{Items: []tracker.Item{{Kind: tracker.Issues, Issues: []tracker.Issue{{Number: 89}, {Number: 94}}, Stamp: "a"}}}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Fatalf("first pass started %v", got)
	}
	failed, _ := w.store.Job("acme/widgets#89")
	failed.Status, failed.Error, failed.Since = state.Failed, jobs.NoPullRequest+" from code-factory/widgets-issues-89", time.Now()
	if err := w.store.Put(failed); err != nil {
		t.Fatal(err)
	}
	// A read that began before the job failed (mid-release, say) isn't the stamp to wait on.
	w.q.Started = failed.Since.Add(-time.Second)
	w.q.Items[0].Stamp = "a, release half done"
	w.pass()
	if got := w.startedNow(); len(got) != 0 {
		t.Fatalf("restarted from a read older than the failure: %v", got)
	}
	w.q.Started = time.Now()
	w.q.Items[0].Stamp = "a, released"
	for range 2 {
		w.pass()
		if got := w.startedNow(); len(got) != 0 {
			t.Fatalf("restarted with nothing changed: %v", got)
		}
	}
	w.q.Items[0].Stamp = "b" // a label, a comment or a sub-issue changed
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("not started after a change: %v", got)
	}
}

// Any other failure (a claim GitHub refused) doesn't hold the item back.
func TestAnItemWhoseJobFailedOtherwiseStartsAgain(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	w.q = tracker.Queue{Items: []tracker.Item{{Kind: tracker.Spec, Number: 3, Stamp: "a"}}}
	if err := w.store.Put(state.Job{ID: "old", Repo: "acme/widgets", Kind: tracker.Spec, Numbers: []int{3}, Status: state.Failed,
		Error: "claiming: gh issue edit: HTTP 502"}); err != nil {
		t.Fatal(err)
	}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("started %v", got)
	}
}

// A spec held at the first read after its job failed with no pull request (its ready tickets wait on blockers outside
// it) was kept out of the queue: when it comes back, once those blockers close, Auto starts it again though nothing
// of its own changed.
func TestASpecHeldAfterItsJobFailedWithNoPullRequestStartsWhenItComesBack(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Fatalf("first pass started %v", got)
	}
	failed, _ := w.store.Job("acme/widgets#13")
	failed.Status, failed.Error, failed.Since = state.Failed, jobs.NoPullRequest+" from code-factory/widgets-spec-13", time.Now()
	if err := w.store.Put(failed); err != nil {
		t.Fatal(err)
	}
	w.q = tracker.Queue{Held: []tracker.Held{{Number: 13, Reason: tracker.NoTicketCanStart + "#14 is blocked by #9, outside the spec",
		WaitsOutside: true}},
		Started: time.Now()} // held: its outside blocker is open
	w.pass()
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()} // the blocker closed
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("not started once back: %v", got)
	}
}

// A spec out of the first read after its job failed with no pull request for another reason (its claim stayed on, say)
// is no sign that what failed it changed: when it comes back unchanged, Auto still waits.
func TestASpecOutForAnotherReasonAfterItsJobFailedWaitsForAChange(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Fatalf("first pass started %v", got)
	}
	failed, _ := w.store.Job("acme/widgets#13")
	failed.Status, failed.Error, failed.Since = state.Failed, jobs.NoPullRequest+" from code-factory/widgets-spec-13", time.Now()
	if err := w.store.Put(failed); err != nil {
		t.Fatal(err)
	}
	w.q = tracker.Queue{Held: []tracker.Held{{Number: 13, Reason: "is in progress"}}, Started: time.Now()}
	w.pass()
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 0 {
		t.Errorf("started again unchanged: %v", got)
	}
	spec.Stamp = "b"
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("not started once changed: %v", got)
	}
}

// A spec held after its job failed with no pull request, but not for a blocker outside it (its tickets' blockers form a
// cycle, say), comes back only when something of its own changed: Auto waits for a change, as for any failed item.
func TestASpecHeldForACycleAfterItsJobFailedWaitsForAChange(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Fatalf("first pass started %v", got)
	}
	failed, _ := w.store.Job("acme/widgets#13")
	failed.Status, failed.Error, failed.Since = state.Failed, jobs.NoPullRequest+" from code-factory/widgets-spec-13", time.Now()
	if err := w.store.Put(failed); err != nil {
		t.Fatal(err)
	}
	w.q = tracker.Queue{Held: []tracker.Held{{Number: 13,
		Reason: tracker.NoTicketCanStart + "#14 is blocked by #15, and their blockers form a cycle"}}, Started: time.Now()}
	w.pass()
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 0 {
		t.Errorf("started again with nothing changed: %v", got)
	}
}
