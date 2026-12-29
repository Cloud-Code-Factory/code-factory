package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/slowness"
)

// controlClients are the names of the clients in control mode on tm's server.
func controlClients(t *testing.T, tm *Tmux) []string {
	t.Helper()
	own := &Tmux{Bin: "tmux", Socket: tm.Socket}
	out, _ := own.Run(context.Background(), "list-clients", "-F", "#{client_control_mode} #{client_name}")
	var names []string
	for _, l := range strings.Split(out, "\n") {
		if name, ok := strings.CutPrefix(l, "1 "); ok {
			names = append(names, name)
		}
	}
	return names
}

// counted is tm with a connection to session, whose processes each leave a line in the file it returns.
func counted(t *testing.T, tm *Tmux, session string) (*Tmux, func() string) {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\" >>'"+calls+"'\nexec tmux \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &Tmux{Bin: bin, Socket: tm.Socket, Limit: tm.Limit, Kept: &Connection{Session: session}}, func() string {
		b, _ := os.ReadFile(calls)
		return string(b)
	}
}

// retry has tm's connection tried again at once, whatever failed before.
func retry(tm *Tmux) {
	tm.Kept.mu.Lock()
	defer tm.Kept.mu.Unlock()
	tm.Kept.until = time.Time{}
}

// connect has tm's connection opened, and waits until calls go over it.
func connect(t *testing.T, tm *Tmux) {
	t.Helper()
	waitFor(t, "the connection", func() bool {
		if _, err := tm.ServerPID(context.Background()); err != nil {
			t.Fatal(err)
		}
		tm.Kept.mu.Lock()
		defer tm.Kept.mu.Unlock()
		return tm.Kept.live != nil
	})
}

// Once the connection is open, calls start no process; what they print and how they fail is as from a process.
func TestCallsOverTheConnectionAnswerAsAProcessDoes(t *testing.T) {
	own, panes := privateTmux(t, [2]string{"work", "cat"}, [2]string{"wé; 'b' \"$HOME\"", "printf 'é ❯ │\\n%%end 1 2 1\\n%%exit\\n\\n  x\\n'; sleep 600"})
	tm, calls := counted(t, own, "jobs")
	ctx := context.Background()
	connect(t, tm)
	odd := panes["wé; 'b' \"$HOME\""]
	waitFor(t, "the screen", func() bool { s, _ := own.Capture(ctx, odd, 0); return strings.Contains(s, "  x") })
	before := calls()
	for _, a := range [][]string{
		{"display-message", "-p", "#{pid}"},
		{"display-message", "-p", ""},
		{"display-message", "-p", "a;"},
		{"display-message", "-p", `a\;`, ";", "display-message", "-p", "~ $HOME #{session_name} 'é' \"\\n\" {b}\nx\ty\r"},
		{"display-message", "-p", "FOO=bar"},
		{"display-message", "-p", "-t", "%999", "[#{pane_id}]"},
		{"list-windows", "-t", "=jobs", "-F", WindowsFormat},
		{"list-windows", "-t", "=nope"},
		{"has-session", "-t", "=nope"},
		{"has-session", "-t", "=jobs"},
		{"capture-pane", "-p", "-J", "-t", odd},
		{"capture-pane", "-p", "-t", "%999"},
		{"display-message", "-p", "one", ";", "list-panes", "-t", "%999", ";", "display-message", "-p", "two"},
		{"if-shell", "-F", "-t", odd, "1", "display-message -p yes ; display-message -p 'and no'"},
		{"kill-window", "-t", "@999"},
		{"no-such-command", "x"},
		{"paste-buffer", "-y"},
	} {
		want, werr := own.Run(ctx, a...)
		got, err := tm.Run(ctx, a...)
		if got != want || fmt.Sprint(err) != fmt.Sprint(werr) || Gone(err) != Gone(werr) {
			t.Errorf("%q:\n got %q %v\nwant %q %v", a, got, err, want, werr)
		}
	}
	if after := calls(); after != before {
		t.Errorf("started processes:\n%s", strings.TrimPrefix(after, before))
	}
}

