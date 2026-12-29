package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
