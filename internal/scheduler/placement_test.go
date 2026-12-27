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
	where := config.MacOnly
	if onWorkers {
		where = config.WorkersFirst
	}
	return config.Repo{Name: name, SessionsAtOnce: n, WhereJobsRun: where, Labels: config.Labels{InProgress: "in-progress"}}
}

// A repo that may not run on workers runs every job on the Mac, however much room the workers have.
func TestARepoOffWorkersNeverGoesToAWorker(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, false)}, []config.Worker{{Alias: "mini", SessionsAtOnce: 4}}, 0)
	w.pass()
	if got := w.on(); got[""] != 3 || got["mini"] != 0 {
		t.Errorf("started %v, want all 3 on the Mac", w.started)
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
	ms := w.s.Machines(w.cfg.RepoList()[0])
	why := map[string]string{}
	for _, m := range ms {
		why[m.Worker] = m.Why
	}
	for alias, want := range map[string]string{"down": "unreachable", "half": "gh sign-in", "new": "readiness check"} {
		if !strings.Contains(why[alias], want) {
			t.Errorf("%s: why %q, want it to mention %q", alias, why[alias], want)
		}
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
	for _, m := range w.s.Machines(widgets) {
		if m.Worker == "cf-linux" && !strings.Contains(m.Why, "another login") {
			t.Errorf("cf-linux for acme/widgets: why %q, want it to say the account is signed in to another login", m.Why)
		}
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

// A worker whose problems are its accounts takes the jobs of the repos on any other, whether it is ready, not ready for
// having no usable account, or asleep; the repo an account holds back is told which account.
func TestAutoPlacesByTheRepoAccount(t *testing.T) {
	widgets, gadgets, private := repo("acme/widgets", 1, true), repo("acme/gadgets", 1, true), repo("acme/private", 1, true)
	gadgets.Account, private.Account = "work", "new"
	w := newPlaceWorld(t, []config.Repo{widgets, gadgets, private}, []config.Worker{{Alias: "mini", SessionsAtOnce: 8}}, 0)
	signIn := workers.Problem{Kind: workers.ProblemSignIn, Account: "work", Text: "claude sign-in for the work account"}
	blocks := signIn
	blocks.Blocks = true
	for name, r := range map[string]workers.Readiness{
		"ready":     {Status: workers.Ready, Problems: []workers.Problem{signIn}},
		"not ready": {Status: workers.NotReady, Missing: []string{signIn.Text}, Problems: []workers.Problem{blocks}},
		"asleep":    {Status: workers.Asleep, LastStatus: workers.NotReady, Missing: []string{signIn.Text}, Problems: []workers.Problem{blocks}},
	} {
		w.ready["mini"] = r
		for _, repo := range w.cfg.RepoList() {
			why := w.s.Machines(repo)[1].Why
			if held := repo.Account == "work"; held != strings.Contains(why, "the work account") || !held && why != "" {
				t.Errorf("%s: %s's why %q", name, repo.Name, why)
			}
		}
	}
	w.pass()
	if want := []string{"acme/widgets#1@mini", "acme/gadgets#1@", "acme/private#1@mini"}; !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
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
	if _, ok := pick(ms); ok {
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
		if m.Worker != "" && !strings.Contains(m.Why, "may not run on workers (Where jobs run, in its settings, is The Mac only)") {
			t.Errorf("%s: why %q for a repo off workers", m.Worker, m.Why)
		}
		if m.Pick != (m.Worker == "") {
			t.Errorf("%q pick %t for a repo off workers", m.Worker, m.Pick)
		}
	}
}

// Each machine says why Start can't start a job there and why no terminal opens there, apart from why Auto passes it
// over, and whether the Machine menu disables it. It answers from what is known: the cloud account isn't asked afresh.
func TestMachinesSayWhyNoStartAndNoTerminal(t *testing.T) {
	const (
		off   = "this repo may not run on workers (Where jobs run, in its settings, is The Mac only)"
		setup = "it is being set up: press Finish in Settings › Workers once it is ready"
		test  = "it is running a capacity test, and takes jobs again once that ends"
		full  = "its 1 session at once is in use"
		down  = "it is unreachable"
	)
	fill := func(w *placeWorld, alias string) {
		if err := w.store.Put(state.Job{ID: "held" + alias, Repo: "acme/other", Numbers: []int{50}, Worker: alias, Status: state.Working}); err != nil {
			w.t.Fatal(err)
		}
	}
	unreachable := func(w *placeWorld) { w.ready["mini"] = workers.Readiness{Status: workers.Unreachable} }
	notReady := func(w *placeWorld) {
		w.ready["mini"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"gh sign-in"}}
	}
	settingUp := func(w *placeWorld) { w.cfg.Workers[0].SettingUp = true }
	cloud := func(w *placeWorld) {
		w.cfg.Workers[0].Cloud = &config.CloudWorker{}
		w.s.Placement.GitHubApp = func(string) string { return "" }
	}
	for _, c := range []struct {
		name            string
		where           string // Where jobs run; "" is workers first
		on              string // the machine asked about
		set             func(w *placeWorld)
		auto            string // what Auto's reason contains
		start, terminal string
		disabled        bool
	}{
		{name: "a free worker", on: "mini"},
		{name: "a repo off workers", where: config.MacOnly, on: "mini", auto: off, start: off, terminal: off, disabled: true},
		{name: "off workers comes first", where: config.MacOnly, on: "mini", set: settingUp, auto: off, start: off, terminal: off, disabled: true},
		{name: "being set up", on: "mini", set: settingUp, auto: setup, start: setup, terminal: setup, disabled: true},
		{name: "being set up and unreachable", on: "mini", set: func(w *placeWorld) { settingUp(w); unreachable(w) }, auto: setup, start: setup, terminal: setup, disabled: true},
		{name: "a capacity test on a worker", on: "mini", set: func(w *placeWorld) { w.s.Placement.Testing = func(a string) bool { return a == "mini" } }, auto: test, start: test, terminal: test, disabled: true},
		{name: "a capacity test on the Mac", set: func(w *placeWorld) { w.s.Placement.Testing = func(a string) bool { return a == "" } }, auto: test, start: test, terminal: test, disabled: true},
		{name: "a full worker", on: "mini", set: func(w *placeWorld) { fill(w, "mini") }, auto: full, start: full},
		{name: "a full Mac", set: func(w *placeWorld) { fill(w, "") }, auto: full, start: full},
		{name: "unreachable", on: "mini", set: unreachable, auto: down, start: down, disabled: true},
		{name: "unreachable and full", on: "mini", set: func(w *placeWorld) { unreachable(w); fill(w, "mini") }, auto: down, start: down, disabled: true},
		{name: "not ready", on: "mini", set: notReady, auto: "gh sign-in"},
		{name: "not ready doesn't hide full slots", on: "mini", set: func(w *placeWorld) { notReady(w); fill(w, "mini") }, auto: "gh sign-in", start: full},
		{name: "not checked yet", on: "mini", set: func(w *placeWorld) { delete(w.ready, "mini") }, auto: notCheckedYet},
		{name: "a memory pause on a worker", on: "mini", set: func(w *placeWorld) { w.s.mem = map[string]bool{"mini": true} }, auto: memoryWhy},
		{name: "a memory pause on the Mac", set: func(w *placeWorld) { w.s.mem = map[string]bool{"": true} }, auto: memoryWhy},
		{name: "the Mac, for a repo on workers only", where: config.WorkersOnly, auto: offTheMac},
		{name: "the cloud refuses", on: "mini", set: func(w *placeWorld) {
			cloud(w)
			w.s.Placement.CloudWhy = func(_ context.Context, fresh bool) string {
				if fresh {
					w.t.Error("the cloud account was asked afresh")
				}
				return "the spend cap is reached"
			}
		}, auto: "the spend cap is reached"},
		{name: "no GitHub App", on: "mini", set: func(w *placeWorld) {
			cloud(w)
			w.s.Placement.GitHubApp = func(string) string { return "the App isn't installed" }
		}, auto: "the App isn't installed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := repo("acme/widgets", 3, true)
			if c.where != "" {
				r.WhereJobsRun = c.where
			}
			w := newPlaceWorld(t, []config.Repo{r}, []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 1)
			if c.set != nil {
				c.set(w)
			}
			ms := w.s.Machines(w.cfg.RepoList()[0])
			m := ms[slices.IndexFunc(ms, func(m Machine) bool { return m.Worker == c.on })]
			if (m.Why == "") != (c.auto == "") || !strings.Contains(m.Why, c.auto) {
				t.Errorf("Auto: %q, want %q", m.Why, c.auto)
			}
			if m.StartWhy != c.start {
				t.Errorf("a start by hand: %q, want %q", m.StartWhy, c.start)
			}
			if m.TerminalWhy != c.terminal {
				t.Errorf("a terminal: %q, want %q", m.TerminalWhy, c.terminal)
			}
			if m.MenuDisabled != c.disabled {
				t.Errorf("disabled in the menu: %t, want %t", m.MenuDisabled, c.disabled)
			}
		})
	}
}

// A worker running a capacity test takes no job, by Auto or by hand, and says why.
func TestAWorkerRunningACapacityTestTakesNoJob(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 1}, {Alias: "max", SessionsAtOnce: 2}}, 0)
	w.s.Placement.Testing = func(alias string) bool { return alias == "max" }
	widgets := w.cfg.RepoList()[0]
	for _, m := range w.s.Machines(widgets) {
		if tested := strings.Contains(m.Why, "running a capacity test"); tested != (m.Worker == "max") || m.Pick != (m.Worker == "mini") {
			t.Errorf("%q: why %q, pick %t", m.Worker, m.Why, m.Pick)
		}
	}
	if why := w.startWhy(widgets, "max"); !strings.Contains(why, "running a capacity test") {
		t.Errorf("by hand: %q", why)
	}
	if why := w.startWhy(widgets, "mini"); why != "" {
		t.Errorf("by hand on the other: %q", why)
	}
}

