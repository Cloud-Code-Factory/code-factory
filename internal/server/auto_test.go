package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type autoState struct {
	Paused bool `json:"paused"` // the global Pause
	Repos  []struct {
		Name           string      `json:"name"`
		Auto           bool        `json:"auto"`
		SessionsAtOnce int         `json:"sessionsAtOnce"`
		SlotsHeld      int         `json:"slotsHeld"`
		Pauses         []pause     `json:"pauses"`
		Queue          []queueItem `json:"queue"`
	} `json:"repos"`
	Jobs []job `json:"jobs"`
}

type pause struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

func specs(numbers ...int) []testharness.Issue {
	var is []testharness.Issue
	for _, n := range numbers {
		is = append(is, testharness.Issue{Number: n, Title: "Spec", Labels: []string{"ready-for-agent"}})
	}
	return withTickets(is...)
}

// autoRepo starts a server with acme/widgets serving issues, its sessions at once set to n.
func autoRepo(t *testing.T, n int, issues []testharness.Issue, o testharness.Options) *testharness.Server {
	t.Helper()
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), SessionsAtOnce: n}}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": issues}
	return testharness.Start(t, o)
}

func setAuto(t *testing.T, s *testharness.Server, on bool) {
	t.Helper()
	body := `{"repo":"acme/widgets","on":false}`
	if on {
		body = `{"repo":"acme/widgets","on":true}`
	}
	if code, b := s.Post("/api/auto", body); code != http.StatusOK {
		t.Fatalf("auto: %d %s", code, b)
	}
}

func autoNow(t *testing.T, s *testharness.Server) autoState {
	t.Helper()
	var st autoState
	s.GetJSON("/api/state", &st)
	return st
}

func jobsWith(st autoState, status string) []job {
	var out []job
	for _, j := range st.Jobs {
		if j.Status == status {
			out = append(out, j)
		}
	}
	return out
}

// A new repo starts with Auto off and starts nothing; with Auto on and 2 sessions at once, two jobs start and the
// third item waits in the queue for a slot.
func TestAutoFillsTheRepoSlotsAndNoMore(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 2, specs(3, 5, 7), testharness.Options{})
	st := autoNow(t, s)
	if r := st.Repos[0]; r.Auto || r.SessionsAtOnce != 2 {
		t.Fatalf("a new repo: %+v", r)
	}
	time.Sleep(5 * testharness.Refresh)
	if len(s.ClaudeRuns()) != 0 {
		t.Fatal("Auto off started a job")
	}

	setAuto(t, s, true)
	s.WaitFor("two jobs", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 2 })
	time.Sleep(5 * testharness.Refresh)
	st = autoNow(t, s)
	if n := len(st.Jobs); n != 2 {
		t.Fatalf("jobs: %+v", st.Jobs)
	}
	var started []int
	for _, j := range st.Jobs {
		started = append(started, j.Numbers...)
	}
	slices.Sort(started)
	if !slices.Equal(started, []int{3, 5}) {
		t.Errorf("started %v, want the first two in the queue", started)
	}
	if r := st.Repos[0]; !r.Auto || r.SlotsHeld != 2 || len(r.Queue) != 1 || r.Queue[0].Number != 7 {
		t.Errorf("repo: %+v", r)
	}

	// Stopping one frees its slot, and Auto fills it again.
	if code, b := s.Post("/api/stop", `{"id":"`+st.Jobs[0].ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("a third job", func() bool {
		st := autoNow(t, s)
		return len(st.Jobs) == 3 && len(jobsWith(st, "working")) == 2
	})
}

