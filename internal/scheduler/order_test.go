package scheduler

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Where jobs run: Auto goes by the repo's order of kinds of machine.

// ordered is a repo whose Where jobs run is kinds, in that order.
func ordered(name string, n int, kinds ...config.MachineKind) config.Repo {
	r := repo(name, n, true)
	r.AutoRunsOn = kinds
	return r
}

const (
	mac   = config.TheMac
	mine  = config.MyWorkers
	cloud = config.CloudWorkers
)

// orderWorld is a repo with Auto on that goes by kinds, two workers of my own (pi with 1 session at once, mini with 2), a
// cloud worker (forge, 2) and the Mac (1).
func orderWorld(t *testing.T, n int, kinds ...config.MachineKind) *placeWorld {
	t.Helper()
	w := newPlaceWorld(t, []config.Repo{ordered("acme/widgets", n, kinds...)}, []config.Worker{
		{Alias: "forge", SessionsAtOnce: 2, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}},
		{Alias: "pi", SessionsAtOnce: 1}, {Alias: "mini", SessionsAtOnce: 2}}, 1)
	w.s.Placement.GitHubApp = func(string) string { return "" }
	return w
}

// machines are the machines Auto started jobs on, in order ("" is the Mac).
func (w *placeWorld) machines() []string {
	var on []string
	for _, s := range w.started {
		_, m, _ := strings.Cut(s, "@")
		on = append(on, m)
	}
	return on
}

// Auto fills the kinds in the repo's order, the machine with the most free slots first within one (ties by alias), and
// starts nothing on a kind that is off.
func TestAutoFillsTheKindsInTheReposOrder(t *testing.T) {
	for _, c := range []struct {
		kinds []config.MachineKind
		want  []string
	}{
		{[]config.MachineKind{mine, cloud, mac}, []string{"mini", "mini", "pi", "forge", "forge", ""}},
		{[]config.MachineKind{cloud, mine, mac}, []string{"forge", "forge", "mini", "mini", "pi", ""}},
		{[]config.MachineKind{mac, cloud, mine}, []string{"", "forge", "forge", "mini", "mini", "pi"}},
		{[]config.MachineKind{cloud, mac}, []string{"forge", "forge", ""}},
		{[]config.MachineKind{mine}, []string{"mini", "mini", "pi"}},
		{[]config.MachineKind{cloud}, []string{"forge", "forge"}},
		{[]config.MachineKind{mac}, []string{""}},
	} {
		t.Run(fmt.Sprint(c.kinds), func(t *testing.T) {
			w := orderWorld(t, 10, c.kinds...)
			w.pass()
			if got := w.machines(); !slices.Equal(got, c.want) {
				t.Errorf("started on %q, want %q", got, c.want)
			}
		})
	}
}

// However every machine of the first kind can't take a job, Auto goes on to the next kind that is on.
func TestAutoGoesOnToTheNextKind(t *testing.T) {
	both := func(r workers.Readiness) func(*placeWorld) {
		return func(w *placeWorld) { w.ready["pi"], w.ready["mini"] = r, r }
	}
	for _, c := range []struct {
		name  string
		first config.MachineKind
		block func(w *placeWorld)
	}{
		{"full", mine, func(w *placeWorld) {
			for i, on := range []string{"pi", "mini", "mini"} {
				w.put(state.Job{ID: fmt.Sprint(i), Repo: "acme/other", Numbers: []int{90 + i}, Worker: on, Status: state.Working})
			}
		}},
		{"unreachable", mine, both(workers.Readiness{Status: workers.Unreachable})},
		{"not ready", mine, both(workers.Readiness{Status: workers.NotReady, Missing: []string{"tmux"}})},
		{"memory-paused", mine, func(w *placeWorld) { w.s.mem = map[string]bool{"pi": true, "mini": true} }},
		{"lacking a tool", mine, func(w *placeWorld) {
			w.cfg.Repos[0].WorkerTools = []string{"go"}
			both(workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false}})(w)
		}},
		{"lacking the account", mine, both(workers.Readiness{Status: workers.Ready, Accounts: []workers.AccountCheck{
			{SignedIn: true, Login: "a@acme.com", Differs: "b@acme.com"}}})},
		{"at the spend cap", cloud, func(w *placeWorld) { w.s.Placement.CloudWhy = (&cloudAccount{why: atCap, cached: atCap}).ask }},
	} {
		t.Run(c.name, func(t *testing.T) {
			next, want := cloud, "forge"
			if c.first == cloud {
				next, want = mine, "mini"
			}
			w := orderWorld(t, 1, c.first, next, mac)
			c.block(w)
			w.pass()
			if got := w.machines(); !slices.Equal(got, []string{want}) {
				t.Errorf("started on %q, want %q", got, want)
			}
		})
	}
}

