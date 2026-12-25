package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const specBody = "## Problem Statement\n\nx\n\n## User Stories\n\n1. y\n\n## Implementation Decisions\n\n- z\n"

const noTicketsYet = "a spec with no tickets yet: split it with /to-tickets"

func unsplit(n int, blockedBy ...int) testharness.Issue {
	is := ready(n)
	is.Body, is.BlockedBy = specBody, blockedBy
	return is
}

type anywayState struct {
	Repos []struct {
		Queue []struct {
			Number   int  `json:"number"`
			Settling bool `json:"settling"`
		} `json:"queue"`
		Held []struct {
			Number      int  `json:"number"`
			StartAnyway bool `json:"startAnyway"`
		} `json:"held"`
	} `json:"repos"`
}

// startAnyways are the issues held out that offer Start anyway.
func startAnyways(s *testharness.Server) []int {
	var st anywayState
	s.GetJSON("/api/state", &st)
	var ns []int
	for _, h := range st.Repos[0].Held {
		if h.StartAnyway {
			ns = append(ns, h.Number)
		}
	}
	return ns
}

// A ready issue that reads as a spec and has no sub-issues is held out, and so is what it blocks. One with a single
// heading, one whose sub-issues are all closed, and one that isn't ready are treated as any other issue.
func TestASpecWithNoTicketsYetIsHeldOut(t *testing.T) {
	testharness.Parallel(t)
	oneHeading, fenced, split, notReady := ready(12), ready(13), unsplit(14), unsplit(16)
	oneHeading.Body = "## User Stories\n"
	fenced.Body = "```\n" + specBody + "```\n"
	split.SubIssues = []int{15}
	notReady.Labels = nil
	s := issuesRepo(t, []testharness.Issue{
		unsplit(10), ready(11), oneHeading, fenced, split, {Number: 15, Title: "Done", State: "CLOSED"}, notReady,
		{Number: 17, Title: "Issue 17", Labels: []string{"ready-for-agent"}, BlockedBy: []int{10}},
		unsplit(18, 16),
	}, testharness.Options{})
	q, held := queueOf(t, s)
	if got := groups(q); len(q) != 1 || len(got) != 1 || !slices.Equal(got[0], []int{11, 12, 13, 14}) {
		t.Errorf("queue %+v, want one group of #11 to #14", q)
	}
	want := []heldIssue{
		{10, "Issue 10", noTicketsYet},
		{17, "Issue 17", "blocked by #10, which is a spec with no tickets yet"},
		{18, "Issue 18", noTicketsYet + ". It is also blocked by #16"},
	}
	if !slices.Equal(held, want) {
		t.Errorf("held %+v, want %+v", held, want)
	}
	// #18's session would find it blocked, and build nothing.
	if got := startAnyways(s); !slices.Equal(got, []int{10}) {
		t.Errorf("Start anyway on %v, want #10 alone", got)
	}
}

// Auto never starts a spec with no tickets yet; Start anyway does, as an issue job of its own.
func TestStartAnywayStartsASpecWithNoTicketsYet(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 2, []testharness.Issue{unsplit(10), ready(11), unsplit(12, 13), {Number: 13, Title: "Open"}}, testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("#11's job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 1 || !slices.Equal(st.Jobs[0].Numbers, []int{11}) {
		t.Fatalf("Auto started %+v, want #11 alone", st.Jobs)
	}

	if code, _, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[10]}`); code != http.StatusConflict {
		t.Errorf("a plain start: %d %q, want refused", code, msg)
	}
	for _, numbers := range []string{"[12]", "[13]", "[10,12]", "[]"} {
		if code, _, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":`+numbers+`,"anyway":true}`); code != http.StatusConflict {
			t.Errorf("start %s anyway: %d %q, want refused", numbers, code, msg)
		}
	}
	code, j, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[10],"anyway":true}`)
	if code != http.StatusOK || j.Kind != "issues" || !slices.Equal(j.Numbers, []int{10}) {
		t.Fatalf("start anyway: %d %q %+v", code, msg, j)
	}
	s.WaitFor("its prompt", func() bool {
		return slices.ContainsFunc(s.ClaudeRuns(), func(c testharness.ClaudeCall) bool {
			return strings.Contains(strings.Join(c.Args, " "), "/code-factory:implement-issues 10 ")
		})
	})
}

// Once it is split, its tickets decide, as for any spec.
func TestASpecSplitIntoTicketsIsNoLongerHeldForThem(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{unsplit(10)}, testharness.Options{})
	if _, held := queueOf(t, s); len(held) != 1 {
		t.Fatalf("held %+v, want #10", held)
	}
	s.AddIssue("acme/widgets", ready(11))
	s.SetSubIssues("acme/widgets", 10, 11)
	s.WaitFor("spec #10 queued", func() bool {
		q, held := queueOf(t, s)
		return len(held) == 0 && len(q) == 1 && q[0].Kind == "spec" && q[0].Number == 10
	})
}

// Auto leaves a spec alone until 5 minutes after its newest open ticket was created, whatever that ticket's labels,
// starts other items meanwhile, and starts it after; a restart changes nothing. The time is GitHub's.
func TestAutoWaitsForASpecsTicketsToSettle(t *testing.T) {
	testharness.Parallel(t)
	const left = 8 * time.Second
	settles := time.Now().Add(left)
	spec, old, fresh := ready(3), ready(4), ready(5)
	spec.SubIssues = []int{4, 5}
	fresh.Labels, fresh.Created = nil, settles.Add(-5*time.Minute)
	s := autoRepo(t, 2, []testharness.Issue{spec, old, fresh, ready(20)}, testharness.Options{})
	settling := func() bool {
		var st anywayState
		s.GetJSON("/api/state", &st)
		return slices.ContainsFunc(st.Repos[0].Queue, func(it struct {
			Number   int  `json:"number"`
			Settling bool `json:"settling"`
		}) bool {
			return it.Number == 3 && it.Settling
		})
	}
	if !settling() {
		t.Fatal("spec #3 isn't in the queue, settling")
	}
	setAuto(t, s, true)
	s.WaitFor("#20's job", func() bool { return len(autoNow(t, s).Jobs) == 1 })
	s.Restart()
	s.WaitFor("spec #3's job", func() bool { return len(autoNow(t, s).Jobs) == 2 })
	for _, j := range autoNow(t, s).Jobs {
		if j.Kind == "spec" && time.Now().Before(settles.Truncate(time.Second)) {
			t.Errorf("spec #3 started %s early", time.Until(settles))
		}
	}
}

// Start by hand doesn't wait for a spec's tickets to settle.
func TestStartByHandSkipsTheSettling(t *testing.T) {
	testharness.Parallel(t)
	is := specOf(ready(3), 4)
	is[1].Created = time.Now()
	s := issuesRepo(t, is, testharness.Options{})
	if code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK || j.Kind != "spec" {
		t.Fatalf("start: %d %q %+v", code, msg, j)
	}
}
