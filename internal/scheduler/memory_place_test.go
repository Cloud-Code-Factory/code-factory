package scheduler

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The memory pause per machine: each machine's memory pressure, this one's and each worker's, read on every
// pass; a machine at critical pressure takes no new Auto jobs, and the others carry on.

// withPressure gives w's scheduler faked pressures: the Mac's under "", each worker's under its alias; a
// pressure left out reads as a failed read.
func (w *placeWorld) withPressure(p map[string]string) {
	read := func(m string) (string, error) {
		if v, ok := p[m]; ok {
			return v, nil
		}
		return "", errors.New("can't read it")
	}
	w.s.Pressure = func() (string, error) { return read("") }
	w.s.WorkerPressure = func(_ context.Context, alias string) (resources.Reading, error) {
		p, err := read(alias)
		return resources.Reading{Pressure: p}, err
	}
}

func (w *placeWorld) memoryPass() {
	w.t.Helper()
	w.s.checkAllMemory(context.Background())
	w.pass()
}

// A worker at critical pressure gets no new Auto jobs, while the Mac and the other workers still do.
func TestAWorkerAtCriticalPressureTakesNoNewAutoJobs(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 6, true)},
		[]config.Worker{{Alias: "alpha", SessionsAtOnce: 2}, {Alias: "beta", SessionsAtOnce: 2}}, 0)
	w.withPressure(map[string]string{"": resources.PressureNormal, "alpha": resources.PressureCritical, "beta": resources.PressureNormal})
	w.memoryPass()
	if got := w.on(); got["alpha"] != 0 || got["beta"] != 2 || got[""] != 4 {
		t.Errorf("started %v; want none on alpha, 2 on beta and the rest here", w.started)
	}
	if w.store.MemoryPaused() {
		t.Error("a memory pause on Auto as a whole, with only one machine at critical pressure")
	}
	if got := w.s.MemoryPausedOn(); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("MemoryPausedOn = %q, want [alpha]", got)
	}
	ms := w.s.Machines(w.cfg.RepoList()[0])
	if ms[1].Worker != "alpha" || ms[1].Why != "its memory pressure is critical" {
		t.Errorf("alpha: %+v", ms[1])
	}
}

// The Mac at critical pressure takes no new Auto jobs; the workers still do, and nothing pauses Auto as a whole.
// A repo that may not run on workers then has no machine, and says why.
func TestThisMachineAtCriticalPressureLeavesTheWorkers(t *testing.T) {
	logs := logtest.Capture(t)
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 4, true), repo("acme/local", 2, false)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 2}}, 0)
	w.withPressure(map[string]string{"": resources.PressureCritical, "mini": resources.PressureNormal})
	w.memoryPass()
	if got := w.on(); got[""] != 0 || got["mini"] != 2 {
		t.Errorf("started %v; want 2 on mini and none here", w.started)
	}
	if w.store.MemoryPaused() {
		t.Error("a memory pause on Auto as a whole, with a worker still at normal pressure")
	}
	var why string
	for _, l := range logs.Find("Auto holding back") {
		if l.Attrs["repo"] == "acme/local" {
			why = l.Attrs["why"]
		}
	}
	if want := "no machine can take a job (the Mac: its memory pressure is critical; mini: this repo may not run on workers (Where jobs run, in its settings, is The Mac only))"; why != want {
		t.Errorf("acme/local held back for %q, want %q", why, want)
	}
	// Start by hand still works on the Mac.
	if err := w.s.CanTake(w.cfg.RepoList()[1], ""); err != nil {
		t.Errorf("Start by hand here refused: %v", err)
	}
}

// With every machine at critical pressure the memory pause holds Auto as a whole, as it did with no workers; it lifts
// once any machine drops below critical.
func TestEveryMachineAtCriticalPressureHoldsAuto(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 4, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 2}}, 0)
	p := map[string]string{"": resources.PressureCritical, "mini": resources.PressureCritical}
	w.withPressure(p)
	w.memoryPass()
	if len(w.started) != 0 {
		t.Fatalf("started %v with every machine critical", w.started)
	}
	if !w.store.MemoryPaused() {
		t.Error("no memory pause with every machine critical")
	}
	if a := w.store.AutoOf("acme/widgets"); a.PausedSince.IsZero() {
		t.Error("Auto's paused time doesn't count the memory pause")
	}
	p["mini"] = resources.PressureWarn
	w.memoryPass()
	if got := w.on(); got["mini"] != 2 || got[""] != 0 {
		t.Errorf("started %v once mini dropped to warn; want 2 on mini", w.started)
	}
	if w.store.MemoryPaused() {
		t.Error("the memory pause didn't lift")
	}
}

// A worker whose pressure can't be read isn't paused, and that is logged once; a worker that isn't ready isn't read.
func TestAWorkersUnknownPressureIsNoPause(t *testing.T) {
	logs := logtest.Capture(t)
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 2, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 2}}, 0)
	var asked []string
	w.withPressure(map[string]string{"": resources.PressureNormal})
	read := w.s.WorkerPressure
	w.s.WorkerPressure = func(ctx context.Context, alias string) (resources.Reading, error) {
		asked = append(asked, alias)
		return read(ctx, alias)
	}
	w.memoryPass()
	w.s.checkAllMemory(context.Background())
	if got := w.on(); got["mini"] != 2 {
		t.Errorf("started %v; want 2 on mini", w.started)
	}
	if n := len(logs.Find("Auto: a worker's memory pressure can't be read")); n != 1 {
		t.Errorf("%d unreadable lines, want 1", n)
	}
	delete(w.ready, "mini")
	asked = nil
	w.s.checkAllMemory(context.Background())
	if len(asked) != 0 {
		t.Errorf("read the pressure of a worker not ready: %v", asked)
	}
}

