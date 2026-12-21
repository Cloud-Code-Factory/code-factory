package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommandHooksGetWhatClaudeCodePasses: a command hook in --settings runs through a shell, with the event's JSON on
// stdin, as Claude Code runs it. A worker's hooks are commands (ADR 0007), so the worker's stub claude runs them.
func TestCommandHooksGetWhatClaudeCodePasses(t *testing.T) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "claude")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	spool := filepath.Join(tmp, "spool.jsonl")
	hook := []map[string]any{{"type": "command", "command": "cat >> '" + spool + "'; echo >> '" + spool + "'", "timeout": 10}}
	settings, _ := json.Marshal(map[string]any{"hooks": map[string]any{
		"Stop":         []map[string]any{{"hooks": hook}},
		"Notification": []map[string]any{{"matcher": "permission_prompt|idle_prompt", "hooks": hook}},
	}})
	work := filepath.Join(tmp, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--session-id", "s1", "--permission-mode", "plan", "--settings", string(settings), "--", "go")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "FAKE_CLAUDE_DIR="+tmp, "CLAUDE_CONFIG_DIR="+filepath.Join(tmp, "cfg"))
	cmd.Stdin = strings.NewReader("!stop All done\n!notify idle_prompt\n!exit\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("session: %v\n%s", err, out)
	}
	b, err := os.ReadFile(spool)
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("hook stdin isn't JSON: %q", line)
		}
		events = append(events, e)
	}
	if len(events) != 2 {
		t.Fatalf("hooks got %d events, want 2: %s", len(events), b)
	}
	wd, _ := filepath.EvalSymlinks(work)
	transcript := filepath.Join(tmp, "cfg", "projects", strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, wd), "s1.jsonl")
	stop, note := events[0], events[1]
	for k, want := range map[string]any{"hook_event_name": "Stop", "session_id": "s1", "cwd": wd,
		"transcript_path": transcript, "permission_mode": "plan", "stop_hook_active": false,
		"last_assistant_message": "All done"} {
		if stop[k] != want {
			t.Errorf("Stop %s = %v, want %v", k, stop[k], want)
		}
	}
	for k, want := range map[string]any{"hook_event_name": "Notification", "session_id": "s1",
		"notification_type": "idle_prompt", "message": "Claude is waiting for your input"} {
		if note[k] != want {
			t.Errorf("Notification %s = %v, want %v", k, note[k], want)
		}
	}
}
