package term

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// sizedWindow is a tmux window whose size a test follows, with the terminals (serve) that open on it.
type sizedWindow struct {
	t    *testing.T
	ctx  context.Context
	tm   *tmux.Tmux
	pane string
	base string
}

// eachMachine runs test on a window of this machine's tmux, and on one reached as a worker's is: through a shell with a
// terminal of its own in between, as ssh -tt gives, which hears of a resize only when the size changes.
func eachMachine(t *testing.T, test func(t *testing.T, w sizedWindow)) {
	for _, on := range []string{"the Mac", "a worker"} {
		t.Run(on, func(t *testing.T) {
			tm, panes := privateTmux(t, [2]string{"work", "cat"}, [2]string{"other", "cat"})
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			t.Cleanup(cancel)
			// A console on another window, in use: whether a screen sets its window's size never depends on it.
			drain(ctx, dial(ctx, t, serve(t, tm, panes), "other"))
			served := tm
			if on == "a worker" {
				served = &tmux.Tmux{Bin: "tmux", Socket: tm.Socket, Host: "mini", Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
					if !tty {
						return exec.CommandContext(ctx, "sh", "-c", script)
					}
					cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelayPTY$")
					cmd.Env = append(os.Environ(), "CF_RELAY_PTY="+script)
					return cmd
				}}
			}
			test(t, sizedWindow{t, ctx, tm, panes["work"], serve(t, served, panes)})
		})
	}
}

// TestRelayPTY isn't a test: it is what stands for ssh -tt in eachMachine.
func TestRelayPTY(t *testing.T) {
	script := os.Getenv("CF_RELAY_PTY")
	if script == "" {
		t.Skip("run by eachMachine")
	}
	switch os.Getenv("CF_RELAY_LEAVES") {
	case "1":
		relayLeaving("CF_RELAY_LEAVES=0")
	case "0":
		files := inheritedRelayFiles()
		go func() {
			_, _ = files[0].Read(make([]byte, 1))
			os.Exit(0) // the far terminal goes with it, and its programs with that
		}()
		relayPTY(script)
	default:
		relayPTY(script)
	}
	os.Exit(0)
}

func drain(ctx context.Context, c *websocket.Conn) {
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
}

// open opens a terminal on the window at cols, as a console that shows it by itself does when background is true.
func (w sizedWindow) open(cols int, background bool) *websocket.Conn {
	w.t.Helper()
	url := fmt.Sprintf("%s/term?pane=work&cols=%d&rows=30", w.base, cols)
	if background {
		url += "&background=1"
	}
	c, _, err := websocket.Dial(w.ctx, url, &websocket.DialOptions{Subprotocols: []string{Subprotocol, "token.abc"}})
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { c.CloseNow() })
	drain(w.ctx, c)
	return c
}

func (w sizedWindow) resize(c *websocket.Conn, cols int, background bool) {
	w.t.Helper()
	write(w.ctx, w.t, c, websocket.MessageText, fmt.Sprintf(`{"type":"resize","cols":%d,"rows":30,"background":%t}`, cols, background))
}

func (w sizedWindow) typed(c *websocket.Conn, s string) {
	w.t.Helper()
	write(w.ctx, w.t, c, websocket.MessageBinary, s)
}

func (w sizedWindow) width() string {
	out, _ := w.tm.Run(w.ctx, "display-message", "-p", "-t", w.pane, "#{window_width}")
	return strings.TrimSpace(out)
}

func (w sizedWindow) wants(what string, cols int) {
	w.t.Helper()
	waitFor(w.t, fmt.Sprintf("%s: the window %d wide (it is %s)", what, cols, w.width()), func() bool { return w.width() == fmt.Sprint(cols) })
}

// stays fails if the window leaves cols in the next second.
func (w sizedWindow) stays(what string, cols int) {
	w.t.Helper()
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got := w.width(); got != fmt.Sprint(cols) {
			w.t.Fatalf("%s: the window is %s wide, want it left at %d", what, got, cols)
		}
	}
}

// attached waits for n clients on the window's view.
func (w sizedWindow) attached(n int) {
	w.t.Helper()
	waitFor(w.t, fmt.Sprintf("%d terminals attached", n), func() bool {
		out, _ := w.tm.Run(w.ctx, "list-clients", "-F", "#{pane_id}")
		return strings.Count(out, w.pane+"\n") == n
	})
}

