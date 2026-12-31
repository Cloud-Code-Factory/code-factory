package term

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// sockets numbers the tmux servers this test process starts, so no two tests share one.
var sockets atomic.Int64

// privateTmux starts a tmux server for this test alone, on its own -L socket and with no config, holding a session
// "jobs" (120×30) with a window per {name, command}, the first being the session's first window. It returns the Tmux
// and the pane id of each window by name, and kills the server when the test is over.
func privateTmux(t *testing.T, windows ...[2]string) (*tmux.Tmux, map[string]string) {
	t.Helper()
	testenv.RequireTmux(t)
	socket := fmt.Sprintf("cf-term-%d-%d", os.Getpid(), sockets.Add(1))
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", socket}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	panes := map[string]string{}
	for i, w := range windows {
		if i == 0 {
			panes[w[0]] = run("-f", "/dev/null", "new-session", "-d", "-s", "jobs", "-x", "120", "-y", "30",
				"-n", w[0], "-P", "-F", "#{pane_id}", w[1])
			t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
			continue
		}
		panes[w[0]] = run("new-window", "-d", "-t", "=jobs:", "-n", w[0], "-P", "-F", "#{pane_id}", w[1])
	}
	return &tmux.Tmux{Bin: "tmux", Socket: socket}, panes
}

// waitFor checks ok every 50ms, failing the test after 5s, naming what it waited for.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 5s for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// serve serves New(tm)'s terminals at /term?pane=<name>, the name being a window's from privateTmux (any other is
// passed on as it is), and returns the server's ws:// base.
func serve(t *testing.T, tm *tmux.Tmux, panes map[string]string) string {
	t.Helper()
	terms := New(tm)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("pane")
		pane, ok := panes[name]
		if !ok {
			pane = name
		}
		terms.Serve(w, r, pane, nil)
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

// dial opens a terminal on the window called name at 100×30, as the page does, checking the server chose Subprotocol.
func dial(ctx context.Context, t *testing.T, base, name string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(ctx, base+"/term?pane="+name+"&cols=100&rows=30",
		&websocket.DialOptions{Subprotocols: []string{Subprotocol, "token.abc"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	c.SetReadLimit(1 << 20)
	if got := c.Subprotocol(); got != Subprotocol {
		t.Fatalf("subprotocol %q, want %q", got, Subprotocol)
	}
	return c
}

// readUntil reads screen frames into seen until it holds want, failing the test if the connection ends first. Text
// frames are skipped.
func readUntil(ctx context.Context, t *testing.T, c *websocket.Conn, seen *strings.Builder, want string) {
	t.Helper()
	for !strings.Contains(seen.String(), want) {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading until %q: %v; seen %q", want, err, seen.String())
		}
		if typ == websocket.MessageBinary {
			seen.Write(b)
		}
	}
}

// readMatch is readUntil for a pattern.
func readMatch(ctx context.Context, t *testing.T, c *websocket.Conn, seen *strings.Builder, want *regexp.Regexp) {
	t.Helper()
	for !want.MatchString(seen.String()) {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading until %v: %v; seen %q", want, err, seen.String())
		}
		if typ == websocket.MessageBinary {
			seen.Write(b)
		}
	}
}

// readText reads frames until a text frame, skipping the screen, and returns it.
func readText(ctx context.Context, t *testing.T, c *websocket.Conn) string {
	t.Helper()
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading a text frame: %v", err)
		}
		if typ == websocket.MessageText {
			return string(b)
		}
	}
}

