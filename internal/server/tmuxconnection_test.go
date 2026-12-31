package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The kept tmux connection leaves a terminal's size alone, also as it is opened again: the window is as wide as the
// browser showing it.
func TestTheTmuxConnectionLeavesTerminalsSizesAlone(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s.TmuxConnection()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/api/term?cols=133&rows=31&job="+j.ID,
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}}, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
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
	w, ok := jobWindow(t, s, j.Name)
	if !ok {
		t.Fatal("no window")
	}
	size := func() string {
		out, _ := s.Tmux.Run(ctx, "display-message", "-p", "-t", w.ID, "#{window_width}x#{window_height}")
		return strings.TrimSpace(out)
	}
	const want = "133x30" // a row less, for the status row
	s.WaitFor("the browser's size", func() bool { return size() == want })
	first := s.TmuxConnection()
	s.CutTmux()
	s.WaitFor("another connection", func() bool { return s.TmuxConnection() != first })
	for range 10 {
		if got := size(); got != want {
			t.Fatalf("after the connection was opened again: %s, want %s", got, want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A connection that is cut fails nothing: the job works on, takes what is typed, and the connection comes back.
func TestTheTmuxConnectionComesBackAfterItIsCut(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	for range 3 {
		first := s.TmuxConnection()
		s.CutTmux()
		if n := len(terminalsNow(t, s).UnknownWindows); n != 0 {
			t.Errorf("%d unknown windows", n)
		}
		s.WaitFor("another connection", func() bool { return s.TmuxConnection() != first })
	}
	text := `it's "$HOME"; é ❯ #{pid} \;`
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"it's \"$HOME\"; é ❯ #{pid} \\;"}`); code != http.StatusOK {
		t.Fatalf("send: %d %s", code, b)
	}
	s.WaitFor("the line", func() bool { return strings.Join(s.Typed(j.SessionID), " ") == text })
	if got := jobByID(s, j.ID).Status; got != "working" {
		t.Errorf("the job is %q", got)
	}
}

// When the tmux server stops, the connection closing with it, its job fails for that and nothing starts another server.
// The next job's session gets a connection again.
func TestTheTmuxConnectionAfterTmuxRestarts(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TmuxConnection()
	if _, err := s.Tmux.Run(context.Background(), "kill-server"); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the job to fail", func() bool { return jobByID(s, j.ID).Status == "failed" })
	for range 10 {
		if pid, err := s.Tmux.ServerPID(context.Background()); pid != 0 || err != nil {
			t.Fatalf("a tmux server was started: %d %v", pid, err)
		}
		time.Sleep(testharness.ScreenCheck)
	}
	openBlank(t, s, "acme/widgets", "shell")
	s.TmuxConnection()
}

// A call that hangs on the connection holds up nothing else: what is typed meanwhile goes in, once. Then the connection
// is another one.
func TestACallThatHangsOnTheTmuxConnection(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	first := s.TmuxConnection()
	s.HangTmux("list-panes")
	awaitTmuxRead()
	start := time.Now()
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"add-tests"}`); code != http.StatusOK {
		t.Errorf("send: %d %s", code, b)
	}
	if took := time.Since(start); took > slowLimit {
		t.Errorf("send took %v", took)
	}
	s.WaitFor("the line", func() bool { return typed(s, j.SessionID, "add-tests") })
	s.WaitFor("another connection", func() bool { return s.TmuxConnection() != first })
	s.MendTmux()
	if got := jobByID(s, j.ID).Status; got != "working" {
		t.Errorf("the job is %q", got)
	}
	if n := timesTyped(s, j.SessionID, "add-tests"); n != 1 {
		t.Errorf("typed %d times", n)
	}
}

// With a tmux that refuses the connection, all goes on as before it, and the log says so once.
func TestATmuxThatRefusesTheConnection(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	s.FailTmux("-C")
	j := startWorking(t, s)
	time.Sleep(4 * time.Second) // tried again meanwhile
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"add-tests"}`); code != http.StatusOK {
		t.Fatalf("send: %d %s", code, b)
	}
	s.WaitFor("the line", func() bool { return typed(s, j.SessionID, "add-tests") })
	if log := s.KillAndLog(); strings.Count(log, "takes no connection in control mode") != 1 {
		t.Errorf("want one line about the connection in the log:\n%s", log)
	}
}
