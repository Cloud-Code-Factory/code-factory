package jobs

import (
	"context"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A merge step that ends without a result says where to look only when there is a window to look in: with no pane,
// or a pane tmux can't capture (its window gone), it says the window is gone and the pull request still open.
func TestStuckReasonWithoutAWindow(t *testing.T) {
	m := &Manager{Tmux: &tmux.Tmux{Bin: "false"}}
	pr := &prInfo{Number: 12, State: "OPEN"}
	for _, c := range []struct {
		what string
		pane string
	}{
		{"no pane", ""},
		{"a pane tmux can't capture", "%7"},
	} {
		if got := m.stuckReason(context.Background(), state.Job{Pane: c.pane}, pr); got != noWindow {
			t.Errorf("%s: %q, want %q", c.what, got, noWindow)
		}
	}
	if got := m.stuckReason(context.Background(), state.Job{LastLine: "MERGE STUCK: CI red"}, pr); got != "CI red" {
		t.Errorf("the skill's reason, without a window: %q", got)
	}
}