// write sends one frame, failing the test if it can't.
func write(ctx context.Context, t *testing.T, c *websocket.Conn, typ websocket.MessageType, s string) {
	t.Helper()
	if err := c.Write(ctx, typ, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

// logBuffer keeps what is logged, for a test to read while the server's goroutines still log.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLog returns what is logged from now until the test is over, which still goes where it went before. slog's
// default logger writes through the log package, whose output, unlike that logger, can be put back as it was.
func captureLog(t *testing.T) *logBuffer {
	t.Helper()
	logged, was := &logBuffer{}, log.Writer()
	log.SetOutput(io.MultiWriter(was, logged))
	t.Cleanup(func() { log.SetOutput(was) })
	return logged
}

// clients lists the clients on tm's server by size.
func clients(tm *tmux.Tmux) string {
	out, _ := tm.Run(context.Background(), "list-clients", "-F", "#{client_width}x#{client_height}")
	return strings.TrimSpace(out)
}

// views counts the view sessions on tm's server.
func views(tm *tmux.Tmux) int {
	out, _ := tm.Run(context.Background(), "list-sessions", "-F", "#{session_name}")
	n := 0
	for _, s := range strings.Fields(out) {
		if strings.HasPrefix(s, tmux.ViewPrefix) {
			n++
		}
	}
	return n
}

// The terminal shows the pane: what is typed echoes, a link the pane prints arrives as OSC 8, and tmux's copy reaches
// the browser as OSC 52. A resize under the least size gives the least, a ping gets a pong, and once the
// browser closes no client is left and the window's one view stays. A pane that isn't there is a 404.
func TestTerminal(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "sh"})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := dial(ctx, t, base, "work")
	var seen strings.Builder

	write(ctx, t, c, websocket.MessageBinary, "echo typed-$((40+2))\r")
	readUntil(ctx, t, c, &seen, "typed-42")

	write(ctx, t, c, websocket.MessageBinary, `printf '\033]8;;https://example.com/x\033\\the-link\033]8;;\033\\\n'`+"\r")
	link := regexp.MustCompile("\x1b]8;[^;\x1b\x07]*;https://example.com/x(\x1b\\\\|\x07)")
	readMatch(ctx, t, c, &seen, link)

	if _, err := tm.Run(ctx, "set-buffer", "-w", "copied-text"); err != nil {
		t.Fatal(err)
	}
	readMatch(ctx, t, c, &seen, regexp.MustCompile("\x1b]52;[a-z]*;Y29waWVkLXRleHQ="))

	write(ctx, t, c, websocket.MessageText, `{"type":"resize","cols":20,"rows":5}`)
	waitFor(t, "the client at 40x8", func() bool { return clients(tm) == "40x8" })

	write(ctx, t, c, websocket.MessageText, `{"type":"ping"}`)
	if got := readText(ctx, t, c); got != `{"type":"pong"}` {
		t.Errorf("ping answered %q", got)
	}

	c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "no client left", func() bool { return clients(tm) == "" })
	if n := views(tm); n != 1 {
		t.Errorf("%d views after the terminal closed, want 1", n)
	}

	for _, name := range []string{"%999", "nope"} {
		res, err := http.Get("http" + strings.TrimPrefix(base, "ws") + "/term?pane=" + strings.ReplaceAll(name, "%", "%25"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("pane %q: status %d, want 404", name, res.StatusCode)
		}
	}
}

// When tmux refuses the keys (here a read-only client is attached, which tmux 3.7 on makes the current client), they
// are dropped and the terminal stays open; keys typed once tmux takes them again arrive. The client stays until the log
// says the keys were refused: a pong does not say so, as keys are typed beside the loop that answers a ping.
func TestTerminalStaysWhenTypingFails(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := dial(ctx, t, base, "work")
	var seen strings.Builder
	write(ctx, t, c, websocket.MessageBinary, "before\r")
	readUntil(ctx, t, c, &seen, "before")

	ro := exec.Command("tmux", "-L", tm.Socket, "-C", "attach-session", "-r", "-t", "=jobs")
	in, err := ro.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := ro.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Process.Kill(); _ = ro.Wait() })
	waitFor(t, "the read-only client", func() bool {
		out, _ := tm.Run(ctx, "list-clients", "-F", "#{client_flags}")
		return strings.Contains(out, "read-only")
	})
	if err := tm.Type(ctx, panes["work"], []byte("x")); err == nil {
		testenv.SkipTmuxTakesKeys(t)
	}
	logged := captureLog(t)
	write(ctx, t, c, websocket.MessageBinary, "dropped\r")
	waitFor(t, "tmux to refuse the keys", func() bool {
		return strings.Contains(logged.String(), "terminal: keys dropped")
	})
	write(ctx, t, c, websocket.MessageText, `{"type":"ping"}`)
	if got := readText(ctx, t, c); got != `{"type":"pong"}` {
		t.Fatalf("ping answered %q", got)
	}

	_ = in.Close()
	_ = ro.Wait()
	waitFor(t, "the read-only client gone", func() bool {
		out, _ := tm.Run(ctx, "list-clients", "-F", "#{client_flags}")
		return !strings.Contains(out, "read-only")
	})
	write(ctx, t, c, websocket.MessageBinary, "after\r")
	readUntil(ctx, t, c, &seen, "after")
	screen, _ := tm.Run(ctx, "capture-pane", "-p", "-t", panes["work"])
	if strings.Contains(screen, "dropped") {
		t.Errorf("keys typed while tmux refused them arrived: %q", screen)
	}
}

