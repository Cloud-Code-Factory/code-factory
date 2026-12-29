package jobs

import (
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A session on a worker is marked only once the worker has answered something else between two reads of its screen that
// failed: until then, and on a worker that dropped off meanwhile, the worker itself may be what gave no answer.
func TestASessionOnAWorkerIsMarkedOnceTheWorkerAnswersWithoutIt(t *testing.T) {
	m := withTerminals(t)
	tick := func() { time.Sleep(2 * time.Millisecond) }
	w := window.OfTerminal(state.Terminal{ID: "t1", WindowRecord: state.WindowRecord{Worker: "mini", Window: "@1", Pane: "%1"}})
	marked := func() bool { _, is := m.NotResponding(w); return is }
	drop := workers.UnreachableError{Msg: "ssh mini: no answer in time"}

	m.noteRead(w, true)
	m.Reach.Note("mini", nil)
	tick()
	m.noteRead(w, false)
	if marked() {
		t.Error("marked before the worker answered")
	}
	tick()
	m.Reach.Note("mini", nil)
	if marked() {
		t.Error("marked on an answer that may be to a command sent before that read")
	}
	m.noteRead(w, false)
	if !marked() {
		t.Error("not marked though the worker answered between two reads that failed")
	}
	m.noteRead(w, false)
	if !marked() {
		t.Error("the mark went on a read that failed")
	}
	m.Reach.Note("mini", drop)
	if marked() {
		t.Error("marked while the worker can't be reached")
	}
	tick()
	m.Reach.Note("mini", nil)
	if marked() {
		t.Error("marked as the worker came back, with no read since")
	}
	tick()
	m.noteRead(w, false)
	if marked() {
		t.Error("marked on the first read since the worker came back")
	}
	tick()
	m.Reach.Note("mini", nil)
	m.noteRead(w, false)
	if !marked() {
		t.Error("not marked though the worker is back and answers")
	}
	m.noteRead(w, true)
	if marked() {
		t.Error("marked after a read that worked")
	}
}

// A screen never read, as after a restart, is marked with no time; a mark is of the session's pane, and ends with it.
func TestAMarkIsOfOnePane(t *testing.T) {
	m := withTerminals(t)
	j := state.Job{ID: "j1", Status: state.Working, WindowRecord: state.WindowRecord{Window: "@1", Pane: "%1"}}
	m.noteRead(window.OfJob(j), false)
	if last, is := m.NotResponding(window.OfJob(j)); !is || !last.IsZero() {
		t.Errorf("never read: %v %v", last, is)
	}
	resumed := j
	resumed.Pane = "%2"
	if _, is := m.NotResponding(window.OfJob(resumed)); is {
		t.Error("the pane it was resumed in is marked for the one before")
	}
	j.Status = state.Stopped
	if _, is := m.NotResponding(window.OfJob(j)); is {
		t.Error("marked though it has ended")
	}
}
