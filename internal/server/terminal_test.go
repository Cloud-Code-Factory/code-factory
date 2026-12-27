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
	// A paste, which the page always marks as one: the session never asked for the markers, so it gets the text alone.
	if err := c.Write(ctx, websocket.MessageBinary, []byte("\x1b[200~pasted-text\x1b[201~\r")); err != nil {
		t.Fatal(err)
	}
	readUntil("got: pasted-text")
	if got := s.Typed(j.SessionID); !slices.Equal(got, []string{"hello-session", "pasted-text"}) {
		t.Errorf("typed into the session: %q", got)
	}

	for name, try := range map[string]struct {
		url, origin, token string
		want               int
	}{
		"no token":                  {ws, s.URL, strings.Repeat("0", 64), http.StatusUnauthorized},
		"another site":              {ws, "http://evil.example", s.Token, http.StatusForbidden},
		"no origin":                 {ws, "", s.Token, http.StatusForbidden},
		"no such job, and no token": {strings.Replace(ws, j.ID, "nope", 1), s.URL, strings.Repeat("0", 64), http.StatusUnauthorized},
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

// A window's terminal is refused, not closed as ended, while tmux can't be read: the page would close its window.
func TestAWindowThatCouldntBeLookedUpIsntReportedEnded(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	startWorking(t, s)
	q := "window=" + url.QueryEscape("@999")
	s.BreakTmuxReads(true)
	if code, status := closedWith(t, s, q); code != 0 || status != http.StatusServiceUnavailable {
		t.Errorf("tmux can't be read: closed with %d, refused with %d; want a 503", code, status)
	}
	s.BreakTmuxReads(false)
	if code, status := closedWith(t, s, q); code != 4000 {
		t.Errorf("tmux reads again: closed with %d, refused with %d; want 4000", code, status)
	}
}

// closedWith is the code the terminal at /api/term?<query> closes with, opened from the page; 0 when it was refused
// before the upgrade, with that status.
func closedWith(t *testing.T, s *testharness.Server, query string) (code websocket.StatusCode, status int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/api/term?cols=100&rows=30&"+query,
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}}, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err != nil {
		if resp == nil {
			t.Fatalf("%s: %v", query, err)
		}
		return 0, resp.StatusCode
	}
	defer c.CloseNow()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			return websocket.CloseStatus(err), 0
		}
	}
}

// Reconnecting to a job or a blank terminal that is gone closes the socket as a session ending does, since a browser
// can't read the status an upgrade is refused with. A request that isn't a WebSocket's still gets the 404.
func TestATerminalThatIsGoneClosesAsEnded(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	shell := openBlank(t, s, "acme/widgets", "shell")
	if code, b := s.Post("/api/terminal/close", `{"id":"`+shell.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	for name, q := range map[string]string{
		"no such job":             "job=nope",
		"a closed blank terminal": "terminal=" + shell.ID,
		"a closed window":         "window=" + url.QueryEscape("@999"),
		"a removed worker's":      "worker=gone&window=" + url.QueryEscape("@1"),
	} {
		if code, status := closedWith(t, s, q); code != 4000 {
			t.Errorf("%s: closed with %d, refused with %d; want 4000", name, code, status)
		}
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if code, status := closedWith(t, s, "job="+j.ID); code != 4000 {
		t.Errorf("a stopped job: closed with %d, refused with %d; want 4000", code, status)
	}
	r, err := http.NewRequest("GET", s.URL+"/api/term?job=nope", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Origin", s.URL)
	r.Header.Set("Authorization", "Bearer "+s.Token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("not a WebSocket: %d, want 404", resp.StatusCode)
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

	// A job's window is there, so it isn't reported as ended.
	if code, status := closedWith(t, s, "window="+url.QueryEscape(mine.ID)); code != 0 || status != http.StatusNotFound {
		t.Errorf("a job's window: closed with %d, refused with %d; want a 404", code, status)
	}
	for name, window := range map[string]string{"no such window": "@999", "not a window": "%1"} {
		if code, status := closedWith(t, s, "window="+url.QueryEscape(window)); code != 4000 {
			t.Errorf("%s: closed with %d, refused with %d; want 4000", name, code, status)
		}
	}
	s.WaitFor("the view to go", func() bool { return order() == before })
	if w, ok := jobWindow(t, s, "by-hand"); !ok || w.Dead || w.ID != byHand.ID {
		t.Errorf("the by-hand window after its terminal closed: %+v %v", w, ok)
	}
}

// A console that shows a terminal by itself (background in its query) leaves the size to the screen that has it, until
// it is typed in.
func TestATerminalShownInTheBackgroundLeavesTheSize(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	win, ok := jobWindow(t, s, j.Name)
	if !ok {
		t.Fatal("no job window")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute) // longer than its two WaitFors
	defer cancel()
	open := func(query string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/api/term?job="+j.ID+"&rows=30&"+query,
			&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}}, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.CloseNow() })
		go func() {
			for {
				if _, _, err := c.Read(ctx); err != nil {
					return
				}
			}
		}()
		return c
	}
	width := func() string {
		out, _ := s.Tmux.Run(ctx, "display-message", "-p", "-t", win.ID, "#{window_width}")
		return strings.TrimSpace(out)
	}
	open("cols=45")
	s.WaitFor("the phone's size", func() bool { return width() == "45" })
	mac := open("cols=160&background=1")
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if got := width(); got != "45" {
			t.Fatalf("shown in the background elsewhere, the terminal is %s wide, want 45", got)
		}
	}
	if err := mac.Write(ctx, websocket.MessageBinary, []byte("x")); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the size of the console typed in", func() bool { return width() == "160" })
}
