package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Placement (ADR 0007): the repo's Where jobs run, per-machine slots, the order of kinds for Auto, and the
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
		Name             string               `json:"name"`
		AutoRunsOn       []config.MachineKind `json:"autoRunsOn"`
		NeverUseWorkers  bool                 `json:"neverUseWorkers"`
		Machines         []machine            `json:"machines"`
		WaitingForWorker string               `json:"waitingForWorker"`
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
	s := placed(t, 1, testharness.Repo{AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, SessionsAtOnce: 2})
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
	if !slices.Equal(st.Repos[0].AutoRunsOn, []config.MachineKind{config.TheMac}) || !strings.Contains(st.Repos[0].Machines[1].Why, "may not run on workers") || !st.Repos[0].Machines[0].Pick {
		t.Fatalf("a repo off workers: %+v", st.Repos[0])
	}
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "cf-test can't take acme/widgets's job now: this repo may not run on workers (Never use workers") {
		t.Fatalf("start on the worker: %d %s", code, b)
	}
	if len(ghWrites(s)) != 0 {
		t.Errorf("gh writes: %q", ghWrites(s))
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","autoRunsOn":["my-workers","mac"],"neverUseWorkers":false}`); code != http.StatusOK || !strings.Contains(string(b), `"autoRunsOn":["my-workers","mac"]`) {
		t.Fatalf("turning it on: %d %s", code, b)
	}
	if st := placementNow(t, s); !slices.Equal(st.Repos[0].AutoRunsOn, []config.MachineKind{config.MyWorkers, config.TheMac}) || !st.Repos[0].Machines[1].Pick {
		t.Fatalf("after turning it on: %+v", st.Repos[0])
	}
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("job: %+v", j)
	}
}

// Start by hand on a worker whose sessions at once are all held is refused, naming why; the Mac still takes it.
func TestStartByHandOnAFullWorkerIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}})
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
	s := placed(t, 1, testharness.Repo{AutoRunsOn: []config.MachineKind{config.MyWorkers}, SessionsAtOnce: 2})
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
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers}}},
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
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","autoRunsOn":["cloud-workers"]}`); code != http.StatusOK {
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

// At the spend cap a repo on cloud workers alone waits, naming its cloud worker and not the Mac. With the Mac on after them
// its next job goes there, and the state says why the cloud worker is passed over; once the Mac is full too, each has its
// reason.
func TestTheStateSaysWhyAKindIsPassedOver(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	edit := func(path, body string) {
		t.Helper()
		if code, b := s.Post(path, body); code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, code, b)
		}
	}
	edit("/api/repo", `{"name":"acme/widgets","autoRunsOn":["cloud-workers"]}`)
	fake.ReachSpendCap(true)
	const capped = "spend cap for cloud workers is reached"
	setAuto(t, s, true)
	s.WaitFor("the card to name the cloud worker alone", func() bool {
		s.GetJSON("/api/workers", &struct{}{}) // Settings › Workers reads the account again
		got := placementNow(t, s).Repos[0].WaitingForWorker
		return strings.HasPrefix(got, "Waiting for a worker: cf-test") && strings.Contains(got, capped) && !strings.Contains(got, "Mac")
	})
	setAuto(t, s, false)
	edit("/api/repo", `{"name":"acme/widgets","autoRunsOn":["cloud-workers","mac"]}`)
	r := placementNow(t, s).Repos[0]
	if ms := r.Machines; !ms[0].Pick || ms[0].SessionsAtOnce != 0 || !strings.Contains(ms[1].Why, capped) || r.WaitingForWorker != "" {
		t.Errorf("with the Mac on: %+v", r)
	}
	edit("/api/machine", `{"sessionsAtOnce":1}`)
	edit("/api/start", `{"repo":"acme/widgets","number":3,"worker":""}`)
	r = placementNow(t, s).Repos[0]
	if ms := r.Machines; ms[0].Pick || ms[1].Pick || ms[0].Why != "its 1 session at once is in use" || !strings.Contains(ms[1].Why, capped) {
		t.Errorf("with the Mac full: %+v", r)
	}
}