// Two failed jobs in a row pause Auto in that repo, and the state says why; nothing more starts there. Turning
// Auto on again lifts the pause. (An API-key login fails each job's sign-in check; a signed-out account would
// pause Auto for its login before any job, accounts_test.go.)
func TestTwoFailedJobsInARowPauseAuto(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5, 7), testharness.Options{Auth: `{"loggedIn": true, "authMethod": "api_key", "apiProvider": "firstParty"}`})
	setAuto(t, s, true)
	s.WaitFor("Auto to pause", func() bool { return len(autoNow(t, s).Repos[0].Pauses) == 1 })
	time.Sleep(5 * testharness.Refresh)

	st := autoNow(t, s)
	p := st.Repos[0].Pauses[0]
	if p.Kind != "failed-jobs" || !strings.Contains(p.Reason, "2 failed jobs in a row") || !strings.Contains(p.Reason, "sign-in") {
		t.Errorf("pause: %+v", p)
	}
	if !st.Repos[0].Auto {
		t.Error("Auto switched off: it should stay on, paused")
	}
	if n := len(jobsWith(st, "failed")); n != 2 || len(st.Jobs) != 2 {
		t.Errorf("jobs after the pause: %+v", st.Jobs)
	}
	if n := len(s.AuthChecks()); n != 2 {
		t.Errorf("%d sign-in checks: a paused Auto still tried", n)
	}

	s.SetAuth("")
	setAuto(t, s, true)
	s.WaitFor("a job after the pause is lifted", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	if ps := autoNow(t, s).Repos[0].Pauses; len(ps) != 0 {
		t.Errorf("pauses after Auto on: %+v", ps)
	}
}

// The global Pause stops all starting, in every repo; running jobs carry on. Lifting it lets Auto fill again.
func TestGlobalPauseStopsStartingAndRunningJobsCarryOn(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("a job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })

	if code, b := s.Post("/api/pause", `{"on":true}`); code != http.StatusOK {
		t.Fatalf("pause: %d %s", code, b)
	}
	st := autoNow(t, s)
	if !st.Paused {
		t.Error("the state doesn't say paused")
	}
	if code, b := s.Post("/api/stop", `{"id":"`+st.Jobs[0].ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 1 {
		t.Fatalf("a job started while paused: %+v", st.Jobs)
	}

	// Paused with a job running: it keeps running.
	if code, b := s.Post("/api/pause", `{"on":false}`); code != http.StatusOK {
		t.Fatalf("unpause: %d %s", code, b)
	}
	s.WaitFor("a job after the Pause is lifted", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	if code, b := s.Post("/api/pause", `{"on":true}`); code != http.StatusOK {
		t.Fatalf("pause: %d %s", code, b)
	}
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(jobsWith(st, "working")) != 1 || !st.Paused {
		t.Errorf("after pausing with a job running: %+v", st)
	}
	if _, ok := jobWindow(t, s, jobsWith(autoNow(t, s), "working")[0].Name); !ok {
		t.Error("the running job's window went")
	}
}

// Work labelled ready-for-agent after Auto ran out of it is picked up on the next refresh from GitHub.
func TestAutoPicksUpNewlyLabelledWorkOnTheNextRefresh(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 2, specs(3), testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("the first job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	time.Sleep(3 * testharness.Refresh)

	for _, is := range specs(5) { // the spec and its ticket
		s.AddIssue("acme/widgets", is)
	}
	s.WaitFor("the newly labelled spec to start", func() bool {
		return slices.ContainsFunc(autoNow(t, s).Jobs, func(j job) bool { return j.Numbers[0] == 5 && j.Status == "working" })
	})
}

// A job waiting on a prompt keeps its slot; a job waiting only for a Merge click frees it for the next job.
func TestSlotsAreHeldOnAPromptAndFreedWhileWaitingForAMergeClick(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("a job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	first := autoNow(t, s).Jobs[0]

	s.TypeInto(first.Name, "!ask")
	s.WaitFor("needs you", func() bool { return len(jobsWith(autoNow(t, s), "needs-you")) == 1 })
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 1 || st.Repos[0].SlotsHeld != 1 {
		t.Fatalf("a job waiting on a prompt let another start: %+v", st)
	}

	// The prompt answered, the turn ends with its pull request open: it waits for the Merge click.
	s.TypeInto(first.Name, "yes")
	s.WaitFor("working again", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: first.Branch, State: "OPEN"})
	s.TypeInto(first.Name, "!stop")
	s.WaitFor("the next job", func() bool {
		return slices.ContainsFunc(autoNow(t, s).Jobs, func(j job) bool { return j.Numbers[0] == 5 && j.Status == "working" })
	})
	st := autoNow(t, s)
	if st.Repos[0].SlotsHeld != 1 || len(jobsWith(st, "awaiting-merge")) != 1 {
		t.Errorf("after the Merge click wait: %+v", st)
	}
}

// A stuck merge frees its slot and counts as a failed job: two in a row pause Auto.
func TestStuckMergesCountTowardsTheFailedJobsPause(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), SessionsAtOnce: 1, Merge: "auto"}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3, 5, 7)},
	})
	setAuto(t, s, true)
	var prs []testharness.PR
	for i := range 2 {
		s.WaitFor("a working job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
		j := jobsWith(autoNow(t, s), "working")[0]
		s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
		prs = append(prs, testharness.PR{Number: 12 + i, Head: j.Branch, State: "OPEN"})
		s.SetPRs("acme/widgets", prs...)
		s.TypeInto(j.Name, "!stop")
		s.WaitFor("merging", func() bool { return len(jobsWith(autoNow(t, s), "merging")) == 1 })
		s.TypeInto(j.Name, `!stop MERGE STUCK: CI still fails after 3 rounds`)
		s.WaitFor("stuck", func() bool { return len(jobsWith(autoNow(t, s), "merge-stuck")) == i+1 })
	}
	s.WaitFor("Auto to pause", func() bool { return len(autoNow(t, s).Repos[0].Pauses) == 1 })
	time.Sleep(5 * testharness.Refresh)
	st := autoNow(t, s)
	if len(st.Jobs) != 2 || st.Repos[0].SlotsHeld != 0 || !strings.Contains(st.Repos[0].Pauses[0].Reason, "2 failed jobs in a row") {
		t.Errorf("after two stuck merges: %+v", st)
	}
}

