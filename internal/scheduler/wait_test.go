package scheduler

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// failSpec13 starts spec #13 on a pass, then fails its job with no pull request, and returns the failed job.
func failSpec13(t *testing.T, w *memoryWorld, spec tracker.Item) state.Job {
	t.Helper()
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
	return failed
}

// The first read after the job failed holds the spec, so noteHeld takes its stamp before Auto looks at it: Auto still
// says, once, that it waits for a change, and not again on later passes.
func TestAutoSaysOnceThatItWaitsForAChange(t *testing.T) {
	logs := logtest.Capture(t)
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
	failed := failSpec13(t, w, spec)
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	for range 3 {
		w.pass()
	}
	if got := w.startedNow(); len(got) != 0 {
		t.Fatalf("started again with nothing changed: %v", got)
	}
	got := logs.Find("Auto waits for a change to an item whose job ended with no pull request")
	if len(got) != 1 {
		t.Fatalf("%d lines, want 1: %v", len(got), got)
	}
	if got[0].Attrs["job"] != failed.Name || got[0].Attrs["repo"] != "acme/widgets" {
		t.Errorf("line: %v", got[0])
	}
}

// WaitsOn names the failed job Auto waits on for an item, as long as Auto would pass it over: before any pass took
// its stamp (after a restart), while its stamp is the same, and not once it changed or a newer job exists.
func TestWaitsOnNamesTheJobAutoWaitsOn(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
	failed := failSpec13(t, w, spec)
	if got := w.s.WaitsOn("acme/widgets", spec); got != failed.Name {
		t.Errorf("before a pass took its stamp: %q, want %q", got, failed.Name)
	}
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.s.WaitsOn("acme/widgets", spec); got != failed.Name {
		t.Errorf("unchanged: %q, want %q", got, failed.Name)
	}
	if got := w.s.WaitsOn("acme/gadgets", spec); got != "" {
		t.Errorf("another repo's item: %q", got)
	}
	if got := w.s.WaitsOn("acme/widgets", tracker.Item{Kind: tracker.Spec, Number: 14}); got != "" {
		t.Errorf("another item: %q", got)
	}
	changed := spec
	changed.Stamp = "b"
	if got := w.s.WaitsOn("acme/widgets", changed); got != "" {
		t.Errorf("changed: %q", got)
	}
	if err := w.store.Put(state.Job{ID: "newer", Repo: "acme/widgets", Kind: tracker.Spec, Numbers: []int{13}, Name: "widgets-spec-13-2",
		Status: state.Stopped, Started: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	if got := w.s.WaitsOn("acme/widgets", spec); got != "" {
		t.Errorf("with a newer job: %q", got)
	}
}

// Asking WaitsOn (the console polling) takes no stamp and logs nothing: Auto's decisions are the same with or
// without it.
func TestAskingWaitsOnChangesNothing(t *testing.T) {
	run := func(poll bool) (started []string, stamps map[string]string, lines int) {
		logs := logtest.Capture(t)
		w := newMemoryWorld(t)
		w.repos = w.repos[:1]
		spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
		failed := failSpec13(t, w, spec)
		ask := func(it tracker.Item) {
			if poll {
				w.s.WaitsOn("acme/widgets", it)
			}
		}
		// A read from before the failure, then the spec out of a read for another reason, then back changed, then
		// unchanged: the console asks before every pass.
		for _, q := range []tracker.Queue{
			{Items: []tracker.Item{{Kind: tracker.Spec, Number: 13, Stamp: "half"}}, Started: failed.Since.Add(-time.Second)},
			{Held: []tracker.Held{{Number: 13, Reason: "is in progress"}}, Started: time.Now()},
			{Items: []tracker.Item{spec}, Started: time.Now()},
			{Items: []tracker.Item{spec}, Started: time.Now()},
		} {
			for _, it := range q.Items {
				ask(it)
			}
			ask(tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "other"})
			w.q = q
			w.pass()
		}
		return w.startedNow(), maps.Clone(w.s.failedStamps), len(logs.Find(waitsLine))
	}
	s1, m1, l1 := run(false)
	s2, m2, l2 := run(true)
	if len(s1) != len(s2) || !maps.Equal(m1, m2) || l1 != l2 {
		t.Errorf("without polling: started %v, stamps %q, %d lines; with: %v, %q, %d", s1, m1, l1, s2, m2, l2)
	}
}

// A pass with Auto off still takes the stamp of an issue group whose job failed with no pull request (noteHeld takes
// only specs'), so a change made while Auto is off counts: turned back on, Auto starts it.
func TestAChangeWhileAutoIsOffStillCounts(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	group := tracker.Item{Kind: tracker.Issues, Issues: []tracker.Issue{{Number: 21}}, Stamp: "a"}
	w.q = tracker.Queue{Items: []tracker.Item{group}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Fatalf("first pass started %v", got)
	}
	failed, _ := w.store.Job("acme/widgets#21")
	failed.Status, failed.Error, failed.Since = state.Failed, jobs.NoPullRequest+" from code-factory/widgets-issues-21", time.Now()
	if err := w.store.Put(failed); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.SetAuto("acme/widgets", false); err != nil {
		t.Fatal(err)
	}
	w.q = tracker.Queue{Items: []tracker.Item{group}, Started: time.Now()}
	w.pass()
	changed := group
	changed.Stamp = "b"
	w.q = tracker.Queue{Items: []tracker.Item{changed}, Started: time.Now()}
	w.pass()
	if _, err := w.s.SetAuto("acme/widgets", true); err != nil {
		t.Fatal(err)
	}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Fatalf("changed while Auto was off, then on: started %v, want the group", got)
	}
}