// Never use workers and a worker choice don't go together: an edit that would leave both is refused whole, whichever of
// them it asks for, and one that turns Never use workers off with the choice is saved.
func TestNeverUseWorkersRefusesAWorkerChoice(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	edit := func(fields string, code int, where []config.MachineKind, never bool) {
		t.Helper()
		got, b := s.Post("/api/repo", `{"name":"acme/widgets",`+fields+`}`)
		if got != code || code != http.StatusOK && !strings.Contains(string(b), "Never use workers") {
			t.Errorf("%s: %d %s", fields, got, b)
		}
		if r := placementNow(t, s).Repos[0]; !slices.Equal(r.AutoRunsOn, where) || r.NeverUseWorkers != never {
			t.Errorf("after %s: %s, never %t; want %s, %t", fields, r.AutoRunsOn, r.NeverUseWorkers, where, never)
		}
	}
	edit(`"sessionsAtOnce":2`, http.StatusOK, []config.MachineKind{config.TheMac}, true)
	edit(`"autoRunsOn":["my-workers","mac"],"neverUseWorkers":true`, http.StatusBadRequest, []config.MachineKind{config.TheMac}, true)
	edit(`"autoRunsOn":["my-workers"]`, http.StatusBadRequest, []config.MachineKind{config.TheMac}, true)
	edit(`"autoRunsOn":["my-workers","mac"],"neverUseWorkers":false`, http.StatusOK, []config.MachineKind{config.MyWorkers, config.TheMac}, false)
	edit(`"neverUseWorkers":true`, http.StatusBadRequest, []config.MachineKind{config.MyWorkers, config.TheMac}, false)
	edit(`"autoRunsOn":["mac"]`, http.StatusOK, []config.MachineKind{config.TheMac}, false)
	edit(`"neverUseWorkers":true`, http.StatusOK, []config.MachineKind{config.TheMac}, true)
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

// The repo's settings refuse a list with no kind, an unknown one or one twice, and keep the order they had.
func TestABadWhereJobsRunIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{AutoRunsOn: []config.MachineKind{config.MyWorkers}})
	for _, v := range []string{`[]`, `["moon"]`, `["my-workers","mac","my-workers"]`} {
		if code, b := s.Post("/api/repo", `{"name":"acme/widgets","autoRunsOn":`+v+`}`); code != http.StatusBadRequest || !strings.Contains(string(b), "Where jobs run") {
			t.Errorf("%s: %d %s", v, code, b)
		}
	}
	if got := placementNow(t, s).Repos[0].AutoRunsOn; !slices.Equal(got, []config.MachineKind{config.MyWorkers}) {
		t.Errorf("now %q", got)
	}
}

// Auto's jobs go by the order saved: with the Mac above the worker they start on the Mac, and once the worker is put
// first, there.
func TestAutosJobsGoByTheOrderSaved(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 2, testharness.Repo{AutoRunsOn: []config.MachineKind{config.TheMac, config.MyWorkers}})
	workerChecked(t, s)
	if ms := placementNow(t, s).Repos[0].Machines; !ms[0].Pick || ms[1].Pick || ms[1].Why != "" {
		t.Fatalf("machines with the Mac first: %+v", ms)
	}
	setAuto(t, s, true)
	s.WaitFor("a job on the Mac", func() bool { js := placementNow(t, s).Jobs; return len(js) == 1 && js[0].Worker == "" })
	setAuto(t, s, false)
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","sessionsAtOnce":2,"autoRunsOn":["my-workers","mac"]}`); code != http.StatusOK {
		t.Fatalf("the worker first: %d %s", code, b)
	}
	setAuto(t, s, true)
	s.WaitFor("the next job on the worker", func() bool {
		js := placementNow(t, s).Jobs
		return len(js) == 2 && slices.ContainsFunc(js, func(j workerJob) bool { return j.Worker == "cf-test" })
	})
}

// A cloud worker added leaves Cloud workers off in the repo: Auto starts nothing there, though a start by hand does.
func TestCloudWorkersStayOffUntilTurnedOnForTheRepo(t *testing.T) {
	testharness.Parallel(t)
	s, _ := cloudWorkerServer(t)
	r := placementNow(t, s).Repos[0]
	if slices.Contains(r.AutoRunsOn, config.CloudWorkers) || r.Machines[1].Pick || r.Machines[1].Why != "Auto doesn't start this repo's jobs on Cloud workers" || r.Machines[1].StartWhy != "" {
		t.Fatalf("with a cloud worker added: %+v", r)
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","autoRunsOn":["my-workers"]}`); code != http.StatusOK {
		t.Fatalf("My workers alone: %d %s", code, b)
	}
	setAuto(t, s, true)
	if code, b := s.Post("/api/refresh", ""); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	if st := placementNow(t, s); len(st.Jobs) != 0 || !strings.HasPrefix(st.Repos[0].WaitingForWorker, "Nothing can start") {
		t.Fatalf("with My workers alone, and none: %q, jobs %+v", st.Repos[0].WaitingForWorker, st.Jobs)
	}
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("by hand: %+v", j)
	}
}
