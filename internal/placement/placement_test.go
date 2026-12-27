package placement_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The reasons as the console shows them against a machine.
const (
	off   = "this repo may not run on workers (Where jobs run, in its settings, is The Mac only)"
	setup = "it is being set up: press Finish in Settings › Workers once it is ready"
	test  = "it is running a capacity test, and takes jobs again once that ends"
	full  = "its 1 session at once is in use"
	down  = "it is unreachable"
	spent = "your spend cap for cloud workers is reached"
	noApp = "the Code Factory GitHub App isn't installed on this repo"
)

// world is acme/widgets with one worker, mini, and the Mac, each with one session at once, in a real config and state
// store; its readiness, capacity test and cloud account are given as data.
type world struct {
	t       *testing.T
	repo    config.Repo
	cfg     *config.Config
	store   *state.Store
	c       *placement.Checker
	ready   map[string]workers.Readiness
	testing map[string]bool
	// lastCloud and freshCloud are why the cloud account refuses, as last read and read afresh; asked counts the reads.
	lastCloud, freshCloud string
	asked                 int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, repo: config.Repo{Name: "acme/widgets", WhereJobsRun: config.WorkersFirst}, store: store,
		cfg:     &config.Config{Workers: []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, MachineSessions: 1},
		ready:   map[string]workers.Readiness{"mini": {Status: workers.Ready}},
		testing: map[string]bool{}}
	w.c = &placement.Checker{Cfg: w.cfg, Store: store,
		Readiness: func(alias string) (workers.Readiness, bool) { r, ok := w.ready[alias]; return r, ok },
		Testing:   func(alias string) bool { return w.testing[alias] },
		CloudWhy: func(_ context.Context, fresh bool) string {
			if fresh {
				w.asked++
				return w.freshCloud
			}
			return w.lastCloud
		},
		GitHubApp: func(string) string { return "" }}
	return w
}

func (w *world) fill(alias string) {
	w.t.Helper()
	if err := w.store.Put(state.Job{ID: "on" + alias, Repo: "acme/other", Numbers: []int{50}, Worker: alias, Status: state.Working}); err != nil {
		w.t.Fatal(err)
	}
}

func offWorkers(w *world)  { w.repo.WhereJobsRun = config.MacOnly }
func settingUp(w *world)   { w.cfg.Workers[0].SettingUp = true }
func tested(w *world)      { w.testing["mini"] = true }
func filled(w *world)      { w.fill("mini") }
func unreachable(w *world) { w.ready["mini"] = workers.Readiness{Status: workers.Unreachable} }
func notReady(w *world) {
	w.ready["mini"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"gh sign-in"}}
}
func cloud(w *world)      { w.cfg.Workers[0].Cloud = &config.CloudWorker{} }
func capReached(w *world) { cloud(w); w.lastCloud, w.freshCloud = spent, spent }
func appMissing(w *world) { cloud(w); w.c.GitHubApp = func(string) string { return noApp } }

