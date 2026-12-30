package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Placement (ADR 0007): the repo's Where jobs run, per-machine slots, workers first for Auto, and the
// machine choice of Start by hand, against the fake worker.

type machine struct {
	Worker         string `json:"worker"`
	SessionsAtOnce int    `json:"sessionsAtOnce"`
	SlotsHeld      int    `json:"slotsHeld"`
	Why            string `json:"why"`
	StartWhy       string `json:"startWhy"`
	TerminalWhy    string `json:"terminalWhy"`
	MenuDisabled   bool   `json:"menuDisabled"`
	Pick           bool   `json:"pick"`
}

type placementState struct {
	Repos []struct {
		Name             string    `json:"name"`
		WhereJobsRun     string    `json:"whereJobsRun"`
		NeverUseWorkers  bool      `json:"neverUseWorkers"`
		Machines         []machine `json:"machines"`
		WaitingForWorker string    `json:"waitingForWorker"`
	} `json:"repos"`
	Jobs []workerJob `json:"jobs"`
}

func placementNow(t *testing.T, s *testharness.Server) placementState {
	t.Helper()
	var st placementState
	s.GetJSON("/api/state", &st)
	return st
}

// workerChecked waits for the worker's first readiness check to end.
func workerChecked(t *testing.T, s *testharness.Server) {
	t.Helper()
	s.WaitFor("the worker's readiness check", func() bool {
		var v struct {
			Workers []struct {
				Readiness *struct {
					Status string `json:"status"`
				} `json:"readiness"`
			} `json:"workers"`
		}
		s.GetJSON("/api/workers", &v)
		return len(v.Workers) == 1 && v.Workers[0].Readiness != nil
	})
}

// placed is acme/widgets with specs #3 and #5 ready, and the fake worker cf-test with n sessions at once.
func placed(t *testing.T, n int, repo testharness.Repo) *testharness.Server {
	t.Helper()
	repo.Name, repo.Folder = "acme/widgets", testharness.GitRepo(t)
	return testharness.Start(t, testharness.Options{FakeWorker: true, Me: "worker",
		Workers: []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: n}},
		Repos:   []testharness.Repo{repo},
		Clones:  map[string]string{"acme/widgets": testharness.GitRepo(t)},
		Issues:  map[string][]testharness.Issue{"acme/widgets": specs(3, 5)}})
}

// With the repo on workers and the worker ready, Auto puts the job there; once the worker's sessions at once are
// held, the next job goes to the Mac. The repo's machines say so: the worker full, the Mac Auto's pick.
func TestAutoPutsJobsOnTheWorkerFirstThenThisMachine(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{WhereJobsRun: config.WorkersFirst, SessionsAtOnce: 2})
	workerChecked(t, s)
	st := placementNow(t, s)
	if ms := st.Repos[0].Machines; len(ms) != 2 || ms[0].Worker != "" || !ms[1].Pick || ms[1].Why != "" {
		t.Fatalf("machines before Auto: %+v", ms)
	}
	setAuto(t, s, true)
	s.WaitFor("two jobs", func() bool { return len(placementNow(t, s).Jobs) == 2 })
	st = placementNow(t, s)
	on := map[string]int{}
	for _, j := range st.Jobs {
		on[j.Worker]++
	}
	if on["cf-test"] != 1 || on[""] != 1 {
		t.Errorf("jobs on %v, want one on cf-test and one here: %+v", on, st.Jobs)
	}
	saysKind(t, s, "cf-test", "own")
	ms := st.Repos[0].Machines
	if ms[1].SlotsHeld != 1 || !strings.Contains(ms[1].Why, "its 1 session at once is in use") {
		t.Errorf("the full worker: %+v", ms[1])
	}
	if !ms[0].Pick || ms[0].SlotsHeld != 1 {
		t.Errorf("the Mac: %+v", ms[0])
	}
}

