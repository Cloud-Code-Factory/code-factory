package testworker

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// The worker suite: a stub worker container, reached as code-factory reaches a worker, by an alias in an SSH
// config. Later worker tickets add their cases here.

func TestWorkerIsReachableAndReady(t *testing.T) {
	w := Start(t)
	// What a worker's readiness asks for: ssh, tmux, git, gh signed in and claude signed in.
	for _, check := range []string{"true", "tmux -V", "git --version", "gh auth status", "claude auth status"} {
		if out, err := w.Command(check).CombinedOutput(); err != nil {
			t.Errorf("%s on the worker: %v\n%s", check, err, out)
		}
	}
	out, err := w.Command("claude auth status").Output()
	var auth struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if err != nil || json.Unmarshal(out, &auth) != nil || !auth.LoggedIn {
		t.Errorf("claude auth status = %q, %v; want signed in", out, err)
	}
	// Node, which the plugin's scripts run on, at least engines.node.
	out, err = w.Command("node --version").Output()
	if v := strings.TrimSpace(string(out)); err != nil || !plugin.AtLeast(v, plugin.NodeMinimum()) {
		t.Errorf("node --version = %q, %v; want at least %s", v, err, plugin.NodeMinimum())
	}
}

// TestWorkerRefusesForwarding: the worker refuses ssh -R, as Fly Sprites do, so nothing comes to rely on it.
func TestWorkerRefusesForwarding(t *testing.T) {
	w := Start(t)
	cmd := exec.Command("ssh", "-F", w.Config, "-o", "ExitOnForwardFailure=yes", "-R", "127.0.0.1:0:127.0.0.1:9", w.Alias, "true")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("ssh -R to the worker worked; want it refused\n%s", out)
	}
}

// TestStubClaudeRunsItsHooksInARemoteTmux: a session started in tmux on the worker runs the command hooks from its
// settings with the JSON Claude Code passes, as a worker's job hooks will append to their spool (ADR 0007).
func TestStubClaudeRunsItsHooksInARemoteTmux(t *testing.T) {
	w := Start(t)
	settings := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"cat >> ~/spool.jsonl; echo >> ~/spool.jsonl"}]}],` +
		`"Notification":[{"matcher":"idle_prompt","hooks":[{"type":"command","command":"cat >> ~/spool.jsonl; echo >> ~/spool.jsonl"}]}]}}`
	script := "mkdir -p ~/repo && printf '%s' '" + settings + "' > ~/settings.json && cd ~/repo && " +
		`tmux new-session -d -s jobs -x 120 -y 40 'claude --session-id s1 --settings "$(cat ~/settings.json)" -- go'`
	if out, err := w.Command(script).CombinedOutput(); err != nil {
		t.Fatalf("starting the session: %v\n%s", err, out)
	}
	waitFor(t, w, "tmux capture-pane -p -t jobs", "fake claude: session s1")
	if out, err := w.Command("tmux send-keys -t jobs '!stop All done' Enter").CombinedOutput(); err != nil {
		t.Fatalf("typing: %v\n%s", err, out)
	}
	spool := waitFor(t, w, "cat ~/spool.jsonl 2>/dev/null", "\n")
	var stop map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(spool)), &stop); err != nil {
		t.Fatalf("the hook's stdin isn't one JSON event: %q", spool)
	}
	for k, want := range map[string]any{"hook_event_name": "Stop", "session_id": "s1", "cwd": "/home/cf/repo",
		"transcript_path": "/home/cf/.claude/projects/-home-cf-repo/s1.jsonl", "last_assistant_message": "All done",
		"stop_hook_active": false} {
		if stop[k] != want {
			t.Errorf("Stop %s = %v, want %v", k, stop[k], want)
		}
	}
}

// waitFor runs cmd on the worker until its output contains want, and returns that output.
func waitFor(t *testing.T, w Worker, cmd, want string) string {
	t.Helper()
	var out []byte
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		out, _ = w.Command(cmd).Output()
		if strings.Contains(string(out), want) {
			return string(out)
		}
	}
	t.Fatalf("%s on the worker never showed %q; last:\n%s", cmd, want, out)
	return ""
}
