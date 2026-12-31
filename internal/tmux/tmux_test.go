package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
)

// SendLine is your own send: it types where TypeLine does, and also answers the folder-trust check (code-factory
// never does on its own), but still never a permission prompt or a choice menu.
func TestSendLineAnswersTheTrustCheck(t *testing.T) {
	tm, panes := privateTmux(t,
		[2]string{"idle", "cat"},
		[2]string{"asking", "printf 'Bash command\\n\\nDo you want to proceed?\\n❯ 1. Yes\\n'; sleep 600"},
		[2]string{"trust", "printf 'Accessing workspace:\\n\\n❯ 1. Yes, I trust this folder\\n  2. No, exit\\n'; cat"})
	ctx := context.Background()
	waitFor(t, "the prompts drawn", func() bool {
		return tm.PaneState(ctx, panes["asking"]) == StatePermission && tm.PaneState(ctx, panes["trust"]) == StateTrust
	})
	if err := tm.SendLine(ctx, panes["trust"], "1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the answer sent", func() bool {
		s, _ := tm.Capture(ctx, panes["trust"], 0)
		return slices.Equal(slices.DeleteFunc(strings.Split(s, "\n"), func(l string) bool { return l != "1" }), []string{"1", "1"})
	})
	if err := tm.SendLine(ctx, panes["idle"], "hi"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the line sent", func() bool {
		s, _ := tm.Capture(ctx, panes["idle"], 0)
		return strings.Count(s, "hi") == 2
	})
	before, _ := tm.Capture(ctx, panes["asking"], 0)
	var blocked Blocked
	if err := tm.SendLine(ctx, panes["asking"], "1"); !errors.As(err, &blocked) {
		t.Errorf("asking: %v", err)
	}
	if after, _ := tm.Capture(ctx, panes["asking"], 0); before != after {
		t.Error("asking: something was typed")
	}
}

