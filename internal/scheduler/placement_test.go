package scheduler

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// placeWorld is a scheduler with Auto on in two repos, workers named in the config with faked readiness checks, and
// a faked start that records each job as working on the machine Auto picked.
type placeWorld struct {
	t       *testing.T
	s       *Scheduler
	cfg     *config.Config
	store   *state.Store
	ready   map[string]workers.Readiness
	q       tracker.Queue
	started []string // repo#number@machine ("" is the Mac)
}

func newPlaceWorld(t *testing.T, repos []config.Repo, ws []config.Worker, machineCap int) *placeWorld {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Repos: repos, Workers: ws, MachineSessions: machineCap}
	w := &placeWorld{t: t, cfg: cfg, store: store, ready: map[string]workers.Readiness{}}
	for _, wk := range ws {
		w.ready[wk.Alias] = workers.Readiness{Status: workers.Ready}
	}
	var items []tracker.Item
	for n := 1; n <= 12; n++ {
		items = append(items, tracker.Item{Kind: tracker.Spec, Number: n})
	}
	w.q = tracker.Queue{Items: items}
	w.s = &Scheduler{Cfg: cfg, Store: store,
		Placement: &placement.Checker{Cfg: cfg, Store: store,
			Readiness: func(alias string) (workers.Readiness, bool) { r, ok := w.ready[alias]; return r, ok }},
		startItem: func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
			r, _ := cfg.Repo(repo) // as the jobs module asks before every start
			if why := w.s.Placement.Refuses(ctx, r, worker, placement.ByHand); why.Kind != placement.None {
				return state.Job{}, jobs.WorkerNotReady{Worker: worker, Msg: why.Refusal(placement.ByHand, repo, worker), Reason: why}
			}
			name := fmt.Sprintf("%s#%d", repo, numbers[0])
			j := state.Job{ID: name, Repo: repo, Kind: kind, Numbers: numbers, Name: name, Worker: worker, Status: state.Working}
			if err := store.Put(j); err != nil {
				return state.Job{}, err
			}
			w.started = append(w.started, name+"@"+worker)
			return j, nil
		}}
	for _, r := range repos {
		if _, err := w.s.SetAuto(r.Name, true); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// startWhy is why Start can't start a job of r by hand on worker.
func (w *placeWorld) startWhy(r config.Repo, worker string) string {
	w.t.Helper()
	ms := w.s.Machines(r)
	i := slices.IndexFunc(ms, func(m Machine) bool { return m.Worker == worker })
	if i < 0 {
		w.t.Fatalf("no machine %q", worker)
	}
	return ms[i].StartWhy
}

func (w *placeWorld) pass() {
	w.t.Helper()
	for _, r := range w.cfg.RepoList() {
		if err := w.s.fillRepo(context.Background(), r, w.q); err != nil {
			w.t.Fatal(err)
		}
	}
}

// on counts the jobs started on each machine ("" is the Mac).
func (w *placeWorld) on() map[string]int {
	n := map[string]int{}
	for _, s := range w.started {
		_, m, _ := strings.Cut(s, "@")
		n[m]++
	}
	return n
}

func repo(name string, n int, onWorkers bool) config.Repo {
	where := []config.MachineKind{config.TheMac}
	if onWorkers {
		where = []config.MachineKind{config.MyWorkers, config.TheMac}
	}
	return config.Repo{Name: name, SessionsAtOnce: n, AutoRunsOn: where, NeverUseWorkers: !onWorkers, Labels: config.Labels{InProgress: "in-progress"}}
}

// A repo that may not run on workers runs every job on the Mac, however much room the workers have.
func TestARepoOffWorkersNeverGoesToAWorker(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, false)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 4}}, 0)
	w.pass()
	if got := w.on(); got[""] != 3 || got["mini"] != 0 {
		t.Errorf("started %v, want all 3 on the Mac", w.started)
	}
}

