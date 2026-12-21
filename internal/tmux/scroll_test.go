package tmux

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// recordingTmux is a fake tmux that writes each call's arguments, one call a line, to a log, and answers nothing.
func recordingTmux(t *testing.T) (bin string, calls func() []string) {
	t.Helper()
	return answeringTmux(t, "")
}

// answeringTmux is recordingTmux that answers display-message with state: the pane's format, as Scroll asks for it.
func answeringTmux(t *testing.T, state string) (bin string, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin = filepath.Join(dir, "tmux")
	script := "#!/bin/sh\necho \"$*\" >> " + shellQuote(log) + "\n"
	if state != "" {
		script += "[ \"$1\" != display-message ] || echo " + shellQuote(state) + "\n"
	}
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// ask is the call where Scroll asks tmux what the pane holds.
const ask = "display-message -p -t %3 " + appMouseFormat

// On a pane that isn't a full-screen app with the mouse on (the fake answers nothing about it), scrolling back enters
// copy mode (one that leaves at the bottom) and scrolls up by the lines; scrolling forward scrolls down only a pane in
// copy mode, leaving it past the bottom; leaving cancels copy mode only where it is on. Each scroll asks what the pane
// holds first; each action is one tmux call, on this machine's tmux or a worker's.
func TestScrollAsksTmux(t *testing.T) {
	bin, calls := recordingTmux(t)
	local := &Tmux{Bin: bin}
	remote := &Tmux{Bin: bin, Over: func(ctx context.Context, script string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", script)
	}}
	ctx := context.Background()
	for _, tm := range []*Tmux{local, remote} {
		if err := tm.Scroll(ctx, "%3", 5); err != nil {
			t.Fatal(err)
		}
		if err := tm.Scroll(ctx, "%3", -2); err != nil {
			t.Fatal(err)
		}
		if err := tm.Scroll(ctx, "%3", 0); err != nil { // nothing to do
			t.Fatal(err)
		}
		if err := tm.LeaveCopyMode(ctx, "%3"); err != nil {
			t.Fatal(err)
		}
		// However far a browser asks, one scroll moves at most maxScroll lines, either way.
		if err := tm.Scroll(ctx, "%3", math.MaxInt); err != nil {
			t.Fatal(err)
		}
		if err := tm.Scroll(ctx, "%3", math.MinInt); err != nil {
			t.Fatal(err)
		}
	}
	most := strconv.Itoa(maxScroll)
	want := []string{
		ask,
		"copy-mode -e -t %3 ; send-keys -t %3 -X -N 5 scroll-up",
		ask,
		"if-shell -F -t %3 #{pane_in_mode} send-keys -t %3 -X -N 2 scroll-down-and-cancel",
		"if-shell -F -t %3 #{pane_in_mode} send-keys -t %3 -X cancel",
		ask,
		"copy-mode -e -t %3 ; send-keys -t %3 -X -N " + most + " scroll-up",
		ask,
		"if-shell -F -t %3 #{pane_in_mode} send-keys -t %3 -X -N " + most + " scroll-down-and-cancel",
	}
	got := calls()
	if strings.Join(got, "\n") != strings.Join(append(want, want...), "\n") {
		t.Errorf("tmux was asked:\n%s\nwant (twice):\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Only a pane id is a target: anything else never reaches tmux.
	if local.Scroll(ctx, "jobs:1", 1) == nil || local.LeaveCopyMode(ctx, "jobs:1") == nil {
		t.Error("a target that isn't a pane id was taken")
	}
}

// An app on the alternate screen with mouse tracking on (Claude Code) scrolls itself: Scroll sends it a wheel event a
// line at the pane's middle, in the SGR encoding when the app asked for it and the legacy one otherwise, and copy mode
// isn't entered. A pane in a mode, on the normal screen or without mouse tracking still scrolls in copy mode.
func TestScrollWheelsAnApp(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		state string
		want  []string
	}{
		{"0 1 1 1 0 120 30", []string{ // SGR: ESC [ < 64 ; 60 ; 15 M, then 65 for down
			"send-keys -t %3 -N 5 -H 1b 5b 3c 36 34 3b 36 30 3b 31 35 4d",
			"send-keys -t %3 -N 2 -H 1b 5b 3c 36 35 3b 36 30 3b 31 35 4d",
		}},
		{"0 1 1 0 0 81 25", []string{ // legacy: ESC [ M, then 32 + 64 or 65, 32 + 41, 32 + 13
			"send-keys -t %3 -N 5 -H 1b 5b 4d 60 49 2d",
			"send-keys -t %3 -N 2 -H 1b 5b 4d 61 49 2d",
		}},
		{"0 1 1 0 0 600 500", []string{ // legacy reaches only cell 223
			"send-keys -t %3 -N 5 -H 1b 5b 4d 60 ff ff",
			"send-keys -t %3 -N 2 -H 1b 5b 4d 61 ff ff",
		}},
		{"0 1 1 0 1 600 500", []string{ // UTF-8: 32 + 300 and 32 + 250 are two bytes each
			"send-keys -t %3 -N 5 -H 1b 5b 4d 60 c5 8c c4 9a",
			"send-keys -t %3 -N 2 -H 1b 5b 4d 61 c5 8c c4 9a",
		}},
		{"0 0 1 1 0 120 30", copyMode}, // normal screen: a shell's history
		{"0 1 0 0 0 120 30", copyMode}, // no mouse tracking: the app can't be wheeled
		{"1 1 1 1 0 120 30", copyMode}, // already in copy mode: scroll there
	} {
		bin, calls := answeringTmux(t, c.state)
		tm := &Tmux{Bin: bin}
		if err := tm.Scroll(ctx, "%3", 5); err != nil {
			t.Fatal(err)
		}
		if err := tm.Scroll(ctx, "%3", -2); err != nil {
			t.Fatal(err)
		}
		want := []string{ask, c.want[0], ask, c.want[1]}
		if got := calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("pane %q: tmux was asked:\n%s\nwant:\n%s", c.state, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

var copyMode = []string{
	"copy-mode -e -t %3 ; send-keys -t %3 -X -N 5 scroll-up",
	"if-shell -F -t %3 #{pane_in_mode} send-keys -t %3 -X -N 2 scroll-down-and-cancel",
}

// Against a real tmux: a program that switches to the alternate screen and turns on mouse tracking, SGR or legacy,
// gets wheel events when scrolled, and the pane stays out of copy mode. The pty goes raw before the modes come on, so
// the test, which waits for the modes, never sends bytes the line discipline would still hold.
func TestScrollWheel(t *testing.T) {
	dir := t.TempDir()
	app := func(modes, file string) string {
		return "stty raw -echo; printf '\\033[?1049h" + modes + "'; exec cat > " + shellQuote(filepath.Join(dir, file))
	}
	tm, panes := privateTmux(t,
		[2]string{"sgr", app(`\033[?1000h\033[?1006h`, "sgr")},
		[2]string{"legacy", app(`\033[?1000h`, "legacy")})
	ctx := context.Background()
	for name, want := range map[string]string{
		"sgr":    strings.Repeat("\x1b[<64;60;15M", 3) + strings.Repeat("\x1b[<65;60;15M", 2),
		"legacy": strings.Repeat("\x1b[M`\\/", 3) + strings.Repeat("\x1b[Ma\\/", 2), // 32 + 60, 32 + 15
	} {
		p := panes[name]
		waitFor(t, name+" on the alternate screen with the mouse on", func() bool {
			out, _ := tm.Run(ctx, "display-message", "-p", "-t", p, "#{alternate_on} #{mouse_any_flag}")
			return strings.TrimSpace(out) == "1 1"
		})
		if err := tm.Scroll(ctx, p, 3); err != nil {
			t.Fatal(err)
		}
		if err := tm.Scroll(ctx, p, -2); err != nil {
			t.Fatal(err)
		}
		var got string
		waitFor(t, name+"'s wheel events", func() bool {
			b, _ := os.ReadFile(filepath.Join(dir, name))
			got = string(b)
			return len(got) >= len(want)
		})
		if got != want {
			t.Errorf("%s got %q, want %q", name, got, want)
		}
		if out, _ := tm.Run(ctx, "display-message", "-p", "-t", p, "#{pane_in_mode}"); strings.TrimSpace(out) != "0" {
			t.Errorf("%s: wheeling entered copy mode", name)
		}
	}
}

// Against a real tmux: a pane's history scrolls back by the lines asked, forward again, and leaving it at the bottom
// (or by leaving) ends copy mode.
func TestScroll(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "seq 1 300; exec cat"})
	ctx := context.Background()
	p := panes["work"]
	waitFor(t, "the history", func() bool {
		out, _ := tm.Run(ctx, "display-message", "-p", "-t", p, "#{history_size}")
		return strings.TrimSpace(out) != "0"
	})
	state := func() string {
		out, _ := tm.Run(ctx, "display-message", "-p", "-t", p, "#{pane_in_mode} #{scroll_position}")
		return strings.TrimSpace(out)
	}
	if err := tm.Scroll(ctx, p, 10); err != nil {
		t.Fatal(err)
	}
	if s := state(); s != "1 10" {
		t.Fatalf("after scrolling back 10: %q, want in copy mode at 10", s)
	}
	if err := tm.Scroll(ctx, p, 4); err != nil {
		t.Fatal(err)
	}
	if err := tm.Scroll(ctx, p, -6); err != nil {
		t.Fatal(err)
	}
	if s := state(); s != "1 8" {
		t.Fatalf("after 4 more back and 6 forward: %q, want in copy mode at 8", s)
	}
	if err := tm.Scroll(ctx, p, -20); err != nil {
		t.Fatal(err)
	}
	if s := state(); !strings.HasPrefix(s, "0") {
		t.Fatalf("scrolled forward past the bottom: %q, want out of copy mode", s)
	}
	if err := tm.Scroll(ctx, p, -3); err != nil { // forward, not in copy mode: nothing happens
		t.Fatal(err)
	}
	if s := state(); !strings.HasPrefix(s, "0") {
		t.Fatalf("scrolling forward out of copy mode: %q", s)
	}
	if err := tm.Scroll(ctx, p, 3); err != nil {
		t.Fatal(err)
	}
	if err := tm.LeaveCopyMode(ctx, p); err != nil {
		t.Fatal(err)
	}
	if s := state(); !strings.HasPrefix(s, "0") {
		t.Fatalf("after leaving: %q, want out of copy mode", s)
	}
	if err := tm.LeaveCopyMode(ctx, p); err != nil { // leaving when not in it: nothing to do, no error
		t.Fatal(err)
	}
}
