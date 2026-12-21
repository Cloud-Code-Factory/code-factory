package tmux

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
)

// servers numbers the private tmux servers this process starts, so each call gets a socket of its own.
var servers atomic.Int64

// privateTmux starts a tmux server only this test uses, reading no config, with a session "jobs" holding one window per
// {name, command} pair: the first is the session's first window (120×30), the rest are added after it, and each command
// runs in tmux's default shell. It returns a Tmux on that server and each window's pane id by name, and kills the
// server when the test ends.
func privateTmux(t *testing.T, windows ...[2]string) (*Tmux, map[string]string) {
	t.Helper()
	testenv.RequireTmux(t)
	if len(windows) == 0 {
		t.Fatal("privateTmux needs at least one window")
	}
	socket := fmt.Sprintf("cf-test-%d-%d", os.Getpid(), servers.Add(1))
	tmux := func(a ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", socket}, a...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %s: %v: %s", strings.Join(a, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	panes := map[string]string{}
	first := windows[0]
	panes[first[0]] = tmux("-f", "/dev/null", "new-session", "-d", "-s", "jobs", "-x", "120", "-y", "30",
		"-n", first[0], "-P", "-F", "#{pane_id}", first[1])
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
	for _, w := range windows[1:] {
		panes[w[0]] = tmux("new-window", "-d", "-t", "=jobs:", "-n", w[0], "-P", "-F", "#{pane_id}", w[1])
	}
	return &Tmux{Bin: "tmux", Socket: socket}, panes
}

// waitFor polls ok every 50ms for about 5s, and fails the test, naming what, if it never holds.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
