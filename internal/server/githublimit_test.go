package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// limitedRepo is a repo as the page reads it while GitHub limits requests.
type limitedRepo struct {
	Name         string      `json:"name"`
	Queue        []queueItem `json:"queue"`
	Error        string      `json:"error"`
	QueueReading bool        `json:"queueReading"`
	LimitedUntil string      `json:"limitedUntil"`
	QueueReadAt  string      `json:"queueReadAt"`
	Paused       bool        `json:"paused"`
	Pauses       []pause     `json:"pauses"`
	PullRequests []reviewRow `json:"pullRequests"`
	Labels       []struct {
		Name string `json:"name"`
	} `json:"missingLabels"`
}

type limitedState struct {
	Repos []limitedRepo `json:"repos"`
	Jobs  []job         `json:"jobs"`
}

func limitedNow(s *testharness.Server) (st limitedState) {
	s.StateNow(&st)
	return st
}

// limitFor is GitHub limiting requests, each refusal saying to wait for seconds. A test that wants the wait over at a moment
// of its own takes hours, and restarts the server: the wait is in memory only.
func limitFor(seconds string) *testharness.GitHubRateLimit {
	return &testharness.GitHubRateLimit{Headers: map[string]string{"Retry-After": seconds}}
}

const hours = "7200"

// readsSent is how many reads reached GitHub over HTTP: every call but gh's own.
func readsSent(s *testharness.Server) int { return len(s.Calls()) - len(s.GhRuns()) }

// waiting is whether every repo is shown as waiting for GitHub's rate limit.
func waiting(s *testharness.Server) bool {
	return !slices.ContainsFunc(limitedNow(s).Repos, func(r limitedRepo) bool { return r.LimitedUntil == "" })
}

// limited has GitHub limit s's requests for hours, and returns once a refresh has met the limit.
func limited(t *testing.T, s *testharness.Server) {
	t.Helper()
	s.LimitGitHub(limitFor(hours))
	mustPost(t, s, "/api/refresh", map[string]any{})
	s.WaitFor("the limit", func() bool { return waiting(s) })
	for n := -1; n != readsSent(s); time.Sleep(300 * time.Millisecond) { // those sent together with the refused one
		n = readsSent(s)
	}
}

// refusedForLimit is a click refused because GitHub limits requests, with when it is asked again as a time.
func refusedForLimit(t *testing.T, code int, b []byte) {
	t.Helper()
	var out struct{ Error, LimitedUntil string }
	_ = json.Unmarshal(b, &out)
	until, err := time.Parse(time.RFC3339, out.LimitedUntil)
	if code != http.StatusConflict || !strings.HasPrefix(out.Error, "GitHub is limiting requests for now. Trying again at ") || err != nil || time.Until(until) < time.Hour {
		t.Errorf("refused with %d %s", code, b)
	}
}

// While GitHub limits requests nothing is read from it for any repo, whatever asks: a pass, a refresh, a freed slot, a start,
// a settings change. Each repo keeps the last queue read, with when that was, less what was skipped since, also the one
// whose own last read worked. A start is refused with nothing claimed. Auto starts nothing, and isn't paused.
func TestNoReadReachesGitHubDuringItsRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), SessionsAtOnce: 1},
			{Name: "acme/gears", Folder: testharness.GitRepo(t)}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3, 5, 7), "acme/gears": specs(4)},
		Pulls:  map[string][]testharness.PR{"acme/widgets": {{Number: 20, Title: "By hand", Head: "by-hand", State: "OPEN"}}},
		// Passes go on during the wait.
		Refresh: time.Second,
	})
	setAuto(t, s, true)
	s.WaitFor("Auto's job", func() bool { st := limitedNow(s); return len(st.Jobs) == 1 && st.Jobs[0].Status == "working" })
	s.WaitFor("a queue without it", func() bool { return len(limitedNow(s).Repos[1].Queue) == 2 && len(limitedNow(s).Repos[0].Queue) == 1 })
	limited(t, s)
	before, writes := readsSent(s), len(ghWrites(s))

	mustPost(t, s, "/api/refresh", map[string]any{})
	code, b := s.Post("/api/start", `{"repo":"acme/gears","number":4}`)
	refusedForLimit(t, code, b)
	mustPost(t, s, "/api/skip", map[string]any{"repo": "acme/widgets", "kind": "spec", "number": 7})
	if got := len(ghWrites(s)); got != writes {
		t.Errorf("%d issue edits and comments after a refused start, %d before", got, writes)
	}
	mustPost(t, s, "/api/stop", map[string]any{"id": limitedNow(s).Jobs[0].ID}) // Auto's one slot is free, with #5 ready
	time.Sleep(3 * time.Second)                                                 // passes

	if got := readsSent(s); got != before {
		t.Errorf("%d reads reached GitHub during the wait: %q", got-before, s.Calls())
	}
	st := limitedNow(s)
	if len(st.Jobs) != 1 {
		t.Errorf("jobs: %+v", st.Jobs)
	}
	for _, r := range st.Repos {
		at, err := time.Parse(time.RFC3339, r.QueueReadAt)
		if r.Error != "" || r.QueueReading || err != nil || time.Since(at) > 5*time.Minute || r.Paused || len(r.Pauses) != 0 {
			t.Errorf("%+v", r)
		}
	}
	w := st.Repos[1] // sorted by name
	if len(w.Queue) != 1 || w.Queue[0].Number != 5 || len(w.PullRequests) != 1 || w.PullRequests[0].Number != 20 {
		t.Errorf("the queue kept: %+v, pull requests %+v", w.Queue, w.PullRequests)
	}

	// The wait is in memory only: after a restart GitHub is asked again. With no queue read since, only the limit is shown.
	s.Restart()
	s.WaitFor("the limit, met again", func() bool { return waiting(s) })
	for _, r := range limitedNow(s).Repos {
		if r.QueueReadAt != "" || len(r.Queue) != 0 || r.Error != "" || r.QueueReading {
			t.Errorf("after a restart: %+v", r)
		}
	}
}