// The Mac only keeps Auto's jobs off workers, with Never use workers off too: a start by hand and a terminal may go there,
// and what the console shows against the worker says it is Auto's alone.
func TestTheMacOnlyKeepsAutoOffWorkersAndNothingElse(t *testing.T) {
	r := repo("acme/widgets", 3, false)
	r.NeverUseWorkers = false
	w := newPlaceWorld(t, []config.Repo{r}, []config.Worker{{Alias: "mini", SessionsAtOnce: 4}}, 2)
	ms := w.s.Machines(r)
	if m := ms[1]; m.Why != "Auto doesn't start this repo's jobs on My workers" || !m.WhyAutoOnly || m.StartWhy != "" || m.TerminalWhy != "" || m.MenuDisabled || m.Pick {
		t.Errorf("the worker: %+v", m)
	}
	if !ms[0].Pick {
		t.Errorf("the Mac: %+v", ms[0])
	}
	w.pass()
	if got := w.on(); got[""] != 2 || got["mini"] != 0 {
		t.Errorf("started %v, want 2 on the Mac, which is full, and none on mini", w.started)
	}
}

// The Mac only saved while a pass is starting jobs on workers holds for the next one it starts.
func TestTheMacOnlySavedDuringAPassStopsStartsOnWorkers(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 4}}, 0)
	start := w.s.startItem
	w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
		w.cfg.Repos[0].AutoRunsOn = []config.MachineKind{config.TheMac}
		return start(ctx, repo, kind, numbers, worker)
	}
	w.pass()
	if want := []string{"acme/widgets#1@mini", "acme/widgets#2@", "acme/widgets#3@"}; !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
}

// With the repo on, Auto fills the ready workers first, the one with the most free slots each time (ties by alias),
// and uses the Mac only once no worker can take a job.
func TestAutoFillsWorkersFirstThenThisMachine(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 6, true)},
		[]config.Worker{{Alias: "zeta", SessionsAtOnce: 1}, {Alias: "beta", SessionsAtOnce: 2}, {Alias: "alpha", SessionsAtOnce: 1}}, 0)
	w.pass()
	want := []string{"acme/widgets#1@beta", "acme/widgets#2@alpha", "acme/widgets#3@beta", "acme/widgets#4@zeta",
		"acme/widgets#5@", "acme/widgets#6@"}
	if !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
}

// A worker that isn't ready, is unreachable, or hasn't been checked yet takes nothing from Auto.
func TestAutoSkipsWorkersThatArentReady(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)},
		[]config.Worker{{Alias: "down", SessionsAtOnce: 4}, {Alias: "half", SessionsAtOnce: 4}, {Alias: "new", SessionsAtOnce: 4}}, 0)
	w.ready["down"] = workers.Readiness{Status: workers.Unreachable, Error: "timed out"}
	w.ready["half"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"gh sign-in"}}
	delete(w.ready, "new")
	w.pass()
	if got := w.on(); got[""] != 3 {
		t.Errorf("started %v, want all 3 on the Mac", w.started)
	}
}

// A worker signed in to another login for a repo's account than the Mac takes none of that repo's jobs from Auto:
// they would spend the other login's usage. Its other accounts' repos still go there.
func TestAutoSkipsAWorkerSignedInToAnotherLoginForTheAccount(t *testing.T) {
	widgets, gadgets := repo("acme/widgets", 2, true), repo("acme/gadgets", 2, true)
	gadgets.Account = "work"
	w := newPlaceWorld(t, []config.Repo{widgets, gadgets}, []config.Worker{{Alias: "cf-linux", SessionsAtOnce: 8}}, 0)
	w.ready["cf-linux"] = workers.Readiness{Status: workers.Ready, Accounts: []workers.AccountCheck{
		{Name: "", Dir: "~/.claude", SignedIn: true, Login: "me@acme.com (Work)", Differs: "me@acme.com (Home)"},
		{Name: "work", Dir: "~/.claude-work", SignedIn: true, Login: "me@acme.com (Work)"},
	}}
	w.pass()
	want := []string{"acme/widgets#1@", "acme/widgets#2@", "acme/gadgets#1@cf-linux", "acme/gadgets#2@cf-linux"}
	if !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
}