// NewWindow makes the session when it isn't there, runs the command as given (no shell) in its folder, and keeps the
// window when the command exits; Windows lists them; KillWindow ends one.
func TestNewWindowAndWindows(t *testing.T) {
	tm, _ := privateTmux(t, [2]string{"other", "cat"})
	ctx := context.Background()
	if ws, err := tm.Windows(ctx, "code-factory"); err != nil || len(ws) != 0 {
		t.Fatalf("no session yet: %v %v", ws, err)
	}
	dir := t.TempDir()
	w, err := tm.NewWindow(ctx, "code-factory", "job-a", dir, true, "", []string{"sh", "-c", `pwd > out; echo "$1"; exit 3`, "sh", "a b;$HOME"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the command to run in its folder", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "out"))
		return strings.TrimSpace(string(b)) != ""
	})
	waitFor(t, "the window kept, dead", func() bool {
		ws, _ := tm.Windows(ctx, "code-factory")
		return slices.ContainsFunc(ws, func(x Window) bool { return x.ID == w.ID && x.Dead && x.Name == "job-a" && x.Pane == w.Pane })
	})
	if s, _ := tm.Capture(ctx, w.Pane, 100); !strings.Contains(s, "a b;$HOME") {
		t.Errorf("the argument went through a shell: %q", s)
	}
	b, err := tm.NewWindow(ctx, "code-factory", "job-b", dir, true, "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tm.KillWindow(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	ws, _ := tm.Windows(ctx, "code-factory")
	var names []string
	for _, x := range ws {
		names = append(names, x.Name)
	}
	if !slices.Equal(names, []string{"home", "job-b"}) || ws[1].Dead || ws[1].Pane != b.Pane {
		t.Errorf("windows after the kill: %+v", ws)
	}
	if err := tm.KillWindow(ctx, "job-b"); err == nil {
		t.Error("killed a window by a name, not an id")
	}
}

// A window opened without keepDead (a blank terminal's) goes away when its command exits, with any exit code, even
// one that exits at once; a job's window (keepDead) beside it stays, dead.
func TestNewWindowWithoutKeepDeadGoesWhenItsCommandExits(t *testing.T) {
	tm, _ := privateTmux(t, [2]string{"other", "cat"})
	ctx := context.Background()
	dir := t.TempDir()
	job, err := tm.NewWindow(ctx, "code-factory", "job", dir, true, "", []string{"sh", "-c", "exit 3"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the job's window kept, dead", func() bool {
		ws, _ := tm.Windows(ctx, "code-factory")
		return slices.ContainsFunc(ws, func(x Window) bool { return x.ID == job.ID && x.Dead })
	})
	for _, cmd := range []string{"sleep 0.3; exit 0", "sleep 0.3; exit 3", "exit 3"} {
		w, err := tm.NewWindow(ctx, "code-factory", "blank", dir, false, "", []string{"sh", "-c", cmd})
		if err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
		waitFor(t, "the window gone after "+cmd, func() bool {
			ws, _ := tm.Windows(ctx, "code-factory")
			return !slices.ContainsFunc(ws, func(x Window) bool { return x.ID == w.ID })
		})
	}
	ws, _ := tm.Windows(ctx, "code-factory")
	if !slices.ContainsFunc(ws, func(x Window) bool { return x.ID == job.ID && x.Dead }) {
		t.Errorf("the job's window went too: %+v", ws)
	}
}

// A window opened for a blank terminal carries its id in the @code-factory-terminal option, which Windows reads and a
// rename doesn't change; a job's window has none.
func TestNewWindowMarksABlankTerminalsWindow(t *testing.T) {
	tm, _ := privateTmux(t, [2]string{"other", "cat"})
	ctx := context.Background()
	dir := t.TempDir()
	job, err := tm.NewWindow(ctx, "code-factory", "job", dir, true, "", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	blank, err := tm.NewWindow(ctx, "code-factory", "blank", dir, false, "abc123", []string{"cat"})
	if err != nil {
		t.Fatal(err)
	}
	if blank.Terminal != "abc123" || job.Terminal != "" {
		t.Errorf("NewWindow gave %+v and %+v", blank, job)
	}
	if _, err := tm.Run(ctx, "rename-window", "-t", blank.ID, "renamed by hand"); err != nil {
		t.Fatal(err)
	}
	ws, _ := tm.Windows(ctx, "code-factory")
	if !slices.ContainsFunc(ws, func(x Window) bool {
		return x.ID == blank.ID && x.Terminal == "abc123" && x.Name == "renamed by hand" && x.Pane == blank.Pane
	}) || !slices.ContainsFunc(ws, func(x Window) bool { return x.ID == job.ID && x.Terminal == "" && x.Name == "job" }) {
		t.Errorf("windows: %+v", ws)
	}
}

func TestWindowName(t *testing.T) {
	for in, want := range map[string]string{
		"widgets-spec-3":               "widgets-spec-3",
		"acme/widgets: spec #3.":       "acme-widgets-spec-3",
		strings.Repeat("a", 39) + "-b": strings.Repeat("a", 39),
	} {
		if got := WindowName(in); got != want {
			t.Errorf("WindowName(%q) = %q, want %q", in, got, want)
		}
	}
}

// PanePIDs gives each live pane's root process, in one call.
func TestPanePIDs(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"live", "sleep 600"})
	ctx := context.Background()
	pids, err := tm.PanePIDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pid, ok := pids[panes["live"]]
	if !ok || pid <= 0 {
		t.Fatalf("no pid for the live pane: %v", pids)
	}
	if out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output(); err != nil || !strings.Contains(string(out), "sleep") {
		t.Errorf("pid %d is %q (%v), not the pane's sleep", pid, out, err)
	}
}

