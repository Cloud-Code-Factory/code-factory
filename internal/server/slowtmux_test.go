package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// stateWithin is the state, which must be answered well within one tmux time limit.
func stateWithin(t *testing.T, s *testharness.Server, limit time.Duration) terminalsState {
	t.Helper()
	var st terminalsState
	start := time.Now()
	s.StateNow(&st)
	if took := time.Since(start); took > limit {
		t.Errorf("the state took %v while tmux hung, want under %v", took, limit)
	}
	return st
}

// While the Mac's tmux gives no answer, the state is answered at once from what was last read, an action stuck on tmux
// beside it or not. Once the reads time out the windows are unknown, and the open terminals stay on the list; a tmux
// that answers again is read again.
func TestTheStateIsAnsweredWhileTmuxHangs(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	j := startWorking(t, s)
	shell := openBlank(t, s, "acme/widgets", "shell")
	claude := openBlank(t, s, "acme/widgets", "claude")
	if _, err := s.Tmux.Run(context.Background(), "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the window opened by hand", func() bool { return len(terminalsNow(t, s).UnknownWindows) == 1 })

	s.HangTmux()
	stopped := make(chan int, 1)
	go func() {
		code, _ := s.Post("/api/stop", `{"id":"`+j.ID+`"}`)
		stopped <- code
	}()
	const quick = 2 * time.Second // each tmux call has 5
	sawNull := false
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		st := stateWithin(t, s, quick)
		if len(st.Terminals) != 2 || st.Terminals[0].ID != shell.ID || st.Terminals[1].ID != claude.ID {
			t.Fatalf("terminals while tmux hangs: %+v", st.Terminals)
		}
		if st.UnknownWindows == nil {
			sawNull = true
		} else if len(st.UnknownWindows) != 1 {
			t.Fatalf("unknown windows while tmux hangs: %+v", st.UnknownWindows)
		}
	}
	if !sawNull {
		t.Error("the windows still pass for read after the reads timed out")
	}
	s.MendTmux()
	select {
	case <-stopped:
	case <-time.After(60 * time.Second):
		t.Fatal("Stop never returned")
	}
	s.WaitFor("the windows to be read again", func() bool {
		st := terminalsNow(t, s)
		return len(st.Terminals) == 2 && st.UnknownWindows != nil
	})
}

// A tmux that answers late, as a busy Mac's does, holds up no state read either, and what it says still counts: a
// terminal that ended by itself comes off the list.
func TestATerminalThatEndedComesOffTheListWhileTmuxIsLate(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	bt := openBlank(t, s, "acme/widgets", "shell")
	keep := openBlank(t, s, "acme/widgets", "shell")
	s.DelayTmux(1500*time.Millisecond, "list-windows", "list-panes")
	s.TypeInto(bt.Name, "exit")
	s.WaitFor("the ended terminal to come off the list", func() bool {
		st := stateWithin(t, s, time.Second)
		return len(st.Terminals) == 1 && st.Terminals[0].ID == keep.ID
	})
}

// What an action did to the windows is in the state as soon as it returns, though no read of tmux has come back since:
// a terminal opened and closed, a job stopped, and none of their windows left as unknown ones.
func TestAnActionsWindowsShowBeforeTheNextRead(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	j := startWorking(t, s)
	bt := openBlank(t, s, "acme/widgets", "shell")
	s.WaitFor("both windows to be read", func() bool {
		return resourcesNow(s).Terminals[0].Resources != nil
	})
	s.HangTmux("list-panes") // the background reads stop here, after the windows
	awaitTmuxRead()
	opened := openBlank(t, s, "acme/widgets", "shell")
	if st := terminalsNow(t, s); len(st.Terminals) != 2 || st.Terminals[1].ID != opened.ID || len(st.UnknownWindows) != 0 {
		t.Errorf("after Open: %+v %+v", st.Terminals, st.UnknownWindows)
	}
	if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	st := terminalsNow(t, s)
	if len(st.Terminals) != 1 || st.Terminals[0].ID != opened.ID || st.UnknownWindows == nil || len(st.UnknownWindows) != 0 {
		t.Errorf("after Close and Stop: %+v %+v", st.Terminals, st.UnknownWindows)
	}
}