// Auto starts nothing on a worker no check has looked at for the repo's account until one has: only that check can tell
// that the account is signed in to another login there. One is enough, whatever it finds.
func TestAutoChecksAnAccountNoCheckHasLookedAt(t *testing.T) {
	for name, c := range map[string]struct {
		found workers.AccountCheck
		want  string
	}{
		"another login":   {workers.AccountCheck{Name: "work", SignedIn: true, Login: "a@x.com", Differs: "b@x.com"}, "acme/widgets#1@"},
		"the same login":  {workers.AccountCheck{Name: "work", SignedIn: true, Login: "a@x.com"}, "acme/widgets#1@sprite"},
		"still unchecked": {workers.AccountCheck{Name: "work", Unchecked: true}, "acme/widgets#1@sprite"},
	} {
		widgets := repo("acme/widgets", 1, true)
		widgets.Account = "work"
		w := newPlaceWorld(t, []config.Repo{widgets}, []config.Worker{{Alias: "sprite", SessionsAtOnce: 8}}, 0)
		asleep := workers.Readiness{Status: workers.Asleep, LastStatus: workers.Ready, Accounts: []workers.AccountCheck{{Name: "work", Unchecked: true}}}
		w.ready["sprite"] = asleep
		checks := 0
		w.s.CheckWorker = func(_ context.Context, alias string) {
			checks++
			asleep.Accounts = []workers.AccountCheck{c.found}
			w.ready[alias] = asleep
		}
		w.pass()
		if !slices.Equal(w.started, []string{c.want}) || checks != 1 {
			t.Errorf("%s: started %v after %d checks, want %s after 1", name, w.started, checks, c.want)
		}
	}
}

// Auto turned off, or paused, while a worker is checked for the account starts nothing once the check ends.
func TestAutoStartsNothingOnceTurnedOffDuringTheCheck(t *testing.T) {
	widgets := repo("acme/widgets", 1, true)
	w := newPlaceWorld(t, []config.Repo{widgets}, []config.Worker{{Alias: "sprite", SessionsAtOnce: 8}}, 0)
	w.s.CheckWorker = func(context.Context, string) {
		if _, err := w.s.SetAuto(widgets.Name, false); err != nil {
			t.Error(err)
		}
	}
	w.pass()
	if len(w.started) != 0 {
		t.Errorf("started %v, want nothing", w.started)
	}
}

// A worker whose problems are its accounts takes the jobs of the repos on any other account, whether it is
// ready, not ready for that alone, or asleep.
func TestAutoPlacesByTheRepoAccount(t *testing.T) {
	widgets, gadgets, private := repo("acme/widgets", 1, true), repo("acme/gadgets", 1, true), repo("acme/private", 1, true)
	gadgets.Account, private.Account = "work", "new"
	signIn := workers.Problem{Kind: workers.ProblemSignIn, Account: "work", Text: "claude sign-in for the work account"}
	blocks := signIn
	blocks.Blocks = true
	for name, r := range map[string]workers.Readiness{
		"ready":     {Status: workers.Ready, Problems: []workers.Problem{signIn}},
		"not ready": {Status: workers.NotReady, Missing: []string{signIn.Text}, Problems: []workers.Problem{blocks}},
		"asleep":    {Status: workers.Asleep, LastStatus: workers.NotReady, Missing: []string{signIn.Text}, Problems: []workers.Problem{blocks}},
	} {
		w := newPlaceWorld(t, []config.Repo{widgets, gadgets, private}, []config.Worker{{Alias: "mini", SessionsAtOnce: 8}}, 0)
		w.ready["mini"] = r
		w.pass()
		if want := []string{"acme/widgets#1@mini", "acme/gadgets#1@", "acme/private#1@mini"}; !slices.Equal(w.started, want) {
			t.Errorf("%s: started %v, want %v", name, w.started, want)
		}
	}
}

