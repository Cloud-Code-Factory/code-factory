package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

// When the check of the Mac's tmux server times out, the screens of its jobs and terminals aren't asked for, and they are
// marked all the same. A job on a worker isn't.
func TestARoundThatIsSkippedMarksWhatItSkipped(t *testing.T) {
	dir := t.TempDir()
	bin, calls := filepath.Join(dir, "tmux"), filepath.Join(dir, "calls")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\" >>'"+calls+"'\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	j := runningJob(time.Now().Add(-time.Hour))
	m := stopManager(t, bin, j)
	m.Tmux.Limit = 500 * time.Millisecond
	there := j
	there.ID, there.Worker = "j2", "mini"
	if err := m.Store.Put(there); err != nil {
		t.Fatal(err)
	}
	m.Reach.Note("mini", workers.UnreachableError{Msg: "ssh mini: no answer in time"})
	bt := state.Terminal{ID: "t1", Repo: "acme/widgets", Kind: state.TermClaude, Name: "a", Window: "@2", Pane: "%2"}
	if err := m.Store.PutTerminal(bt); err != nil {
		t.Fatal(err)
	}
	m.CheckScreens(context.Background(), time.Second)
	m.CheckTerminals(context.Background())
	for what, w := range map[string]window.Window{"job": window.OfJob(j), "terminal": window.OfTerminal(bt)} {
		if _, is := m.NotResponding(w); !is {
			t.Errorf("the %s isn't marked", what)
		}
	}
	if _, is := m.NotResponding(window.OfJob(there)); is {
		t.Error("the worker's job is marked")
	}
	b, err := os.ReadFile(calls)
	if err != nil || strings.Contains(string(b), "%1") || strings.Contains(string(b), "%2") {
		t.Errorf("a screen was asked for, or tmux wasn't: %q %v", b, err)
	}
	if got, _ := m.Store.Job(j.ID); got.Status != state.Working {
		t.Errorf("the job is %s", got.Status)
	}
}