// Merge Auto couldn't type the merge step because a prompt is on the session's screen: the job waits on you with its
// pull request open, and keeps its slot (a prompt waits on you).
func TestAPullRequestStuckBehindAPromptKeepsItsSlot(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), SessionsAtOnce: 1, Merge: "auto"}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3, 5)},
	})
	setAuto(t, s, true)
	s.WaitFor("a job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	first := autoNow(t, s).Jobs[0]
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(first.Name), "fake claude: session") })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: first.Branch, State: "OPEN"})
	s.TypeInto(first.Name, "!stop-ask")
	s.WaitFor("pr open", func() bool { return len(jobsWith(autoNow(t, s), "pr-open")) == 1 })
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 1 || st.Repos[0].SlotsHeld != 1 {
		t.Errorf("a job waiting on a prompt let another start: %+v", st)
	}
}

// When the flow can't move a job on for a reason that is no prompt (gh can't read its pull request), the job is
// stalled: in Needs you with the reason, without its slot.
func TestAStalledFlowWaitsOnYouWithoutItsSlot(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("a job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	first := autoNow(t, s).Jobs[0]
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(first.Name), "fake claude: session") })
	s.FailPRs("acme/widgets", "HTTP 502: Bad Gateway")
	s.TypeInto(first.Name, "!stop")
	s.WaitFor("the next job", func() bool {
		return slices.ContainsFunc(autoNow(t, s).Jobs, func(j job) bool { return j.Numbers[0] == 5 && j.Status == "working" })
	})
	got, st := status(s, first.ID)
	if got != "stalled" {
		t.Errorf("first job: %s", got)
	}
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Job != first.ID || !strings.Contains(st.NeedsYou[0].Why, "Bad Gateway") {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

type estimateView struct {
	AutoOff       bool     `json:"autoOff"`
	PausedRunning bool     `json:"pausedRunning"`
	RunningOnly   bool     `json:"runningOnly"`
	Rate          *float64 `json:"rate"`
	JobLength     *int64   `json:"jobLength"`
	WorkLeft      int      `json:"workLeft"`
	Held          int      `json:"held"`
	Finish        string   `json:"finish"`
	Why           string   `json:"why"`
}

type estimateState struct {
	Repos []struct {
		Estimate *estimateView `json:"estimate"`
	} `json:"repos"`
	Estimate *struct {
		Rate          *float64 `json:"rate"`
		Finish        string   `json:"finish"`
		NotEstimated  int      `json:"notEstimated"`
		NoRate        int      `json:"noRate"`
		PausedRunning int      `json:"pausedRunning"`
		Paused        int      `json:"paused"`
		AutoOff       int      `json:"autoOff"`
		Why           string   `json:"why"`
	} `json:"estimate"`
}

func estimateNow(s *testharness.Server) estimateState {
	var st estimateState
	s.GetJSON("/api/state", &st)
	return st
}

// sameFinish checks that the wall display's summary has the console's finish, or none when it has none. The estimate moves
// with the time it is asked at, never back: the console's answer lies between those of a summary before and one after.
func sameFinish(t *testing.T, s *testharness.Server, when string) {
	t.Helper()
	ask := func() (string, time.Time) {
		var d server.Display
		s.GetJSON("/api/display", &d)
		at, _ := time.Parse(time.RFC3339, d.Finish)
		return d.Finish, at
	}
	before, from := ask()
	st := estimateNow(s)
	after, to := ask()
	if st.Estimate == nil || st.Estimate.Finish == "" {
		if before != "" || after != "" {
			t.Errorf("%s: the summary's finish is %q, then %q; the console has none", when, before, after)
		}
		return
	}
	if at, err := time.Parse(time.RFC3339, st.Estimate.Finish); err != nil || before == "" || at.Before(from) || at.After(to) {
		t.Errorf("%s: the console's finish %q isn't between the summary's %q and %q (%v)", when, st.Estimate.Finish, before, after, err)
	}
}

// With Auto on, a repo's estimate waits for its first merge, then gives a rate and a finish, its running job's as no other work is left; the
// global line sums it. Under the global Pause, the finish is the running job's. With Auto off and no merged job the repo says so, and the global line leaves it out; with Auto off after a
// merge, the repo's running jobs finish at its typical job length, whatever the global Pause, and the global line
// has no rate. With Auto on again, the running job's finish needs no rate; once it merges, the total leaves out the rate of a
// repo with no work left.
func TestTheEstimateAfterTheFirstMerge(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{})
	st := estimateNow(s)
	if e := st.Repos[0].Estimate; e == nil || !e.AutoOff || e.Why != "no-history" || e.Rate != nil || e.JobLength != nil || e.Finish != "" {
		t.Fatalf("Auto off, no merge: %+v", e)
	}
	if st.Estimate != nil {
		t.Fatalf("a global estimate with Auto off and no merge: %+v", st.Estimate)
	}
	sameFinish(t, s, "Auto off, no merge")
	setAuto(t, s, true)
	s.WaitFor("a job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	first := autoNow(t, s).Jobs[0]
	st = estimateNow(s)
	if e := st.Repos[0].Estimate; e == nil || e.Why != "not-yet" || e.Rate != nil || e.WorkLeft != 2 || e.Finish != "" {
		t.Errorf("before the first merge: %+v", e)
	}
	if g := st.Estimate; g == nil || g.NotEstimated != 1 || g.Why != "not-yet" {
		t.Errorf("global before the first merge: %+v", g)
	}
	sameFinish(t, s, "before the first merge")

	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(first.Name), "fake claude: session") })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: first.Branch, State: "OPEN"})
	s.TypeInto(first.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return len(jobsWith(autoNow(t, s), "awaiting-merge")) == 1 })
	s.CloseIssue("acme/widgets", 3)
	s.CloseIssue("acme/widgets", 1003) // its ticket: the pull request closes it too
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: first.Branch, State: "MERGED"})
	s.WaitFor("merged", func() bool { return len(jobsWith(autoNow(t, s), "merged")) == 1 })
	s.WaitFor("the second job, out of the queue", func() bool {
		st = estimateNow(s)
		return len(jobsWith(autoNow(t, s), "working")) == 1 && st.Repos[0].Estimate.WorkLeft == 1
	})
	e := st.Repos[0].Estimate
	if e == nil || e.Why != "" || e.Rate == nil || *e.Rate <= 0 || !e.RunningOnly || e.WorkLeft != 1 || e.Finish == "" {
		t.Fatalf("after the first merge: %+v", e)
	}
	if g := st.Estimate; g == nil || g.Rate == nil || *g.Rate != *e.Rate || g.Finish != e.Finish || g.NotEstimated != 0 || g.NoRate != 0 {
		t.Errorf("global after the first merge: %+v", g)
	}
	sameFinish(t, s, "Auto on")

	if code, b := s.Post("/api/pause", `{"on":true}`); code != http.StatusOK {
		t.Fatalf("pause: %d %s", code, b)
	}
	st = estimateNow(s)
	if e := st.Repos[0].Estimate; e.Why != "" || !e.PausedRunning || e.RunningOnly || e.Rate == nil || e.Finish == "" {
		t.Errorf("paused: %+v", e)
	}
	if g := st.Estimate; g.Why != "" || g.Finish != st.Repos[0].Estimate.Finish || g.PausedRunning != 1 || g.Paused != 0 {
		t.Errorf("global paused: %+v", g)
	}
	sameFinish(t, s, "paused, its job still running")

	setAuto(t, s, false)
	st = estimateNow(s)
	if e := st.Repos[0].Estimate; e == nil || !e.AutoOff || e.Why != "" || e.Rate != nil || e.JobLength == nil || *e.JobLength < 0 || e.WorkLeft != 1 || e.Finish == "" {
		t.Errorf("Auto off after a merge: %+v", e)
	}
	if g := st.Estimate; g == nil || g.Why != "" || g.Rate != nil || g.AutoOff != 1 || g.Finish != st.Repos[0].Estimate.Finish {
		t.Errorf("global with Auto off after a merge: %+v", g)
	}
	sameFinish(t, s, "Auto off")

	// Turned on again, Auto has no merge yet and so no rate, but the running job has all the work left.
	if code, b := s.Post("/api/pause", `{"on":false}`); code != http.StatusOK {
		t.Fatalf("unpause: %d %s", code, b)
	}
	setAuto(t, s, true)
	st = estimateNow(s)
	if e := st.Repos[0].Estimate; e == nil || !e.RunningOnly || e.Why != "" || e.Rate != nil || e.WorkLeft != 1 || e.Finish == "" {
		t.Errorf("Auto on again, no merge since: %+v", e)
	}
	if g := st.Estimate; g == nil || g.NoRate != 1 || g.NotEstimated != 0 || g.Rate != nil || g.Why != "" || g.Finish != st.Repos[0].Estimate.Finish {
		t.Errorf("global with Auto on again, no merge since: %+v", g)
	}
	sameFinish(t, s, "Auto on again")

	// Once it merges too, the repo has a rate and no work left: the total leaves its rate out.
	second := jobsWith(autoNow(t, s), "working")[0]
	s.WaitFor("the second session", func() bool { return strings.Contains(s.Screen(second.Name), "fake claude: session") })
	s.SetPRs("acme/widgets", testharness.PR{Number: 13, Head: second.Branch, State: "OPEN"})
	s.TypeInto(second.Name, "!stop")
	s.WaitFor("the second awaiting merge", func() bool { return len(jobsWith(autoNow(t, s), "awaiting-merge")) == 1 })
	s.CloseIssue("acme/widgets", 5)
	s.CloseIssue("acme/widgets", 1005)
	s.SetPRs("acme/widgets", testharness.PR{Number: 13, Head: second.Branch, State: "MERGED"})
	s.WaitFor("no work left", func() bool {
		st = estimateNow(s)
		e := st.Repos[0].Estimate
		return e != nil && e.Why == "queue-empty"
	})
	if e := st.Repos[0].Estimate; e.Rate == nil || e.WorkLeft != 0 || e.Finish != "" {
		t.Errorf("no work left: %+v", e)
	}
	if g := st.Estimate; g == nil || g.Rate != nil || g.NoRate != 0 || g.Why != "queue-empty" {
		t.Errorf("global with no work left: %+v", g)
	}
	sameFinish(t, s, "no work left")
}

