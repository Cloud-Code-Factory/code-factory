package server_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Every change to a job's status goes through one entry in the jobs manager: it notifies you when the job
// fails, and asks Auto for a pass when the job lets go of its slot or fails. These run the ways a job ends that went
// round it before, through the binary. The refresh is far off where Auto's pass is what is shown, so only the change
// itself can have asked for it.

// failedNotice is whether a notification says job name failed.
func failedNotice(s *testharness.Server, name string) bool {
	return slices.ContainsFunc(s.Notifications(), func(n []string) bool {
		a := strings.Join(n, " ")
		return strings.Contains(a, name+" failed")
	})
}

// Stopping a job frees its slot, and Auto fills it at once (from the top of the queue, where the stopped job's item
// is back): the stop asks for the pass itself.
func TestStoppingAJobWakesAutoAtOnce(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{Refresh: time.Hour})
	setAuto(t, s, true)
	s.WaitFor("a job", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	first := jobsWith(autoNow(t, s), "working")[0]
	if code, b := s.Post("/api/stop", `{"id":"`+first.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("the next job", func() bool {
		return slices.ContainsFunc(autoNow(t, s).Jobs, func(j job) bool { return j.ID != first.ID && j.Status == "working" })
	})
}

// A job that fails to start (here its sign-in check refuses it) notifies you, and asks Auto for a pass as a later
// failure does: the item, back in the queue, is tried again at once, and its second failure in a row pauses Auto.
func TestAFailedStartNotifiesAndAsksAutoForAPass(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3), testharness.Options{Refresh: time.Hour, Auth: apiKeyLogin})
	// The first pass, made at start with Auto off, is over: Auto on asks for one pass, which tries the item once.
	var st readState
	s.WaitFor("the first pass", func() bool { s.StateNow(&st); return st.QueuesReadAt != "" })
	setAuto(t, s, true)
	s.WaitFor("Auto to pause", func() bool { return len(autoNow(t, s).Repos[0].Pauses) == 1 })
	now := autoNow(t, s)
	if n := len(jobsWith(now, "failed")); n != 2 || !strings.Contains(now.Repos[0].Pauses[0].Reason, "2 failed jobs in a row") {
		t.Fatalf("after two failed starts: %+v", now)
	}
	for _, j := range now.Jobs {
		s.WaitFor("a notification that "+j.Name+" failed", func() bool { return failedNotice(s, j.Name) })
	}
}

// A job the restart check fails (its window gone while code-factory was down) notifies you, as any failure does.
func TestAJobFailedAtRestartNotifies(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	w, _ := jobWindow(t, s, j.Name)
	s.Kill()
	if err := s.Tmux.KillWindow(context.Background(), w.ID); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if got, _ := stateJob(t, s, j.ID); got.Status != "failed" {
		t.Fatalf("job after restart: %+v", got)
	}
	s.WaitFor("a notification that it failed", func() bool { return failedNotice(s, j.Name) })
}