// A machine that refuses the start is skipped for the pass: Auto takes the next one of its kind, then the next kind.
func TestARefusedStartGoesOnWithinTheKindFirst(t *testing.T) {
	w := orderWorld(t, 1, mine, cloud, mac)
	start, tried := w.s.startItem, []string{}
	w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
		tried = append(tried, worker)
		if worker == "mini" || worker == "pi" {
			return state.Job{}, jobs.RefusedBy(worker, "worker "+worker, workers.It("went down"))
		}
		return start(ctx, repo, kind, numbers, worker)
	}
	w.pass()
	if want := []string{"mini", "pi", "forge"}; !slices.Equal(tried, want) {
		t.Errorf("tried %q, want %q", tried, want)
	}
}

// An order saved while a pass starts jobs holds for the starts after it.
func TestAnOrderSavedDuringAPassHoldsForTheNextStart(t *testing.T) {
	w := orderWorld(t, 3, mine, cloud)
	start := w.s.startItem
	w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
		w.cfg.Repos[0].AutoRunsOn = []config.MachineKind{cloud, mac}
		return start(ctx, repo, kind, numbers, worker)
	}
	w.pass()
	if got, want := w.machines(), []string{"mini", "forge", "forge"}; !slices.Equal(got, want) {
		t.Errorf("started on %q, want %q", got, want)
	}
}

// A kind that is off is Auto's alone to leave out: a start by hand and a terminal may use it. A repo with the Mac off
// waits, and names only machines of the kinds that are on.
func TestAKindThatIsOffIsStillThereByHand(t *testing.T) {
	w := orderWorld(t, 1, mine)
	w.ready["pi"], w.ready["mini"] = workers.Readiness{Status: workers.Unreachable}, workers.Readiness{Status: workers.Unreachable}
	w.pass()
	if len(w.started) != 0 {
		t.Errorf("started %q", w.started)
	}
	for _, m := range w.s.Machines(w.cfg.RepoList()[0]) {
		if m.Kind != mine && (!m.WhyAutoOnly || m.StartWhy != "" || m.TerminalWhy != "" || m.MenuDisabled) || m.Pick {
			t.Errorf("%q: %+v", m.Worker, m)
		}
	}
	if got, want := w.waiting(0), "Waiting for a worker: pi is unreachable; mini is unreachable"; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
}

// With no machine of the kinds that are on, a repo with the Mac off says that nothing can start, whatever workers there
// are of another kind.
func TestAKindWithNoMachinesSaysNothingCanStart(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{ordered("acme/widgets", 1, cloud)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 0)
	w.pass()
	if got := w.waiting(0); len(w.started) != 0 || !strings.HasPrefix(got, "Nothing can start: this repo's jobs run on Cloud workers only, and there are none.") {
		t.Errorf("started %q, says %q", w.started, got)
	}
}

// shown is what the console is given for the repo's machines: each one's why by its name, but where Auto runs alone, and
// Auto's pick ("the Mac", or "" with none).
func (w *placeWorld) shown() (whys map[string]string, pick string) {
	whys = map[string]string{}
	for _, m := range w.s.ShownMachines(w.cfg.RepoList()[0]) {
		name := cmp.Or(m.Worker, "the Mac")
		if m.Why != "" && !m.WhyAutoOnly {
			whys[name] = m.Why
		}
		if m.Pick {
			pick = name
		}
	}
	return whys, pick
}