// NewView's placeholder window, killed as soon as the window is linked in, leaves no process behind even when many
// views are made at once: run through a shell, a few shells killed while starting blocked for good opening
// their terminal, each keeping a pty, until the machine had none left.
func TestNewViewLeavesNoPlaceholder(t *testing.T) {
	tm, _ := privateTmux(t, [2]string{"base", "cat"})
	tm.Limit = time.Minute // the views queue for one server: on CI's Macs the last of them waits past the usual limit
	ctx := context.Background()
	// A placeholder only this run makes, short enough to wait past: any process still running it after that is stuck.
	dur := fmt.Sprintf("2.%06d", os.Getpid()%1000000)
	defer func(p []string) { placeholder = p }(placeholder)
	placeholder = []string{"sleep", dur}
	const n = 120
	wins := make([]string, n)
	for i := range wins {
		out, err := tm.Run(ctx, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", "=jobs:", "sleep", "600")
		if err != nil {
			t.Fatal(err)
		}
		wins[i] = strings.TrimSpace(out)
	}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for _, w := range wins {
		wg.Go(func() {
			if _, err := tm.NewView(ctx, w); err != nil {
				errs <- fmt.Errorf("%s: %w", w, err)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if _, err := tm.Run(ctx, "kill-server"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second) // past the placeholder's sleep
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || !strings.HasSuffix(l, "sleep "+dur) {
			continue
		}
		t.Errorf("placeholder left running, parent %s: %s", f[1], strings.Join(f[2:], " "))
		if pid, err := strconv.Atoi(f[0]); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL) // don't leave it holding a pty
		}
	}
}

// ServerPID names the server while it runs, and reads 0 (not an error) once it has gone.
func TestServerPID(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"w", "echo ready; sleep 30"})
	// The pane's process starts as a copy of the server, with the server's socket open until it runs its command: a server
	// killed before that would seem to be there still.
	waitFor(t, "the pane's command to run", func() bool {
		out, err := tm.Run(context.Background(), "capture-pane", "-p", "-t", panes["w"])
		return err == nil && strings.Contains(out, "ready")
	})
	pid, err := tm.ServerPID(context.Background())
	if err != nil || pid <= 0 {
		t.Fatalf("running server: pid %d, error %v", pid, err)
	}
	if err := exec.Command("tmux", "-L", tm.Socket, "kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	// kill-server returns before the server has exited, and a call that reaches it on its way out fails ("server exited
	// unexpectedly"). The wait is for its process, not for what ServerPID says, which is what is tested.
	waitFor(t, fmt.Sprintf("the killed server, %d, to exit", pid), func() bool { return !testwatch.Running(pid) })
	pid, err = tm.ServerPID(context.Background())
	if err != nil || pid != 0 {
		t.Fatalf("gone server: pid %d, error %v; want 0, nil", pid, err)
	}
	none := &Tmux{Bin: "tmux", Socket: tm.Socket + "-never"}
	if pid, err := none.ServerPID(context.Background()); err != nil || pid != 0 {
		t.Fatalf("never started: pid %d, error %v; want 0, nil", pid, err)
	}
}

// argvTmux is a fake tmux that writes each argument it gets on a line of its own, and a blank line after each call.
func argvTmux(t *testing.T) (bin string, calls func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "argv")
	bin = filepath.Join(dir, "tmux")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done >> " + shellQuote(log) + "\necho >> " + shellQuote(log) + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() string {
		b, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return string(b)
	}
}

// A socket puts -L <socket> before tmux's own arguments, and nothing else is added; on another machine the arguments
// arrive through the remote shell exactly as given.
func TestCommandLine(t *testing.T) {
	bin, calls := argvTmux(t)
	ctx := context.Background()
	odd := []string{"display-message", "-p", "it's a b;$HOME `x` \"q\"", "", "end;"}
	over := func(ctx context.Context, script string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", script)
	}
	for _, c := range []struct {
		tm   *Tmux
		want []string
	}{
		{&Tmux{Bin: bin}, odd},
		{&Tmux{Bin: bin, Socket: "sock"}, append([]string{"-L", "sock"}, odd...)},
		{&Tmux{Bin: bin, Over: over}, odd},
		{&Tmux{Bin: bin, Socket: "sock", Over: over}, append([]string{"-L", "sock"}, odd...)},
	} {
		if _, err := c.tm.Run(ctx, odd...); err != nil {
			t.Fatal(err)
		}
		if got, want := calls(), strings.Join(c.want, "\n")+"\n\n"; got != want {
			t.Errorf("remote %v, socket %q: tmux got\n%q\nwant\n%q", c.tm.Remote(), c.tm.Socket, got, want)
		}
	}
	if (&Tmux{Bin: bin}).Remote() || !(&Tmux{Bin: bin, Over: over}).Remote() {
		t.Error("Remote is wrong")
	}
	for flag, ignoreSize := range map[string]bool{"": false, " -f ignore-size": true} {
		args := (&Tmux{Bin: bin, Socket: "sock"}).AttachArgs("web-w3", "x", ignoreSize)
		if got := strings.Join(args, " "); got != "-L sock -u -T hyperlinks,clipboard attach-session -E"+flag+
			" -t =web-w3 ; set-option -F -t =web-w3: @code-factory-client-x #{client_name}" {
			t.Errorf("AttachArgs: %s", got)
		}
	}
}

