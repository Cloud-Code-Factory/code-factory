package testworker

import (
	"context"
	"os/exec"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A paste into a worker's terminal goes over ssh to the worker's own tmux, an older one than the Mac's, and arrives
// without its markers in a program that didn't ask for them, and with them in one that did.
func TestAPasteReachesAWorkersPane(t *testing.T) {
	w := Start(t)
	tm := &tmux.Tmux{Bin: "tmux", Socket: "paste", Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
		c := w.Command(script)
		return exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	}}
	ctx := context.Background()
	for name, want := range map[string]string{
		"plain": "one\rtwo é;\rafter",
		"asked": "\x1b[200~one\rtwo é;\x1b[201~\rafter",
	} {
		ask := ""
		if name == "asked" {
			ask = `printf '\033[?2004h'; `
		}
		win, err := tm.NewWindow(ctx, "jobs", name, "/tmp", false, "", []string{"sh", "-c", "stty raw -echo; " + ask + "exec cat > /tmp/" + name})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, w, "sleep 0.2; ls /tmp/"+name, name)
		for _, frame := range []string{"\x1b[200~one\rtwo é;\x1b[201~\r", "after"} {
			if err := tm.Type(ctx, win.Pane, []byte(frame)); err != nil {
				t.Fatal(err)
			}
		}
		if got := waitFor(t, w, "cat /tmp/"+name, "after"); got != want {
			t.Errorf("%s got %q, want %q", name, got, want)
		}
	}
	if out, err := tm.Run(ctx, "list-buffers"); err != nil || out != "" {
		t.Errorf("buffers left on the worker: %q %v", out, err)
	}
}
