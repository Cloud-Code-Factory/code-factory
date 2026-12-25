package testworker

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/term"
)

// The first-run terminal over real SSH: closed early, its claude and its folder are gone from the worker; opened again
// and finished, it closes by itself and leaves nothing either.
func TestAnAccountsFirstRunFinishesOverSSH(t *testing.T) {
	w := Start(t)
	s := serveOn(t, w)
	if out, err := w.Command(`printf '{"numStartups": 0}' > ~/.claude.json`).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	open := func() *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(context.Background(), "ws://"+s.Host+"/api/term/first-run?worker="+w.Alias+"&configDir=&cols=100&rows=30",
			&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"http://" + s.Host}}, Subprotocols: []string{term.Subprotocol, "token." + s.Token}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		waitFor(t, w, "pgrep -x fakeclaude >/dev/null && ls ~/.code-factory/first-run | wc -l", "1")
		return c
	}
	const nothing = "pgrep -x fakeclaude >/dev/null || [ -e ~/.code-factory/first-run ] || echo gone"
	_ = open().CloseNow()
	waitFor(t, w, nothing, "gone")

	c := open()
	if err := c.Write(context.Background(), websocket.MessageBinary, []byte("1\r")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if code := websocket.CloseStatus(err); code != term.CloseEnded {
				t.Errorf("closed with %v, want %d", err, term.CloseEnded)
			}
			break
		}
	}
	waitFor(t, w, nothing, "gone")
}