// A failed call names the subcommand and carries tmux's own words and its exit status; Unreachable is only ever true
// for a worker's tmux that ssh couldn't reach or that took too long.
// workersAgree is what workers.IsUnreachable goes by for a refused session.
func workersAgree(err error) bool { return errors.As(err, new(sshrefusal.Error)) }

// Text whose SSH session was refused never got to the pane, so it is typed again later; an Enter refused after it left
// the text there.
func TestALineWhoseSSHSessionIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		refuse string
		typed  bool
	}{"the text": {"-l", false}, "the Enter": {"Enter", true}} {
		tm := &Tmux{Bin: "tmux", Over: func(ctx context.Context, script string, _ bool) *exec.Cmd {
			if strings.Contains(script, "send-keys") && strings.Contains(script, c.refuse) {
				return exec.CommandContext(ctx, "sh", "-c", "echo 'SSH session rejected: rate_limited' >&2; exit 1")
			}
			return exec.CommandContext(ctx, "true")
		}}
		err := tm.typeOnce(context.Background(), "%1", c.refuse, c.refuse == "-l")
		var nr NotResponding
		if !errors.As(err, &nr) || nr.Typed != c.typed {
			t.Errorf("%s refused: %v (typed %v), want typed %v", name, err, nr.Typed, c.typed)
		}
	}
}

// A pane read by a script with more in it (PaneScript) reads as PaneStateServer has it.
func TestPaneScriptReadsAsPaneState(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"live", "echo hello; exec cat"}, [2]string{"ended", "echo bye"})
	ctx := context.Background()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if screen, err := tm.Capture(ctx, panes["live"], 0); err == nil && strings.Contains(screen, "hello") {
			break
		}
	}
	read := func(tmux, pane string) PaneRead {
		out, err := exec.Command("sh", "-c", PaneScript(tmux, pane)).Output()
		if err != nil {
			t.Fatal(err)
		}
		return ParsePane(string(out))
	}
	at := "tmux -L " + tm.Socket
	r := read(at, panes["live"])
	state, agents, screen, server := tm.PaneStateServer(ctx, panes["live"])
	if r != (PaneRead{state, agents, screen, server}) || r.Server == 0 || !strings.Contains(r.Screen, "hello") {
		t.Errorf("read %+v, want %q %v %q %d", r, state, agents, screen, server)
	}
	over := &Tmux{Bin: "tmux", Socket: tm.Socket, Over: func(ctx context.Context, script string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", script)
	}}
	if state, agents, screen, server := over.PaneStateServer(ctx, panes["live"]); r != (PaneRead{state, agents, screen, server}) {
		t.Errorf("over ssh %q %v %q %d, want %+v", state, agents, screen, server, r)
	}
	if r := read(at, "%999"); r.State != StateGone {
		t.Errorf("a pane that isn't there: %+v", r)
	}
	if r := read(at+"-none", "%1"); r.State != StateGone {
		t.Errorf("no server: %+v", r)
	}
	if r := read("false", "%1"); r.State != StateNotResponding {
		t.Errorf("tmux failing otherwise: %+v", r)
	}
	if PaneScript("tmux", "%1; reboot") != "" {
		t.Error("a script for what is no pane id")
	}
}

