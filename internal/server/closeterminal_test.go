package server_test

import (
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The console's state says whether closing a terminal asks first, as POST /api/skip-close-terminal-confirm saved it,
// after a restart too.
func TestSkipCloseTerminalConfirmIsInTheState(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	check := func(when string, want bool) {
		t.Helper()
		var st struct {
			Skip bool `json:"skipCloseTerminalConfirm"`
		}
		s.GetJSON("/api/state", &st)
		if st.Skip != want {
			t.Errorf("%s: %v, want %v", when, st.Skip, want)
		}
	}
	check("not set", false)
	mustPost(t, s, "/api/skip-close-terminal-confirm", map[string]any{"skip": true})
	check("set", true)
	s.Restart()
	check("after a restart", true)
	mustPost(t, s, "/api/skip-close-terminal-confirm", map[string]any{"skip": false})
	check("set back", false)
}
