package workers_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A worker is down from the first command that didn't get through until one does; a command that ran and failed
// doesn't put it down. While it is down it is tried again only after its backoff.
func TestReachKeepsWhetherAWorkerAnswers(t *testing.T) {
	t.Parallel()
	var r workers.Reach
	if _, _, down := r.Down("mini"); down || !r.Due("mini") {
		t.Fatal("a worker never tried is down, or not due")
	}
	if r.Note("mini", errors.New("on mini: exit status 1")) {
		t.Error("a failed script changed the worker's reach")
	}
	if !r.Note("mini", workers.UnreachableError{Msg: "ssh mini: Connection refused"}) {
		t.Error("the first unreachable command didn't put it down")
	}
	since, msg, down := r.Down("mini")
	if !down || since.IsZero() || msg != "ssh mini: Connection refused" {
		t.Errorf("down %v since %v: %q", down, since, msg)
	}
	if r.Due("mini") {
		t.Error("tried again at once, with no backoff")
	}
	if r.Note("mini", workers.UnreachableError{Msg: "again"}) {
		t.Error("a second unreachable command changed it")
	}
	if again, _, _ := r.Down("mini"); !again.Equal(since) {
		t.Errorf("down since moved: %v, was %v", again, since)
	}
	if !r.Note("mini", nil) {
		t.Error("a command that got through didn't bring it back")
	}
	if _, _, down := r.Down("mini"); down || !r.Due("mini") {
		t.Error("still down once back")
	}
	var none *workers.Reach
	none.Note("mini", workers.UnreachableError{})
	if _, _, down := none.Down("mini"); down {
		t.Error("a nil Reach has a worker down")
	}
}

// A worker that stopped answering the jobs' commands reads Unreachable in its last check, so Settings shows it and
// Auto places nothing on it, until it answers again.
func TestMonitorShowsAWorkerThatDroppedOffUnreachable(t *testing.T) {
	t.Parallel()
	m := &workers.Monitor{Reach: &workers.Reach{}}
	if _, ok := m.Last("mini"); ok {
		t.Fatal("a check before any ran")
	}
	m.Reach.Note("mini", workers.UnreachableError{Msg: "ssh mini: no answer in time"})
	r, ok := m.Last("mini")
	if !ok || r.Status != workers.Unreachable || r.Error != "ssh mini: no answer in time" {
		t.Errorf("last check after the drop: %+v %v", r, ok)
	}
	m.Reach.Note("mini", nil)
	if _, ok := m.Last("mini"); ok {
		t.Errorf("still a check once it answered")
	}
}

// Commands under way that fail together make the next try wait once, not longer for each.
func TestABurstOfRefusalsIsOneTry(t *testing.T) {
	t.Parallel()
	var r workers.Reach
	for range 20 {
		r.Note("mini", workers.UnreachableError{Msg: "ssh mini: SSH session rejected: rate_limited"})
	}
	time.Sleep(1100 * time.Millisecond)
	if !r.Due("mini") {
		t.Error("not due a second after a burst of refusals")
	}
}