func TestRunErrorsAndUnreachable(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'no server running on /x' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, err := (&Tmux{Bin: bin}).Run(ctx, "list-windows", "-t", "=jobs")
	var exit *exec.ExitError
	if err == nil || !strings.Contains(err.Error(), "list-windows") || !strings.Contains(err.Error(), "no server running on /x") || !errors.As(err, &exit) {
		t.Fatalf("error: %v", err)
	}
	if pid, err := (&Tmux{Bin: bin}).ServerPID(ctx); pid != 0 || err != nil {
		t.Errorf("ServerPID with no server: %d %v", pid, err)
	}
	ssh := func(code string) func(ctx context.Context, script string, _ bool) *exec.Cmd {
		return func(ctx context.Context, _ string, _ bool) *exec.Cmd {
			return exec.CommandContext(ctx, "sh", "-c", code)
		}
	}
	if (&Tmux{Bin: bin}).Unreachable(err) {
		t.Error("this machine's tmux is never unreachable")
	}
	down := &Tmux{Bin: bin, Over: ssh("exit 255")}
	if _, err := down.Run(ctx, "has-session"); !down.Unreachable(err) {
		t.Errorf("ssh failing to connect: %v", err)
	}
	failing := &Tmux{Bin: bin, Over: ssh("exit 1")}
	if _, err := failing.Run(ctx, "has-session"); err == nil || failing.Unreachable(err) {
		t.Errorf("tmux failing on the worker: %v", err)
	}
	told := 0
	for _, status := range []string{"0", "1", "255"} {
		refused := &Tmux{Bin: bin, Over: ssh("echo 'SSH session rejected: rate_limited' >&2; exit " + status), Refused: func(error) { told++ }}
		_, err := refused.Run(ctx, "has-session")
		if !refused.Unreachable(err) || !workersAgree(err) || !strings.Contains(err.Error(), "SSH session rejected: rate_limited") {
			t.Errorf("a refused session, ssh exiting with %s: %v", status, err)
		}
		if s := refused.PaneState(ctx, "%1"); s != StateNotResponding {
			t.Errorf("a pane whose read was refused is %q", s)
		}
	}
	if told != 6 {
		t.Errorf("Refused was told of %d refusals, want 6", told)
	}
	spent := &Tmux{Bin: bin, Over: ssh("echo 'SSH exec failed: This Sprite reached its spend limit of $2.00, so it is stopped.' >&2; exit 1")}
	if _, err := spent.Run(ctx, "has-session"); !spent.Unreachable(err) || Gone(err) || !workersAgree(err) {
		t.Errorf("a Sprite stopped at its spend limit: %v", err)
	}
	if s := spent.PaneState(ctx, "%1"); s != StateNotResponding {
		t.Errorf("a pane on a Sprite stopped at its spend limit is %q", s)
	}
	says := &Tmux{Bin: bin, Over: ssh("echo 'SSH session rejected: rate_limited'; exit 1")}
	if _, err := says.Run(ctx, "has-session"); err == nil || says.Unreachable(err) {
		t.Errorf("a command that prints the same words: %v", err)
	}
	slow := &Tmux{Bin: bin, Over: ssh("sleep 30")}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := slow.Run(short, "has-session"); !errors.Is(err, context.DeadlineExceeded) || !slow.Unreachable(err) {
		t.Errorf("timed out: %v", err)
	}
}

// Nothing but a pane or window id, as tmux prints it, ever reaches tmux as a target.
func TestOnlyIDsAreTargets(t *testing.T) {
	bin, calls := argvTmux(t)
	tm := &Tmux{Bin: bin}
	ctx := context.Background()
	for _, bad := range []string{"", "jobs:1", "%", "%1;kill-server", "=jobs", "%1234567", "@3", " %3"} {
		if IsPane(bad) {
			t.Errorf("IsPane(%q)", bad)
		}
		if _, err := tm.Capture(ctx, bad, 0); err == nil {
			t.Errorf("Capture(%q)", bad)
		}
		if tm.SendKeys(ctx, bad, "x", true) == nil || tm.Type(ctx, bad, []byte("x")) == nil || tm.TypeLine(ctx, bad, "x") == nil || tm.SendLine(ctx, bad, "x") == nil {
			t.Errorf("typed into %q", bad)
		}
		if s := tm.PaneState(ctx, bad); s != StateGone {
			t.Errorf("PaneState(%q) = %q", bad, s)
		}
		if _, _, err := tm.Locate(ctx, bad); err == nil {
			t.Errorf("Locate(%q)", bad)
		}
	}
	for _, bad := range []string{"", "job-a", "@", "@3;kill-server", "%3", "=jobs:1"} {
		if _, err := tm.NewView(ctx, bad); err == nil {
			t.Errorf("NewView(%q)", bad)
		}
		if tm.KillWindow(ctx, bad) == nil || tm.SizeToLatest(ctx, bad) == nil {
			t.Errorf("acted on window %q", bad)
		}
	}
	if got := calls(); got != "" {
		t.Errorf("tmux was run: %q", got)
	}
	if !IsPane("%0") || !IsPane("%123456") {
		t.Error("a pane id was refused")
	}
}

func TestParseWindows(t *testing.T) {
	out := "@1 %1 0  home\n@2 %5 1 abc my window  name\nbad line\n@x %6 0  x\n@3 %7 0 t\n@4 %8 0  last\n"
	want := []Window{
		{ID: "@1", Pane: "%1", Name: "home"},
		{ID: "@2", Pane: "%5", Dead: true, Terminal: "abc", Name: "my window  name"},
		{ID: "@4", Pane: "%8", Name: "last"},
	}
	if got := ParseWindows(out); !slices.Equal(got, want) {
		t.Errorf("ParseWindows:\n%+v\nwant\n%+v", got, want)
	}
}

