package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// auto is the jobs' own server, except while a running job's window is still on the default server; the other
// words pass through.
func TestChooseSocket(t *testing.T) {
	testenv.RequireTmux(t)
	ctx := context.Background()
	sock := fmt.Sprintf("cf-choose-%d", os.Getpid())
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	shared := &tmux.Tmux{Bin: "tmux", Socket: sock} // stands in for the default server
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}

	for flag, want := range map[string]string{"default": "", "": "", "mine": "mine"} {
		if got := chooseSocket(ctx, flag, store, shared); got != want {
			t.Errorf("flag %q: socket %q, want %q", flag, got, want)
		}
	}
	if got := chooseSocket(ctx, autoSocket, store, shared); got != ownSocket {
		t.Errorf("auto with no server there: %q, want %q", got, ownSocket)
	}

	out, err := exec.Command("tmux", "-L", sock, "-f", "/dev/null", "new-session", "-d", "-s", sessions.TmuxSession,
		"-P", "-F", "#{window_id}", "sleep 300").Output()
	if err != nil {
		t.Fatal(err)
	}
	window := strings.TrimSpace(string(out))
	if got := chooseSocket(ctx, autoSocket, store, shared); got != ownSocket {
		t.Errorf("auto with no job's window there: %q, want %q", got, ownSocket)
	}
	j := state.Job{ID: "j1", Name: "widgets-1", Status: state.Working, Window: window, Pane: "%0", Started: time.Now()}
	if err := store.Put(j); err != nil {
		t.Fatal(err)
	}
	if got := chooseSocket(ctx, autoSocket, store, shared); got != "" {
		t.Errorf("auto with a running job there: %q, want the default server", got)
	}
	j.Status = state.Failed
	if err := store.Put(j); err != nil {
		t.Fatal(err)
	}
	if got := chooseSocket(ctx, autoSocket, store, shared); got != ownSocket {
		t.Errorf("auto with only a finished job's window there: %q, want %q", got, ownSocket)
	}
}