// Keys go to each terminal's own pane, whichever window is current, in order and as they are: escape, control and
// multibyte characters, and a paste of 34 KB in one frame. A terminal's reply to tmux never reaches the pane.
func TestTerminalTypesIntoItsOwnPane(t *testing.T) {
	dir := t.TempDir()
	record := func(name string) string { // a pane that keeps every byte it is given in a file
		return fmt.Sprintf("stty raw -echo; exec cat > '%s'", filepath.Join(dir, name))
	}
	tm, panes := privateTmux(t, [2]string{"one", record("one")}, [2]string{"two", record("two")})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	waitFor(t, "both panes recording", func() bool {
		for _, n := range []string{"one", "two"} {
			if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
				return false
			}
		}
		return true
	})
	one, two := dial(ctx, t, base, "one"), dial(ctx, t, base, "two")
	for _, c := range []*websocket.Conn{one, two} {
		go func() { // drain the screen
			for {
				if _, _, err := c.Read(ctx); err != nil {
					return
				}
			}
		}()
	}
	paste := strings.Repeat("0123456789abcdef", 34*1024/16)
	frames := map[string][]string{
		"one": {"first ", "\x1b", "\x1b[A", "\x03", "\x1b[I", "héllo ✓ ", paste, "\x1b[O", " last"},
		"two": {"second ", "\x7f", "日本語", "\x1b[?62;22c", "\r", "end"},
	}
	want := map[string]string{
		"one": "first \x1b\x1b[A\x03héllo ✓ " + paste + " last",
		"two": "second \x7f日本語\rend",
	}
	if _, err := tm.Run(ctx, "select-window", "-t", panes["two"]); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		done := true
		for name, c := range map[string]*websocket.Conn{"one": one, "two": two} {
			if i < len(frames[name]) {
				done = false
				write(ctx, t, c, websocket.MessageBinary, frames[name][i])
			}
		}
		if done {
			break
		}
	}
	for _, name := range []string{"one", "two"} {
		var got []byte
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			got, _ = os.ReadFile(filepath.Join(dir, name))
			if len(got) >= len(want[name]) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond) // anything more, such as a reply, would have arrived by now
		got, _ = os.ReadFile(filepath.Join(dir, name))
		if !bytes.Equal(got, []byte(want[name])) {
			if len(got) > 200 || len(want[name]) > 200 {
				t.Errorf("pane %s got %d bytes, want %d; starts %q", name, len(got), len(want[name]), got[:min(len(got), 80)])
			} else {
				t.Errorf("pane %s got %q, want %q", name, got, want[name])
			}
		}
	}
}

