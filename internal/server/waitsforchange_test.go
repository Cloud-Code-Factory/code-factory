package server_test

import (
	"net/http"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type waitingItem struct {
	Number         int    `json:"number"`
	WaitsForChange string `json:"waitsForChange"`
}

// waitingQueue is acme/widgets' queue as the state answers it, with what Auto waits on for each item.
func waitingQueue(s *testharness.Server) []waitingItem {
	var st struct {
		Repos []struct {
			Queue []waitingItem `json:"queue"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) == 0 {
		return nil
	}
	return st.Repos[0].Queue
}

func spec3Waits(s *testharness.Server) string {
	for _, it := range waitingQueue(s) {
		if it.Number == 3 {
			return it.WaitsForChange
		}
	}
	return "(not in the queue)"
}

// failedWithNoPullRequest starts spec #3 by hand and has both its turns end with no pull request, so the job fails;
// it waits until #3 is back in the queue.
func failedWithNoPullRequest(t *testing.T) (*testharness.Server, job) {
	t.Helper()
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	s.WaitFor("#3 back in the queue", func() bool { return spec3Waits(s) != "(not in the queue)" })
	return s, j
}

// An item whose last job failed with no pull request is marked in the queue with that job's name, also after a
// restart; once one of its issues changes, the mark goes.
func TestTheQueueMarksAnItemAutoWaitsOnUntilItChanges(t *testing.T) {
	testharness.Parallel(t)
	s, j := failedWithNoPullRequest(t)
	if got := spec3Waits(s); got != j.Name {
		t.Fatalf("waitsForChange = %q, want %q", got, j.Name)
	}
	for _, it := range waitingQueue(s) {
		if it.Number != 3 && it.WaitsForChange != "" {
			t.Errorf("#%d marked: %q", it.Number, it.WaitsForChange)
		}
	}
	s.Restart()
	s.WaitFor("#3 back after the restart", func() bool { return spec3Waits(s) != "(not in the queue)" })
	if got := spec3Waits(s); got != j.Name {
		t.Errorf("after a restart: %q, want %q", got, j.Name)
	}
	s.WaitFor("a pass to take its stamp", func() bool { return spec3Waits(s) == j.Name })
	s.SetIssueLabels("acme/widgets", 3, "ready-for-agent", "bug") // a label changed
	s.WaitFor("the mark to go once #3 changed", func() bool { return spec3Waits(s) == "" })
}

// A newer job for the item (started by hand, here stopped again) lifts the wait, and the mark goes.
func TestANewerJobLiftsTheMark(t *testing.T) {
	testharness.Parallel(t)
	s, j := failedWithNoPullRequest(t)
	if got := spec3Waits(s); got != j.Name {
		t.Fatalf("waitsForChange = %q, want %q", got, j.Name)
	}
	code, again, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+again.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("#3 back, not marked", func() bool { return spec3Waits(s) == "" })
}
