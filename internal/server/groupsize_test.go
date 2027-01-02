package server_test

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Issues per group and implementers at once.

// With issues per group 2, six ready unblocked issues make three groups of two.
func TestIssuesPerGroupSetsTheGroupSize(t *testing.T) {
	testharness.Parallel(t)
	var issues []testharness.Issue
	for n := 10; n <= 15; n++ {
		issues = append(issues, ready(n))
	}
	s := issuesRepo(t, issues, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets",
		Folder: testharness.GitRepo(t), IssuesPerGroup: 2}}})
	q, _ := queueOf(t, s)
	want := [][]int{{10, 11}, {12, 13}, {14, 15}}
	if got := groups(q); !equalGroups(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
}

// Blockers still join a group up to twice issues per group, and a chain longer than that is cut, the rest held out
// with the same reason as before.
func TestIssuesPerGroupCapsAtTwiceIt(t *testing.T) {
	testharness.Parallel(t)
	// #1 is blocked by #2, #2 by #3, ... #6 by nothing: a chain of 6.
	var issues []testharness.Issue
	for n := 1; n <= 6; n++ {
		is := ready(n)
		if n < 6 {
			is.BlockedBy = []int{n + 1}
		}
		issues = append(issues, is)
	}
	s := issuesRepo(t, issues, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets",
		Folder: testharness.GitRepo(t), IssuesPerGroup: 2}}})
	q, held := queueOf(t, s)
	if got, want := groups(q), [][]int{{6, 5, 4, 3}}; !equalGroups(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
	if len(held) != 2 || held[0].Number != 1 || held[1].Number != 2 || held[1].Reason != "waits for #3, in an earlier group" {
		t.Errorf("held: %+v", held)
	}
}

// Changing issues per group in Settings reads the queue again with the new size, and the setting survives a restart;
// a value outside 1 to 10 is refused, saying so.
func TestEditIssuesPerGroup(t *testing.T) {
	testharness.Parallel(t)
	var issues []testharness.Issue
	for n := 10; n <= 15; n++ {
		issues = append(issues, ready(n))
	}
	s := issuesRepo(t, issues, testharness.Options{})
	if q, _ := queueOf(t, s); !equalGroups(groups(q), [][]int{{10, 11, 12, 13, 14}, {15}}) {
		t.Fatalf("default groups: %v", groups(q))
	}
	if got := repoIssuesPerGroup(t, s); got != 5 {
		t.Errorf("issues per group shown before the edit: %d, want 5", got)
	}
	// A Settings save sends back the 5 it was shown: an unset value stays unset, following the default.
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "issuesPerGroup": 5})
	if b, err := os.ReadFile(s.ConfigPath); err != nil || strings.Contains(string(b), "issuesPerGroup") {
		t.Errorf("a save of the default pinned it: %v %s", err, b)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "issuesPerGroup": 3})
	want := [][]int{{10, 11, 12}, {13, 14, 15}}
	if q, _ := queueOf(t, s); !equalGroups(groups(q), want) {
		t.Errorf("after the edit: %v, want %v", groups(q), want)
	}
	s.Restart()
	if q, _ := queueOf(t, s); !equalGroups(groups(q), want) || repoIssuesPerGroup(t, s) != 3 {
		t.Errorf("after a restart: %v, issues per group %d", groups(q), repoIssuesPerGroup(t, s))
	}
	for _, n := range []int{0, 11, -1} {
		code, b := s.Post("/api/repo", `{"name":"acme/widgets","issuesPerGroup":`+strconv.Itoa(n)+`}`)
		if code != http.StatusBadRequest || !strings.Contains(string(b), "issues per group") || !strings.Contains(string(b), "1 to 10") {
			t.Errorf("issues per group %d: %d %s", n, code, b)
		}
	}
}

func repoIssuesPerGroup(t *testing.T, s *testharness.Server) int {
	t.Helper()
	var st struct {
		Repos []struct {
			IssuesPerGroup int `json:"issuesPerGroup"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos: %+v", st.Repos)
	}
	return st.Repos[0].IssuesPerGroup
}

// A job on the Mac tells its session the Mac's implementers at once.
func TestAJobIsToldThisMachinesImplementers(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{MachineImplementers: 7})
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	a := s.ClaudeRuns()[0].Args
	if got := a[len(a)-1]; got != "/code-factory:implement-spec 3 --ready ready-for-agent --human ready-for-human --waiting waiting --implementers 7" {
		t.Errorf("first prompt %q", got)
	}
}

// A job on a worker tells its session the worker's implementers at once, not the Mac's.
func TestAJobOnAWorkerIsToldItsImplementers(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{MachineImplementers: 7,
		Workers: []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 2, ImplementersAtOnce: 3}}})
	startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	a := s.ClaudeRuns()[0].Args
	if got := a[len(a)-1]; !strings.HasSuffix(got, " --implementers 3") || !strings.HasPrefix(got, "/code-factory:implement-spec 3 ") {
		t.Errorf("first prompt %q", got)
	}
}
