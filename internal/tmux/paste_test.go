package tmux

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pasted is text as the page sends a paste of it.
func pasted(text string) string { return "\x1b[200~" + text + "\x1b[201~" }

// recorder is a command for a pane that keeps every byte it is given in the file at path, once its program has asked
// for bracketed paste, when asks is true.
func recorder(path string, asks bool) string {
	ask := ""
	if asks {
		ask = `printf '\033[?2004h'; `
	}
	return "stty raw -echo; " + ask + "exec cat > " + shellQuote(path)
}

// recorded waits until the file at path holds as many bytes as want, and fails the test unless they are want.
func recorded(t *testing.T, path, want string) {
	t.Helper()
	var got string
	read := func() {
		b, _ := os.ReadFile(path)
		got = string(b)
	}
	for deadline := time.Now().Add(5 * time.Second); len(got) < len(want) && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		read()
	}
	time.Sleep(100 * time.Millisecond) // anything more would have arrived by now
	read()
	if got == want {
		return
	}
	if len(got) > 300 || len(want) > 300 {
		t.Errorf("got %d bytes, want %d; starts %q, ends %q", len(got), len(want), got[:min(len(got), 80)], got[max(0, len(got)-80):])
		return
	}
	t.Errorf("got %q, want %q", got, want)
}

// noBuffers fails the test if tm holds a paste buffer.
func noBuffers(t *testing.T, tm *Tmux) {
	t.Helper()
	if out, err := tm.Run(context.Background(), "list-buffers"); err != nil || out != "" {
		t.Errorf("buffers left: %q %v", out, err)
	}
}

// A paste arrives with its markers only in a program that asked for bracketed paste, byte for byte, in order with what
// is typed around it, and leaves no tmux buffer behind.
func TestTypePaste(t *testing.T) {
	large := strings.Repeat("0123456789\tabcdé ✓ 日本語;\r\n", 1500) // some 50 KB
	for name, c := range map[string]struct {
		frames       []string
		plain, asked string // what a program that didn't ask gets, and one that did
	}{
		"a paste":                 {[]string{pasted("hello")}, "hello", pasted("hello")},
		"typed around, one frame": {[]string{"a\x1b[A" + pasted("b\rc") + "\x1b[B\r"}, "a\x1b[Ab\rc\x1b[B\r", "a\x1b[A" + pasted("b\rc") + "\x1b[B\r"},
		"typed around, frames":    {[]string{"a", pasted("b"), "c", pasted("d"), "\r"}, "abcd\r", "a" + pasted("b") + "c" + pasted("d") + "\r"},
		"large":                   {[]string{pasted(large), "\r"}, large + "\r", pasted(large) + "\r"},
		"control characters":      {[]string{pasted("\x1b[31m\x01\x7f\\033;")}, "\x1b[31m\x01\x7f\\033;", pasted("\x1b[31m\x01\x7f\\033;")},
		"looks like an option":    {[]string{pasted("-b x; #{pane_id}")}, "-b x; #{pane_id}", pasted("-b x; #{pane_id}")},
		"a marker inside":         {[]string{pasted("a\x1b[201~\rb") + "\r"}, "a\rb\r", pasted("a\rb") + "\r"},
		"markers in a marker":     {[]string{pasted("a\x1b[20\x1b[201~1~\x1b[2\x1b[200~01~b")}, "ab", pasted("ab")},
		"nothing pasted":          {[]string{"a", pasted(""), "b"}, "ab", "a" + pasted("") + "b"},
		"no end":                  {[]string{"\x1b[200~a"}, "\x1b[200~a", "\x1b[200~a"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			plain, asked := filepath.Join(dir, "plain"), filepath.Join(dir, "asked")
			tm, panes := privateTmux(t, [2]string{"plain", recorder(plain, false)}, [2]string{"asked", recorder(asked, true)})
			ctx := context.Background()
			waitFor(t, "both panes recording", func() bool {
				_, err := os.Stat(plain)
				_, err2 := os.Stat(asked)
				return err == nil && err2 == nil
			})
			time.Sleep(200 * time.Millisecond)
			for _, f := range c.frames {
				for _, pane := range panes {
					if err := tm.Type(ctx, pane, []byte(f)); err != nil {
						t.Fatal(err)
					}
				}
			}
			recorded(t, plain, c.plain)
			recorded(t, asked, c.asked)
			noBuffers(t, tm)
		})
	}
}

