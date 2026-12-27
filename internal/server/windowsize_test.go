package server_test

import (
	"context"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A job's tmux window takes the size of whichever client used it last, a browser terminal or a terminal attached by
// hand, and a browser never makes it narrower than 40 columns. The tmux server is set to size windows by their
// smallest client first, as a user's tmux.conf may: the job's window must follow its latest client all the same.
func TestJobWindowFollowsItsLatestClient(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute) // longer than its four waits for a width
	defer cancel()
	if _, err := s.Tmux.Run(ctx, "new-session", "-d", "-s", "other", ";", "set-option", "-g", "window-size", "smallest"); err != nil {
		t.Fatal(err)
	}
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	ws, err := s.Tmux.Windows(ctx, "code-factory")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ws, func(w tmux.Window) bool { return w.Name == j.Name })
	if i < 0 {
		t.Fatalf("no window for %s in %+v", j.Name, ws)
	}
	win := ws[i].ID
	width := func() int {
		out, err := s.Tmux.Run(ctx, "display-message", "-p", "-t", win, "#{window_width}")
		if err != nil {
			return -1
		}
		n, _ := strconv.Atoi(strings.TrimSpace(out))
		return n
	}
	wantWidth := func(what string, want int) {
		t.Helper()
		got := width()
		for deadline := time.Now().Add(60 * time.Second); got != want; got = width() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: window is %d columns after 60 s, want %d", what, got, want)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// A browser terminal at 100 columns.
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?job=" + j.ID + "&cols=100&rows=30"
	h := http.Header{}
	h.Set("Origin", s.URL)
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	go func() { // drain the screen
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	wantWidth("browser at 100", 100)

	// A terminal attached by hand, at 80 columns, on the job's window.
	if _, err := s.Tmux.Run(ctx, "select-window", "-t", "=code-factory:"+win); err != nil {
		t.Fatal(err)
	}
	hand := exec.Command("tmux", "-L", s.Tmux.Socket, "attach-session", "-t", "=code-factory")
	hand.Env = append(hand.Environ(), "TERM=xterm-256color")
	f, err := pty.StartWithSize(hand, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close(); _ = hand.Process.Kill(); _ = hand.Wait() }()
	go func() { // drain the hand terminal
		buf := make([]byte, 4096)
		for {
			if _, err := f.Read(buf); err != nil {
				return
			}
		}
	}()
	wantWidth("attached by hand at 80", 80)

	// The browser again, asking for 30 columns: the window follows it, but not below 40.
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":30,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	wantWidth("browser asking for 30", 40)

	// And the hand terminal, used last, at 120.
	if err := pty.Setsize(f, &pty.Winsize{Cols: 120, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	wantWidth("hand terminal at 120", 120)
}

// A live job's window that a code-factory from before window-size latest made (or one whose option was lost) gets
// it when code-factory restarts and takes the job back.
func TestAJobTakenBackAfterARestartFollowsItsLatestClient(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	w, ok := jobWindow(t, s, j.Name)
	if !ok {
		t.Fatal("no window")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	size := func() string {
		out, _ := s.Tmux.Run(ctx, "show-options", "-w", "-v", "-t", w.ID, "window-size")
		return strings.TrimSpace(out)
	}
	s.Kill()
	if _, err := s.Tmux.Run(ctx, "set-option", "-w", "-u", "-t", w.ID, "window-size"); err != nil {
		t.Fatal(err)
	}
	if got := size(); got == "latest" {
		t.Fatalf("window-size still %q after unsetting it", got)
	}
	s.Restart()
	if got := jobByID(s, j.ID); !got.Live {
		t.Fatalf("job not taken back: %+v", got)
	}
	if got := size(); got != "latest" {
		t.Errorf("window-size %q after the restart, want latest", got)
	}
}
