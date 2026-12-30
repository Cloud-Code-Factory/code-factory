package scheduler

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Where jobs run with My workers alone on: Auto never uses the Mac, and the repo's jobs wait in the queue for a worker.

func workersOnly(name string, n int) config.Repo {
	r := repo(name, n, true)
	r.AutoRunsOn = []config.MachineKind{config.MyWorkers}
	return r
}

// waiting is what the console says of the i-th repo now.
func (w *placeWorld) waiting(i int) string {
	r := w.cfg.RepoList()[i]
	return w.s.WaitingForWorker(r, w.s.Machines(r), w.q)
}

// However a worker is unavailable, nothing starts on the Mac, the console says why, another repo carries on, and the
// jobs start there once the worker can take them.
func TestWorkersOnlyWaitsHoweverAWorkerIsUnavailable(t *testing.T) {
	for _, c := range []struct {
		name  string
		block func(w *placeWorld)
		free  func(w *placeWorld)
		want  string
	}{
		{"full", func(w *placeWorld) {
			w.put(state.Job{ID: "x", Repo: "acme/other", Numbers: []int{90}, Worker: "mini", Status: state.Working})
		}, func(w *placeWorld) {
			w.put(state.Job{ID: "x", Repo: "acme/other", Numbers: []int{90}, Worker: "mini", Status: state.Stopped})
		}, "Waiting for a worker: mini's 1 session at once is in use"},
		{"unreachable", ready("mini", workers.Readiness{Status: workers.Unreachable}), nil, "Waiting for a worker: mini is unreachable"},
		{"not ready", ready("mini", workers.Readiness{Status: workers.NotReady, Missing: []string{"tmux"}}), nil,
			"Waiting for a worker: mini isn't ready: it needs tmux"},
		{"not checked yet", func(w *placeWorld) { delete(w.ready, "mini") }, nil,
			"Waiting for a worker: mini's readiness check hasn't finished yet"},
		{"memory-paused", func(w *placeWorld) { w.s.mem = map[string]bool{"mini": true} }, func(w *placeWorld) { w.s.mem = nil },
			"Waiting for a worker: mini's memory pressure is critical"},
		{"being set up", func(w *placeWorld) { w.cfg.Workers[0].SettingUp = true }, func(w *placeWorld) { _ = w.cfg.FinishWorker("mini") },
			"Waiting for a worker: mini is being set up: press Finish"},
		{"missing a tool", ready("mini", workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false}}), nil,
			"Waiting for a worker: mini lacks go"},
		{"signed in to another login", ready("mini", workers.Readiness{Status: workers.Ready, Accounts: []workers.AccountCheck{
			{SignedIn: true, Login: "a@acme.com", Differs: "b@acme.com"}}}), nil,
			"Waiting for a worker: mini: the default account is signed in to another login"},
	} {
		t.Run(c.name, func(t *testing.T) {
			widgets := workersOnly("acme/widgets", 1)
			widgets.WorkerTools = []string{"go"}
			w := newPlaceWorld(t, []config.Repo{widgets, repo("acme/local", 1, false)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 0)
			c.block(w)
			w.pass()
			if want := []string{"acme/local#1@"}; !slices.Equal(w.started, want) {
				t.Fatalf("started %v, want %v", w.started, want)
			}
			if got := w.waiting(0); !strings.HasPrefix(got, c.want) {
				t.Errorf("says %q, want %q", got, c.want)
			}
			if got := w.waiting(1); got != "" {
				t.Errorf("the other repo says %q", got)
			}
			if c.free != nil {
				c.free(w)
			} else {
				w.ready["mini"] = workers.Readiness{Status: workers.Ready}
			}
			w.pass()
			if want := []string{"acme/local#1@", "acme/widgets#1@mini"}; !slices.Equal(w.started, want) {
				t.Errorf("once mini can take it: started %v, want %v", w.started, want)
			}
			if got := w.waiting(0); got != "" {
				t.Errorf("still says %q", got)
			}
		})
	}
}

