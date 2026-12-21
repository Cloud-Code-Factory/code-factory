package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A repo's Merge setting is read live: a change applies to its running jobs, not only to jobs started after it.

// setMerge sets a repo's Merge on the page (Ask or Auto).
func setMerge(t *testing.T, s *testharness.Server, repo, merge string) {
	t.Helper()
	mustPost(t, s, "/api/repo", map[string]any{"name": repo, "merge": merge})
}

// timesTyped is how many times line was typed into the job's session.
func timesTyped(s *testharness.Server, sessionID, line string) int {
	n := 0
	for _, l := range s.Typed(sessionID) {
		if l == line {
			n++
		}
	}
	return n
}

// startedIn starts issue #3 of repo and waits for its session.
func startedIn(t *testing.T, s *testharness.Server, repo string) job {
	t.Helper()
	code, j, msg := start(t, s, `{"repo":"`+repo+`","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start %s: %d %q", repo, code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	return j
}

// A job started under Merge Ask whose repo is switched to Auto before its turn ends gets the merge step typed.
func TestSwitchingToMergeAutoAppliesToARunningJobsTurn(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	setMerge(t, s, "acme/widgets", "auto")
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branchOf(s, j.ID), State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the merge step", func() bool { return typed(s, j.SessionID, "/code-factory:merge") })
	s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
}

// A job started under Merge Auto whose repo is switched to Ask before its turn ends waits for the Merge click.
func TestSwitchingToMergeAskAppliesToARunningJobsTurn(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Merge: "auto"}}})
	j := startedIn(t, s, "acme/widgets")
	setMerge(t, s, "acme/widgets", "ask")
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	if typed(s, j.SessionID, "/code-factory:merge") {
		t.Errorf("typed: %q", s.Typed(j.SessionID))
	}
}

// Switching a repo to Auto moves each of its jobs waiting for the Merge click to merging, the merge step typed; a job
// of another repo waits on.
func TestSwitchingToMergeAutoMergesTheJobsWaitingForTheClick(t *testing.T) {
	testharness.Parallel(t)
	issues := withTickets(testharness.Issue{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}})
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{
			{Name: "acme/widgets", Folder: testharness.GitRepo(t)},
			{Name: "acme/gears", Folder: testharness.GitRepo(t)},
		},
		Issues: map[string][]testharness.Issue{"acme/widgets": issues, "acme/gears": issues},
	})
	w, g := startedIn(t, s, "acme/widgets"), startedIn(t, s, "acme/gears")
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: w.Branch, State: "OPEN"})
	s.SetPRs("acme/gears", testharness.PR{Number: 7, Head: g.Branch, State: "OPEN"})
	s.TypeInto(w.Name, "!stop")
	s.TypeInto(g.Name, "!stop")
	s.WaitFor("both awaiting merge", func() bool {
		return jobByID(s, w.ID).Status == "awaiting-merge" && jobByID(s, g.ID).Status == "awaiting-merge"
	})

	setMerge(t, s, "acme/widgets", "auto")
	s.WaitFor("the merge step", func() bool { return typed(s, w.SessionID, "/code-factory:merge") })
	s.WaitFor("merging", func() bool { return jobByID(s, w.ID).Status == "merging" })
	if _, st := status(s, w.ID); len(st.NeedsYou) != 1 || st.NeedsYou[0].Job != g.ID {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	time.Sleep(5 * testharness.Refresh)
	if got := jobByID(s, g.ID).Status; got != "awaiting-merge" || typed(s, g.SessionID, "/code-factory:merge") {
		t.Errorf("the other repo's job: %s, typed %q", got, s.Typed(g.SessionID))
	}
}

// A stuck merge waits on you for its own reason: switching to Auto types nothing into it.
func TestSwitchingToMergeAutoLeavesAStuckMergeAlone(t *testing.T) {
	testharness.Parallel(t)
	s, j, _ := merging(t)
	s.TypeInto(j.Name, `!stop MERGE STUCK: CI still fails after 3 rounds`)
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	setMerge(t, s, "acme/widgets", "auto")
	time.Sleep(5 * testharness.Refresh)
	if got := jobByID(s, j.ID).Status; got != "merge-stuck" || timesTyped(s, j.SessionID, "/code-factory:merge") != 1 {
		t.Errorf("after the switch: %s, typed %q", got, s.Typed(j.SessionID))
	}
}

// A stalled flow waits on you for its own reason: switching to Auto types nothing into it.
func TestSwitchingToMergeAutoLeavesAStalledJobAlone(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.FailPRs("acme/widgets", "HTTP 502: Bad Gateway")
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("stalled", func() bool { return jobByID(s, j.ID).Status == "stalled" })
	setMerge(t, s, "acme/widgets", "auto")
	time.Sleep(5 * testharness.Refresh)
	if got := jobByID(s, j.ID).Status; got != "stalled" || typed(s, j.SessionID, "/code-factory:merge") {
		t.Errorf("after the switch: %s, typed %q", got, s.Typed(j.SessionID))
	}
}

// A job waiting for the click with a prompt on its screen can't take the merge step when its repo switches to Auto:
// it waits on you with its pull request open (pr-open).
func TestSwitchingToMergeAutoBehindAPromptWaitsOnYou(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branchOf(s, j.ID), State: "OPEN"})
	s.TypeInto(j.Name, "!stop-ask")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	setMerge(t, s, "acme/widgets", "auto")
	s.WaitFor("pr open", func() bool { return jobByID(s, j.ID).Status == "pr-open" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 1 || !strings.Contains(st.NeedsYou[0].Why, "couldn't type /code-factory:merge") {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if got := jobByID(s, j.ID); got.PR != 12 {
		t.Errorf("its pull request: %+v", got)
	}
}

// A job whose repo was taken out of the config goes by the Merge it started with.
func TestARemovedReposJobKeepsItsSavedMerge(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Merge: "auto"}}})
	j := startedIn(t, s, "acme/widgets")
	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the merge step", func() bool { return typed(s, j.SessionID, "/code-factory:merge") })
	s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
}