// A paste, and several lines from the compose box with the Enter right behind them, reach a program that didn't ask for
// bracketed paste as plain text, and one that did as one paste.
func TestTerminalPaste(t *testing.T) {
	dir := t.TempDir()
	record := func(name, ask string) string {
		return fmt.Sprintf("stty raw -echo; %s exec cat > '%s'", ask, filepath.Join(dir, name))
	}
	tm, panes := privateTmux(t, [2]string{"plain", record("plain", "")},
		[2]string{"asked", record("asked", `printf '\033[?2004h';`)})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const frames = "\x1b[200~hello\x1b[201~|x|\x1b[200~one\rtwo é\x1b[201~\r"
	for name, want := range map[string]string{
		"plain": "helloxone\rtwo é\r",
		"asked": strings.ReplaceAll(frames, "|", ""),
	} {
		file := filepath.Join(dir, name)
		waitFor(t, name+" recording", func() bool { _, err := os.Stat(file); return err == nil })
		c := dial(ctx, t, base, name)
		var seen strings.Builder
		readMatch(ctx, t, c, &seen, regexp.MustCompile(`\x1b\[\?2004h`)) // tmux asks the page for it either way
		for _, f := range strings.Split(frames, "|") {
			write(ctx, t, c, websocket.MessageBinary, f)
		}
		var got []byte
		waitFor(t, name+"'s keys", func() bool { got, _ = os.ReadFile(file); return len(got) >= len(want) })
		time.Sleep(100 * time.Millisecond) // anything more would have arrived by now
		if got, _ = os.ReadFile(file); string(got) != want {
			t.Errorf("%s got %q, want %q", name, got, want)
		}
	}
}

// The page hears when copy mode turns on in the terminal's pane, and then off: the first mode frame is on.
func TestTerminalSaysCopyMode(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "seq 1 100; exec cat"})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := dial(ctx, t, base, "work")
	waitFor(t, "the terminal attached", func() bool { return clients(tm) == "100x30" })
	time.Sleep(time.Second) // a few polls with copy mode off: none of them may say so
	if _, err := tm.Run(ctx, "copy-mode", "-t", panes["work"]); err != nil {
		t.Fatal(err)
	}
	if got := readText(ctx, t, c); got != `{"type":"mode","in_mode":true}` {
		t.Fatalf("first mode frame %q", got)
	}
	if _, err := tm.Run(ctx, "send-keys", "-t", panes["work"], "-X", "cancel"); err != nil {
		t.Fatal(err)
	}
	if got := readText(ctx, t, c); got != `{"type":"mode","in_mode":false}` {
		t.Fatalf("second mode frame %q", got)
	}
}