// byHand attaches a terminal to the window by hand, at cols.
func (w sizedWindow) byHand(cols uint16) (f *os.File, detach func()) {
	w.t.Helper()
	cmd := exec.Command("tmux", "-L", w.tm.Socket, "attach-session", "-t", "=jobs")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: 40})
	if err != nil {
		w.t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, f) }()
	detach = func() { _ = f.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }
	w.t.Cleanup(detach)
	return f, detach
}

// The screen in use sets a terminal's size, never one that only shows it: opened by itself, or resized in the
// background. That one keeps its new size for when it is used.
func TestTheScreenInUseSetsTheSize(t *testing.T) {
	eachMachine(t, func(t *testing.T, w sizedWindow) {
		phone := w.open(45, false)
		w.wants("the phone opened it", 45)
		mac := w.open(160, true)
		w.attached(2)
		w.stays("the Mac's console shows it by itself", 45)
		w.resize(mac, 150, true)
		w.stays("the Mac's console resized in the background", 45)
		w.typed(mac, "\x1b[I")
		w.typed(mac, "\x1b[?1;2c")
		w.stays("what xterm sends by itself", 45)

		w.typed(mac, "x")
		w.wants("typed on the Mac", 150)
		w.resize(phone, 44, true)
		w.stays("the phone resized in the background", 150)
		w.typed(phone, "y")
		w.wants("typed on the phone", 44)
		w.resize(mac, 150, false)
		w.wants("focused on the Mac, its size unchanged", 150)
		w.resize(mac, 140, true)
		w.wants("the Mac, in use, resized", 140)
		w.open(50, false)
		w.wants("opened by hand on a third", 50)
	})
}

// Once the screen in use closes, one still showing the terminal takes the size: the one used last.
func TestAScreenLeftTakesTheSize(t *testing.T) {
	eachMachine(t, func(t *testing.T, w sizedWindow) {
		mac := w.open(160, false)
		w.wants("the Mac opened it", 160)
		w.open(120, true)
		phone := w.open(45, false)
		w.wants("the phone opened it", 45)
		w.attached(3)
		phone.CloseNow()
		w.wants("the phone gone", 160)
		w.resize(mac, 150, true)
		w.wants("and the Mac's follows its box", 150)
		mac.CloseNow()
		w.wants("the Mac gone", 120)
	})
}

// The only screen on a terminal sets its size however it was opened, and on every resize.
func TestTheOnlyScreenSetsTheSize(t *testing.T) {
	eachMachine(t, func(t *testing.T, w sizedWindow) {
		c := w.open(160, true)
		w.wants("opened by itself", 160)
		w.resize(c, 100, true)
		w.wants("resized in the background", 100)
		c.CloseNow()
		w.attached(0)
		w.open(90, true)
		w.wants("connected again by itself", 90)
	})
}

// A terminal attached by hand takes the size when it is used, and a console takes it back when it is used, by what is
// typed there too, but not in the background. When the one attached by hand goes, the console has it.
func TestAScreenTakesTheSizeBackFromOneAttachedByHand(t *testing.T) {
	eachMachine(t, func(t *testing.T, w sizedWindow) {
		c := w.open(100, false)
		w.wants("opened", 100)
		w.attached(1)
		hand, detach := w.byHand(80)
		w.wants("attached by hand", 80)
		w.typed(c, "x")
		w.wants("typed in the console", 100)
		_, _ = hand.WriteString("y")
		w.wants("typed by hand", 80)
		w.resize(c, 110, true)
		w.stays("the console resized in the background", 80)
		w.open(120, true)
		w.attached(3)
		w.stays("another console shows it by itself", 80)
		w.typed(c, "z")
		w.wants("typed in the console again", 110)
		_, _ = hand.WriteString("y")
		w.wants("typed by hand again", 80)
		w.resize(c, 105, true)
		w.stays("the console resized again", 80)
		detach()
		w.wants("the one attached by hand gone", 105)
	})
}