// When the next job goes past the first kind, every machine passed over before the pick has its reason.
func TestEveryMachinePassedOverHasItsReason(t *testing.T) {
	t.Run("the spend cap", func(t *testing.T) {
		w := orderWorld(t, 1, cloud, mine, mac)
		w.s.Placement.CloudWhy = (&cloudAccount{why: atCap, cached: atCap}).ask
		if whys, pick := w.shown(); pick != "mini" || !maps.Equal(whys, map[string]string{"forge": atCap}) {
			t.Errorf("picks %q, passed over %q", pick, whys)
		}
	})
	t.Run("a start refused, and made on the next kind", func(t *testing.T) {
		w := orderWorld(t, 1, cloud, mac)
		start := w.s.startItem
		w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
			if worker == "forge" {
				return state.Job{}, jobs.RefusedBy(worker, "worker forge", workers.It("can't reach GitHub for this job"))
			}
			return start(ctx, repo, kind, numbers, worker)
		}
		w.cfg.MachineSessions = 2
		w.pass()
		if got := w.machines(); !slices.Equal(got, []string{""}) {
			t.Fatalf("started on %q", got)
		}
		if whys, pick := w.shown(); pick != "the Mac" || whys["forge"] != "it can't reach GitHub for this job" {
			t.Errorf("picks %q, passed over %q", pick, whys)
		}
	})
	t.Run("a start the Mac refused", func(t *testing.T) {
		w := orderWorld(t, 1, mac, mine)
		start := w.s.startItem
		w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
			if worker == "" {
				return state.Job{}, jobs.RefusedBy(worker, "", workers.It("needs node"))
			}
			return start(ctx, repo, kind, numbers, worker)
		}
		w.pass()
		if whys, pick := w.shown(); pick != "mini" && pick != "pi" || whys["the Mac"] != "it needs node" {
			t.Errorf("picks %q, passed over %q", pick, whys)
		}
	})
}

// With no machine to take a job, the log's line and the card's give the reason of every machine of the kinds that are on,
// and never name one of a kind that is off, whatever is wrong with it.
func TestNoMachineOfAKindThatIsOffIsNamed(t *testing.T) {
	for _, c := range []struct {
		kinds      []config.MachineKind
		log, waits string
	}{
		{kinds: []config.MachineKind{mine, mac}, log: "no machine can take a job (the Mac: its 1 session at once is in use; pi: it is unreachable; mini: it is unreachable)"},
		{kinds: []config.MachineKind{mac}, log: "no machine can take a job (the Mac: its 1 session at once is in use)"},
		{kinds: []config.MachineKind{mine}, log: "Waiting for a worker: pi is unreachable; mini is unreachable", waits: "Waiting for a worker: pi is unreachable; mini is unreachable"},
		{kinds: []config.MachineKind{cloud}, log: "Waiting for a worker: forge: " + atCap, waits: "Waiting for a worker: forge: " + atCap},
	} {
		t.Run(fmt.Sprint(c.kinds), func(t *testing.T) {
			var logged bytes.Buffer
			was := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
			defer slog.SetDefault(was)
			w := orderWorld(t, 1, c.kinds...)
			w.put(state.Job{ID: "x", Repo: "acme/other", Numbers: []int{90}, Status: state.Working})
			w.ready["pi"], w.ready["mini"] = workers.Readiness{Status: workers.Unreachable}, workers.Readiness{Status: workers.Unreachable}
			w.s.Placement.CloudWhy = (&cloudAccount{why: atCap, cached: atCap}).ask
			w.pass()
			if want := fmt.Sprintf("why=%q\n", c.log); len(w.started) != 0 || !strings.Contains(logged.String(), want) {
				t.Errorf("started %q, logged %s\nwant %s", w.started, logged.String(), want)
			}
			if got := w.waiting(0); got != c.waits {
				t.Errorf("the card says %q, want %q", got, c.waits)
			}
		})
	}
}

// With no machines of the kinds that are on, the card says the three ways out.
func TestNothingCanStartSaysWhatToChange(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{ordered("acme/widgets", 1, mine, cloud)}, nil, 0)
	got := w.waiting(0)
	for _, want := range []string{"My workers and Cloud workers", "Add one in Settings › Workers", "change where Auto runs", "pick The Mac under By hand on"} {
		if !strings.Contains(got, want) {
			t.Errorf("says %q, without %q", got, want)
		}
	}
}