// A job on the Mac finishes as the repo's merged jobs on the Mac did (30m), not as those on every machine, whose median,
// the typical job length, is 45m with as many of 60m on a worker.
func TestTheFinishGoesByTheJobsOnTheSameMachine(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	s.Kill()
	path := filepath.Join(s.Dir, "state.json")
	st := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var merged []cfstate.Job
	for i := range 5 {
		end := time.Now().UTC().Add(-time.Duration(i+1) * time.Hour)
		for worker, length := range map[string]time.Duration{"": 30 * time.Minute, "pi": time.Hour} {
			id := fmt.Sprintf("m%d%s", i, worker)
			j := cfstate.Job{ID: id, Name: id, Repo: "acme/widgets", Kind: "spec", Numbers: []int{100 + i}, Status: cfstate.Merged, Started: end.Add(-length), Since: end}
			j.Worker = worker
			merged = append(merged, j)
		}
	}
	st["jobs"] = merged
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()

	before := time.Now()
	startWorking(t, s)
	e := estimateNow(s).Repos[0].Estimate
	if e == nil || e.JobLength == nil || *e.JobLength != 45*60 {
		t.Fatalf("estimate: %+v, want a typical job length of 45m", e)
	}
	// The finish may be cut to a second.
	at, err := time.Parse(time.RFC3339, e.Finish)
	if from, to := before.Add(30*time.Minute-time.Second), time.Now().Add(30*time.Minute); err != nil || at.Before(from) || at.After(to) {
		t.Errorf("finish %q (%v), want 30m after the job's start, between %v and %v", e.Finish, err, from, to)
	}
	sameFinish(t, s, "jobs on two machines")
}