// Every byte typed over the connection reaches the program as it is.
func TestTextTypedOverTheConnectionArrivesAsItIs(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	own, panes := privateTmux(t, [2]string{"work", "stty raw -echo; echo ready; exec cat >'" + out + "'"})
	tm, calls := counted(t, own, "jobs")
	ctx := context.Background()
	connect(t, tm)
	waitFor(t, "the program", func() bool { s, _ := own.Capture(ctx, panes["work"], 0); return strings.Contains(s, "ready") })
	before := calls()
	text := "it's \"$HOME\" `x` \\n \\; #{pid} %1 ~ {a} é ❯ 日本 👍 line;\nnext\r\ttab;"
	for c := 1; c < 0x80; c++ {
		if c != 0x1b { // begins a key's name
			text += string(rune(c))
		}
	}
	text += ";"
	if err := tm.Type(ctx, panes["work"], []byte(text)); err != nil {
		t.Fatal(err)
	}
	got := ""
	waitFor(t, "the text", func() bool { b, _ := os.ReadFile(out); got = string(b); return len(got) >= len(text) })
	if got != text {
		t.Errorf("got %q\nwant %q", got, text)
	}
	if after := calls(); after != before {
		t.Errorf("started processes:\n%s", strings.TrimPrefix(after, before))
	}
}

// A window opened over the connection finds programs on code-factory's PATH, not on the one its session was made with.
func TestAWindowOpenedOverTheConnectionHasOurPath(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, calls := counted(t, own, "jobs")
	path := t.TempDir() + ":" + os.Getenv("PATH")
	tm.Env = append(os.Environ(), "PATH="+path)
	connect(t, tm)
	before := calls()
	w, err := tm.NewWindow(context.Background(), "jobs", "path", t.TempDir(), true, "", []string{"sh", "-c", `test "$PATH" = "$1" && echo same`, "sh", path})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the same PATH", func() bool {
		s, _ := own.Capture(context.Background(), w.Pane, 100)
		return strings.Contains(s, "same")
	})
	if after := calls(); after != before {
		t.Errorf("started processes:\n%s", strings.TrimPrefix(after, before))
	}
}