// A script's hidden prompt reads exactly what was pasted.
func TestTypePasteAtAHiddenPrompt(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	out := filepath.Join(t.TempDir(), "out")
	script := `read -rsp "Token: " t; printf %s "$t" > ` + shellQuote(out)
	tm, panes := privateTmux(t, [2]string{"prompt", shellQuote(bash) + " -c " + shellQuote(script)}, [2]string{"keep", "cat"})
	ctx := context.Background()
	waitFor(t, "the prompt", func() bool {
		s, _ := tm.Capture(ctx, panes["prompt"], 0)
		return strings.Contains(s, "Token:")
	})
	token := `sk-é_\n$HOME;`
	if err := tm.Type(ctx, panes["prompt"], []byte(pasted(token))); err != nil {
		t.Fatal(err)
	}
	if err := tm.Type(ctx, panes["prompt"], []byte("\r")); err != nil {
		t.Fatal(err)
	}
	recorded(t, out, token)
}

// A paste neither replaces the user's latest tmux buffer nor stays in one of its own when it can't be pasted, and what
// was pasted isn't in the error.
func TestTypePasteLeavesTheBuffersAlone(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx := context.Background()
	if _, err := tm.Run(ctx, "set-buffer", "the user's"); err != nil {
		t.Fatal(err)
	}
	if err := tm.Type(ctx, panes["work"], []byte(pasted("secret"))); err != nil {
		t.Fatal(err)
	}
	if err := tm.Type(ctx, "%999", []byte(pasted("secret"))); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("a paste into a pane that isn't there: %v", err)
	}
	if out, err := tm.Run(ctx, "show-buffer"); err != nil || out != "the user's" {
		t.Errorf("the latest buffer: %q %v", out, err)
	}
	if out, _ := tm.Run(ctx, "list-buffers", "-F", "#{buffer_sample}"); out != "the user's\n" {
		t.Errorf("buffers: %q", out)
	}
}

// oldTmux is a tmux whose paste-buffer has no -S, refused in the words given, as before it had one; argv records each
// call's arguments.
func oldTmux(t *testing.T, tm *Tmux, says string) (old *Tmux, argv string) {
	t.Helper()
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	argv = filepath.Join(dir, "argv")
	bin := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + shellQuote(argv) + "\ncase \"$*\" in *'paste-buffer '*' -S '*)\n" +
		"\t" + shellQuote(real) + " -L " + tm.Socket + " load-buffer -b \"$5\" -\n\techo " + shellQuote(says) + " >&2; exit 1;;\nesac\nexec " +
		shellQuote(real) + " \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Tmux{Bin: bin, Socket: tm.Socket}, argv
}

// A tmux whose paste-buffer has no -S pastes all the same, once, and what is pasted is on no command line.
func TestTypePasteOnAnOlderTmux(t *testing.T) {
	for _, says := range []string{"command paste-buffer: unknown flag -S", "usage: paste-buffer [-dpr] [-s separator] [-b buffer-name] [-t target-pane]"} {
		out := filepath.Join(t.TempDir(), "out")
		tm, panes := privateTmux(t, [2]string{"raw", recorder(out, true)})
		waitFor(t, "the pane recording", func() bool {
			_, err := os.Stat(out)
			return err == nil
		})
		time.Sleep(200 * time.Millisecond)
		old, argv := oldTmux(t, tm, says)
		if err := old.Type(context.Background(), panes["raw"], []byte(pasted("secret é")+"\r")); err != nil {
			t.Fatal(err)
		}
		recorded(t, out, pasted("secret é")+"\r")
		noBuffers(t, tm)
		if b, _ := os.ReadFile(argv); len(b) == 0 || strings.Contains(string(b), "secret") {
			t.Errorf("tmux was run with %q", b)
		}
	}
}

