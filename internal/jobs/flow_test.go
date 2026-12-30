package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A merge step that ends without a result says where to look only when there is a window to look in: with no pane,
// or a pane tmux says isn't there, it says the window is gone and the pull request still open. A tmux that gives no such
// answer leaves the reason open: the screen may have it once it can be read.
func TestStuckReasonWithoutAWindow(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(gone, []byte("#!/bin/sh\necho \"can't find pane: %7\" >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Tmux: &tmux.Tmux{Bin: gone}}
	pr := &prInfo{Number: 12, State: "OPEN"}
	for _, c := range []struct {
		what string
		pane string
	}{
		{"no pane", ""},
		{"a pane that is gone", "%7"},
	} {
		if got, err := m.stuckReason(context.Background(), state.Job{Pane: c.pane}, pr); got != noWindow || err != nil {
			t.Errorf("%s: %q %v, want %q", c.what, got, err, noWindow)
		}
	}
	if got, err := m.stuckReason(context.Background(), state.Job{LastLine: "MERGE STUCK: CI red"}, pr); got != "CI red" || err != nil {
		t.Errorf("the skill's reason, without a window: %q %v", got, err)
	}
	m = &Manager{Tmux: &tmux.Tmux{Bin: "false"}}
	if got, err := m.stuckReason(context.Background(), state.Job{Pane: "%7"}, pr); !errors.As(err, new(tmux.NotResponding)) {
		t.Errorf("a tmux that can't be asked: %q %v", got, err)
	}
}

// A merge that Auto couldn't type, its session not responding, no longer waits to be typed once Merge is Ask: it is for
// your click then. Under Auto it goes on waiting while the session doesn't respond.
func TestAMergeStopsWaitingForItsSessionOnceMergeIsAsk(t *testing.T) {
	for merge, waits := range map[string]bool{config.MergeAuto: true, config.MergeAsk: false} {
		m := withTerminals(t)
		m.Cfg = &config.Config{Repos: []config.Repo{{Name: "o/r", Merge: merge}}}
		m.Tmux = &tmux.Tmux{Bin: "false"}
		if err := m.Store.Put(state.Job{ID: "a", Repo: "o/r", Pane: "%7", PR: 7, Status: state.AwaitingMerge, StepWaits: true}); err != nil {
			t.Fatal(err)
		}
		m.stepAgain(context.Background(), "a")
		for end := time.Now().Add(10 * time.Second); !m.startSettle("a step"); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the step never ended")
			}
		}
		if j, _ := m.Store.Job("a"); j.StepWaits != waits || j.Status != state.AwaitingMerge {
			t.Errorf("Merge %s: waits %v, %s; want %v, awaiting merge", merge, j.StepWaits, j.Status, waits)
		}
	}
}