func (w *placeWorld) put(j state.Job) {
	w.t.Helper()
	if err := w.store.Put(j); err != nil {
		w.t.Fatal(err)
	}
}

func ready(alias string, r workers.Readiness) func(*placeWorld) {
	return func(w *placeWorld) { w.ready[alias] = r }
}

// A worker that refuses the start, down since its last check, doesn't send the job to the Mac either.
func TestWorkersOnlyStaysOffTheMacWhenAWorkerRefusesTheStart(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{workersOnly("acme/widgets", 2)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 2}}, 0)
	w.s.startItem = func(_ context.Context, _, _ string, _ []int, worker string) (state.Job, error) {
		if worker == "" {
			t.Error("started on the Mac")
		}
		return state.Job{}, jobs.RefusedBy(worker, "worker mini", workers.It("can't reach GitHub for this job"))
	}
	w.pass()
	// mini still passes its readiness check, so only the refusal says why the jobs wait.
	if got, want := w.waiting(0), "Waiting for a worker: mini can't reach GitHub for this job"; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
	w.s.startItem = func(context.Context, string, string, []int, string) (state.Job, error) { return state.Job{}, nil }
	w.pass()
	if got := w.waiting(0); got != "" {
		t.Errorf("once mini takes them it still says %q", got)
	}
}

// The console doesn't name a worker that refused the last pass's start as Auto's pick, and says why; Auto tries it again.
func TestShownMachinesPassOverAWorkerThatRefusedTheStart(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 2, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 2}}, 1)
	w.put(state.Job{ID: "a", Repo: "acme/other", Numbers: []int{50}, Status: state.Working})
	tried := 0
	w.s.startItem = func(_ context.Context, _, _ string, _ []int, worker string) (state.Job, error) {
		tried++
		return state.Job{}, jobs.RefusedBy(worker, "worker mini", workers.It("can't reach GitHub for this job"))
	}
	w.pass()
	for _, m := range w.s.ShownMachines(w.cfg.RepoList()[0]) {
		if m.Pick {
			t.Errorf("%q is shown as the pick", m.Worker)
		}
		if m.Worker == "mini" && (m.Why != "it can't reach GitHub for this job" || m.StartWhy != "") {
			t.Errorf("mini: %+v", m)
		}
	}
	w.pass()
	if tried != 2 {
		t.Errorf("mini was tried %d times in two passes, want 2", tried)
	}
}

// Every worker is named with its own why; the Mac isn't, and Auto has no pick.
func TestWorkersOnlyNamesEachWorker(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{workersOnly("acme/widgets", 1)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 1}, {Alias: "max", SessionsAtOnce: 1}}, 0)
	w.ready["mini"] = workers.Readiness{Status: workers.Unreachable}
	w.s.mem = map[string]bool{"max": true}
	if got, want := w.waiting(0), "Waiting for a worker: mini is unreachable; max's memory pressure is critical"; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
	for _, m := range w.s.Machines(w.cfg.RepoList()[0]) {
		if m.Pick {
			t.Errorf("%q picked", m.Worker)
		}
	}
}

// With no workers at all it says that nothing can start, whatever Auto and the queue, and other repos carry on.
func TestWorkersOnlyWithNoWorkersSaysNothingCanStart(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{workersOnly("acme/widgets", 1), repo("acme/first", 1, true)}, nil, 0)
	w.pass()
	if want := []string{"acme/first#1@"}; !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
	if _, err := w.s.SetAuto("acme/widgets", false); err != nil {
		t.Fatal(err)
	}
	w.q = tracker.Queue{}
	if got := w.waiting(0); !strings.HasPrefix(got, "Nothing can start") {
		t.Errorf("says %q", got)
	}
	if got := w.waiting(1); got != "" {
		t.Errorf("a workers first repo says %q", got)
	}
}