// An asleep Fly Sprite takes Auto's jobs, whose start checks it first, unless its last check found it not
// ready; its memory pressure isn't read, as that would connect to it and keep it awake.
func TestAnAsleepSpriteTakesJobsAndIsntRead(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)},
		[]config.Worker{{Alias: "sprite", SessionsAtOnce: 1}, {Alias: "new", SessionsAtOnce: 1}, {Alias: "half", SessionsAtOnce: 1}}, 0)
	w.ready["sprite"] = workers.Readiness{Status: workers.Asleep, LastStatus: workers.Ready}
	w.ready["new"] = workers.Readiness{Status: workers.Asleep}
	w.ready["half"] = workers.Readiness{Status: workers.Asleep, LastStatus: workers.NotReady, Missing: []string{"gh sign-in"}}
	var read []string
	w.withPressure(map[string]string{"": resources.PressureNormal})
	w.s.WorkerPressure = func(_ context.Context, alias string) (resources.Reading, error) {
		read = append(read, alias)
		return resources.Reading{Pressure: resources.PressureNormal}, nil
	}
	w.memoryPass()
	if len(read) != 0 {
		t.Errorf("read the pressure of %q", read)
	}
	if got := w.on(); got["sprite"] != 1 || got["new"] != 1 || got["half"] != 0 {
		t.Errorf("started %v; want one on sprite and new, none on half", w.started)
	}
	for _, m := range w.s.Machines(w.cfg.RepoList()[0]) {
		if m.Worker == "half" && !(strings.Contains(m.Why, "gh sign-in") && strings.Contains(m.Why, "press Check again")) {
			t.Errorf("half: why %q", m.Why)
		}
	}
}

// The pass's own reading of a worker's memory is what the suggestion after real jobs comes from: one read a pass, none of
// an asleep Sprite, and nothing kept for a cloud worker, for the Mac or once the worker is removed.
func TestThePassKeepsAWorkersMemoryWhileJobsRunThere(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 1, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 2, ImplementersAtOnce: 2},
		{Alias: "forge", SessionsAtOnce: 2, Cloud: &config.CloudWorker{ID: "w", Host: "h", User: "u"}}}, 0)
	w.withPressure(map[string]string{"": resources.PressureNormal})
	reads := map[string]int{}
	used, pressure := int64(9), resources.PressureNormal
	var mu sync.Mutex // the workers are read at once
	during := func() {}
	w.s.WorkerPressure = func(_ context.Context, alias string) (resources.Reading, error) {
		mu.Lock()
		defer mu.Unlock()
		reads[alias]++
		during()
		return resources.Reading{Pressure: pressure, MemoryUsed: used, MemoryTotal: 20}, nil
	}
	pass := func() { w.s.checkAllMemory(context.Background()) }
	run := func(id string) {
		t.Helper()
		for _, on := range []string{"mini", "forge"} {
			j := state.Job{ID: id + on, Name: id, Worker: on, Status: state.Working, Started: time.Now().UTC()}
			if err := w.store.Put(j); err != nil {
				t.Fatal(err)
			}
			defer func() { j.Status = state.Merged; _ = w.store.Put(j) }()
		}
		pass()
	}
	suggested := func() *workers.JobSuggestion {
		mini, _ := w.cfg.Worker("mini")
		return workers.AfterJobs(w.store, mini)
	}
	pass()
	run("a")
	used = 11
	run("b")
	used = 8
	run("c")
	if got := suggested(); got == nil || *got != (workers.JobSuggestion{Implementers: 3, Peak: 55}) {
		t.Errorf("suggested %+v, want 3 implementers after a 55%% peak", got)
	}
	if reads["mini"] != 4 {
		t.Errorf("%d reads of mini in 4 passes", reads["mini"])
	}
	if _, ok := w.store.WorkerMemory("forge"); ok {
		t.Error("a cloud worker's memory use is kept")
	}
	pressure = resources.PressureCritical
	run("d")
	if got := suggested(); got == nil || got.Implementers != 1 || !got.MemoryPaused {
		t.Errorf("suggested %+v once memory-paused, want 1", got)
	}
	w.ready["mini"] = workers.Readiness{Status: workers.Asleep, LastStatus: workers.Ready}
	pass()
	if reads["mini"] != 5 {
		t.Error("an asleep Sprite was read")
	}
	w.ready["mini"] = workers.Readiness{Status: workers.Ready}

	// Removed while it is read, and another machine added under its alias: that one has nothing of it.
	during = func() {
		if err := w.cfg.RemoveWorker("mini", nil); err != nil {
			return
		}
		_ = w.store.DropWorkerMemory(func(alias string) bool { return alias == "mini" })
		_ = w.cfg.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 2, ImplementersAtOnce: 2})
	}
	w.cfg.Workers = w.cfg.Workers[:1]
	pass()
	if m, ok := w.store.WorkerMemory("mini"); ok {
		t.Errorf("kept of the one removed: %+v", m)
	}
	during = func() {}
	pass()
	if _, ok := w.store.WorkerMemory("mini"); !ok {
		t.Fatal("nothing kept of the new one")
	}
	if err := w.cfg.RemoveWorker("mini", nil); err != nil {
		t.Fatal(err)
	}
	pass()
	if _, ok := w.store.WorkerMemory("mini"); ok {
		t.Error("kept once the worker was removed")
	}
}