// slowly is tm, but once the function it returns is called, each answer about how a window is sized arrives a second
// after tmux gave it. asked waits for the first such answer.
func slowly(t *testing.T, tm *tmux.Tmux) (slowed *tmux.Tmux, slow, asked func()) {
	t.Helper()
	dir := t.TempDir()
	flag, wrapper := filepath.Join(dir, "slow"), filepath.Join(dir, "tmux")
	script := "#!/bin/sh\nfor a; do\n  if [ \"$a\" = list-clients ] && [ -e '" + flag + "' ]; then\n" +
		"    out=$(tmux \"$@\") || exit 1\n    touch '" + flag + ".asked'\n    sleep 1\n    printf '%s\\n' \"$out\"\n    exit 0\n  fi\ndone\nexec tmux \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &tmux.Tmux{Bin: wrapper, Socket: tm.Socket}, func() {
			if err := os.WriteFile(flag, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}, func() {
			t.Helper()
			waitFor(t, "tmux asked", func() bool { _, err := os.Stat(flag + ".asked"); return err == nil })
		}
}

// A screen that closes while tmux is being asked about the window doesn't get the size again: one still showing it does.
func TestAScreenThatLeavesMeanwhileIsNotPicked(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"}, [2]string{"other", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	drain(ctx, dial(ctx, t, serve(t, tm, panes), "other")) // in use, as in eachMachine
	slowed, slow, asked := slowly(t, tm)
	w := sizedWindow{t, ctx, tm, panes["work"], serve(t, slowed, panes)}
	mac := w.open(160, false)
	w.wants("the Mac opened it", 160)
	w.open(120, true)
	phone := w.open(45, false)
	w.wants("the phone opened it", 45)
	w.attached(3)
	time.Sleep(500 * time.Millisecond) // settled
	slow()
	phone.CloseNow()
	asked()
	mac.CloseNow()
	w.wants("both gone", 120)
}

// A console resized in the background just after a terminal attached by hand was used, while tmux's answer from before
// that is on its way, doesn't take the size.
func TestABackgroundResizeIsJudgedByWhatCameBefore(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	slowed, slow, asked := slowly(t, tm)
	w := sizedWindow{t, ctx, tm, panes["work"], serve(t, slowed, panes)}
	c := w.open(100, false)
	w.attached(1)
	hand, _ := w.byHand(80)
	w.wants("attached by hand", 80)
	w.resize(c, 100, false)
	w.wants("the console focused", 100)
	time.Sleep(500 * time.Millisecond) // settled
	slow()
	w.resize(c, 100, true) // has tmux asked, and changes nothing
	asked()
	_, _ = hand.WriteString("y")
	w.wants("typed by hand", 80)
	w.resize(c, 110, true)
	w.stays("the console resized in the background", 80)
	w.stays("and once tmux has answered again", 80)
}

// Typing on takes the size even where tmux answers slower than the keys come, as a worker's can.
func TestTypingOnTakesTheSizeFromASlowTmux(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	slowed, slow, _ := slowly(t, tm)
	w := sizedWindow{t, ctx, tm, panes["work"], serve(t, slowed, panes)}
	mac := w.open(160, true)
	w.wants("the Mac opened it", 160)
	w.open(45, false)
	w.wants("the phone opened it", 45)
	w.attached(2)
	time.Sleep(700 * time.Millisecond) // settled
	slow()
	for end := time.Now().Add(4 * time.Second); w.width() != "160"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("typing on the Mac for 4s left the window %s wide, want 160", w.width())
		}
		w.typed(mac, "x")
	}
}

// A worker whose connection dropped can keep a closed screen's client, which isn't a terminal attached by hand: the
// console that connects again by itself has the size all the same, and its window's changes.
func TestAClientAWorkerHoldsOnToDoesNotKeepTheSize(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	files := relayFiles(t)
	served := &tmux.Tmux{Bin: "tmux", Socket: tm.Socket, Host: "mini", Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
		if !tty {
			return exec.CommandContext(ctx, "sh", "-c", script)
		}
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelayPTY$")
		cmd.Env = append(os.Environ(), "CF_RELAY_PTY="+script, "CF_RELAY_LEAVES=1")
		cmd.ExtraFiles = files
		return cmd
	}}
	w := sizedWindow{t, ctx, tm, panes["work"], serve(t, served, panes)}
	c := w.open(100, false)
	w.wants("opened", 100)
	time.Sleep(500 * time.Millisecond) // settled
	c.CloseNow()
	time.Sleep(500 * time.Millisecond)
	w.attached(1) // still there
	c = w.open(90, true)
	w.wants("connected again by itself", 90)
	w.attached(2)
	time.Sleep(3 * time.Second) // longer than a client that has left takes to go
	w.resize(c, 80, true)
	w.wants("resized in the background", 80)
}

