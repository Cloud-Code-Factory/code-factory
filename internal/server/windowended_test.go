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

// A window nobody owns whose program is ended in its browser terminal is out of the state once that terminal closes: the
// page reads the state then, and would show the window again.
func TestAnUnknownWindowEndedInItsTerminalIsOffTheStateAtOnce(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	startWorking(t, s) // tmux and its session stay up without the window
	id, err := s.Tmux.Run(context.Background(), "new-window", "-d", "-P", "-F", "#{window_id}", "-t", "=code-factory:", "-n", "by-hand", "cat")
	if err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the window to be listed", func() bool { return len(terminalsNow(t, s).UnknownWindows) == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?cols=100&rows=30&window=" + strings.Replace(strings.TrimSpace(id), "@", "%40", 1)
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
		Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageBinary, []byte{4}); err != nil { // Ctrl-D
		t.Fatal(err)
	}
	for err == nil {
		_, _, err = c.Read(ctx)
	}
	if code := websocket.CloseStatus(err); code != 4000 {
		t.Fatalf("the terminal closed with %v (%v), want 4000", code, err)
	}
	if st := terminalsNow(t, s); st.UnknownWindows == nil || len(st.UnknownWindows) != 0 {
		t.Errorf("unknown windows: %+v", st.UnknownWindows)
	}
}