// Each reason against each kind of work started by hand: what the console shows from the last answers, and what refuses
// the work as it starts. An empty string is a yes.
func TestWhatStopsWorkByHand(t *testing.T) {
	all := func(sets ...func(*world)) func(*world) {
		return func(w *world) {
			for _, set := range sets {
				set(w)
			}
		}
	}
	for _, c := range []struct {
		name   string
		worker string // the machine asked about
		set    func(*world)
		// For a job started by hand, and for a blank terminal: shown, then refused.
		jobShown, jobRefused   string
		termShown, termRefused string
	}{
		{name: "a free worker", worker: "mini"},
		{name: "the free Mac"},
		{name: "a repo off workers", worker: "mini", set: offWorkers, jobShown: off, jobRefused: off, termShown: off, termRefused: off},
		{name: "a repo off workers, on the Mac", set: offWorkers},
		{name: "being set up", worker: "mini", set: settingUp, jobShown: setup, jobRefused: setup, termShown: setup, termRefused: setup},
		{name: "a capacity test on a worker", worker: "mini", set: tested, jobShown: test, jobRefused: test, termShown: test, termRefused: test},
		{name: "a capacity test on the Mac", set: func(w *world) { w.testing[""] = true }, jobShown: test, jobRefused: test, termShown: test, termRefused: test},
		{name: "a full worker", worker: "mini", set: filled, jobShown: full, jobRefused: full},
		{name: "a full Mac", set: func(w *world) { w.fill("") }, jobShown: full, jobRefused: full},
		{name: "several sessions at once, all held", worker: "mini", set: func(w *world) {
			w.cfg.Workers[0].SessionsAtOnce = 2
			w.fill("mini")
			if err := w.store.Put(state.Job{ID: "2", Repo: "acme/widgets", Numbers: []int{51}, Worker: "mini", Status: state.Working}); err != nil {
				w.t.Fatal(err)
			}
		}, jobShown: "its 2 sessions at once are in use", jobRefused: "its 2 sessions at once are in use"},
		{name: "a Mac with no cap", set: func(w *world) { w.cfg.MachineSessions = 0; w.fill("") }},
		{name: "last seen unreachable", worker: "mini", set: unreachable, jobShown: down},
		{name: "asleep, last seen unreachable", worker: "mini", set: func(w *world) {
			w.ready["mini"] = workers.Readiness{Status: workers.Asleep, LastStatus: workers.Unreachable}
		}},
		{name: "not ready", worker: "mini", set: notReady},
		{name: "not checked yet", worker: "mini", set: func(w *world) { delete(w.ready, "mini") }},
		{name: "a tool missing", worker: "mini", set: func(w *world) {
			w.repo.WorkerTools = []string{"go"}
			w.ready["mini"] = workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false}}
		}},
		{name: "another login", worker: "mini", set: func(w *world) {
			w.ready["mini"] = workers.Readiness{Status: workers.Ready, Accounts: []workers.AccountCheck{{SignedIn: true, Login: "a@x.com", Differs: "b@x.com"}}}
		}},
		{name: "the Mac, for a repo on workers only", set: func(w *world) { w.repo.WhereJobsRun = config.WorkersOnly }},
		{name: "the cloud refuses", worker: "mini", set: capReached, jobRefused: spent},
		{name: "the cloud refused, but doesn't now", worker: "mini", set: func(w *world) { cloud(w); w.lastCloud = spent }},
		{name: "the cloud refuses since", worker: "mini", set: func(w *world) { cloud(w); w.freshCloud = spent }, jobRefused: spent},
		{name: "the cloud's word on a self-run worker", worker: "mini", set: func(w *world) { w.lastCloud, w.freshCloud = spent, spent }},
		{name: "no GitHub App", worker: "mini", set: appMissing, jobRefused: noApp},
		{name: "nothing to ask about the App", worker: "mini", set: func(w *world) { cloud(w); w.c.GitHubApp = nil },
			jobRefused: "whether the Code Factory GitHub App is installed on this repo isn't known here"},

		// Two at once: the first in the table's order, and one that doesn't stop the work never hides one that does.
		{name: "off workers and being set up", worker: "mini", set: all(settingUp, offWorkers), jobShown: off, jobRefused: off, termShown: off, termRefused: off},
		{name: "being set up and unreachable", worker: "mini", set: all(unreachable, settingUp), jobShown: setup, jobRefused: setup, termShown: setup, termRefused: setup},
		{name: "unreachable and full", worker: "mini", set: all(unreachable, filled), jobShown: down, jobRefused: full},
		{name: "not ready and full", worker: "mini", set: all(notReady, filled), jobShown: full, jobRefused: full},
		{name: "the cloud refuses and full", worker: "mini", set: all(capReached, filled), jobShown: full, jobRefused: full},
		{name: "the cloud refuses and no App", worker: "mini", set: all(appMissing, capReached), jobRefused: spent},
		{name: "unreachable and the cloud refuses", worker: "mini", set: all(unreachable, capReached), jobShown: down, jobRefused: spent},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			if c.set != nil {
				c.set(w)
			}
			for _, k := range []struct {
				name           string
				work           placement.Work
				shown, refused string
			}{
				{"a job by hand", placement.ByHand, c.jobShown, c.jobRefused},
				{"a terminal", placement.Terminal, c.termShown, c.termRefused},
			} {
				if got := w.c.Shown(w.repo, c.worker, k.work).String(); got != k.shown {
					t.Errorf("%s, shown: %q, want %q", k.name, got, k.shown)
				}
				if got := w.c.Refuses(context.Background(), w.repo, c.worker, k.work).String(); got != k.refused {
					t.Errorf("%s, refused: %q, want %q", k.name, got, k.refused)
				}
			}
		})
	}
}

