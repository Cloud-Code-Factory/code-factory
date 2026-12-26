package server_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The state has the next item of every repo that has one, those with Auto on first: the wall display's summary has the
// first three of the same list. An item Auto would skip for now is passed over, unless it is all there is. Asking starts
// no read of GitHub.
func TestTheStateHasWhatIsUpNextInEachRepo(t *testing.T) {
	testharness.Parallel(t)
	issue := func(n int, title string) testharness.Issue {
		return testharness.Issue{Number: n, Title: title, Labels: []string{"ready-for-agent"}}
	}
	// A spec whose ticket was just made: Auto leaves it alone for now.
	settling := func(n int) []testharness.Issue {
		spec, ticket := issue(n, "Settling spec"), issue(n+1, "Its ticket")
		spec.SubIssues, ticket.Created = []int{n + 1}, time.Now()
		return []testharness.Issue{spec, ticket}
	}
	o := testharness.Options{Refresh: time.Hour, Issues: map[string][]testharness.Issue{
		"acme/a": {issue(1, "First of a"), issue(2, "Second of a")},
		"acme/b": append(settling(11), issue(13, "After the spec")),
		"acme/c": {issue(21, "First of c")},
		"acme/d": {issue(31, "First of d")},
		"acme/e": settling(41),
	}}
	for _, name := range []string{"acme/a", "acme/b", "acme/c", "acme/d", "acme/e", "acme/empty"} {
		o.Repos = append(o.Repos, testharness.Repo{Name: name, Folder: testharness.GitRepo(t), IssuesPerGroup: 1})
	}
	s := testharness.Start(t, o)
	get := func() server.State {
		var st server.State
		s.GetJSON("/api/state", &st)
		return st
	}
	s.WaitFor("the queues to be read", func() bool { return len(get().UpNext) == 5 })
	post := func(path, body string) {
		t.Helper()
		if code, b := s.Post(path, body); code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, code, b)
		}
	}
	next := func(repo string, n int, title, auto string) server.DisplayNext {
		return server.DisplayNext{Repo: repo, Numbers: []int{n}, Title: title, Auto: auto}
	}
	check := func(when, auto string) {
		t.Helper()
		want := []server.DisplayNext{next("acme/e", 41, "Settling spec", auto), next("acme/a", 1, "First of a", "off"),
			next("acme/b", 13, "After the spec", "off"), next("acme/c", 21, "First of c", "off"), next("acme/d", 31, "First of d", "off")}
		if got := get().UpNext; !reflect.DeepEqual(got, want) {
			t.Errorf("%s, up next: %+v", when, got)
		}
		var d server.Display
		s.GetJSON("/api/display", &d)
		if !reflect.DeepEqual(d.UpNext, want[:3]) || d.UpNextCount != len(want) {
			t.Errorf("%s, up next on the wall display: %+v of %d", when, d.UpNext, d.UpNextCount)
		}
	}
	post("/api/auto", `{"repo":"acme/e","on":true}`)
	check("Auto on", "on")
	post("/api/pause", `{"on":true}`)
	check("paused", "paused")

	// What the calls above read may still be under way: wait until no read has started for a while.
	calls, since := len(s.Calls()), time.Now()
	s.WaitFor("GitHub reads to settle", func() bool {
		if n := len(s.Calls()); n != calls {
			calls, since = n, time.Now()
		}
		return time.Since(since) > 700*time.Millisecond
	})
	for range 5 {
		get()
	}
	if n := len(s.Calls()); n != calls {
		t.Errorf("the state made %d GitHub calls: %v", n-calls, s.Calls()[calls:])
	}
}
