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
	off   = "this repo may not run on workers (Never use workers, in its settings, is on)"
	setup = "it is being set up: press Finish in Settings › Workers once it is ready"
	test  = "it is running a capacity test, and takes jobs again once that ends"
	full  = "its 1 session at once is in use"
	down  = "it is unreachable"
	spent = "your spend cap for cloud workers is reached"
	noApp = "the Code Factory GitHub App isn't installed on this repo"

	unchecked = "its readiness check hasn't finished yet"
	lacksGH   = "it isn't ready: it needs gh sign-in"
	pressure  = "its memory pressure is critical"
	slow      = "it is slow"
	macOff    = "Auto doesn't start this repo's jobs on the Mac"
	mineOff   = "Auto doesn't start this repo's jobs on My workers"
	cloudOff  = "Auto doesn't start this repo's jobs on Cloud workers"
	lacksGo   = "it lacks go, which this repo needs (its \"Commands its jobs need on a worker\" setting): the Tools step of its setup " +
		"checklist, in Settings › Workers, installs it or says what you have to install"
	signedOut = "it needs a claude sign-in for the default account, which this repo uses: use Sign in beside it in Settings › Workers"
	elsewhere = "the default account is signed in to another login there than on the Mac, so its jobs would spend that login's usage: " +
		"use Sign in beside it in Settings › Workers"
)

// world is acme/widgets with one worker, mini, and the Mac, each with one session at once, in a real config and state
// store; its readiness, capacity test, memory pause and cloud account are given as data.
type world struct {
	t       *testing.T
	repo    config.Repo
	cfg     *config.Config
	store   *state.Store
	c       *placement.Checker
	ready   map[string]workers.Readiness
	testing map[string]bool
	paused  map[string]bool // memory-paused
	slow    bool            // the Mac is slow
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
	w := &world{t: t, repo: config.Repo{Name: "acme/widgets", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}, store: store,
		cfg:     &config.Config{Workers: []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}, MachineSessions: 1},
		ready:   map[string]workers.Readiness{"mini": {Status: workers.Ready}},
		testing: map[string]bool{}, paused: map[string]bool{}}
	w.c = &placement.Checker{Cfg: w.cfg, Store: store,
		Readiness: func(alias string) (workers.Readiness, bool) { r, ok := w.ready[alias]; return r, ok },
		Testing:   func(alias string) bool { return w.testing[alias] },

		MemoryPaused: func(alias string) bool { return w.paused[alias] },
		MacSlow:      func() bool { return w.slow },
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

func offWorkers(w *world) {
	w.repo.AutoRunsOn, w.repo.NeverUseWorkers = []config.MachineKind{config.TheMac}, true
}
func macOnly(w *world)     { w.repo.AutoRunsOn = []config.MachineKind{config.TheMac} }
func settingUp(w *world)   { w.cfg.Workers[0].SettingUp = true }
func tested(w *world)      { w.testing["mini"] = true }
func filled(w *world)      { w.fill("mini") }
func unreachable(w *world) { w.ready["mini"] = workers.Readiness{Status: workers.Unreachable} }
func notReady(w *world) {
	w.ready["mini"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"gh sign-in"}}
}
func notChecked(w *world) { delete(w.ready, "mini") }
func toolMissing(w *world) {
	w.repo.WorkerTools = []string{"go"}
	w.ready["mini"] = workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false}}
}
func otherLogin(w *world) {
	r := w.ready["mini"]
	r.Accounts = []workers.AccountCheck{{SignedIn: true, Login: "a@x.com", Differs: "b@x.com"}}
	w.ready["mini"] = r
}
func memoryPaused(w *world) { w.paused["mini"] = true }
func cloud(w *world) {
	w.cfg.Workers[0].Cloud = &config.CloudWorker{}
	w.repo.AutoRunsOn = []config.MachineKind{config.MyWorkers, config.CloudWorkers, config.TheMac}
}
func noCloud(w *world) {
	cloud(w)
	w.repo.AutoRunsOn = []config.MachineKind{config.MyWorkers, config.TheMac}
}
func capReached(w *world) { cloud(w); w.lastCloud, w.freshCloud = spent, spent }
func appMissing(w *world) { cloud(w); w.c.GitHubApp = func(string) string { return noApp } }