// Nothing waits for a worker while something else holds the repo's jobs back.
func TestWorkersOnlySaysNothingWhenItsJobsDontWaitForAWorker(t *testing.T) {
	for name, hold := range map[string]func(w *placeWorld) error{
		"Auto off":         func(w *placeWorld) error { _, err := w.s.SetAuto("acme/widgets", false); return err },
		"Auto paused":      func(w *placeWorld) error { return w.s.Pause("acme/widgets", PauseLogin, "signed out") },
		"the global Pause": func(w *placeWorld) error { return w.s.SetPaused(true) },
		"an empty queue":   func(w *placeWorld) error { w.q = tracker.Queue{}; return nil },
		"only a spec whose tickets are settling": func(w *placeWorld) error {
			w.q = tracker.Queue{Items: []tracker.Item{{Kind: tracker.Spec, Number: 3, NewestTicket: time.Now()}}}
			return nil
		},
		"its own slots held": func(w *placeWorld) error {
			return w.store.Put(state.Job{ID: "a", Repo: "acme/widgets", Numbers: []int{50}, Status: state.Working})
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPlaceWorld(t, []config.Repo{workersOnly("acme/widgets", 1)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 0)
			w.ready["mini"] = workers.Readiness{Status: workers.Unreachable}
			if w.waiting(0) == "" {
				t.Fatal("says nothing while its jobs wait")
			}
			if err := hold(w); err != nil {
				t.Fatal(err)
			}
			if got := w.waiting(0); got != "" {
				t.Errorf("says %q", got)
			}
		})
	}
}

// A start by hand may still use the Mac, while it has a slot free, whatever its memory pressure.
func TestWorkersOnlyStartsByHandOnTheMac(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{workersOnly("acme/widgets", 1)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 1)
	w.withPressure(map[string]string{"": resources.PressureCritical, "mini": resources.PressureNormal})
	w.s.checkMemory()
	r := w.cfg.RepoList()[0]
	if why := w.startWhy(r, ""); why != "" {
		t.Errorf("by hand on the Mac: %q", why)
	}
	// The Mac's own reason comes before Where jobs run's, which By hand on leaves out.
	if m := w.s.Machines(r)[0]; m.Why != "its memory pressure is critical" || m.WhyAutoOnly {
		t.Errorf("the Mac: %+v", m)
	}
	w.put(state.Job{ID: "a", Repo: "acme/other", Numbers: []int{50}, Status: state.Working})
	if why := w.startWhy(r, ""); why != "its 1 session at once is in use" {
		t.Errorf("by hand on a full Mac: %q", why)
	}
}

// Workers only saved while a pass reads the repo's queue, and Auto turned on with it, holds for that pass: a worker that
// refuses the start doesn't send the job to the Mac.
func TestWorkersOnlySavedDuringAPassStaysOffTheMac(t *testing.T) {
	r := workersOnly("acme/widgets", 2)
	r.AutoRunsOn = []config.MachineKind{config.MyWorkers, config.TheMac}
	w := newPlaceWorld(t, []config.Repo{r}, []config.Worker{{Alias: "mini", SessionsAtOnce: 2}}, 0)
	w.s.Jobs = &jobs.Manager{Cfg: w.cfg, Store: w.store}
	w.s.readQueue = func(context.Context, config.Repo) (tracker.Queue, error) {
		w.cfg.Repos[0].AutoRunsOn = []config.MachineKind{config.MyWorkers}
		return w.q, nil
	}
	w.s.startItem = func(_ context.Context, _, _ string, _ []int, worker string) (state.Job, error) {
		if worker == "" {
			t.Error("started on the Mac")
		}
		return state.Job{}, jobs.RefusedBy(worker, "worker mini", workers.It("can't reach GitHub for this job"))
	}
	w.s.Fill(context.Background()) // a whole pass, its queue reads too
	if got, want := w.waiting(0), "Waiting for a worker: mini can't reach GitHub for this job"; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
}
