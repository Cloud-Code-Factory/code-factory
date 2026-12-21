package sessions

import (
	"slices"
	"testing"
)

// A job's session starts in Claude's auto permission mode, whatever the account's settings.json sets as its
// permissions.defaultMode (bypassPermissions, say), so routine commands run and the prompts auto mode holds back reach
// Needs you. The flag goes before
// "--", which ends the flags ahead of the prompt.
func TestArgvStartsInAutoPermissionMode(t *testing.T) {
	s := Spec{Name: "acme-3", SessionID: "id", Prompt: "/code-factory:implement-issues 3", Claude: "claude",
		PluginDir: "/plugin", Settings: "{}"}
	a := s.Argv()
	end := slices.Index(a, "--")
	if end < 0 || a[len(a)-1] != s.Prompt || end != len(a)-2 {
		t.Fatalf("argv %q: want -- then the prompt at the end", a)
	}
	i := slices.Index(a, "--permission-mode")
	if i < 0 || i+1 >= end || a[i+1] != "auto" {
		t.Errorf("argv %q: want --permission-mode auto before --", a)
	}
}
