package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// markedRow is a job or a terminal in the state, with its mark.
type markedRow struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Unreachable   string `json:"unreachable"`
	NotResponding *struct {
		LastRead string `json:"lastRead"`
	} `json:"notResponding"`
}

type markedState struct {
	Jobs      []markedRow `json:"jobs"`
	Terminals []markedRow `json:"terminals"`
}

func marksNow(s *testharness.Server) markedState {
	var st markedState
	s.StateNow(&st)
	return st
}

// A job and a Claude terminal whose screens can't be read are marked with when they were last read, the job beside its
// status. The mark goes by itself once they are read again, and isn't saved.
func TestAScreenThatCantBeReadIsMarkedUntilItIs(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	openBlank(t, s, "acme/widgets", "claude")
	time.Sleep(6 * testharness.ScreenCheck) // both have been read
	if st := marksNow(s); st.Jobs[0].NotResponding != nil || st.Terminals[0].NotResponding != nil {
		t.Fatalf("marked while tmux answers: %+v", st)
	}
	hung := time.Now()
	s.HangTmux()
	marked := func() bool {
		st := marksNow(s)
		return st.Jobs[0].NotResponding != nil && st.Terminals[0].NotResponding != nil
	}
	s.WaitFor("both to be marked", marked)
	first := marksNow(s)
	for what, row := range map[string]markedRow{"job": first.Jobs[0], "terminal": first.Terminals[0]} {
		at, err := time.Parse(time.RFC3339, row.NotResponding.LastRead)
		if err != nil || at.After(hung.Add(time.Second)) || at.Before(hung.Add(-10*time.Second)) {
			t.Errorf("the %s was last read at %q, and tmux hung at %v: %v", what, row.NotResponding.LastRead, hung, err)
		}
	}
	if first.Jobs[0].Status != "working" {
		t.Errorf("the job's status: %q", first.Jobs[0].Status)
	}
	time.Sleep(2 * slowLimit)
	if later := marksNow(s); later.Jobs[0].NotResponding == nil || *later.Jobs[0].NotResponding != *first.Jobs[0].NotResponding {
		t.Errorf("the job's mark after more reads that failed: %+v, was %+v", later.Jobs[0].NotResponding, first.Jobs[0].NotResponding)
	}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "state.json")); err != nil || strings.Contains(strings.ToLower(string(b)), "responding") {
		t.Errorf("the state file has the mark, or can't be read: %v", err)
	}
	s.MendTmux()
	s.WaitFor("the marks to go", func() bool {
		st := marksNow(s)
		return st.Jobs[0].NotResponding == nil && st.Terminals[0].NotResponding == nil
	})
	if got := jobByID(s, j.ID).Status; got != "working" {
		t.Errorf("the job's status after: %q", got)
	}
}

// On a worker that can't be reached a job and a terminal say that alone: they aren't marked too, neither before it is
// noticed nor as the worker comes back.
func TestAWorkerThatCantBeReachedMarksNothing(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	startOnWorker(t, s)
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	s.WaitFor("the sessions on the worker", func() bool { return len(s.ClaudeRuns()) == 2 })
	time.Sleep(4 * testharness.ScreenCheck)
	unmarked := func(when string) markedState {
		t.Helper()
		st := marksNow(s)
		if st.Jobs[0].NotResponding != nil || st.Terminals[0].NotResponding != nil {
			t.Fatalf("marked %s: %+v", when, st)
		}
		return st
	}
	s.WorkerDown(true)
	s.WaitFor("both to show the worker unreachable", func() bool {
		st := unmarked("as the worker drops off")
		return st.Jobs[0].Unreachable != "" && st.Terminals[0].Unreachable != ""
	})
	for range 10 {
		unmarked("while the worker is away")
		time.Sleep(50 * time.Millisecond)
	}
	s.WorkerDown(false)
	s.WaitFor("the worker to be back", func() bool {
		st := unmarked("as the worker comes back")
		return st.Jobs[0].Unreachable == "" && st.Terminals[0].Unreachable == ""
	})
	for range 10 {
		unmarked("once the worker is back")
		time.Sleep(50 * time.Millisecond)
	}
}