// A phone in portrait fits about 45 columns: the pty, and the window (window-size latest), take the size the page
// draws, on connect and on a resize. When a terminal attached by hand has resized the window since, the page
// sending its size again, unchanged, takes the window back.
func TestTerminalTakesAPhonesSize(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	win, err := tm.Run(ctx, "display-message", "-p", "-t", panes["work"], "#{window_id}")
	if err != nil {
		t.Fatal(err)
	}
	if err := tm.SizeToLatest(ctx, strings.TrimSpace(win)); err != nil {
		t.Fatal(err)
	}
	sizes := func(format string) string {
		out, _ := tm.Run(context.Background(), "list-windows", "-a", "-F", format)
		return out
	}
	c, _, err := websocket.Dial(ctx, base+"/term?pane=work&cols=45&rows=30",
		&websocket.DialOptions{Subprotocols: []string{Subprotocol, "token.abc"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	clientSize := func() string {
		out, _ := tm.Run(context.Background(), "list-clients", "-F", "#{client_width}x#{client_height}")
		return strings.TrimSpace(out)
	}
	waitFor(t, "the pty at 45x30", func() bool { return clientSize() == "45x30" })
	waitFor(t, "the window 45 wide", func() bool { return strings.Contains(sizes("#{window_name} #{window_width}"), "work 45") })
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":42,"rows":12}`)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pty at 42x12", func() bool { return clientSize() == "42x12" })
	time.Sleep(500 * time.Millisecond) // settled: a look still on its way would take the size back for the phone, just used

	// A terminal on the Mac attaches to the window, at its own size, and the window follows it.
	other := exec.Command("tmux", "-L", tm.Socket, "attach-session", "-t", "=jobs")
	other.Env = append(os.Environ(), "TERM=xterm-256color")
	f, err := pty.StartWithSize(other, &pty.Winsize{Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close(); _ = other.Process.Kill(); _ = other.Wait() })
	go func() { _, _ = io.Copy(io.Discard, f) }()
	waitFor(t, "the window 120 wide", func() bool { return strings.Contains(sizes("#{window_name} #{window_width}"), "work 120") })
	// The page sends its size again, unchanged: the window is the phone's again.
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":42,"rows":12}`)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the window 42 wide again", func() bool { return strings.Contains(sizes("#{window_name} #{window_width}"), "work 42") })
}

// A terminal that couldn't be set up closes with CloseSetup and the reason, not CloseEnded: the session is still
// there, so the page keeps its window. A session that ends closes with CloseEnded.
func TestTerminalSaysWhyItCouldntOpen(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	// A tmux that refuses to make a view's session, as when tmux is too busy to answer.
	wrapper := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\nfor a; do [ \"$a\" = new-session ] && exit 1; done\nexec tmux \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := &tmux.Tmux{Bin: wrapper, Socket: tm.Socket}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := dial(ctx, t, serve(t, broken, panes), "work")
	_, _, err := c.Read(ctx)
	if got := websocket.CloseStatus(err); got != CloseSetup {
		t.Fatalf("close code %d (%v), want %d", got, err, CloseSetup)
	}
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Reason != "couldn't open that window" {
		t.Errorf("close reason: %v", err)
	}

	c = dial(ctx, t, serve(t, tm, panes), "work")
	if err := c.Write(ctx, websocket.MessageBinary, []byte("attached\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	readUntil(ctx, t, c, &seen, "attached")
	if _, err := tm.Run(ctx, "kill-window", "-t", panes["work"]); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err = c.Read(ctx); err != nil {
			break
		}
	}
	if got := websocket.CloseStatus(err); got != CloseEnded {
		t.Errorf("a session that ended: close code %d (%v), want %d", got, err, CloseEnded)
	}
}

// A pane that is gone closes the socket with CloseEnded, which closes the page's window. A tmux that couldn't be asked is
// no proof of that: the terminal is refused before the upgrade, and the page tries again.
func TestTerminalSaysEndedOnlyWhenThePaneIsGone(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := dial(ctx, t, serve(t, tm, panes), "%25999")
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != CloseEnded {
		t.Errorf("a pane that is gone: %v, want %d", err, CloseEnded)
	}
	for name, script := range map[string]string{
		"a tmux that fails":   "echo 'server exited unexpectedly' >&2; exit 1",
		"a tmux that is shot": "kill -9 $$",
	} {
		wrapper := filepath.Join(t.TempDir(), "tmux")
		if err := os.WriteFile(wrapper, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, resp, err := websocket.Dial(ctx, serve(t, &tmux.Tmux{Bin: wrapper, Socket: tm.Socket}, panes)+"/term?pane=work",
			&websocket.DialOptions{Subprotocols: []string{Subprotocol}})
		if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("%s: %v %v, want a 503", name, resp, err)
		}
	}
}

// A window's terminal is told its tmux server, and naming another one on connecting again finds the window gone: a new
// server gives its id to another window.
func TestTerminalOnAWindowKnowsItsServer(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pid, err := tm.ServerPID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	frame := fmt.Sprintf(`{"type":"server","server":"%d"}`, pid)
	if got := readText(ctx, t, dial(ctx, t, base, "work&window=x")); got != frame {
		t.Errorf("told %s, want %s", got, frame)
	}
	if got := readText(ctx, t, dial(ctx, t, base, fmt.Sprintf("work&window=x&server=%d", pid))); got != frame {
		t.Errorf("on the same server: %s, want %s", got, frame)
	}
	c := dial(ctx, t, base, "work&window=x&server=1")
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != CloseEnded {
		t.Errorf("on another server: %v, want %d", err, CloseEnded)
	}
}

// On a worker, an ssh that drops, while the terminal opens or once it is attached, closes it as unreachable: the page
// connects again. Only a pane that is gone ends it.
func TestAWorkersTerminalOutlivesItsSSH(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for name, drops := range map[string]string{"while it opens": "new-session", "once attached": "attach-session"} {
		// A server each: the view one leaves behind would let the other open without a new-session.
		tm, panes := privateTmux(t, [2]string{"work", "cat"})
		over := &tmux.Tmux{Bin: "tmux", Socket: tm.Socket, Over: func(ctx context.Context, script string, _ bool) *exec.Cmd {
			if strings.Contains(script, drops) {
				script = "exit 255"
			}
			return exec.CommandContext(ctx, "sh", "-c", script)
		}}
		c := dial(ctx, t, serve(t, over, panes), "work")
		if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != CloseUnreachable {
			t.Errorf("%s: %v, want %d", name, err, CloseUnreachable)
		}
	}
}

// An SSH session the worker refused, whichever of the terminal's calls it was for, closes it as unreachable, saying so:
// the page connects again. One that tmux itself fails while the view is made is a failed setup, as before.
func TestARefusedSSHSessionIsTriedAgain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const refusal = "echo 'SSH session rejected: rate_limited' >&2; exit 1"
	const why = "the worker refused the connection (rate_limited)"
	const spent = "echo 'SSH exec failed: This Sprite reached its spend limit of $2.00, so it is stopped.' >&2; exit 1"
	const stopped = "the worker is stopped at its spend limit: Settings › Workers says when it can start"
	for name, c := range map[string]struct {
		call, script, why string
		code              websocket.StatusCode
	}{
		"while its pane is looked up": {"display-message", refusal, why, CloseUnreachable},
		"while its view is made":      {"new-session", refusal, why, CloseUnreachable},
		"while it attaches":           {"attach-session", refusal, why, CloseUnreachable},
		"stopped, on the lookup":      {"display-message", spent, stopped, CloseUnreachable},
		"stopped, on making its view": {"new-session", spent, stopped, CloseUnreachable},
		"stopped, on attaching":       {"attach-session", spent, stopped, CloseUnreachable},
		"tmux failing":                {"new-session", "echo 'some tmux error' >&2; exit 1", "couldn't open that window", CloseSetup},
	} {
		tm, panes := privateTmux(t, [2]string{"work", "cat"})
		over := &tmux.Tmux{Bin: "tmux", Socket: tm.Socket, Over: func(ctx context.Context, script string, _ bool) *exec.Cmd {
			if strings.Contains(script, c.call) {
				script = c.script
			}
			return exec.CommandContext(ctx, "sh", "-c", script)
		}}
		conn := dial(ctx, t, serve(t, over, panes), "work")
		var err error
		for err == nil {
			var kind websocket.MessageType
			var drew []byte
			// The page takes any screen for a terminal that is back, and starts its retry wait over.
			if kind, drew, err = conn.Read(ctx); err == nil && kind == websocket.MessageBinary {
				t.Errorf("%s: %q was drawn", name, drew)
			}
		}
		var closed websocket.CloseError
		if !errors.As(err, &closed) || closed.Code != c.code || closed.Reason != c.why {
			t.Errorf("%s: %v, want %d %q", name, err, c.code, c.why)
		}
	}
}

// A scroll frame scrolls the pane's history in copy mode, by its lines (back, above 0; forward, below 0), and scrolling
// forward past the bottom leaves copy mode; a leave frame leaves it. The page hears of each through mode frames.
func TestTerminalScrolls(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "seq 1 300; exec cat"})
	base := serve(t, tm, panes)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p := panes["work"]
	waitFor(t, "the history", func() bool {
		out, _ := tm.Run(ctx, "display-message", "-p", "-t", p, "#{history_size}")
		return strings.TrimSpace(out) != "0"
	})
	c := dial(ctx, t, base, "work")
	go func() { // drain the screen and mode frames
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	// Once attached at its size: a window resized under copy mode may move its place in the history.
	waitFor(t, "the terminal attached", func() bool {
		out, _ := tm.Run(ctx, "list-clients", "-F", "#{client_width}x#{client_height}")
		return strings.Contains(out, "100x30")
	})
	send := func(s string) {
		t.Helper()
		if err := c.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	state := func(want string) {
		t.Helper()
		waitFor(t, "the pane at "+want, func() bool {
			out, _ := tm.Run(ctx, "display-message", "-p", "-t", p, "#{pane_in_mode} #{scroll_position}")
			return strings.TrimSpace(out) == want || want == "out" && strings.HasPrefix(out, "0")
		})
	}
	send(`{"type":"scroll","lines":12}`)
	state("1 12")
	send(`{"type":"scroll","lines":-5}`)
	state("1 7")
	send(`{"type":"scroll","lines":-50}`)
	state("out")
	send(`{"type":"scroll","lines":3}`)
	state("1 3")
	send(`{"type":"leave"}`)
	state("out")
}