func macTested(w *world)   { w.testing[""] = true }
func macFull(w *world)     { w.fill("") }
func macPaused(w *world)   { w.paused[""] = true }
func macSlow(w *world)     { w.slow = true }
func workersOnly(w *world) { w.repo.AutoRunsOn = []config.MachineKind{config.MyWorkers} }

// signIn is the default account signed out on a worker: blocks says that no account is usable there.
func signIn(blocks bool) workers.Problem {
	return workers.Problem{Kind: workers.ProblemSignIn, Text: "claude sign-in", Blocks: blocks}
}

// Each reason against each kind of work: what the console shows from the last answers, which is what Auto goes by, and
// what refuses the work as it starts. An empty string is a yes.
func TestWhatStopsWork(t *testing.T) {
	all := func(sets ...func(*world)) func(*world) {
		return func(w *world) {
			for _, set := range sets {
				set(w)
			}
		}
	}
	found := func(r workers.Readiness) func(*world) { return func(w *world) { w.ready["mini"] = r } }
	for _, c := range []struct {
		name   string
		worker string // the machine asked about
		set    func(*world)
		auto   string // why Auto starts no job there
		// For a job started by hand, and for a blank terminal: shown, then refused.
		jobShown, jobRefused   string
		termShown, termRefused string
	}{
		{name: "a free worker", worker: "mini"},
		{name: "the free Mac"},
		{name: "a repo off workers", worker: "mini", set: offWorkers, auto: off, jobShown: off, jobRefused: off, termShown: off, termRefused: off},
		{name: "a repo off workers, on the Mac", set: offWorkers},
		{name: "Auto on the Mac only", worker: "mini", set: macOnly, auto: mineOff},
		{name: "Auto on the Mac only, on the Mac", set: macOnly},
		{name: "being set up", worker: "mini", set: settingUp, auto: setup, jobShown: setup, jobRefused: setup, termShown: setup, termRefused: setup},
		{name: "a capacity test on a worker", worker: "mini", set: tested, auto: test, jobShown: test, jobRefused: test, termShown: test, termRefused: test},
		{name: "a capacity test on the Mac", set: macTested, auto: test, jobShown: test, jobRefused: test, termShown: test, termRefused: test},
		{name: "a capacity test on another machine", worker: "mini", set: macTested},
		{name: "a full worker", worker: "mini", set: filled, auto: full, jobShown: full, jobRefused: full},
		{name: "a full Mac", set: macFull, auto: full, jobShown: full, jobRefused: full},
		{name: "several sessions at once, all held", worker: "mini", set: func(w *world) {
			w.cfg.Workers[0].SessionsAtOnce = 2
			w.fill("mini")
			if err := w.store.Put(state.Job{ID: "2", Repo: "acme/widgets", Numbers: []int{51}, Worker: "mini", Status: state.Working}); err != nil {
				w.t.Fatal(err)
			}
		}, auto: "its 2 sessions at once are in use", jobShown: "its 2 sessions at once are in use", jobRefused: "its 2 sessions at once are in use"},
		{name: "a Mac with no cap", set: func(w *world) { w.cfg.MachineSessions = 0; w.fill("") }},
		{name: "last seen unreachable", worker: "mini", set: unreachable, auto: down, jobShown: down},
		{name: "not ready", worker: "mini", set: notReady, auto: lacksGH},
		{name: "not checked yet", worker: "mini", set: notChecked, auto: unchecked},
		{name: "no readiness checks here", worker: "mini", set: func(w *world) { w.c.Readiness = nil }, auto: unchecked},
		{name: "asleep, last seen ready", worker: "mini", set: found(workers.Readiness{Status: workers.Asleep, LastStatus: workers.Ready})},
		{name: "asleep, never checked", worker: "mini", set: found(workers.Readiness{Status: workers.Asleep})},
		{name: "asleep, last seen unreachable", worker: "mini", set: found(workers.Readiness{Status: workers.Asleep, LastStatus: workers.Unreachable})},
		{name: "asleep, last seen not ready", worker: "mini",
			set:  found(workers.Readiness{Status: workers.Asleep, LastStatus: workers.NotReady, Missing: []string{"tmux", "gh sign-in"}}),
			auto: "it isn't ready: it needs tmux, gh sign-in (it is asleep: press Check again in Settings › Workers once that is fixed)"},
		{name: "a tool missing", worker: "mini", set: toolMissing, auto: lacksGo},
		{name: "only the tools it lacks", worker: "mini", set: func(w *world) {
			w.repo.WorkerTools = []string{"go", "make"}
			w.ready["mini"] = workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false, "make": true}}
		}, auto: lacksGo},
		{name: "a tool this repo doesn't need", worker: "mini", set: found(workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false}})},
		{name: "its account signed out", worker: "mini", set: found(workers.Readiness{Status: workers.Ready, Problems: []workers.Problem{signIn(false)}}), auto: signedOut},
		{name: "its account signed out, with no other usable", worker: "mini",
			set:  found(workers.Readiness{Status: workers.NotReady, Missing: []string{"claude sign-in"}, Problems: []workers.Problem{signIn(true)}}),
			auto: signedOut},
		{name: "its account signed out, asleep", worker: "mini", set: found(workers.Readiness{Status: workers.Asleep, LastStatus: workers.NotReady,
			Missing: []string{"claude sign-in"}, Problems: []workers.Problem{signIn(true)}}), auto: signedOut},
		{name: "another repo's account signed out", worker: "mini", set: func(w *world) {
			w.repo.Account = "work"
			w.ready["mini"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"claude sign-in"}, Problems: []workers.Problem{signIn(true)}}
		}},
		{name: "its account not set up", worker: "mini",
			set: found(workers.Readiness{Status: workers.Ready, Problems: []workers.Problem{{Kind: workers.ProblemFirstRun}}}),
			auto: "claude's first-run setup isn't finished for the default account, which this repo uses: finish it there, then press Check again in " +
				"Settings › Workers"},
		{name: "a repo its GitHub sign-in can't push to", worker: "mini",
			set:  found(workers.Readiness{Status: workers.Ready, Problems: []workers.Problem{{Kind: workers.ProblemGitHubPush, Repos: []string{"acme/widgets"}}}}),
			auto: "its GitHub sign-in can't push to this repo: use Sign in beside it in Settings › Workers, as a login or with a token that can"},
		{name: "another login", worker: "mini", set: otherLogin, auto: elsewhere},
		{name: "another login for a named account", worker: "mini", set: func(w *world) {
			w.repo.Account = "work"
			w.ready["mini"] = workers.Readiness{Status: workers.Ready, Accounts: []workers.AccountCheck{{Name: "work", SignedIn: true, Login: "a@x.com", Differs: "b@x.com"}}}
		}, auto: "the work account is signed in to another login there than on the Mac, so its jobs would spend that login's usage: " +
			"use Sign in beside it in Settings › Workers"},
		{name: "another login for another repo's account", worker: "mini", set: func(w *world) { otherLogin(w); w.repo.Account = "work" }},
		{name: "a memory pause on a worker", worker: "mini", set: memoryPaused, auto: pressure},
		{name: "a memory pause on the Mac", set: macPaused, auto: pressure},
		{name: "a memory pause on another machine", worker: "mini", set: macPaused},
		{name: "a slow Mac", set: macSlow, auto: slow},
		{name: "a slow Mac, for a repo off workers", set: func(w *world) { offWorkers(w); macSlow(w) }, auto: slow},
		{name: "a worker, while the Mac is slow", worker: "mini", set: macSlow},
		{name: "the Mac, for a repo on workers only", set: workersOnly, auto: macOff},
		{name: "a worker, for a repo on workers only", worker: "mini", set: workersOnly},
		{name: "a cloud worker, for a repo with those off", worker: "mini", set: noCloud, auto: cloudOff},
		{name: "a cloud worker, for a repo with only those on", worker: "mini", set: func(w *world) { cloud(w); w.repo.AutoRunsOn = []config.MachineKind{config.CloudWorkers} }},
		{name: "the cloud refuses", worker: "mini", set: capReached, auto: spent, jobRefused: spent},
		{name: "the cloud refused, but doesn't now", worker: "mini", set: func(w *world) { cloud(w); w.lastCloud = spent }, auto: spent},
		{name: "the cloud refuses since", worker: "mini", set: func(w *world) { cloud(w); w.freshCloud = spent }, jobRefused: spent},
		{name: "the cloud's word on a self-run worker", worker: "mini", set: func(w *world) { w.lastCloud, w.freshCloud = spent, spent }},
		{name: "no GitHub App", worker: "mini", set: appMissing, auto: noApp, jobRefused: noApp},
		{name: "nothing to ask about the App", worker: "mini", set: func(w *world) { cloud(w); w.c.GitHubApp = nil },
			auto:       "whether the Code Factory GitHub App is installed on this repo isn't known here",
			jobRefused: "whether the Code Factory GitHub App is installed on this repo isn't known here"},

		// Several at once: the first in the table's order, and one that doesn't stop the work never hides one that does. For
		// Auto on a worker, each is given before the next one down.
		{name: "off workers and being set up", worker: "mini", set: all(settingUp, offWorkers), auto: off, jobShown: off, jobRefused: off, termShown: off, termRefused: off},
		{name: "being set up and a capacity test", worker: "mini", set: all(tested, settingUp), auto: setup, jobShown: setup, jobRefused: setup, termShown: setup, termRefused: setup},
		{name: "being set up and unreachable", worker: "mini", set: all(unreachable, settingUp), auto: setup, jobShown: setup, jobRefused: setup, termShown: setup, termRefused: setup},
		{name: "a capacity test and not checked yet", worker: "mini", set: all(notChecked, tested), auto: test, jobShown: test, jobRefused: test, termShown: test, termRefused: test},
		{name: "not checked yet and the cloud refuses", worker: "mini", set: all(notChecked, capReached), auto: unchecked, jobRefused: spent},
		{name: "unreachable and the cloud refuses", worker: "mini", set: all(unreachable, capReached), auto: down, jobShown: down, jobRefused: spent},
		{name: "not ready and the cloud refuses", worker: "mini", set: all(notReady, capReached), auto: lacksGH, jobRefused: spent},
		{name: "the cloud refuses and no App", worker: "mini", set: all(appMissing, capReached), auto: spent, jobRefused: spent},
		{name: "no App and a tool missing", worker: "mini", set: all(toolMissing, appMissing), auto: noApp, jobRefused: noApp},
		{name: "a tool missing and another login", worker: "mini", set: all(toolMissing, otherLogin), auto: lacksGo},
		{name: "another login and a memory pause", worker: "mini", set: all(memoryPaused, otherLogin), auto: elsewhere},
		{name: "a memory pause and full", worker: "mini", set: all(filled, memoryPaused), auto: pressure, jobShown: full, jobRefused: full},
		{name: "unreachable and full", worker: "mini", set: all(unreachable, filled), auto: down, jobShown: down, jobRefused: full},
		{name: "not ready and full", worker: "mini", set: all(notReady, filled), auto: lacksGH, jobShown: full, jobRefused: full},
		{name: "the cloud refuses and full", worker: "mini", set: all(capReached, filled), auto: spent, jobShown: full, jobRefused: full},
		// Where Auto runs comes last on a worker: whatever else is wrong there is worth more to a start by hand.
		{name: "Auto on the Mac only and not ready", worker: "mini", set: all(macOnly, notReady), auto: lacksGH},
		{name: "Auto on the Mac only and full", worker: "mini", set: all(macOnly, filled), auto: full, jobShown: full, jobRefused: full},
		{name: "Auto on the Mac only and unreachable", worker: "mini", set: all(macOnly, unreachable), auto: down, jobShown: down},
		// Workers only is given after the Mac's own reasons, which a start by hand there meets too or is warned of.
		{name: "the Mac under test, with all the rest", set: all(macTested, workersOnly, macPaused, macFull), auto: test, jobShown: test, jobRefused: test, termShown: test, termRefused: test},
		{name: "the Mac, workers only and a memory pause", set: all(workersOnly, macPaused), auto: pressure},
		{name: "the Mac, workers only and full", set: all(workersOnly, macFull), auto: full, jobShown: full, jobRefused: full},
		{name: "the Mac, a memory pause and full", set: all(macPaused, macFull), auto: pressure, jobShown: full, jobRefused: full},
		{name: "the Mac, a memory pause and slow", set: all(macSlow, macPaused), auto: pressure},
		{name: "the Mac, slow and full", set: all(macSlow, macFull), auto: slow, jobShown: full, jobRefused: full},
		{name: "the Mac, slow and workers only", set: all(workersOnly, macSlow), auto: slow},
		{name: "the Mac, workers only, a memory pause and full", set: all(workersOnly, macPaused, macFull), auto: pressure, jobShown: full, jobRefused: full},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			if c.set != nil {
				c.set(w)
			}
			if got := w.c.Shown(w.repo, c.worker, placement.Auto).String(); got != c.auto {
				t.Errorf("Auto: %q, want %q", got, c.auto)
			}
			if w.asked != 0 {
				t.Error("Auto's reason asked the cloud account afresh")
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

// Named, a reason is a sentence about that machine, as "Waiting for a worker" says it.
func TestAReasonNamesItsMachine(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*world)
		want string
	}{
		{"nothing", func(*world) {}, ""},
		{"off workers", offWorkers, "mini: " + off},
		{"Auto on the Mac only", macOnly, "mini: " + mineOff},
		{"being set up", settingUp, "mini is being set up: press Finish in Settings › Workers once it is ready"},
		{"a capacity test", tested, "mini is running a capacity test, and takes jobs again once that ends"},
		{"not checked yet", notChecked, "mini's readiness check hasn't finished yet"},
		{"unreachable", unreachable, "mini is unreachable"},
		{"not ready", notReady, "mini isn't ready: it needs gh sign-in"},
		{"the cloud refuses", capReached, "mini: " + spent},
		{"no App", appMissing, "mini: " + noApp},
		{"a tool missing", toolMissing, "mini" + lacksGo[len("it"):]},
		{"not set up", func(w *world) {
			w.ready["mini"] = workers.Readiness{Status: workers.Ready, Problems: []workers.Problem{{Kind: workers.ProblemFirstRun}}}
		}, "mini: claude's first-run setup isn't finished for the default account, which this repo uses: finish it there, then press Check again in " +
			"Settings › Workers"},
		{"can't push", func(w *world) {
			w.ready["mini"] = workers.Readiness{Status: workers.Ready, Problems: []workers.Problem{{Kind: workers.ProblemGitHubPush, Repos: []string{"acme/widgets"}}}}
		}, "mini's GitHub sign-in can't push to this repo: use Sign in beside it in Settings › Workers, as a login or with a token that can"},
		{"another login", otherLogin, "mini: " + elsewhere},
		{"a memory pause", memoryPaused, "mini's memory pressure is critical"},
		{"full", filled, "mini's 1 session at once is in use"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.set(w)
			if got := w.c.Shown(w.repo, "mini", placement.Auto).On("mini"); got != c.want {
				t.Errorf("says %q, want %q", got, c.want)
			}
		})
	}
}