// A view holds just its window, which stays in the jobs' session, whose current window doesn't change; its status
// line is blank; it is made once and found again; it goes with its window, after which no view can be made for it.
func TestViews(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"a", "cat"}, [2]string{"b", "cat"})
	ctx := context.Background()
	session, win, err := tm.Locate(ctx, panes["b"])
	if err != nil || session != "jobs" || !strings.HasPrefix(win, "@") {
		t.Fatalf("Locate: %q %q %v", session, win, err)
	}
	current := func() string {
		out, _ := tm.Run(ctx, "display-message", "-p", "-t", "=jobs:", "#{window_id}")
		return strings.TrimSpace(out)
	}
	before := current()
	view, err := tm.NewView(ctx, win)
	if err != nil {
		t.Fatal(err)
	}
	// Named as views were before the rewrite, so those are found again: web-w<N> for window @<N>.
	if view != ViewPrefix+"w"+strings.TrimPrefix(win, "@") || strings.ContainsAny(view, ":.") {
		t.Errorf("view name %q", view)
	}
	ids := func(session string) []string {
		out, _ := tm.Run(ctx, "list-windows", "-t", "="+session, "-F", "#{window_id}")
		return strings.Fields(out)
	}
	if got := ids(view); !slices.Equal(got, []string{win}) {
		t.Errorf("the view holds %v, want just %s", got, win)
	}
	if !slices.Contains(ids("jobs"), win) || current() != before {
		t.Errorf("the jobs' session lost its window or its current window: %v, %s (was %s)", ids("jobs"), current(), before)
	}
	if out, err := tm.Run(ctx, "show-options", "-v", "-t", "="+view+":", "status-format[0]"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("status-format[0]: %q %v", out, err)
	}
	if out, err := tm.Run(ctx, "show-options", "-v", "-t", "="+view+":", "status-style"); err != nil || !strings.Contains(out, "bg=default") {
		t.Errorf("status-style: %q %v", out, err)
	}
	if again, err := tm.NewView(ctx, win); err != nil || again != view {
		t.Errorf("second NewView: %q %v", again, err)
	}
	if err := tm.KillWindow(ctx, win); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the view to go with its window", func() bool {
		_, err := tm.Run(ctx, "has-session", "-t", "="+view)
		return err != nil
	})
	if _, err := tm.NewView(ctx, win); err == nil {
		t.Error("made a view for a window that's gone")
	}
	sessions, _ := tm.Run(ctx, "list-sessions", "-F", "#{session_name}")
	if strings.Fields(sessions)[0] != "jobs" || len(strings.Fields(sessions)) != 1 {
		t.Errorf("sessions left: %q", sessions)
	}
}

// TypeLine types and sends at a prompt, a trailing ; included, and types nothing at a permission prompt, a choice
// menu, the folder-trust check or the first-run setup; a pane that doesn't exist is an error.
func TestTypeLine(t *testing.T) {
	tm, panes := privateTmux(t,
		[2]string{"idle", "cat"},
		[2]string{"permission", "printf 'Bash command\\n\\nDo you want to proceed?\\n❯ 1. Yes\\n  2. No\\n'; sleep 600"},
		[2]string{"menu", "printf 'Pick one\\n\\n❯ 1. Red\\n  2. Blue\\n\\nEnter to select\\n'; sleep 600"},
		[2]string{"trust", "printf 'Accessing workspace:\\n\\n❯ 1. Yes, I trust this folder\\n  2. No, exit\\n'; sleep 600"},
		[2]string{"setup", "printf 'Select login method:\\n\\n❯ 1. Claude account\\n'; sleep 600"})
	ctx := context.Background()
	want := map[string]string{"permission": StatePermission, "menu": StateInput, "trust": StateTrust, "setup": StateFirstRun}
	waitFor(t, "the screens drawn", func() bool {
		for name, state := range want {
			if tm.PaneState(ctx, panes[name]) != state {
				return false
			}
		}
		return true
	})
	if err := tm.TypeLine(ctx, panes["idle"], "stop here;"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the line typed and sent", func() bool {
		s, _ := tm.Capture(ctx, panes["idle"], 0)
		return strings.Count(s, "stop here;\n") == 2
	})
	for name := range want {
		before, _ := tm.Capture(ctx, panes[name], 0)
		var blocked Blocked
		if err := tm.TypeLine(ctx, panes[name], "hello"); !errors.As(err, &blocked) || blocked.Error() == "" {
			t.Errorf("%s: %v, want Blocked", name, err)
		}
		time.Sleep(100 * time.Millisecond)
		if after, _ := tm.Capture(ctx, panes[name], 0); after != before {
			t.Errorf("%s: something was typed:\n%s", name, after)
		}
	}
	if err := tm.TypeLine(ctx, "%999999", "hello"); err == nil {
		t.Error("typed into a pane that doesn't exist")
	}
}

