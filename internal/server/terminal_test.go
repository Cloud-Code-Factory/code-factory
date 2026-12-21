package server_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The page opens a job's session as a live terminal (its token as a subprotocol, from its own origin), sees the
// session's screen, and what it types reaches the session.
func TestTerminalReachesTheJobsSession(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?job=" + j.ID + "&cols=100&rows=30"
	dial := func(url, origin, token string) (*websocket.Conn, *http.Response, error) {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"code-factory.v1", "token." + token}})
	}

	c, _, err := dial(ws, s.URL, s.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	var seen strings.Builder
	readUntil := func(want string) {
		t.Helper()
		for !strings.Contains(seen.String(), want) {
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("reading for %q: %v (got %q)", want, err, seen.String())
			}
			seen.Write(data)
		}
	}
	readUntil("fake claude: session " + j.SessionID)
	if err := c.Write(ctx, websocket.MessageBinary, []byte("hello-session\r")); err != nil {
		t.Fatal(err)
	}
	readUntil("got: hello-session")
	if got := s.Typed(j.SessionID); !slices.Equal(got, []string{"hello-session"}) {
		t.Errorf("typed into the session: %q", got)
	}

	for name, try := range map[string]struct {
		url, origin, token string
		want               int
	}{
		"no token":     {ws, s.URL, strings.Repeat("0", 64), http.StatusUnauthorized},
		"another site": {ws, "http://evil.example", s.Token, http.StatusForbidden},
		"no origin":    {ws, "", s.Token, http.StatusForbidden},
		"no such job":  {strings.Replace(ws, j.ID, "nope", 1), s.URL, s.Token, http.StatusNotFound},
	} {
		if _, resp, err := dial(try.url, try.origin, try.token); err == nil || resp == nil || resp.StatusCode != try.want {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			t.Errorf("%s: %d %v, want %d", name, code, err, try.want)
		}
	}
}

// A tmux window code-factory doesn't own opens as a terminal too (GET /api/term?window=<its id>): its screen shows,
// what is typed reaches it, and neither opening nor closing it kills or moves it. A job's own window, or anything
// else, isn't served this way.
func TestTerminalOnAWindowCodeFactoryDoesNotOwn(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	bg := context.Background()
	if _, err := s.Tmux.Run(bg, "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand", "cat"); err != nil {
		t.Fatal(err)
	}
	order := func() string {
		out, err := s.Tmux.Run(bg, "list-windows", "-t", "=code-factory", "-F", "#{window_index} #{window_id} #{window_name}")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := order()
	byHand, ok := jobWindow(t, s, "by-hand")
	if !ok {
		t.Fatal("no by-hand window")
	}
	mine, ok := jobWindow(t, s, j.Name)
	if !ok {
		t.Fatal("no job window")
	}

	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	ws := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?cols=100&rows=30&window="
	dial := func(window string) (*websocket.Conn, *http.Response, error) {
		h := http.Header{"Origin": {s.URL}}
		return websocket.Dial(ctx, ws+url.QueryEscape(window), &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	}
	c, _, err := dial(byHand.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageBinary, []byte("typed-by-hand\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for strings.Count(seen.String(), "typed-by-hand") < 2 { // the echo, then cat's copy
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading: %v (got %q)", err, seen.String())
		}
		seen.Write(data)
	}
	c.Close(websocket.StatusNormalClosure, "")

	for name, window := range map[string]string{"a job's window": mine.ID, "no such window": "@999", "not a window": "%1"} {
		if _, resp, err := dial(window); err == nil || resp == nil || resp.StatusCode != http.StatusNotFound {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			t.Errorf("%s: %d %v, want 404", name, code, err)
		}
	}
	s.WaitFor("the view to go", func() bool { return order() == before })
	if w, ok := jobWindow(t, s, "by-hand"); !ok || w.Dead || w.ID != byHand.ID {
		t.Errorf("the by-hand window after its terminal closed: %+v %v", w, ok)
	}
}