// What the gate or a grant refused a start with is a reason too: as its error says it, and naming the machine once.
func TestARefusedStartIsAReason(t *testing.T) {
	for _, c := range []struct {
		why         placement.Reason
		says, named string
	}{
		{placement.Refused("worker mini", workers.It("is unreachable: timed out")), "worker mini is unreachable: timed out", "mini is unreachable: timed out"},
		{placement.Refused("worker mini", workers.Says("no such folder")), "worker mini: no such folder", "mini: no such folder"},
		{placement.Refused("", workers.Says("no worker named that")), "no worker named that", "mini: no worker named that"},
	} {
		if c.why.Kind != placement.StartRefused || c.why.String() != c.says || c.why.On("mini") != c.named {
			t.Errorf("%v: %q and %q, want %q and %q", c.why.Kind, c.why.String(), c.why.On("mini"), c.says, c.named)
		}
	}
}

// Whether a worker is ready for some repo's jobs is apart from what one repo's account or tools lack there.
func TestReadyIsTheMachinesOwn(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*world)
		want bool
	}{
		"ready": {func(*world) {}, true}, "a tool missing": {toolMissing, true}, "another login": {otherLogin, true}, "full": {filled, true},
		"not checked yet": {notChecked, false}, "unreachable": {unreachable, false}, "not ready": {notReady, false},
	} {
		w := newWorld(t)
		c.set(w)
		if got := w.c.Ready("mini"); got != c.want {
			t.Errorf("%s: ready %t, want %t", name, got, c.want)
		}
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
		{"what Auto goes by", cloud, func(w *world) placement.Reason { return w.c.Shown(w.repo, "mini", placement.Auto) }, 0},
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
			"acme/widgets may not run on workers (Never use workers, in its settings, is on): no terminal opened on mini"},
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