// A job ended from nothing to build holds its item as a failure with no pull request does, until the item changes; a job
// stopped otherwise doesn't.
func TestAutoWaitsAfterEndJob(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	spec := tracker.Item{Kind: tracker.Spec, Number: 13, Stamp: "a"}
	ended := failSpec13(t, w, spec)
	ended.Status, ended.Error, ended.NothingToBuild = state.Stopped, "", true
	if err := w.store.Put(ended); err != nil {
		t.Fatal(err)
	}
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	w.pass()
	if got := w.startedNow(); len(got) != 0 {
		t.Fatalf("started again with nothing changed: %v", got)
	}
	if got := w.s.WaitsOn("acme/widgets", spec); got != ended.Name {
		t.Errorf("WaitsOn: %q, want %q", got, ended.Name)
	}
	ended.Status, ended.Error = state.Failed, "its tmux server or session was gone when Code Factory restarted"
	if err := w.store.Put(ended); err != nil {
		t.Fatal(err)
	}
	if got := w.s.WaitsOn("acme/widgets", spec); got != ended.Name {
		t.Errorf("its session went while it waited: WaitsOn %q, want %q", got, ended.Name)
	}
	ended.Status, ended.Error = state.Stopped, ""
	ended.NothingToBuild = false
	if err := w.store.Put(ended); err != nil {
		t.Fatal(err)
	}
	if got := w.s.WaitsOn("acme/widgets", spec); got != "" {
		t.Errorf("after a plain Stop: %q", got)
	}
	ended.NothingToBuild = true
	if err := w.store.Put(ended); err != nil {
		t.Fatal(err)
	}
	spec.Stamp = "b"
	w.q = tracker.Queue{Items: []tracker.Item{spec}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("changed: started %v, want the spec", got)
	}
}

// An issue whose claim came off while its job still waits with nothing to build (a Close or End job GitHub refused
// halfway), or works again after that, isn't started a second time, on its own or in another group.
func TestAutoLeavesAnIssueItsLiveJobStillHas(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	live := state.Job{ID: "j", Name: "widgets-issues-11", Repo: "acme/widgets", Kind: tracker.Issues, Numbers: []int{11, 12, 13},
		Status: state.NothingToBuild, Claimed: true}
	group := tracker.Item{Kind: tracker.Issues, Issues: []tracker.Issue{{Number: 11}, {Number: 12}}}
	for _, change := range []func(){
		func() {},
		func() { live.Status = state.Working }, // the label came off, but its comment was refused: not in Released
		func() { live.Released = []int{11, 12} },
	} {
		change()
		if err := w.store.Put(live); err != nil {
			t.Fatal(err)
		}
		w.q = tracker.Queue{Items: []tracker.Item{group}, Started: time.Now()}
		w.pass()
		if got := w.startedNow(); len(got) != 0 {
			t.Errorf("%s: started %v", live.Status, got)
		}
	}
	live.Status = state.Stopped
	if err := w.store.Put(live); err != nil {
		t.Fatal(err)
	}
	w.pass()
	if got := w.startedNow(); len(got) != 1 {
		t.Errorf("once it ended: started %v, want the group", got)
	}
}

// Auto passes over a spec whose tickets are settling, without holding up the items after it.
func TestAutoPassesOverASettlingSpec(t *testing.T) {
	w := newMemoryWorld(t)
	w.repos = w.repos[:1]
	fresh := tracker.Item{Kind: tracker.Spec, Number: 3, NewestTicket: time.Now().Add(-4 * time.Minute)}
	settled := tracker.Item{Kind: tracker.Spec, Number: 5, NewestTicket: time.Now().Add(-5 * time.Minute)}
	w.q = tracker.Queue{Items: []tracker.Item{fresh, settled}, Started: time.Now()}
	w.pass()
	if got := w.startedNow(); !slices.Equal(got, []string{"acme/widgets#5"}) {
		t.Errorf("started %v, want #5 alone", got)
	}
}