// A pass runs as the wait ends, long before the next refresh, and one that works takes the message away.
func TestAPassFollowsGitHubsRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Refresh: time.Hour})
	s.WaitFor("the queue", func() bool { return len(limitedNow(s).Repos[0].Queue) == 1 })
	s.LimitGitHub(limitFor("2"))
	mustPost(t, s, "/api/refresh", map[string]any{})
	s.WaitFor("the limit", func() bool { return waiting(s) })
	s.AddIssue("acme/widgets", testharness.Issue{Number: 6, Title: "New", Labels: []string{"ready-for-agent"}})
	s.LimitGitHub(nil)
	s.WaitFor("a pass", func() bool {
		r := limitedNow(s).Repos[0]
		return len(r.Queue) == 2 && r.LimitedUntil == "" && r.QueueReadAt == "" && r.Error == ""
	})
}

// gh's own calls are still tried during the wait: a label is created, and no longer said to be missing.
func TestGhStillWritesDuringTheRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Labels: map[string][]string{"acme/widgets": {"ready-for-agent"}}})
	missing := func() int { return len(limitedNow(s).Repos[0].Labels) }
	s.WaitFor("the missing labels", func() bool { return missing() > 0 })
	limited(t, s)
	was, name := missing(), limitedNow(s).Repos[0].Labels[0].Name
	mustPost(t, s, "/api/labels", map[string]string{"repo": "acme/widgets", "name": name})
	if !slices.ContainsFunc(s.GhRuns(), func(c []string) bool {
		return len(c) > 2 && c[0] == "label" && c[1] == "create" && slices.Contains(c, name)
	}) {
		t.Errorf("no label created: %q", s.GhRuns())
	}
	if got := missing(); got != was-1 {
		t.Errorf("%d labels missing after one of %d was created", got, was)
	}
}

// Merge in a review terminal reads the pull request first, so it is refused during the wait, with nothing typed.
func TestMergeInAReviewTerminalIsRefusedDuringTheRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s, rt, _, _ := reviewed(t, testharness.Options{}, gears)
	limited(t, s)
	code, b := clickMerge(t, s, rt.ID)
	refusedForLimit(t, code, b)
	if n := mergesTyped(s); n != 0 {
		t.Errorf("%d merges typed", n)
	}
	code, b = s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","pullRequest":21}`)
	refusedForLimit(t, code, b)
}

// A job whose turn ends while GitHub limits requests isn't stalled: it keeps its status over the wait, and over a restart
// during it, and then takes its next step with nobody acting. Its own read may be the one that meets the limit.
func TestAJobsNextStepWaitsForGitHubsRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.LimitGitHub(limitFor(hours)) // no refresh: the job's read meets it
	s.TypeInto(j.Name, "!stop")
	stays := func(when string) {
		t.Helper()
		s.WaitFor("the turn's end "+when, func() bool { got, _ := status(s, j.ID); return got == "turn-ended" })
		time.Sleep(5 * testharness.ScreenCheck)
		if got, st := status(s, j.ID); got != "turn-ended" || len(st.NeedsYou) != 0 {
			t.Errorf("%s: %s, needs you %+v", when, got, st.NeedsYou)
		}
		if typed(s, j.SessionID, "/code-factory:pull-request") {
			t.Errorf("%s: a step was typed", when)
		}
	}
	stays("during the wait")
	s.Restart()
	stays("after a restart during the wait")
	s.LimitGitHub(nil)
	s.Restart()
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.WaitFor("working on it", func() bool { got, _ := status(s, j.ID); return got == "working" })
}

// The same with no restart, once the wait is over, for the read of a spec's sub-issues behind a report of nothing to build.
func TestAReportOfNothingToBuildWaitsForGitHubsRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	l := limitFor("2")
	l.On = "sub_issues"
	s.LimitGitHub(l)
	s.TypeInto(j.Name, "!stop Looked at it.\\n\\nNOTHING TO BUILD (#3): merged by hand in #9")
	met := func() bool {
		return slices.ContainsFunc(s.Calls(), func(c []string) bool { return strings.Contains(strings.Join(c, " "), "sub_issues") })
	}
	s.WaitFor("the read of its sub-issues", met)
	for range 10 {
		if got, _ := nothingNow(s, j.ID); got.Status == "stalled" {
			t.Fatalf("stalled: %+v", got)
		}
		time.Sleep(testharness.ScreenCheck)
	}
	s.LimitGitHub(nil)
	s.WaitFor("nothing to build", func() bool { got, _ := nothingNow(s, j.ID); return got.Status == "nothing-to-build" })
}