// In copy mode a paste does what the same keys typed do: tmux reads them as its own commands.
func TestTypePasteInCopyMode(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	tm, panes := privateTmux(t, [2]string{"raw", recorder(out, false)})
	ctx := context.Background()
	waitFor(t, "the pane recording", func() bool {
		_, err := os.Stat(out)
		return err == nil
	})
	time.Sleep(200 * time.Millisecond)
	inCopyMode := func(do func() error) string {
		t.Helper()
		if err := os.Truncate(out, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := tm.Run(ctx, "copy-mode", "-t", panes["raw"]); err != nil {
			t.Fatal(err)
		}
		err := do() // tmux refuses the rest once the marker's Escape has left copy mode
		time.Sleep(200 * time.Millisecond)
		mode, _ := tm.Run(ctx, "display-message", "-p", "-t", panes["raw"], "#{pane_in_mode}")
		if lerr := tm.LeaveCopyMode(ctx, panes["raw"]); lerr != nil {
			t.Fatal(lerr)
		}
		b, _ := os.ReadFile(out)
		return fmt.Sprintf("in mode: %q, error: %v, typed: %q", mode, err, bytes.TrimLeft(b, "\x00")) // cat keeps its place in the file
	}
	typed := inCopyMode(func() error { return tm.SendKeys(ctx, panes["raw"], pasted("hello"), true) })
	got := inCopyMode(func() error { return tm.Type(ctx, panes["raw"], []byte(pasted("hello"))) })
	if got != typed {
		t.Errorf("a paste in copy mode gave %s; the same keys typed %s", got, typed)
	}
	noBuffers(t, tm)
}

// A paste reaches every pane of a window whose panes are synchronized, as typed keys do, each with the markers only if
// its own program asked for them; and only its own pane once they aren't.
func TestTypePasteInSynchronizedPanes(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
	tm, panes := privateTmux(t, [2]string{"work", recorder(first, true)})
	ctx := context.Background()
	if _, err := tm.Run(ctx, "split-window", "-d", "-t", panes["work"], recorder(second, false)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both panes recording", func() bool {
		_, err := os.Stat(first)
		_, err2 := os.Stat(second)
		return err == nil && err2 == nil
	})
	time.Sleep(200 * time.Millisecond)
	for _, on := range []string{"on", "off"} {
		if _, err := tm.Run(ctx, "set-option", "-w", "-t", panes["work"], "synchronize-panes", on); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{on, ""} {
			if err := tm.Type(ctx, panes["work"], []byte(pasted(text)+"\r")); err != nil {
				t.Fatal(err)
			}
		}
	}
	recorded(t, first, pasted("on")+"\r"+pasted("")+"\r"+pasted("off")+"\r"+pasted("")+"\r")
	recorded(t, second, "on\r\r")
	noBuffers(t, tm)
}

// With a synchronized pane zoomed, tmux gives the keys typed into a hidden one to the zoomed one too, and those typed
// into the zoomed one to it alone: a paste goes the same way.
func TestTypePasteWithASynchronizedPaneZoomed(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
	tm, panes := privateTmux(t, [2]string{"work", recorder(first, false)})
	ctx := context.Background()
	out, err := tm.Run(ctx, "split-window", "-P", "-F", "#{pane_id}", "-t", panes["work"], recorder(second, false))
	if err != nil {
		t.Fatal(err)
	}
	zoomed := strings.TrimSpace(out)
	waitFor(t, "both panes recording", func() bool {
		_, err := os.Stat(first)
		_, err2 := os.Stat(second)
		return err == nil && err2 == nil
	})
	time.Sleep(200 * time.Millisecond)
	if _, err := tm.Run(ctx, "set-option", "-w", "-t", zoomed, "synchronize-panes", "on", ";", "resize-pane", "-Z", "-t", zoomed); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{panes["work"], "a"}, {zoomed, "b"}} {
		if err := tm.Type(ctx, c[0], []byte(c[1]+pasted(c[1])+"\r")); err != nil {
			t.Fatal(err)
		}
	}
	recorded(t, first, "aa\r")
	recorded(t, second, "aa\rbb\r")
	noBuffers(t, tm)
}

// A dead pane, such as the one of a job whose session exited, ignores a paste as it does typed keys.
func TestTypePasteIntoADeadPane(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"keep", "cat"})
	ctx := context.Background()
	w, err := tm.NewWindow(ctx, "jobs", "dead", t.TempDir(), true, "", []string{"true"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pane to die", func() bool { return tm.PaneState(ctx, w.Pane) == StateDead })
	for _, text := range []string{"hello", ""} {
		if err := tm.Type(ctx, w.Pane, []byte(pasted(text)+"\r")); err != nil {
			t.Errorf("pasting %q: %v", text, err)
		}
	}
	noBuffers(t, tm)
	if state := tm.PaneState(ctx, panes["keep"]); state == StateGone {
		t.Error("the tmux server is gone")
	}
}