// The tmux server going takes every job with it: they fail naming the server, and don't pause Auto, which starts
// work again on a new server.
func TestTheTmuxServerGoingDoesntPauseAuto(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 2, specs(3, 5, 7), testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("two jobs", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 2 })
	running := jobsWith(autoNow(t, s), "working")
	for _, j := range running {
		s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	}
	// A screen check sees the server with both jobs on it, as one would long before a server went for real: a job
	// started after the server was last seen isn't known to have run there (jobs.lostWith).
	time.Sleep(3 * testharness.ScreenCheck)
	if err := s.Tmux.Command(context.Background(), "kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	// Those two by name: Auto starts others the moment a slot frees, and one of those can fail too, so a count of
	// failed jobs can pass 2 between two polls.
	failed := func(name string) *job {
		for _, j := range jobsWith(autoNow(t, s), "failed") {
			if j.Name == name {
				return &j
			}
		}
		return nil
	}
	s.WaitFor("both to fail", func() bool { return failed(running[0].Name) != nil && failed(running[1].Name) != nil })
	for _, r := range running {
		j := failed(r.Name)
		if !strings.Contains(j.Error, "the tmux server stopped") {
			t.Errorf("%s failed with %q, want the tmux server named", j.Name, j.Error)
		}
	}
	s.WaitFor("Auto to start again", func() bool { return len(jobsWith(autoNow(t, s), "working")) > 0 })
	if ps := autoNow(t, s).Repos[0].Pauses; len(ps) != 0 {
		t.Errorf("pauses after the server went: %+v", ps)
	}
}

// Raising the Mac's sessions at once wakes Auto: with a refresh far off, the item waiting for a slot here
// starts at once, so only the change itself can have started it.
func TestRaisingTheMacsSessionsAtOnceStartsTheWaitingItemAtOnce(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 2, specs(3, 5), testharness.Options{Refresh: time.Hour})
	if code, b := s.Post("/api/machine", `{"sessionsAtOnce":1}`); code != http.StatusOK {
		t.Fatalf("machine: %d %s", code, b)
	}
	setAuto(t, s, true)
	s.WaitFor("one job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 1 || len(st.Repos[0].Queue) != 1 {
		t.Fatalf("with the Mac at 1 session at once: jobs %+v, queue %+v", st.Jobs, st.Repos[0].Queue)
	}

	if code, b := s.Post("/api/machine", `{"sessionsAtOnce":2}`); code != http.StatusOK {
		t.Fatalf("machine: %d %s", code, b)
	}
	s.WaitFor("the waiting item's job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 2 })
}
