package server_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const colimaBack = "tell me once Colima is back"

// needsYouNotes is how many notifications said job j needs you.
func needsYouNotes(s *testharness.Server, j job) int {
	n := 0
	for _, note := range s.Notifications() {
		if strings.Contains(strings.Join(note, " "), j.Name+" needs you") {
			n++
		}
	}
	return n
}

// keepsWaitingFor waits until job j waits in status for why, then checks that it goes on waiting through several screen checks,
// in Needs you, with its slot, claim and window, notified once more than before, and with nothing typed meanwhile.
func keepsWaitingFor(t *testing.T, s *testharness.Server, j job, status, why string, before int) {
	t.Helper()
	s.WaitFor(status, func() bool { return jobByID(s, j.ID).Status == status })
	lines := len(s.Typed(j.SessionID))
	time.Sleep(8 * testharness.ScreenCheck)
	got, st := nothingNow(s, j.ID)
	if got.Status != status || got.Waiting != why || got.Failed || !got.Live || !got.WaitsOnYou {
		t.Fatalf("job: %+v, want %s for %q", got, status, why)
	}
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != why {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if st.Repos[0].SlotsHeld != 1 {
		t.Errorf("slots held: %d, want 1", st.Repos[0].SlotsHeld)
	}
	if released(s, "3") || !slices.Contains(windowNames(t, s, false), j.Name) {
		t.Error("its claim or its window went")
	}
	if n := needsYouNotes(s, j) - before; n != 1 {
		t.Errorf("%d notifications for this wait, want 1", n)
	}
	if now := len(s.Typed(j.SessionID)); now != lines {
		t.Errorf("typed while it waited: %q", s.Typed(j.SessionID)[lines:])
	}
}

// A session that stops for you after its work waits in Needs you with what it asked. Answered, it works again, and its
// next turn's end gets the pull request step, where a report or a question waits too; one with neither fails.
func TestASessionThatStopsForYouWaitsForYourAnswer(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, `!stop All committed.\n\nWAITING FOR YOU: `+colimaBack)
	keepsWaitingFor(t, s, j, "needs-you", colimaBack, 0)
	if typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Fatal("the pull request step was typed over the wait")
	}

	s.TypeInto(j.Name, "it is back")
	s.WaitFor("working", func() bool { return jobByID(s, j.ID).Status == "working" })
	s.TypeInto(j.Name, "!stop Shall I open it?") // no report: a work turn's question gets the step all the same
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.WaitFor("working on it", func() bool { return jobByID(s, j.ID).Status == "working" })

	s.TypeInto(j.Name, "!stop WAITING FOR YOU: which base branch")
	keepsWaitingFor(t, s, j, "needs-you", "which base branch", 1)
	// Answers whose turns are over at once: no screen check sees the session busy.
	s.TypeInto(j.Name, `!stop Merged the ticket.\n\nShall I run the tests now?`)
	s.WaitFor("the question", func() bool { got, _ := nothingNow(s, j.ID); return got.Waiting == "Shall I run the tests now?" })
	keepsWaitingFor(t, s, j, "needs-you", "Shall I run the tests now?", 2)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	if got := jobByID(s, j.ID); !strings.Contains(got.Error, "no pull request from ") || !released(s, "3") {
		t.Errorf("job: %+v", got)
	}
}

// With its pull request open, a session that stops for you leaves the job PR open with what it asked, whatever the repo's
// Merge, and nothing is typed; an answer, however short its turn, moves it on as Merge says.
func TestASessionThatStopsForYouWithItsPullRequestOpen(t *testing.T) {
	testharness.Parallel(t)
	for merge, next := range map[string]string{"ask": "awaiting-merge", "auto": "merging"} {
		t.Run(merge, func(t *testing.T) {
			testharness.Parallel(t)
			s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Merge: merge}}})
			code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
			if code != 200 {
				t.Fatalf("start: %d %q", code, msg)
			}
			s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
			s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
			s.TypeInto(j.Name, "!stop WAITING FOR YOU: "+colimaBack)
			keepsWaitingFor(t, s, j, "pr-open", colimaBack, 0)
			if got := jobByID(s, j.ID); got.PR != 12 || !got.CanMerge || typed(s, j.SessionID, "/code-factory:merge") {
				t.Errorf("job: %+v, typed %q", got, s.Typed(j.SessionID))
			}
			s.TypeInto(j.Name, "it is back")
			s.WaitFor("working", func() bool { return jobByID(s, j.ID).Status == "working" })
			s.TypeInto(j.Name, "!stop WAITING FOR YOU: one more thing")
			keepsWaitingFor(t, s, j, "pr-open", "one more thing", 1)
			s.TypeInto(j.Name, "!stop")
			s.WaitFor(next, func() bool { return jobByID(s, j.ID).Status == next })
		})
	}
}

// The Merge click still works on a job that waits for your answer with its pull request open.
func TestTheMergeClickOnAJobWaitingForYourAnswer(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branchOf(s, j.ID), State: "OPEN"})
	s.TypeInto(j.Name, "!stop WAITING FOR YOU: "+colimaBack)
	s.WaitFor("PR open", func() bool { return jobByID(s, j.ID).Status == "pr-open" })
	if code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`); code != 200 {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.WaitFor("the merge step", func() bool { return typed(s, j.SessionID, "/code-factory:merge") })
	if got, st := status(s, j.ID); got != "merging" || len(st.NeedsYou) != 0 {
		t.Errorf("after the click: %q %+v", got, st.NeedsYou)
	}
}

// A resumed job whose pull request step ends on a question waits for the answer too, rather than stall with a reason that
// doesn't say what it asked.
func TestAResumedJobThatEndsOnAQuestionWaitsForYou(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumedJob(t)
	s.TypeInto(j.Name, "!stop WAITING FOR YOU: "+colimaBack)
	s.WaitFor("the wait", func() bool {
		got, _ := nothingNow(s, j.ID)
		return got.Status == "needs-you" && got.Waiting == colimaBack
	})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return jobByID(s, j.ID).Status == "working" })
	s.TypeInto(j.Name, "!stop Shall I go on without it?")
	s.WaitFor("the question", func() bool {
		got, _ := nothingNow(s, j.ID)
		return got.Status == "needs-you" && got.Waiting == "Shall I go on without it?"
	})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("stalled", func() bool { return jobByID(s, j.ID).Status == "stalled" })
}