// numbersNow are the numbers in the one repo's queue as the page shows it.
func numbersNow(s *testharness.Server) (out []int) {
	for _, it := range limitedNow(s).Repos[0].Queue {
		out = append(out, it.Number)
	}
	return out
}

// During the wait an item can be skipped and is back once it is unskipped. A change of the settings that choose the queue takes
// the old one off the card: only the limit is shown.
func TestTheQueueShownDuringTheRateLimitFollowsClicks(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{})
	s.WaitFor("the queue", func() bool { return len(numbersNow(s)) == 2 })
	limited(t, s)
	item := map[string]any{"repo": "acme/widgets", "kind": "spec", "number": 3}
	mustPost(t, s, "/api/skip", item)
	if got := numbersNow(s); !slices.Equal(got, []int{5}) {
		t.Errorf("after a skip: %v", got)
	}
	mustPost(t, s, "/api/unskip", item)
	if got := numbersNow(s); !slices.Equal(got, []int{3, 5}) {
		t.Errorf("after its unskip: %v", got)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "onlyAssignedToMe": true})
	if r := limitedNow(s).Repos[0]; r.LimitedUntil == "" || r.QueueReadAt != "" || len(r.Queue) != 0 || r.Error != "" {
		t.Errorf("after other settings: %+v", r)
	}
}

// Once the wait is over and until its repo is read again, a card gives no time that is past: it says when its queue was read.
func TestAfterTheRateLimitTheQueueIsBeingReadAgain(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Refresh: time.Hour})
	s.WaitFor("the queue", func() bool { return len(numbersNow(s)) == 1 })
	s.LimitGitHub(limitFor("3"))
	mustPost(t, s, "/api/refresh", map[string]any{})
	s.WaitFor("the limit", func() bool { return waiting(s) })
	s.LimitGitHub(nil)
	release := s.HoldGh()
	s.WaitFor("the wait's end", func() bool { return !waiting(s) })
	if r := limitedNow(s).Repos[0]; r.QueueReadAt == "" || len(r.Queue) != 1 || r.Error != "" || r.QueueReading {
		t.Errorf("before the read: %+v", r)
	}
	release()
	s.WaitFor("the read", func() bool { r := limitedNow(s).Repos[0]; return r.QueueReadAt == "" && len(r.Queue) == 1 })
}

// The search for reviews asked of your teams can be the read that meets the limit: it is then on the whole read.
func TestTheRateLimitOnTheTeamsReadIsOnTheRepo(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{Me: "alex", MyTeams: []string{"gears"}},
		testharness.PR{Number: 20, Head: "a", Author: "sam", ReviewerTeams: []string{"gears"}})
	mine := func() []int { return mineNumbers(pullsNow(t, s).PullRequests) }
	s.WaitFor("the team's pull request", func() bool { return slices.Equal(mine(), []int{20}) })
	l := limitFor(hours)
	l.On = "review-requested"
	s.LimitGitHub(l)
	mustPost(t, s, "/api/refresh", map[string]any{})
	s.WaitFor("the limit", func() bool { return waiting(s) })
	if r := limitedNow(s).Repos[0]; r.QueueReadAt == "" || r.Error != "" || !slices.Equal(mine(), []int{20}) {
		t.Errorf("during the wait: %+v, mine %v", r, mine())
	}
}

// Start triage goes on during the wait, and gh assigns the issue to the login already known. After a restart none is: the
// notice says why the issue wasn't assigned, without a time in the Mac's own zone.
func TestStartTriageAssignsDuringTheRateLimit(t *testing.T) {
	testharness.Parallel(t)
	s, _ := assignServer(t, true)
	triageNow(t, s)
	limited(t, s)
	before := readsSent(s)
	startTriage(t, s, "1")
	if got := s.Assignees("acme/widgets", 1); !slices.Equal(got, []string{"alex"}) {
		t.Errorf("#1 is assigned to %q", got)
	}
	if got := readsSent(s); got != before {
		t.Errorf("%d reads reached GitHub", got-before)
	}
	s.AddIssue("acme/widgets", testharness.Issue{Number: 5, Title: "Also nobody's", Labels: []string{"needs-triage"}})
	s.Restart()
	s.WaitFor("the limit, met again", func() bool { return waiting(s) })
	startTriage(t, s, "5")
	ns := terminalNotices(s)
	if got := ns[len(ns)-1]; got != "#5 wasn't assigned to you: GitHub is limiting requests for now" {
		t.Errorf("notice %q", got)
	}
	code, b := s.Post("/api/skip", `{"repo":"acme/widgets","kind":"spec","number":3}`)
	refusedForLimit(t, code, b)
}
