package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const apiKeyLogin = `{"loggedIn": true, "authMethod": "api_key", "apiProvider": "firstParty"}`

// failedJob starts the spec in body on a login the sign-in check refuses: a failed job.
func failedJob(t *testing.T, s *testharness.Server, body string) job {
	t.Helper()
	code, j, msg := start(t, s, body)
	if code != http.StatusConflict || j.ID == "" {
		t.Fatalf("start on an API key login: %d %+v %s", code, j, msg)
	}
	if got, _ := stateJob(t, s, j.ID); got.Status != "failed" {
		t.Fatalf("job after a refused sign-in check: %+v", got)
	}
	return j
}

func listed(t *testing.T, s *testharness.Server, id string) bool {
	t.Helper()
	var st jobsState
	s.GetJSON("/api/state", &st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return true
		}
	}
	return false
}

// Dismissing a failed job takes it out of the Jobs list, and it stays out after a restart.
func TestDismissedFailedJobLeavesTheJobsListForGood(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Auth: apiKeyLogin})
	j := failedJob(t, s, `{"repo":"acme/widgets","number":3}`)

	if code, b := s.Post("/api/dismiss", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", code, b)
	}
	if listed(t, s, j.ID) {
		t.Error("the dismissed job is still in the Jobs list")
	}
	s.Restart()
	if listed(t, s, j.ID) {
		t.Error("the dismissed job came back after a restart")
	}
	if code, b := s.Post("/api/dismiss", `{"id":"nope"}`); code != http.StatusNotFound {
		t.Errorf("unknown job: %d %s", code, b)
	}
}

// A running job can't be dismissed: 409, and it stays listed as it was.
func TestDismissingARunningJobIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	before, _ := stateJob(t, s, j.ID)

	code, b := s.Post("/api/dismiss", `{"id":"`+j.ID+`"}`)
	refusals.Check(t, "dismissNotFinished", code, b)
	if got, _ := stateJob(t, s, j.ID); got.Status != "working" || !reflect.DeepEqual(got, before) {
		t.Errorf("job after a refused dismiss: %+v, was %+v", got, before)
	}
	if _, ok := jobWindow(t, s, j.Name); !ok {
		t.Error("the job's window went")
	}
}

// Dismissing a stopped job leaves its worktree and branch as Stop left them.
func TestDismissingLeavesTheWorktreeAndBranch(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if code, b := s.Post("/api/dismiss", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", code, b)
	}
	if listed(t, s, j.ID) {
		t.Error("the dismissed job is still in the Jobs list")
	}
	if _, err := os.Stat(j.Worktree); err != nil {
		t.Errorf("worktree gone: %v", err)
	}
	if err := exec.Command("git", "-C", folder, "rev-parse", "--verify", "--quiet", "refs/heads/"+j.Branch).Run(); err != nil {
		t.Errorf("branch %s gone: %v", j.Branch, err)
	}
}

// Clear finished dismisses the failed and stopped jobs, and leaves the running one listed.
func TestClearFinishedDismissesOnlyFinishedJobs(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 3, specs(3, 5, 7), testharness.Options{Auth: apiKeyLogin})
	failed := failedJob(t, s, `{"repo":"acme/widgets","number":3}`)
	s.SetAuth("")
	code, stopped, why := start(t, s, `{"repo":"acme/widgets","number":5}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, why)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	if code, b := s.Post("/api/stop", `{"id":"`+stopped.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	code, running, msg := start(t, s, `{"repo":"acme/widgets","number":7}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}

	code, b := s.Post("/api/clear-finished", `{}`)
	if code != http.StatusOK {
		t.Fatalf("clear finished: %d %s", code, b)
	}
	var out struct {
		Dismissed []string `json:"dismissed"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out.Dismissed)
	want := []string{failed.ID, stopped.ID}
	slices.Sort(want)
	if !slices.Equal(out.Dismissed, want) {
		t.Errorf("dismissed %v, want %v", out.Dismissed, want)
	}
	var st jobsState
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || st.Jobs[0].ID != running.ID || st.Jobs[0].Status != "working" {
		t.Errorf("jobs after Clear finished: %+v", st.Jobs)
	}
}

// Two failed jobs in a row pause Auto even when each was dismissed as soon as it failed.
func TestDismissedFailedJobsStillPauseAuto(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5, 7), testharness.Options{Auth: apiKeyLogin})
	if code, b := s.Post("/api/pause", `{"on":true}`); code != http.StatusOK { // Auto starts nothing by itself
		t.Fatalf("pause: %d %s", code, b)
	}
	setAuto(t, s, true)
	for _, n := range []string{"3", "5"} {
		j := failedJob(t, s, `{"repo":"acme/widgets","number":`+n+`}`)
		if code, b := s.Post("/api/dismiss", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
			t.Fatalf("dismiss: %d %s", code, b)
		}
	}
	s.WaitFor("Auto to pause", func() bool { return len(autoNow(t, s).Repos[0].Pauses) == 1 })
	time.Sleep(3 * testharness.Refresh)
	st := autoNow(t, s)
	if p := st.Repos[0].Pauses; len(p) != 1 || p[0].Kind != "failed-jobs" {
		t.Errorf("pauses: %+v", p)
	}
	if len(st.Jobs) != 0 {
		t.Errorf("dismissed jobs listed: %+v", st.Jobs)
	}
}
