package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Placement (ADR 0007): the repo's May run on workers, per-machine slots, workers first for Auto, and the
// machine choice of Start by hand, against the fake worker.

type machine struct {
	Worker         string `json:"worker"`
	SessionsAtOnce int    `json:"sessionsAtOnce"`
	SlotsHeld      int    `json:"slotsHeld"`
	Why            string `json:"why"`
	Pick           bool   `json:"pick"`
}

type placementState struct {
	Repos []struct {
		Name            string    `json:"name"`
		MayRunOnWorkers bool      `json:"mayRunOnWorkers"`
		Machines        []machine `json:"machines"`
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
	s := placed(t, 1, testharness.Repo{MayRunOnWorkers: true, SessionsAtOnce: 2})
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
	ms := st.Repos[0].Machines
	if ms[1].SlotsHeld != 1 || !strings.Contains(ms[1].Why, "1 sessions at once") {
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
	if st.Repos[0].MayRunOnWorkers || !strings.Contains(st.Repos[0].Machines[1].Why, "may not run on workers") || !st.Repos[0].Machines[0].Pick {
		t.Fatalf("a repo off workers: %+v", st.Repos[0])
	}
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "may not run on workers") {
		t.Fatalf("start on the worker: %d %s", code, b)
	}
	if len(ghWrites(s)) != 0 {
		t.Errorf("gh writes: %q", ghWrites(s))
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","mayRunOnWorkers":true}`); code != http.StatusOK || !strings.Contains(string(b), `"mayRunOnWorkers":true`) {
		t.Fatalf("turning it on: %d %s", code, b)
	}
	if st := placementNow(t, s); !st.Repos[0].MayRunOnWorkers || !st.Repos[0].Machines[1].Pick {
		t.Fatalf("after turning it on: %+v", st.Repos[0])
	}
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("job: %+v", j)
	}
}

// Start by hand on a worker whose sessions at once are all held is refused, naming why; the Mac still takes it.
func TestStartByHandOnAFullWorkerIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{MayRunOnWorkers: true})
	startOnWorker(t, s)
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":5,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "sessions at once") {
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