// A repo's sessions at once holds across every machine: jobs on a worker count toward it.
func TestARepoCapHoldsAcrossMachines(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 8}}, 0)
	for i, m := range []string{"mini", ""} {
		j := state.Job{ID: fmt.Sprint("run", i), Repo: "acme/widgets", Numbers: []int{100 + i}, Worker: m, Status: state.Working}
		if err := w.store.Put(j); err != nil {
			t.Fatal(err)
		}
	}
	w.pass()
	if len(w.started) != 1 {
		t.Errorf("started %v, want 1: 2 of 3 slots are held, one on each machine", w.started)
	}
}

// A worker's sessions at once holds across every repo: once its slots are full, the next job goes to the Mac.
func TestAWorkerCapHoldsAcrossRepos(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 2, true), repo("acme/gadgets", 2, true)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 3}}, 0)
	w.pass()
	if got := w.on(); got["mini"] != 3 || got[""] != 1 {
		t.Errorf("started %v, want 3 on mini and 1 here", w.started)
	}
	if placement.SlotsOn(w.store.Jobs(), "mini") != 3 {
		t.Errorf("mini holds %d slots, want 3", placement.SlotsOn(w.store.Jobs(), "mini"))
	}
}

// The Mac's own sessions at once, when set, caps it across every repo; with every machine full Auto starts
// nothing more and says why.
func TestThisMachineCapHoldsAcrossRepos(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, false), repo("acme/gadgets", 3, false)}, nil, 4)
	w.pass()
	if got := w.on(); got[""] != 4 {
		t.Errorf("started %v, want 4: the Mac's cap", w.started)
	}
	ms := w.s.Machines(w.cfg.RepoList()[1])
	if len(ms) != 1 || ms[0].Worker != "" || !strings.Contains(ms[0].Why, "4 sessions at once") {
		t.Errorf("machines %+v, want the Mac full", ms)
	}
	if _, ok := pick(w.cfg.RepoList()[1], ms); ok {
		t.Error("a full machine was picked")
	}
}

// Machines lists the Mac first, then the workers in the config's order, and marks Auto's pick: Start by hand's
// default. A repo off workers lists the workers with why.
func TestMachinesListsEveryMachineWithAutosPick(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true), repo("acme/gadgets", 3, false)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 1}, {Alias: "max", SessionsAtOnce: 2}}, 0)
	ms := w.s.Machines(w.cfg.RepoList()[0])
	var names []string
	for _, m := range ms {
		names = append(names, m.Worker)
		if m.Pick != (m.Worker == "max") {
			t.Errorf("%q pick %t", m.Worker, m.Pick)
		}
	}
	if !slices.Equal(names, []string{"", "mini", "max"}) {
		t.Errorf("machines %q", names)
	}
	for _, m := range w.s.Machines(w.cfg.RepoList()[1]) {
		if m.Worker != "" && !strings.Contains(m.Why, "may not run on workers (Never use workers, in its settings, is on)") {
			t.Errorf("%s: why %q for a repo off workers", m.Worker, m.Why)
		}
		if m.Pick != (m.Worker == "") {
			t.Errorf("%q pick %t for a repo off workers", m.Worker, m.Pick)
		}
	}
}