// A client on the view that no screen here has, whose name was never known (its connection dropped before that, or it is
// from before Code Factory restarted), isn't one attached by hand either.
func TestAClientFromBeforeDoesNotKeepTheSize(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	w := sizedWindow{t, ctx, tm, panes["work"], serve(t, tm, panes)}
	first := w.open(100, false)
	w.wants("opened", 100)
	out, err := tm.Run(ctx, "list-clients", "-F", "#{client_session}")
	if err != nil {
		t.Fatal(err)
	}
	old := tm.Attach(ctx, strings.TrimSpace(out), "old", false)
	f, err := pty.StartWithSize(old, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close(); _ = old.Process.Kill(); _ = old.Wait() })
	go func() { _, _ = io.Copy(io.Discard, f) }()
	w.attached(2)
	first.CloseNow()
	w.attached(1)
	c := w.open(90, true)
	w.wants("opened by itself", 90)
	time.Sleep(3 * time.Second) // longer than a client that has left takes to go
	w.resize(c, 80, true)
	w.wants("resized in the background", 80)
}

// When tmux fails partway through setting the flags, a screen whose flag had come off gets it again, though another was
// used before the next try.
func TestAFlagSetBeforeAFailureIsKnown(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	flag, wrapper := filepath.Join(dir, "fail"), filepath.Join(dir, "tmux")
	// Once, a call that takes a flag off does only that, then fails.
	script := "#!/bin/sh\nif [ -e '" + flag + "' ]; then\n  case \"$*\" in *!ignore-size*)\n    rm '" + flag + "'\n" +
		"    while [ \"$1\" != refresh-client ]; do shift; done\n    tmux -L '" + tm.Socket + "' \"$1\" \"$2\" \"$3\" \"$4\" \"$5\"\n    exit 1;;\n  esac\nfi\nexec tmux \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w := sizedWindow{t, ctx, tm, panes["work"], serve(t, &tmux.Tmux{Bin: wrapper, Socket: tm.Socket}, panes)}
	phone := w.open(45, false)
	w.wants("the phone opened it", 45)
	mac := w.open(160, true)
	w.attached(2)
	time.Sleep(500 * time.Millisecond) // settled
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	w.typed(mac, "x")
	waitFor(t, "tmux to fail", func() bool { _, err := os.Stat(flag); return os.IsNotExist(err) })
	w.typed(phone, "y")
	w.wants("typed on the phone", 45)
	time.Sleep(500 * time.Millisecond)
	w.resize(mac, 150, true)
	w.stays("the Mac resized in the background", 45)
}

// The wheel or a button is use of the screen; the mouse only moving over it isn't.
func TestTheMouseTakesTheSize(t *testing.T) {
	eachMachine(t, func(t *testing.T, w sizedWindow) {
		w.open(45, false)
		w.wants("the phone opened it", 45)
		mac := w.open(160, true)
		w.attached(2)
		w.typed(mac, "\x1b[<35;10;5M")
		w.stays("the mouse moved over the Mac's", 45)
		w.typed(mac, "\x1b[<64;10;5M")
		w.wants("scrolled on the Mac", 160)
	})
}

// A name a closed screen's client had can be given to a new client once that one has gone, which isn't one a worker
// holds on to.
func TestAClientGivenAnotherOnesNameIsNotHeld(t *testing.T) {
	w := &sized{view: "web-w1", left: map[string]time.Time{"/dev/pts/5": time.Now().Add(-time.Minute)}}
	held := []tmux.Client{{Name: "/dev/pts/5", Session: "web-w1"}}
	if _, _, stale := w.others(held, nil); len(stale) != 1 {
		t.Fatalf("a client held on to for a minute: stale %q, want it", stale)
	}
	w.others(nil, nil) // it has gone
	if byHand, going, stale := w.others(held, nil); byHand || !going || len(stale) != 0 {
		t.Errorf("a new client of its name: by hand %t, going %t, stale %q; want it given time to be named", byHand, going, stale)
	}
}