// The Mac running a capacity test takes no job, by Auto or by hand, whatever else would stop one there, and Auto goes on
// starting jobs on the workers.
func TestTheMacRunningACapacityTestTakesNoJob(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 3, true), repo("acme/gadgets", 3, false)},
		[]config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, 0)
	w.s.Placement.Testing = func(alias string) bool { return alias == "" }
	for _, r := range w.cfg.RepoList() {
		for _, m := range w.s.Machines(r) {
			if tested := strings.Contains(m.Why, "running a capacity test"); tested != (m.Worker == "") {
				t.Errorf("%s, %q: why %q", r.Name, m.Worker, m.Why)
			}
		}
		if why := w.startWhy(r, ""); !strings.Contains(why, "it is running a capacity test") {
			t.Errorf("%s by hand on the Mac: %q", r.Name, why)
		}
	}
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
			return state.Job{}, jobs.WorkerNotReady{Msg: "the Mac can't take it now"}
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
			return state.Job{}, jobs.WorkerNotReady{Worker: "mini", Msg: "worker mini is unreachable"}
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
	widgets, gadgets := repo("acme/widgets", 3, true), repo("acme/gadgets", 2, true)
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
	for _, m := range w.s.Machines(widgets) {
		if m.Worker == "forge" && !strings.Contains(m.Why, "GitHub App") {
			t.Errorf("forge for acme/widgets: why %q, want it to name the GitHub App", m.Why)
		}
	}
}

// Without anything that answers for the App, a cloud worker takes no job: its jobs couldn't reach GitHub.
func TestACloudWorkerTakesNoJobWithNothingToAskAboutTheApp(t *testing.T) {
	cloudy := config.Worker{Alias: "forge", SessionsAtOnce: 8, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}}
	w := newPlaceWorld(t, []config.Repo{repo("acme/widgets", 2, true)}, []config.Worker{cloudy}, 0)
	w.pass()
	if got := w.on(); got["forge"] != 0 || got[""] != 2 {
		t.Errorf("started %v, want both on the Mac", w.started)
	}
}
