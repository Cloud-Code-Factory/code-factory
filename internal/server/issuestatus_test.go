package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A job's issues show In progress on GitHub while it holds them, again once it is resumed, and Todo once it is stopped,
// but for one that someone moved meanwhile, or that is closed.
func TestAClaimShowsInTheIssuesStatus(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	n := j.Numbers[0]
	is := func(when, want string) {
		t.Helper()
		if got := s.IssueStatus("acme/widgets", n); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	is("started", "In progress")
	hadATurn(s, j)
	stopJob(t, s, j.ID)
	is("stopped", "Todo")
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	is("resumed", "In progress")
	s.SetIssueStatus("acme/widgets", n, "Backlog")
	stopJob(t, s, j.ID)
	is("stopped after someone moved it", "Backlog")
}

// Close with nothing to build leaves the issues it closed Done, and puts the others back to Todo.
func TestCloseLeavesClosedIssuesDone(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{})
	reports(s, j, "NOTHING TO BUILD (#11, #13): merged by hand in #9")
	if code, b := s.Post("/api/close-built", `{"id":"`+j.ID+`","numbers":[11,13]}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	for n, want := range map[int]string{11: "Done", 12: "Todo", 13: "Done"} {
		if got := s.IssueStatus("acme/widgets", n); got != want {
			t.Errorf("#%d is %s, want %s", n, got, want)
		}
	}
	if s.IssueState("acme/widgets", 11) != "CLOSED" {
		t.Error("#11 was opened again")
	}
}

// Where GitHub has no statuses, a job is claimed, stopped and released as ever, and the log says why none was set.
func TestAClaimWithoutStatuses(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	s.FailStatuses("acme/widgets", "Field 'planningStatuses' doesn't exist on type 'Repository'")
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	stopJob(t, s, j.ID)
	if got, _ := status(s, j.ID); got != "stopped" || !released(s, "3") || resumableNow(t, s, j.ID).Error != "" {
		t.Errorf("job is %s, #3 released %v, error %q", got, released(s, "3"), resumableNow(t, s, j.ID).Error)
	}
	if log := s.KillAndLog(); !strings.Contains(log, "planningStatuses") {
		t.Errorf("the log doesn't say so:\n%s", log)
	}
}