// Each machine carries placement's answer for Auto, for a start by hand and for a terminal, and whether the By hand on menu
// disables it: when no terminal opens there, or it was last seen unreachable. Which reason stops what is package
// placement's test.
func TestMachinesCarryPlacementsAnswers(t *testing.T) {
	const (
		setup = "it is being set up: press Finish in Settings › Workers once it is ready"
		full  = "its 1 session at once is in use"
		down  = "it is unreachable"
	)
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)}, []config.Worker{{Alias: "new", SessionsAtOnce: 1, SettingUp: true},
		{Alias: "full", SessionsAtOnce: 1}, {Alias: "down", SessionsAtOnce: 1}, {Alias: "half", SessionsAtOnce: 1}, {Alias: "free", SessionsAtOnce: 1}}, 1)
	w.put(state.Job{ID: "held", Repo: "acme/other", Numbers: []int{50}, Worker: "full", Status: state.Working})
	w.ready["down"] = workers.Readiness{Status: workers.Unreachable}
	w.ready["half"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"tmux"}}
	for i, want := range []Machine{
		{Kind: config.TheMac, SessionsAtOnce: 1},
		{Worker: "new", Kind: config.MyWorkers, SessionsAtOnce: 1, Why: setup, StartWhy: setup, TerminalWhy: setup, MenuDisabled: true},
		{Worker: "full", Kind: config.MyWorkers, SessionsAtOnce: 1, SlotsHeld: 1, Why: full, StartWhy: full},
		{Worker: "down", Kind: config.MyWorkers, SessionsAtOnce: 1, Why: down, StartWhy: down, MenuDisabled: true},
		{Worker: "half", Kind: config.MyWorkers, SessionsAtOnce: 1, Why: "it isn't ready: it needs tmux"},
		{Worker: "free", Kind: config.MyWorkers, SessionsAtOnce: 1, Pick: true},
	} {
		got := w.s.Machines(w.cfg.RepoList()[0])[i]
		if got.why.String() != got.Why {
			t.Errorf("%q: goes by %q and says %q", got.Worker, got.why, got.Why)
		}
		got.why = placement.Reason{}
		if got != want {
			t.Errorf("machine %d: %+v, want %+v", i, got, want)
		}
	}
}

// A worker running a capacity test takes no job, though it has the most free slots: Auto starts them on another worker.
func TestAWorkerRunningACapacityTestTakesNoJob(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 1, true)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 1}, {Alias: "max", SessionsAtOnce: 2}}, 0)
	w.s.Placement.Testing = func(alias string) bool { return alias == "max" }
	w.pass()
	if want := []string{"acme/widgets#1@mini"}; !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
}

// The Mac running a capacity test takes no job, and Auto goes on starting jobs on the workers.
func TestTheMacRunningACapacityTestTakesNoJob(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true), repo("acme/gadgets", 3, false)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 0)
	w.s.Placement.Testing = func(alias string) bool { return alias == "" }
	w.pass()
	if want := []string{"acme/widgets#1@mini"}; !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
	w.s.Placement.Testing = func(string) bool { return false }
	w.pass()
	if got := w.on(); got[""] != 5 {
		t.Errorf("once it ended: %v", w.started)
	}
}

// A test that begins on the Mac just as Auto starts a job there refuses the start: the item stays in the queue.
func TestATestBegunAsAutoStartsOnTheMac(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, false)}, nil, 0)
	testing, tries := false, 0
	w.s.Placement.Testing = func(alias string) bool { return alias == "" && testing }
	start := w.s.startItem
	w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
		if tries++; tries == 1 {
			testing = true
			return state.Job{}, jobs.RefusedBy("", "the Mac", workers.It("can't take it now"))
		}
		return start(ctx, repo, kind, numbers, worker)
	}
	w.pass()
	if tries != 1 || len(w.started) != 0 {
		t.Errorf("%d tries, started %v", tries, w.started)
	}
	testing = false
	w.pass()
	if len(w.started) != 3 || !w.s.Store.AutoOf("acme/widgets").On {
		t.Errorf("once it ended: %v", w.started)
	}
}

// A worker the Monitor last saw ready may be down or not ready by the time Auto starts a job on it: the start is
// refused, not failed, so nothing counts toward the failed-in-a-row pause, and the rest of the pass goes to
// the other machines rather than trying that worker again for every item.
func TestAWorkerThatRefusesTheStartIsSkippedForThePass(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 3}}, 3)
	start, tries := w.s.startItem, 0
	w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
		if worker == "mini" {
			tries++
			return state.Job{}, jobs.RefusedBy("mini", "worker mini", workers.It("is unreachable"))
		}
		return start(ctx, repo, kind, numbers, worker)
	}
	w.pass()
	if tries != 1 {
		t.Errorf("tried mini %d times in the pass, want once", tries)
	}
	if got := w.on(); got[""] != 3 {
		t.Errorf("started %v, want 3 on the Mac", w.started)
	}
	if !w.s.Store.AutoOf("acme/widgets").On {
		t.Error("Auto paused")
	}
}