// Type sends a browser's keystrokes in order: the cursor keys as tmux keys, the rest as they came, ; included, and a
// paste far over tmux's command size arrives whole.
func TestType(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	tm, panes := privateTmux(t, [2]string{"raw", "stty raw -echo; exec cat > " + shellQuote(out)})
	ctx := context.Background()
	waitFor(t, "the pane raw", func() bool {
		_, err := os.Stat(out)
		return err == nil
	})
	time.Sleep(200 * time.Millisecond)
	paste := strings.Repeat("0123456789abcdé;", 2000)
	if err := tm.Type(ctx, panes["raw"], []byte("hi\x1b[A\x03\x00é;"+paste)); err != nil {
		t.Fatal(err)
	}
	want := "hi\x1b[A\x03\x00é;" + paste // cat's terminal is in normal cursor mode: Up is ESC [ A
	var got string
	waitFor(t, "the keystrokes", func() bool {
		b, _ := os.ReadFile(out)
		got = string(b)
		return len(got) >= len(want)
	})
	if got != want {
		t.Errorf("got %d bytes, want %d; start %q", len(got), len(want), got[:min(len(got), 40)])
	}
}

// Only tmux's own answer says a pane or a session isn't there: a tmux that failed, or was cut off, says nothing.
func TestGoneIsTmuxsOwnAnswer(t *testing.T) {
	tm, panes := privateTmux(t, [2]string{"work", "cat"})
	ctx := context.Background()
	if _, _, err := tm.Locate(ctx, panes["work"]); err != nil {
		t.Errorf("a pane that is there: %v", err)
	}
	none := &Tmux{Bin: "tmux", Socket: tm.Socket + "-none"}
	conf := filepath.Join(t.TempDir(), "tmux.conf")
	if err := os.WriteFile(conf, []byte("set -g exit-empty off\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := &Tmux{Bin: "tmux", Socket: tm.Socket + "-empty"}
	if out, err := exec.Command("tmux", "-L", empty.Socket, "-f", conf, "start-server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Cleanup(func() { _, _ = empty.Run(context.Background(), "kill-server") })
	for name, x := range map[string]*Tmux{"no such pane": tm, "no server": none, "a server with no session": empty} {
		if _, _, err := x.Locate(ctx, "%999"); !errors.Is(err, ErrGone) {
			t.Errorf("%s: %v, want ErrGone", name, err)
		}
		if ws, err := x.Windows(ctx, "nope"); err != nil || len(ws) != 0 {
			t.Errorf("%s: windows %v %v, want none", name, ws, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	failing := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\necho 'lost server' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]struct {
		tm  *Tmux
		ctx context.Context
	}{"a request cut off": {tm, cancelled}, "a tmux that fails": {&Tmux{Bin: failing}, ctx}} {
		if _, _, err := try.tm.Locate(try.ctx, panes["work"]); err == nil || errors.Is(err, ErrGone) {
			t.Errorf("%s: %v, want an error that isn't ErrGone", name, err)
		}
		if _, err := try.tm.Windows(try.ctx, "nope"); err == nil {
			t.Errorf("%s: windows read as none", name)
		}
	}
}

// A listing of the windows that ran out of time isn't followed by a second call, which would only wait as long again.
func TestWindowsAsksOnceWhenTmuxHangs(t *testing.T) {
	dir := t.TempDir()
	bin, calls := filepath.Join(dir, "tmux"), filepath.Join(dir, "calls")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$1\" >> '"+calls+"'\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tm := &Tmux{Bin: bin, Limit: 500 * time.Millisecond}
	if ws, err := tm.Windows(context.Background(), "jobs"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a tmux that hangs: %v, %v", ws, err)
	}
	if got, _ := os.ReadFile(calls); string(got) != "list-windows\n" {
		t.Errorf("tmux was asked: %q", got)
	}
}

// fakeTmux is a tmux that logs each call's command to calls, then runs script, a sh fragment with the command in $1 and
// how many calls there have been in $n.
func fakeTmux(t *testing.T, script string) (tm *Tmux, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "tmux"), filepath.Join(dir, "calls")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$1 $4\" >> '"+log+"'\nn=$(($(wc -l <'"+log+"')))\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Tmux{Bin: bin, Limit: time.Second}, func() []string {
		b, _ := os.ReadFile(log)
		var out []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			c, arg, _ := strings.Cut(l, " ")
			if arg == "Enter" {
				c = "Enter"
			}
			out = append(out, c)
		}
		return out
	}
}

// A pane is gone only when tmux says so. Any other failure to read it is not responding.
func TestAPaneIsGoneOnlyWhenTmuxSaysSo(t *testing.T) {
	for name, try := range map[string]struct{ script, want string }{
		"no such pane":          {"echo \"can't find pane: %7\" >&2; exit 1", StateGone},
		"no server":             {"echo 'no server running on /tmp/tmux-501/x' >&2; exit 1", StateGone},
		"no socket":             {"echo 'error connecting to /tmp/tmux-501/x (No such file or directory)' >&2; exit 1", StateGone},
		"a socket out of reach": {"echo 'error connecting to /tmp/tmux-501/x (Permission denied)' >&2; exit 1", StateNotResponding},
		"another failure":       {"echo 'lost server' >&2; exit 1", StateNotResponding},
		"no answer":             {"exec sleep 30", StateNotResponding},
		"gone between the two":  {"[ $1 = display-message ] && { echo '0 12'; exit; }; echo \"can't find pane: %7\" >&2; exit 1", StateGone},
		"slow between the two":  {"[ $1 = display-message ] && { echo '0 12'; exit; }; exec sleep 30", StateNotResponding},
	} {
		tm, _ := fakeTmux(t, try.script)
		if got := tm.PaneState(context.Background(), "%7"); got != try.want {
			t.Errorf("%s: %q, want %q", name, got, try.want)
		}
	}
	tm, _ := fakeTmux(t, "exec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := tm.PaneState(ctx, "%7"); got != StateNotResponding {
		t.Errorf("a cancelled read: %q", got)
	}
	tm, _ = fakeTmux(t, "echo 'error connecting to /tmp/tmux-501/x (Permission denied)' >&2; exit 1")
	if pid, err := tm.ServerPID(context.Background()); err == nil {
		t.Errorf("a server out of reach was read as pid %d", pid)
	}
}

// Nothing is typed into a session that isn't responding. Once it stopped responding after the text went in, Enter isn't
// pressed, and no call that types is made twice.
func TestTypingIntoASessionThatStopsResponding(t *testing.T) {
	const idle = "case $1 in display-message) echo '0 12' ;; esac; exit 0\n"
	for name, try := range map[string]struct {
		script string
		calls  []string
		typed  bool
	}{
		"from the start":      {"exec sleep 30", []string{"display-message"}, false},
		"as the text goes":    {"[ $1 = send-keys ] && exec sleep 30\n" + idle, []string{"display-message", "capture-pane", "send-keys"}, true},
		"once the text is in": {"[ $n = 4 ] && exec sleep 30\n" + idle, []string{"display-message", "capture-pane", "send-keys", "display-message"}, true},
		"as Enter goes": {"[ $n = 6 ] && exec sleep 30\n" + idle,
			[]string{"display-message", "capture-pane", "send-keys", "display-message", "capture-pane", "Enter"}, true},
	} {
		tm, calls := fakeTmux(t, try.script)
		err := tm.TypeLine(context.Background(), "%7", "hello")
		var n NotResponding
		if !errors.As(err, &n) || n.Typed != try.typed {
			t.Errorf("%s: %v (typed %v), want typed %v", name, err, n.Typed, try.typed)
		}
		if got := calls(); !slices.Equal(got, try.calls) {
			t.Errorf("%s: called %q, want %q", name, got, try.calls)
		}
	}
}