// Ending the last window ends the session, and so the connection: the call still succeeded. Then calls go on as
// processes, which is how the server is known to be gone, and none starts one.
func TestTheConnectionStartsNoServer(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, _ := counted(t, own, "jobs")
	ctx := context.Background()
	connect(t, tm)
	ws, err := tm.Windows(ctx, "jobs")
	if err != nil || len(ws) != 1 {
		t.Fatalf("%v %v", ws, err)
	}
	if err := tm.KillWindow(ctx, ws[0].ID); err != nil {
		t.Errorf("ending the last window: %v", err)
	}
	waitFor(t, "the server to be gone", func() bool { pid, err := tm.ServerPID(ctx); return pid == 0 && err == nil })
	if _, err := tm.Run(ctx, "has-session", "-t", "=jobs"); !Gone(err) {
		t.Errorf("has-session with no server: %v", err)
	}
	for range 5 {
		if pid, err := tm.ServerPID(ctx); pid != 0 || err != nil {
			t.Fatalf("a server runs: %d %v", pid, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if out, err := exec.Command("tmux", "-L", own.Socket, "list-sessions").CombinedOutput(); err == nil {
		t.Errorf("sessions: %s", out)
	}
}

// Of a server without the session, the connection opens none; one whose session ends isn't moved to another.
func TestTheConnectionKeepsToItsSession(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, _ := counted(t, own, "mine")
	ctx := context.Background()
	for range 5 {
		retry(tm)
		if _, err := tm.ServerPID(ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if out, _ := own.Run(ctx, "list-sessions", "-F", "#{session_name}"); out != "jobs\n" {
		t.Errorf("sessions: %q", out)
	}
	if _, err := own.Run(ctx, "set-option", "-g", "detach-on-destroy", "off"); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Run(ctx, "new-session", "-d", "-s", "mine", "cat"); err != nil {
		t.Fatal(err)
	}
	connect(t, tm)
	if _, err := tm.Run(ctx, "kill-session", "-t", "=mine"); err != nil {
		t.Errorf("kill-session: %v", err)
	}
	waitFor(t, "the connection to close", func() bool { return len(controlClients(t, tm)) == 0 })
}

// A server started anew on the same socket is the one asked, though the old one still runs with its connection open.
func TestTheConnectionFollowsTheSocket(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, _ := counted(t, own, "jobs")
	ctx := context.Background()
	connect(t, tm)
	old, err := tm.ServerPID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("kill", strconv.Itoa(old)).Run() })
	path, err := own.Run(ctx, "display-message", "-p", "#{socket_path}")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(strings.TrimSpace(path)); err != nil {
		t.Fatal(err)
	}
	if pid, err := tm.ServerPID(ctx); pid != 0 || err != nil {
		t.Errorf("with no socket: %d %v, want no server", pid, err)
	}
	if _, err := tm.Run(ctx, "new-session", "-d", "-s", "jobs", "cat"); err != nil {
		t.Fatal(err)
	}
	if pid, err := tm.ServerPID(ctx); pid == 0 || pid == old || err != nil {
		t.Errorf("after a new server: %d %v (the old one is %d)", pid, err, old)
	}
}

// hangable is tm with a connection, whose lines holding the word are held up while the file hang is there.
func hangable(t *testing.T, own *Tmux, word string) (tm *Tmux, hang string) {
	t.Helper()
	dir := t.TempDir()
	hang = filepath.Join(dir, "hang")
	bin := filepath.Join(dir, "tmux")
	script := `#!/bin/sh
case " $* " in *" -C "*) ;; *) exec tmux "$@" ;; esac
while IFS= read -r line; do
	case $line in *` + word + `*) while [ -e '` + hang + `' ] && kill -0 $$ 2>/dev/null; do sleep 0.05; done ;; esac
	kill -0 $$ 2>/dev/null || exit
	printf '%s\n' "$line"
done | tmux "$@"
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &Tmux{Bin: bin, Socket: own.Socket, Limit: 2 * time.Second, Kept: &Connection{Session: "jobs"}}, hang
}

// A call that hangs on the connection holds up no other, and once it is given up the connection is opened again, with no
// answer given to the wrong call.
func TestACallThatHangsOnTheConnection(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, hang := hangable(t, own, "stuck")
	ctx := context.Background()
	connect(t, tm)
	first := controlClients(t, tm)
	if err := os.WriteFile(hang, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stuck := make(chan error, 1)
	go func() {
		_, err := tm.Run(ctx, "set-option", "-t", "=jobs:", "@stuck", "1")
		stuck <- err
	}()
	time.Sleep(100 * time.Millisecond)
	for i := range 5 {
		start := time.Now()
		if out, err := tm.Run(ctx, "display-message", "-p", strconv.Itoa(i)); out != strconv.Itoa(i)+"\n" || err != nil {
			t.Errorf("beside it, %d: %q %v", i, out, err)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("beside it, %d took %v", i, took)
		}
	}
	err := <-stuck
	if !errors.Is(err, context.DeadlineExceeded) || Gone(err) {
		t.Errorf("the one that hangs: %v", err)
	}
	if err := os.Remove(hang); err != nil {
		t.Fatal(err)
	}
	connect(t, tm)
	for i := range 20 {
		if out, err := tm.Run(ctx, "display-message", "-p", strconv.Itoa(i)); out != strconv.Itoa(i)+"\n" || err != nil {
			t.Errorf("after it, %d: %q %v", i, out, err)
		}
	}
	waitFor(t, "one connection, a new one", func() bool {
		now := controlClients(t, tm)
		return len(now) == 1 && now[0] != first[0]
	})
	if out, _ := own.Run(ctx, "show-options", "-v", "-t", "=jobs:", "@stuck"); out != "" {
		t.Errorf("the call given up was carried out: %q", out)
	}
}

// The connection closing under a call says nothing of the server: a read is made again by a process, and a change isn't.
func TestTheConnectionClosingUnderACall(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, hang := hangable(t, own, "cut")
	ctx := context.Background()
	for _, c := range []struct {
		args []string
		read bool
	}{
		{[]string{"display-message", "-p", "cut"}, true},
		{[]string{"set-option", "-t", "=jobs:", "@cut", "1"}, false},
	} {
		connect(t, tm)
		if err := os.WriteFile(hang, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		type answer struct {
			out string
			err error
		}
		got := make(chan answer, 1)
		go func() { out, err := tm.Run(ctx, c.args...); got <- answer{out, err} }()
		time.Sleep(200 * time.Millisecond)
		if _, err := own.Run(ctx, "detach-client", "-t", controlClients(t, tm)[0]); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(hang); err != nil {
			t.Fatal(err)
		}
		a := <-got
		if c.read && (a.out != "cut\n" || a.err != nil) {
			t.Errorf("a read: %q %v", a.out, a.err)
		}
		if !c.read && (a.err == nil || Gone(a.err) || !cutOff(a.err)) {
			t.Errorf("a change: %v, want one nothing is known of", a.err)
		}
	}
	if out, _ := own.Run(ctx, "show-options", "-v", "-t", "=jobs:", "@cut"); out != "" {
		t.Errorf("the change was made again: %q", out)
	}
}

// The connection has no say in a window's size, and isn't one of the clients showing it.
func TestTheConnectionDoesntCountForAWindowsSize(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, _ := counted(t, own, "jobs")
	ctx := context.Background()
	ws, err := own.Windows(ctx, "jobs")
	if err != nil {
		t.Fatal(err)
	}
	if err := own.SizeToLatest(ctx, ws[0].ID); err != nil {
		t.Fatal(err)
	}
	before, err := own.Sizing(ctx, ws[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	connect(t, tm)
	after, err := tm.Sizing(ctx, ws[0].ID)
	if err != nil || len(after.Clients) != 0 || after.Cols != before.Cols || after.Rows != before.Rows {
		t.Errorf("with the connection: %+v %v, before %+v", after, err, before)
	}
}

// A call over the connection counts for how slow the Mac is as one of a process does: once, and as late when it is.
func TestCallsOverTheConnectionCountForASlowMac(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	tm, hang := hangable(t, own, "stuck")
	tm.Mac = &slowness.Mac{Late: time.Second, Recovery: 500 * time.Millisecond}
	ctx := context.Background()
	connect(t, tm)
	if err := os.WriteFile(hang, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	first := make(chan error, 1)
	go func() { _, err := tm.Run(ctx, "display-message", "-p", "stuck"); first <- err }()
	time.Sleep(1300 * time.Millisecond)
	if tm.Mac.Slow() {
		t.Error("one late call counts twice")
	}
	if err := <-first; !errors.Is(err, context.DeadlineExceeded) || tm.FromSlowMac(err) {
		t.Errorf("the first late call: %v, from a slow Mac: %v", err, tm.FromSlowMac(err))
	}
	// Opened again with no call in time since, so that the next late one is the second in a row.
	l, err := tm.attachControl(ctx, "jobs")
	if err != nil {
		t.Fatal(err)
	}
	tm.Kept.mu.Lock()
	tm.Kept.live = l
	tm.Kept.mu.Unlock()
	if _, err := tm.Run(ctx, "display-message", "-p", "stuck"); !tm.FromSlowMac(err) {
		t.Errorf("the second late call in a row: %v, from a slow Mac: %v", err, tm.FromSlowMac(err))
	}
	if err := os.Remove(hang); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	connect(t, tm)
	if _, err := tm.ServerPID(ctx); err != nil || tm.Mac.Slow() {
		t.Errorf("once calls over it are in time: slow %v, %v", tm.Mac.Slow(), err)
	}
}

// A tmux that refuses the connection, as one before 3.2 does its flags, is asked by processes, and the log says so once.
func TestATmuxWithoutTheConnection(t *testing.T) {
	own, _ := privateTmux(t, [2]string{"work", "cat"})
	for name, refuse := range map[string]string{
		"on stderr":   `echo 'tmux: unknown option -- N' >&2; exit 1`,
		"by the call": `exec tmux "$@" -y`, // attach-session has no -y
	} {
		log := logtest.Capture(t)
		bin := filepath.Join(t.TempDir(), "tmux")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\ncase \" $* \" in *' -C '*) "+refuse+" ;; esac\nexec tmux \"$@\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		tm := &Tmux{Bin: bin, Socket: own.Socket, Kept: &Connection{Session: "jobs"}}
		for range 10 {
			retry(tm)
			if pid, err := tm.ServerPID(context.Background()); pid == 0 || err != nil {
				t.Errorf("%s: %d %v", name, pid, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if got := log.All(); len(got) != 1 || !strings.Contains(got[0].Msg, "takes no connection") {
			t.Errorf("%s: logged %v, want one line about it", name, got)
		}
	}
}
