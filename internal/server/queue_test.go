package server_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func TestMain(m *testing.M) { testharness.Main(m) }

type queueItem struct {
	Kind   string `json:"kind"`
	Number int    `json:"number"`
	Title  string `json:"title"`
}

type state struct {
	Repos []struct {
		Name  string      `json:"name"`
		Queue []queueItem `json:"queue"`
		Error string      `json:"error"`
	} `json:"repos"`
}

// A repo's queue holds its open specs with a ticket that can start and not in-progress, whether or not the spec itself
// is labelled ready-for-agent, oldest first, then its issue groups (groups_test.go).
func TestQueueListsUnclaimedSpecsWithAReadyTicket(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Issues: map[string][]testharness.Issue{"acme/widgets": withTickets(
			testharness.Issue{Number: 7, Title: "Spec: newer", Labels: []string{"ready-for-agent"}},
			testharness.Issue{Number: 3, Title: "Spec: older", Labels: []string{"ready-for-agent"}},
			testharness.Issue{Number: 5, Title: "Spec: claimed", Labels: []string{"ready-for-agent", "in-progress"}},
			testharness.Issue{Number: 6, Title: "Spec: not labelled"},
			testharness.Issue{Number: 8, Title: "Spec: closed", State: "CLOSED", Labels: []string{"ready-for-agent"}},
			testharness.Issue{Number: 9, Title: "An issue", Labels: []string{"ready-for-agent"}},
		)},
	})
	var st state
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 || st.Repos[0].Name != "acme/widgets" {
		t.Fatalf("repos: %+v", st.Repos)
	}
	want := []queueItem{{"spec", 3, "Spec: older"}, {"spec", 6, "Spec: not labelled"}, {"spec", 7, "Spec: newer"}, {"issues", 0, ""}}
	got := st.Repos[0].Queue
	if len(got) != len(want) {
		t.Fatalf("queue %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("queue[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A repo whose gh call fails shows why, and the other repos still show their queues.
func TestQueueShowsAGhFailure(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/gone", Folder: t.TempDir()}, {Name: "acme/widgets", Folder: t.TempDir()}},
		Issues: map[string][]testharness.Issue{"acme/widgets": withTickets(
			testharness.Issue{Number: 1, Title: "Spec: one", Labels: []string{"ready-for-agent"}},
		)},
		GhFailures: map[string]string{"acme/gone": "GraphQL: Could not resolve to a Repository with the name 'acme/gone'."},
	})
	var st state
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 2 {
		t.Fatalf("repos: %+v", st.Repos)
	}
	if gone := st.Repos[0]; gone.Name != "acme/gone" || !strings.Contains(gone.Error, "Could not resolve") || len(gone.Queue) != 0 {
		t.Errorf("the failing repo: %+v", gone)
	}
	if ok := st.Repos[1]; ok.Error != "" || len(ok.Queue) != 1 || ok.Queue[0].Number != 1 {
		t.Errorf("the other repo: %+v", ok)
	}
}

// issueLists is how many times the server listed a repo's issues from GitHub so far.
func issueLists(s *testharness.Server) int {
	n := 0
	for _, c := range s.Calls() {
		if len(c) >= 3 && c[0] == "api" && strings.HasPrefix(c[2], "repos/") && strings.Contains(c[2], "/issues?state=open") {
			n++
		}
	}
	return n
}

// The page looks at the queue every few seconds; GitHub is read on the refresh, and after a change made here (a
// skip, a start, a repo's settings), not on every look.
func TestTheQueueIsReadOnTheRefreshNotOnEveryLook(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:   []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Issues:  map[string][]testharness.Issue{"acme/widgets": withTickets(testharness.Issue{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}})},
		Refresh: time.Hour,
	})
	queue := func() []int {
		var st state
		s.GetJSON("/api/state", &st)
		var ns []int
		for _, it := range st.Repos[0].Queue {
			ns = append(ns, it.Number)
		}
		return ns
	}
	if got := queue(); !slices.Equal(got, []int{3}) {
		t.Fatalf("queue %v", got)
	}
	time.Sleep(500 * time.Millisecond) // the refresh made at start finishes
	reads := issueLists(s)
	for range 5 {
		queue()
	}
	if n := issueLists(s); n != reads {
		t.Errorf("5 looks at the queue read GitHub %d more times", n-reads)
	}

	for _, is := range withTickets(testharness.Issue{Number: 5, Title: "Spec: levers", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/widgets", is)
	}
	if got := queue(); !slices.Equal(got, []int{3}) {
		t.Errorf("queue before the refresh %v", got)
	}
	if code, b := s.Post("/api/skip", `{"repo":"acme/widgets","number":3}`); code != 200 {
		t.Fatalf("skip: %d %s", code, b)
	}
	if got := queue(); !slices.Equal(got, []int{5}) {
		t.Errorf("queue after a skip %v", got)
	}
}
