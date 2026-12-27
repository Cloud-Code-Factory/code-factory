package state

import "encoding/json"

// WindowRecord is what is kept of a window, by the job or blank terminal whose window it is, in its own entry: the keys
// are the owner's. internal/window has the rules for it, and alone reads or sets KillOnReach.
type WindowRecord struct {
	// Worker is the alias of the worker the window is on (ADR 0007), in code-factory's tmux session there; empty: the
	// Mac. Its owner's worktree and plugin folder are the worker's then.
	Worker string `json:"worker,omitempty"`
	Window string `json:"window,omitempty"` // tmux window id, @N; empty once it has ended
	Pane   string `json:"pane,omitempty"`   // tmux pane id, %N
	// KillOnReach is what is still to end on the worker, once it can be reached again: the id of a window whose job
	// ended, or whose terminal was closed, while it couldn't be. "unopened" is a terminal whose window never opened,
	// whose worktree is still to go.
	KillOnReach string `json:"killOnReach,omitempty"`
}

// MarshalJSON writes a blank terminal's window and pane though they are empty, as its entry always had them; a job's
// are left out then.
func (t Terminal) MarshalJSON() ([]byte, error) {
	type plain Terminal
	return json.Marshal(struct {
		plain
		Window string `json:"window"`
		Pane   string `json:"pane"`
	}{plain(t), t.Window, t.Pane})
}