// A machine the jobs module refuses, filled by hand since Auto picked it, isn't the item's fault: Auto tries another
// machine for the item. An item that is gone or started already is passed over for the next.
func TestAutoTellsAMachinesRefusalFromAnItems(t *testing.T) {
	for _, full := range []string{"mini", ""} { // the first pick, a worker, then the Mac once no worker is left
		ws := []config.Worker{{Alias: "mini", SessionsAtOnce: 1}, {Alias: "zeta", SessionsAtOnce: 1}}
		want := []string{"acme/widgets#2@zeta", "acme/widgets#3@"}
		if full == "" {
			ws, want = ws[:1], nil
		}
		w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 2, full != "")}, ws, 1)
		w.q.Items = w.q.Items[:3]
		start := w.s.startItem
		var tried []string
		w.s.startItem = func(ctx context.Context, repo, kind string, numbers []int, worker string) (state.Job, error) {
			tried = append(tried, fmt.Sprintf("%d@%s", numbers[0], worker))
			if numbers[0] == 1 {
				return state.Job{}, jobs.Refused{Msg: "#1 is being started already"}
			}
			if _, held := w.store.Job("by hand"); !held {
				w.put(state.Job{ID: "by hand", Repo: "acme/other", Numbers: []int{50}, Worker: full, Status: state.Working})
			}
			return start(ctx, repo, kind, numbers, worker)
		}
		w.pass()
		if !slices.Equal(w.started, want) {
			t.Errorf("%q filled: started %v, want %v", full, w.started, want)
		}
		wantTried := []string{"1@mini", "2@mini", "2@zeta"}
		if full == "" {
			wantTried = []string{"1@", "2@"}
		}
		if len(tried) < len(wantTried) || !slices.Equal(tried[:len(wantTried)], wantTried) {
			t.Errorf("%q filled: tried %v, want %v first", full, tried, wantTried)
		}
		if full == "" && len(tried) != 2 {
			t.Errorf("the Mac filled: tried %v, want it left alone for the rest of the pass", tried)
		}
	}
}

// A repo without the Code Factory GitHub App gets no job on a cloud worker: its jobs could reach GitHub there
// only through the App. They still run on self-run workers and on the Mac; with the App installed on the repo, the
// cloud worker takes them too.
func TestARepoWithoutTheGitHubAppStaysOffCloudWorkers(t *testing.T) {
	widgets, gadgets := ordered("acme/widgets", 3, mine, cloud, mac), ordered("acme/gadgets", 2, mine, cloud, mac)
	cloudy := config.Worker{Alias: "forge", SessionsAtOnce: 8, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}}
	w := newPlaceWorld(t, []config.Repo{widgets, gadgets}, []config.Worker{cloudy, {Alias: "mini", SessionsAtOnce: 1}}, 0)
	w.s.Placement.GitHubApp = func(repo string) string {
		if repo == "acme/gadgets" {
			return ""
		}
		return "the Code Factory GitHub App isn't installed on " + repo
	}
	w.pass()
	want := []string{"acme/widgets#1@mini", "acme/widgets#2@", "acme/widgets#3@", "acme/gadgets#1@forge", "acme/gadgets#2@forge"}
	if !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
}

// Without anything that answers for the App, a cloud worker takes no job: its jobs couldn't reach GitHub.
func TestACloudWorkerTakesNoJobWithNothingToAskAboutTheApp(t *testing.T) {
	cloudy := config.Worker{Alias: "forge", SessionsAtOnce: 8, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}}
	w := newPlaceWorld(t, []config.Repo{ordered("acme/widgets", 2, cloud, mac)}, []config.Worker{cloudy}, 0)
	w.pass()
	if got := w.on(); got["forge"] != 0 || got[""] != 2 {
		t.Errorf("started %v, want both on the Mac", w.started)
	}
}