// Only a start on a cloud worker asks Code Factory Cloud afresh, once.
func TestOnlyAStartOnACloudWorkerAsksTheCloudAfresh(t *testing.T) {
	for _, c := range []struct {
		name  string
		set   func(*world)
		ask   func(*world) placement.Reason
		asked int
	}{
		{"a start on a cloud worker", cloud, func(w *world) placement.Reason {
			return w.c.Refuses(context.Background(), w.repo, "mini", placement.ByHand)
		}, 1},
		{"a start on a self-run worker", nil, func(w *world) placement.Reason {
			return w.c.Refuses(context.Background(), w.repo, "mini", placement.ByHand)
		}, 0},
		{"a start on the Mac", cloud, func(w *world) placement.Reason {
			return w.c.Refuses(context.Background(), w.repo, "", placement.ByHand)
		}, 0},
		{"a terminal on a cloud worker", cloud, func(w *world) placement.Reason {
			return w.c.Refuses(context.Background(), w.repo, "mini", placement.Terminal)
		}, 0},
		{"what the console shows of a start", cloud, func(w *world) placement.Reason { return w.c.Shown(w.repo, "mini", placement.ByHand) }, 0},
		{"what the console shows of a terminal", cloud, func(w *world) placement.Reason { return w.c.Shown(w.repo, "mini", placement.Terminal) }, 0},
		{"what Auto is told of the account", cloud, func(w *world) placement.Reason { return w.c.LastCloud(w.repo, "mini") }, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			if c.set != nil {
				c.set(w)
			}
			if why := c.ask(w); why.Kind != placement.None {
				t.Errorf("stopped: %q", why)
			}
			if w.asked != c.asked {
				t.Errorf("asked afresh %d times, want %d", w.asked, c.asked)
			}
		})
	}
}

// The sentence a refused start or terminal answers with, naming the machine.
func TestRefusalSentences(t *testing.T) {
	for _, c := range []struct {
		name, worker string
		set          func(*world)
		work         placement.Work
		want         string
	}{
		{"a job on a full worker", "mini", filled, placement.ByHand, "mini can't take acme/widgets's job now: " + full},
		{"a job on the full Mac", "", func(w *world) { w.fill("") }, placement.ByHand, "the Mac can't take acme/widgets's job now: " + full},
		{"a job on a worker being set up", "mini", settingUp, placement.ByHand, "mini can't take acme/widgets's job now: " + setup},
		{"a job of a repo off workers", "mini", offWorkers, placement.ByHand, "mini can't take acme/widgets's job now: " + off},
		{"a job past the spend cap", "mini", capReached, placement.ByHand, "mini can't take acme/widgets's job now: " + spent},
		{"a terminal of a repo off workers", "mini", offWorkers, placement.Terminal,
			"acme/widgets may not run on workers (Where jobs run, in its settings, is The Mac only): no terminal opened on mini"},
		{"a terminal on a worker being set up", "mini", settingUp, placement.Terminal,
			"worker mini is being set up: press Finish in Settings › Workers once it is ready"},
		{"a terminal on a worker under test", "mini", tested, placement.Terminal, "worker mini can't take it now: " + test + ": no terminal opened"},
		{"a terminal on the Mac under test", "", func(w *world) { w.testing[""] = true }, placement.Terminal,
			"the Mac can't take it now: " + test + ": no terminal opened"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.set(w)
			if got := w.c.Refuses(context.Background(), w.repo, c.worker, c.work).Refusal(c.work, w.repo.Name, c.worker); got != c.want {
				t.Errorf("says %q, want %q", got, c.want)
			}
		})
	}
}