// A repo off workers runs Auto's jobs here, and Start by hand can't put one on a worker; the repo's settings turn it
// on, and then Start by hand can.
func TestARepoOffWorkersStaysHereUntilItsSettingIsOn(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	workerChecked(t, s)
	st := placementNow(t, s)
	if st.Repos[0].WhereJobsRun != config.MacOnly || !strings.Contains(st.Repos[0].Machines[1].Why, "may not run on workers") || !st.Repos[0].Machines[0].Pick {
		t.Fatalf("a repo off workers: %+v", st.Repos[0])
	}
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "cf-test can't take acme/widgets's job now: this repo may not run on workers (Never use workers") {
		t.Fatalf("start on the worker: %d %s", code, b)
	}
	if len(ghWrites(s)) != 0 {
		t.Errorf("gh writes: %q", ghWrites(s))
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","whereJobsRun":"workers-first","neverUseWorkers":false}`); code != http.StatusOK || !strings.Contains(string(b), `"whereJobsRun":"workers-first"`) {
		t.Fatalf("turning it on: %d %s", code, b)
	}
	if st := placementNow(t, s); st.Repos[0].WhereJobsRun != config.WorkersFirst || !st.Repos[0].Machines[1].Pick {
		t.Fatalf("after turning it on: %+v", st.Repos[0])
	}
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("job: %+v", j)
	}
}

// Start by hand on a worker whose sessions at once are all held is refused, naming why; the Mac still takes it.
func TestStartByHandOnAFullWorkerIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{WhereJobsRun: config.WorkersFirst})
	startOnWorker(t, s)
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":5,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "session at once") {
		t.Fatalf("a second start on the full worker: %d %s", code, b)
	}
}

// The usage cap covers both machines: usage that a job's status line saves on the worker comes back to the Mac's
// account, as a job here reports it.
func TestUsageOnAWorkerCountsTowardTheAccount(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	s.TypeIntoWorker(j.Name, "!usage 40 72")
	s.WaitFor("the worker's usage on the account", func() bool {
		a, _ := accountNamed(accountsNow(t, s), "")
		return !a.NoCap && len(a.Usage) == 2
	})
	a, _ := accountNamed(accountsNow(t, s), "")
	if a.Usage[1].UsedPercentage != 72 {
		t.Errorf("usage: %+v", a.Usage)
	}
}

// A repo on workers only keeps its next job in the queue while the worker is full, and says so; Start by hand still
// puts it on the Mac.
func TestWorkersOnlyWaitsForTheWorkerAndStartsByHandOnTheMac(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{WhereJobsRun: config.WorkersOnly, SessionsAtOnce: 2})
	workerChecked(t, s)
	setAuto(t, s, true)
	const want = "Waiting for a worker: cf-test's 1 session at once is in use"
	s.WaitFor("the repo to wait for the worker", func() bool { return placementNow(t, s).Repos[0].WaitingForWorker == want })
	st := placementNow(t, s)
	if len(st.Jobs) != 1 || st.Jobs[0].Worker != "cf-test" {
		t.Fatalf("jobs: %+v", st.Jobs)
	}
	setAuto(t, s, false)
	if got := placementNow(t, s).Repos[0].WaitingForWorker; got != "" {
		t.Errorf("with Auto off it says %q", got)
	}
	left := 3 + 5 - st.Jobs[0].Numbers[0]
	if code, b := s.Post("/api/start", fmt.Sprintf(`{"repo":"acme/widgets","number":%d,"worker":""}`, left)); code != http.StatusOK {
		t.Fatalf("by hand on the Mac: %d %s", code, b)
	}
}

// A repo on workers only with no workers says that nothing can start, and Auto leaves its queue alone.
func TestWorkersOnlyWithNoWorkersSaysNothingCanStart(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), WhereJobsRun: config.WorkersOnly}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3)}})
	setAuto(t, s, true)
	if code, b := s.Post("/api/refresh", ""); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	st := placementNow(t, s)
	if got := st.Repos[0].WaitingForWorker; !strings.HasPrefix(got, "Nothing can start") {
		t.Errorf("says %q", got)
	}
	if len(st.Jobs) != 0 {
		t.Errorf("jobs: %+v", st.Jobs)
	}
}

