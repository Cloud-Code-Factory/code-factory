package server_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// loginLookups are how many times gh was asked which login it is signed in as.
func loginLookups(s *testharness.Server) int {
	n := 0
	for _, c := range s.Calls() {
		if slices.Equal(c, []string{"api", "user"}) {
			n++
		}
	}
	return n
}

// loginServer is two repos, acme/widgets set to "only assigned to me", each with issue #1 of alex's and #2 of robin's, ready
// and waiting for triage as #3 and #4.
func loginServer(t *testing.T, o testharness.Options) *testharness.Server {
	t.Helper()
	issues := []testharness.Issue{
		{Number: 1, Title: "Alex's", Assignees: []string{"alex"}, Labels: []string{"ready-for-agent"}},
		{Number: 2, Title: "Robin's", Assignees: []string{"robin"}, Labels: []string{"ready-for-agent"}},
		{Number: 3, Title: "Alex's to triage", Author: "alex", Labels: []string{"needs-triage"}},
		{Number: 4, Title: "Robin's to triage", Author: "robin", Labels: []string{"needs-triage"}},
	}
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), OnlyAssignedToMe: true},
		{Name: "acme/gears", Folder: testharness.GitRepo(t)}}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": issues, "acme/gears": issues}
	return testharness.Start(t, o)
}

// goesBy checks whose issues are queued in acme/widgets (picked) and Mine in both repos' triage queues (mine).
func goesBy(t *testing.T, s *testharness.Server, picked, mine int) {
	t.Helper()
	var st struct {
		Repos []struct {
			Name   string        `json:"name"`
			Error  string        `json:"error"`
			Queue  []groupItem   `json:"queue"`
			Triage []triageIssue `json:"triage"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	for _, r := range st.Repos {
		if r.Error != "" {
			t.Errorf("%s: error %q", r.Name, r.Error)
		}
		if got := triageMine(r.Triage); !slices.Equal(got, []int{mine}) {
			t.Errorf("%s: Mine %v, want [%d]", r.Name, got, mine)
		}
		if r.Name != "acme/widgets" {
			continue
		}
		var queued []int
		for _, it := range r.Queue {
			queued = append(queued, groupNumbers(it)...)
		}
		if !slices.Equal(queued, []int{picked}) {
			t.Errorf("%s: queue %v, want [%d]", r.Name, queued, picked)
		}
	}
}

// Every repo's reads, pass after pass, go by one lookup of gh's login.
func TestTheLoginIsLookedUpOnceForAllReposAndReads(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex"})
	goesBy(t, s, 1, 3)
	passes(s)
	passes(s)
	if n := loginLookups(s); n != 1 {
		t.Errorf("%d login lookups, want 1", n)
	}
}

// A change of login in gh is picked up by Refresh, with one more lookup, for "only assigned to me" and Mine alike.
func TestRefreshLooksTheLoginUpAgain(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex", Refresh: time.Hour})
	goesBy(t, s, 1, 3)
	refreshNow(t, s) // past the first pass, which may still be reading
	before := loginLookups(s)
	s.SetMe("robin")
	refreshNow(t, s)
	goesBy(t, s, 2, 4)
	if n := loginLookups(s) - before; n != 1 {
		t.Errorf("Refresh made %d login lookups, want 1", n)
	}
}

// Once GitHub refuses gh's sign-in, the login is looked up again, as another one may be signed in since: no Refresh is
// needed.
func TestARefusedSignInLooksTheLoginUpAgain(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex"})
	goesBy(t, s, 1, 3)
	s.RefuseSignIn(true)
	s.WaitFor("both repos to say so", func() bool {
		return !slices.ContainsFunc(queueErrors(s), func(e string) bool { return !strings.Contains(e, "Bad credentials (HTTP 401)") })
	})
	s.SetMe("robin")
	s.RefuseSignIn(false)
	s.WaitFor("the queues to be read again", func() bool { return slices.Equal(queueErrors(s), []string{"", ""}) })
	goesBy(t, s, 2, 4)
}

// While the login can't be read again, the last one known is used, and one warning is logged until a lookup works.
func TestAFailedLookupKeepsTheLastLogin(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex", Refresh: time.Hour})
	goesBy(t, s, 1, 3)
	fails := func() {
		t.Helper()
		s.SetMe("") // the lookup alone fails
		refreshNow(t, s)
		refreshNow(t, s)
		goesBy(t, s, 1, 3)
	}
	fails()
	s.SetMe("alex")
	refreshNow(t, s)
	fails()
	if log := s.KillAndLog(); strings.Count(log, "reading gh's login") != 2 {
		t.Errorf("want one warning for each time the login couldn't be read, two in all:\n%s", log)
	}
}
