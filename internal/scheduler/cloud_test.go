package scheduler

import (
	"context"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Cloud workers' availability: while the Code Factory Cloud account says cloud workers aren't available
// (signed out, not included, the spend cap reached), Auto starts no job on one, and the machines say why. Self-run
// workers carry on; a job already running on a cloud worker is left to finish.

// cloudAccount is a faked account: why cloud workers are unavailable now ("" available), and how often it was asked
// afresh.
type cloudAccount struct {
	why    string
	cached string // what the last answer said; a fresh ask sets it to why
	fresh  int
}

func (a *cloudAccount) ask(_ context.Context, fresh bool) string {
	if fresh {
		a.fresh++
		a.cached = a.why
	}
	return a.cached
}

func cloudWorld(t *testing.T, acct *cloudAccount) *placeWorld {
	t.Helper()
	w := newPlaceWorld(t, []config.Repo{ordered("acme/widgets", 3, config.CloudWorkers, config.MyWorkers, config.TheMac)},
		[]config.Worker{{Alias: "forge", SessionsAtOnce: 2, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}},
			{Alias: "mini", SessionsAtOnce: 1}}, 0)
	w.s.Placement.CloudWhy = acct.ask
	w.s.Placement.GitHubApp = func(string) string { return "" } // the Code Factory GitHub App is installed on the repo
	return w
}

const atCap = "your spend cap for cloud workers is reached"

// At the spend cap, Auto starts nothing on the cloud worker, though it has the most room: the self-run worker and
// the Mac take the jobs, and the cloud worker's machine says why.
func TestAutoStartsNoJobOnACloudWorkerAtTheSpendCap(t *testing.T) {
	acct := &cloudAccount{why: atCap, cached: atCap}
	w := cloudWorld(t, acct)
	w.pass()
	if got := w.on(); got["forge"] != 0 || got["mini"] != 1 || got[""] != 2 {
		t.Errorf("started %v, want none on forge", w.started)
	}
	for _, m := range w.s.Machines(w.cfg.RepoList()[0]) {
		if m.Worker == "forge" && m.Why != atCap {
			t.Errorf("forge: why %q", m.Why)
		}
		if m.Worker == "mini" && strings.Contains(m.Why, "spend cap") {
			t.Errorf("mini, a self-run worker: why %q", m.Why)
		}
	}
}

// The account is asked afresh before each start on a cloud worker: one that reached its cap since the last read
// takes nothing, and the job goes elsewhere.
func TestAutoAsksTheAccountBeforeEachStartOnACloudWorker(t *testing.T) {
	acct := &cloudAccount{why: atCap} // the last read said available; the cap was reached since
	w := cloudWorld(t, acct)
	w.pass()
	if acct.fresh != 1 {
		t.Errorf("the account was asked %d times before the start, want once", acct.fresh)
	}
	if got := w.on(); got["forge"] != 0 {
		t.Errorf("started %v, want none on forge", w.started)
	}

	acct.why = ""                          // the cap raised on the account page
	w.s.refreshCloud(context.Background()) // as each pass does first
	for _, j := range w.s.Store.Jobs() {
		j.Status = state.Merged
		if err := w.s.Store.Put(j); err != nil {
			t.Fatal(err)
		}
	}
	w.started = nil
	w.pass()
	if got := w.on(); got["forge"] != 2 {
		t.Errorf("started %v, want 2 on forge once available", w.started)
	}
}

// A job already running on a cloud worker when the cap is reached finishes: Auto leaves it alone.
func TestAJobRunningOnACloudWorkerIsLeftToFinish(t *testing.T) {
	acct := &cloudAccount{why: atCap, cached: atCap}
	w := cloudWorld(t, acct)
	j := state.Job{ID: "run", Repo: "acme/widgets", Numbers: []int{100}, Worker: "forge", Status: state.Working}
	if err := w.store.Put(j); err != nil {
		t.Fatal(err)
	}
	w.pass()
	got, ok := w.store.Job("run")
	if !ok || got.Status != state.Working {
		t.Errorf("the running job: %+v", got)
	}
}

// Through the jobs module itself, a start by Auto on a cloud worker asks the account afresh once, and its refusal is what
// the repo waits for, in the account's own words.
func TestAutosStartAsksTheAccountOnce(t *testing.T) {
	acct := &cloudAccount{why: atCap} // the last read said available
	w := newPlaceWorld(t, []config.Repo{ordered("acme/widgets", 3, config.CloudWorkers)},
		[]config.Worker{{Alias: "forge", SessionsAtOnce: 2, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}}}, 0)
	w.s.Placement.CloudWhy = acct.ask
	w.s.Placement.GitHubApp = func(string) string { return "" }
	w.s.Jobs = &jobs.Manager{Cfg: w.cfg, Store: w.store, Workers: &workers.SSH{}, Placement: w.s.Placement}
	w.s.startItem = nil
	w.pass()
	if acct.fresh != 1 {
		t.Errorf("asked afresh %d times for the start, want once", acct.fresh)
	}
	if got, want := w.waiting(0), "Waiting for a worker: forge: "+atCap; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
	if js := w.store.Jobs(); len(js) != 0 {
		t.Errorf("jobs recorded: %+v", js)
	}
}