// A worker that passes its readiness check but refuses the start, here a cloud worker with no grant to be had, is named
// with why, and the job stays off the Mac; once the worker takes it, the card says nothing.
func TestWorkersOnlyNamesAWorkerThatRefusedTheStart(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	fake.RefuseGrants("Grants are closed for now.")
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","whereJobsRun":"workers-only"}`); code != http.StatusOK {
		t.Fatalf("workers only: %d %s", code, b)
	}
	setAuto(t, s, true)
	s.WaitFor("the repo to name the refusal", func() bool {
		got := placementNow(t, s).Repos[0].WaitingForWorker
		return strings.HasPrefix(got, "Waiting for a worker: cf-test can't reach GitHub for this job") && strings.Contains(got, "Grants are closed")
	})
	if st := placementNow(t, s); len(st.Jobs) != 0 {
		t.Fatalf("jobs: %+v", st.Jobs)
	}
	fake.RefuseGrants("")
	setAuto(t, s, true)
	s.WaitFor("the job on the worker", func() bool {
		st := placementNow(t, s)
		return len(st.Jobs) > 0 && st.Jobs[0].Worker == "cf-test" && st.Repos[0].WaitingForWorker == ""
	})
}

// Never use workers and a worker choice don't go together: an edit that would leave both is refused whole, whichever of
// them it asks for, and one that turns Never use workers off with the choice is saved.
func TestNeverUseWorkersRefusesAWorkerChoice(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	edit := func(fields string, code int, where string, never bool) {
		t.Helper()
		got, b := s.Post("/api/repo", `{"name":"acme/widgets",`+fields+`}`)
		if got != code || code != http.StatusOK && !strings.Contains(string(b), "Never use workers") {
			t.Errorf("%s: %d %s", fields, got, b)
		}
		if r := placementNow(t, s).Repos[0]; r.WhereJobsRun != where || r.NeverUseWorkers != never {
			t.Errorf("after %s: %s, never %t; want %s, %t", fields, r.WhereJobsRun, r.NeverUseWorkers, where, never)
		}
	}
	edit(`"sessionsAtOnce":2`, http.StatusOK, config.MacOnly, true)
	edit(`"whereJobsRun":"workers-first","neverUseWorkers":true`, http.StatusBadRequest, config.MacOnly, true)
	edit(`"whereJobsRun":"workers-only"`, http.StatusBadRequest, config.MacOnly, true)
	edit(`"whereJobsRun":"workers-first","neverUseWorkers":false`, http.StatusOK, config.WorkersFirst, false)
	edit(`"neverUseWorkers":true`, http.StatusBadRequest, config.WorkersFirst, false)
	edit(`"whereJobsRun":"mac"`, http.StatusOK, config.MacOnly, false)
	edit(`"neverUseWorkers":true`, http.StatusOK, config.MacOnly, true)
}

// Under The Mac only with Never use workers off, Auto starts its jobs on the Mac, and a job and a terminal started by
// hand still go to the worker.
func TestTheMacOnlyStillTakesAWorkerByHand(t *testing.T) {
	testharness.Parallel(t)
	never := false
	s := placed(t, 2, testharness.Repo{NeverUseWorkers: &never})
	workerChecked(t, s)
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("by hand: %+v", j)
	}
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`); code != http.StatusOK {
		t.Errorf("a shell: %d %s", code, b)
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","sessionsAtOnce":2}`); code != http.StatusOK {
		t.Fatalf("a second slot: %d %s", code, b)
	}
	setAuto(t, s, true)
	s.WaitFor("Auto's job", func() bool { return len(placementNow(t, s).Jobs) == 2 })
	on := map[string]int{}
	for _, j := range placementNow(t, s).Jobs {
		on[j.Worker]++
	}
	if on[""] != 1 || on["cf-test"] != 1 {
		t.Errorf("jobs on %v, want Auto's on the Mac", on)
	}
}

// The repo's settings refuse a choice there isn't.
func TestAnUnknownWhereJobsRunIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{WhereJobsRun: config.WorkersOnly})
	for _, v := range []string{"", "moon"} {
		if code, b := s.Post("/api/repo", `{"name":"acme/widgets","whereJobsRun":"`+v+`"}`); code != http.StatusBadRequest || !strings.Contains(string(b), "whereJobsRun") {
			t.Errorf("%q: %d %s", v, code, b)
		}
	}
	if got := placementNow(t, s).Repos[0].WhereJobsRun; got != config.WorkersOnly {
		t.Errorf("now %q", got)
	}
}
