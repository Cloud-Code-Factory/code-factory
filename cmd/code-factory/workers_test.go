package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// fakeSSHBin is an ssh for which mini is a ready Linux worker with 8 CPUs, 16 GB of memory and an outdated key exchange, box lacks tmux,
// blocked is on the local network with no route to it, and anything else is down.
func fakeSSHBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "ssh")
	script := `#!/bin/sh
alias=""; G=""; V=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o|-F) shift 2 ;;
    -G) G=1; shift ;;
    -v) V=1; shift ;;
    -*) shift ;;
    *) alias="$1"; break ;;
  esac
done
[ -n "$V" ] && printf 'debug1: kex: algorithm: diffie-hellman-group14-sha256\r\n' >&2
if [ -n "$G" ]; then [ "$alias" = blocked ] && alias=192.168.1.20 || alias="$alias.lan"; echo "hostname $alias"; exit 0; fi
case "$alias" in
  mini) printf 'os Linux\narch x86_64\ncpus 8\nmemory-kb 16252928\nhas tmux\nhas git\nhas gh\ngh-auth ok\nnode v999.0.0\nhas claude\n' ;;
  box) printf 'os Linux\narch x86_64\ncpus 4\nhas git\nhas gh\ngh-auth ok\nnode v999.0.0\nhas claude\n' ;;
  blocked) echo "ssh: connect to host blocked port 22: No route to host" >&2; exit 255 ;;
  *) echo "ssh: connect to host $alias port 22: Connection refused" >&2; exit 255 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func runWorkers(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = workersCommand(append(args, "-ssh", fakeSSHBin(t)), dir, &out, &errOut)
	return code, out.String(), errOut.String()
}

// The CLI adds a worker (checking it, and suggesting both its numbers from its CPUs and memory), lists, tests, changes and
// removes it, as the Mac's console does.
func TestWorkersCommand(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	code, out, errOut := runWorkers(t, dir, "add", "mini")
	if code != 0 || !strings.Contains(out, "Ready") || !strings.Contains(out, "Suggested from its 8 CPUs and 16 GB of memory.") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	cfg, _ := config.Load(filepath.Join(dir, "config.json"))
	if w, ok := cfg.Worker("mini"); !ok || w.SessionsAtOnce != 2 || w.ImplementersAtOnce != 4 || w.SettingUp || w.SuggestNumbers {
		t.Errorf("mini: %+v %v (want 2 sessions with 4 implementers)", w, ok)
	}
	if code, out, _ := runWorkers(t, dir, "add", "box", "-sessions", "2"); code != 0 || !strings.Contains(out, "Not ready") || !strings.Contains(out, "tmux") {
		t.Errorf("add box: %d %q", code, out)
	}
	if code, out, _ := runWorkers(t, dir, "list"); code != 0 || !strings.Contains(out, "mini") || !strings.Contains(out, "box") {
		t.Errorf("list: %d %q", code, out)
	}
	if code, out, _ := runWorkers(t, dir, "test", "mini"); code != 0 || !strings.Contains(out, "Ready") {
		t.Errorf("test: %d %q", code, out)
	}
	if code, _, errOut := runWorkers(t, dir, "set", "mini", "-sessions", "6"); code != 0 {
		t.Errorf("set: %d %q", code, errOut)
	}
	if code, _, errOut := runWorkers(t, dir, "machine", "-sessions", "3"); code != 0 {
		t.Errorf("machine: %d %q", code, errOut)
	}
	cfg, _ = config.Load(filepath.Join(dir, "config.json"))
	if w, _ := cfg.Worker("mini"); w.SessionsAtOnce != 6 || cfg.MachineSessionsAtOnce() != 3 {
		t.Errorf("after set: %+v, the Mac %d", w, cfg.MachineSessionsAtOnce())
	}
	if code, _, errOut := runWorkers(t, dir, "remove", "box"); code != 0 {
		t.Errorf("remove: %d %q", code, errOut)
	}
	cfg, _ = config.Load(filepath.Join(dir, "config.json"))
	if len(cfg.WorkerList()) != 1 {
		t.Errorf("after remove: %+v", cfg.WorkerList())
	}
}

// With one number given, add fits the other to the machine; a number given is kept as it is. mini is suggested 2 sessions
// with 4 implementers.
func TestWorkersCommandFitsTheNumberLeftOut(t *testing.T) {
	for args, want := range map[string]workers.Numbers{
		"-sessions 4":                  {Sessions: 4, Implementers: 2},
		"-sessions 1":                  {Sessions: 1, Implementers: 5},
		"-sessions 20":                 {Sessions: 20, Implementers: 1},
		"-implementers 2":              {Sessions: 4, Implementers: 2},
		"-implementers 10":             {Sessions: 1, Implementers: 10},
		"-sessions 6 -implementers 10": {Sessions: 6, Implementers: 10},
	} {
		dir := t.TempDir()
		writeConfig(t, dir, `{"repos": []}`)
		if code, out, errOut := runWorkers(t, dir, append([]string{"add", "mini"}, strings.Fields(args)...)...); code != 0 {
			t.Errorf("%s: %d %q %q", args, code, out, errOut)
		}
		cfg, _ := config.Load(filepath.Join(dir, "config.json"))
		if w, _ := cfg.Worker("mini"); w.SessionsAtOnce != want.Sessions || w.Implementers() != want.Implementers {
			t.Errorf("%s: %+v, want %+v", args, w, want)
		}
	}
}

// A worker added while it can't be reached starts with 1 session and 1 implementer, and the running code-factory gives it
// the suggested numbers once a check reads its machine. A worker with numbers of its own keeps them.
func TestWatchWorkersSetsTheSuggestedNumbers(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "box", "sessionsAtOnce": 7}]}`)
	code, out, errOut := runWorkers(t, dir, "add", "down")
	if code != 0 || !strings.Contains(out, "Unreachable") || !strings.Contains(out, "1 sessions at once, 1 implementers at once") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	cfg, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	// down answers from now on, as mini does.
	bin := fakeSSHBin(t)
	script, _ := os.ReadFile(bin)
	if err := os.WriteFile(bin, []byte(strings.Replace(string(script), "  mini)", "  down)", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &workers.Monitor{SSH: workers.SSH{Bin: bin, ControlDir: t.TempDir()}, Reach: &workers.Reach{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); watchWorkers(ctx, cfg, m, nil, nil, 10*time.Millisecond, time.Hour) }()
	defer func() { cancel(); <-done }()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		w, _ := cfg.Worker("down")
		if _, checked := m.Last("box"); checked && w.SessionsAtOnce == 2 && w.ImplementersAtOnce == 4 && !w.SuggestNumbers {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("still %+v", w)
		}
	}
	if w, _ := cfg.Worker("box"); w.SessionsAtOnce != 7 || w.Implementers() != 5 {
		t.Errorf("box: %+v, want its own numbers", w)
	}
}

// list says a worker's setup in the console isn't finished, which keeps jobs off it.
func TestWorkersCommandListsAWorkerBeingSetUp(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2, "settingUp": true}]}`)
	if code, out, errOut := runWorkers(t, dir, "list"); code != 0 || !strings.Contains(out, "Being set up, so it takes no jobs until Finish") {
		t.Errorf("list: %d %q %q", code, out, errOut)
	}
}

// add and test warn of an SSH connection on outdated algorithms, and the worker is Ready all the same.
func TestWorkersCommandWarnsOfOutdatedAlgorithms(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	for _, cmd := range []string{"add", "test"} {
		code, out, errOut := runWorkers(t, dir, cmd, "mini")
		if code != 0 || !strings.Contains(out, "Ready (") ||
			!strings.Contains(out, "Warning: The SSH connection to mini uses an outdated key exchange (diffie-hellman-group14-sha256).") {
			t.Errorf("%s: %d %q %q", cmd, code, out, errOut)
		}
	}
}

// The CLI says what ssh said of a worker on the local network it finds no route to, and never that macOS may be blocking
// Code Factory: its own ssh runs from a terminal.
func TestWorkersCommandHasNoLocalNetworkHint(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	for _, args := range [][]string{{"add", "blocked"}, {"test", "blocked"}, {"list"}} {
		_, out, errOut := runWorkers(t, dir, args...)
		if !strings.Contains(out, "Unreachable: ssh blocked: ssh: connect to host blocked port 22: No route to host") ||
			strings.Contains(out+errOut, "Local Network") {
			t.Errorf("%s: %q %q", args[0], out, errOut)
		}
	}
}

// A worker the CLI removes is forgotten by the running app, its warning included, so one added again under its alias
// starts afresh.
func TestWatchWorkersForgetsAWorkerTheCLIRemoved(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	if code, out, errOut := runWorkers(t, dir, "add", "mini"); code != 0 {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	cfg, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &workers.Monitor{SSH: workers.SSH{Bin: fakeSSHBin(t), ControlDir: t.TempDir()}, Reach: &workers.Reach{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); watchWorkers(ctx, cfg, m, nil, nil, 10*time.Millisecond, time.Hour) }()
	defer func() { cancel(); <-done }()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	waitFor("its warning", func() bool { r, _ := m.Last("mini"); return len(r.Warnings) == 1 })
	if code, out, errOut := runWorkers(t, dir, "remove", "mini"); code != 0 {
		t.Fatalf("remove: %d %q %q", code, out, errOut)
	}
	waitFor("it to be forgotten", func() bool { r, ok := m.Last("mini"); return !ok && len(r.Warnings) == 0 })
}

// Ending what ran on a worker the CLI removed doesn't hold up the checks of the others, and is waited for as the watch ends.
func TestWatchWorkersLooksAfterTheOthersAsOneEnds(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1}]}`)
	cfg, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &workers.Monitor{SSH: workers.SSH{Bin: fakeSSHBin(t), ControlDir: t.TempDir()}, Reach: &workers.Reach{}}
	ending, slow := make(chan string, 1), make(chan struct{})
	removed := func(alias string) { ending <- alias; <-slow }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); watchWorkers(ctx, cfg, m, nil, removed, 10*time.Millisecond, time.Hour) }()
	checked := func(alias string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, ok := m.Last(alias); ok {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s was never checked", alias)
			}
		}
	}
	checked("mini")
	if code, out, errOut := runWorkers(t, dir, "remove", "mini"); code != 0 {
		t.Fatalf("remove: %d %q %q", code, out, errOut)
	}
	if alias := <-ending; alias != "mini" {
		t.Errorf("ended what runs on %q", alias)
	}
	if code, out, errOut := runWorkers(t, dir, "add", "nas"); code != 0 {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	checked("nas")
	cancel()
	select {
	case <-done:
		t.Error("the watch ended with something still ending")
	case <-time.After(50 * time.Millisecond):
	}
	close(slow)
	<-done
}

// A worker held (a cloud worker still being made) isn't connected to until it no longer is.
func TestWatchWorkersLeavesAHeldWorkerAlone(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1}]}`)
	cfg, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &workers.Monitor{SSH: workers.SSH{Bin: fakeSSHBin(t), ControlDir: t.TempDir()}, Reach: &workers.Reach{}}
	var free atomic.Bool
	var asked atomic.Int32
	held := func(string) bool { asked.Add(1); return !free.Load() }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); watchWorkers(ctx, cfg, m, held, nil, 10*time.Millisecond, time.Hour) }()
	defer func() { cancel(); <-done }()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	waitFor("some passes", func() bool { return asked.Load() > 20 })
	if _, ok := m.Last("mini"); ok {
		t.Error("checked while held")
	}
	free.Store(true)
	waitFor("its check once free", func() bool { _, ok := m.Last("mini"); return ok })
}

// The CLI doesn't connect to a cloud worker still being made.
func TestWorkersCommandLeavesACloudWorkerBeingMadeAlone(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1,
		"cloud": {"id": "w1", "host": "sprites.dev", "user": "mini", "creating": true}}]}`)
	if code, out, _ := runWorkers(t, dir, "test", "mini"); code == 0 || !strings.Contains(out, "still being made") {
		t.Errorf("test: %d %q", code, out)
	}
}

// A worker removed and added again between two reloads is another one: nothing of the old one's stays.
func TestWatchWorkersForgetsAReplacedWorker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	write := func(added string) {
		t.Helper()
		b := []byte(`{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1, "added": "` + added + `"}]}`)
		if err := os.WriteFile(path+".new", b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	m := &workers.Monitor{SSH: workers.SSH{Bin: fakeSSHBin(t), ControlDir: t.TempDir()}, Reach: &workers.Reach{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); watchWorkers(ctx, cfg, m, nil, nil, 10*time.Millisecond, time.Hour) }()
	defer func() { cancel(); <-done }()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	waitFor("its first check", func() bool { r, _ := m.Last("mini"); return len(r.Warnings) == 1 })
	write("second")
	waitFor("the old one to be forgotten", func() bool { return m.Forgets("mini") == 1 })
	waitFor("the new one's check", func() bool { r, _ := m.Last("mini"); return len(r.Warnings) == 1 })
}

// A worker that can't be reached shows Unreachable, and Test exits non-zero.
func TestWorkersCommandUnreachable(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "down", "sessionsAtOnce": 1}]}`)
	code, out, _ := runWorkers(t, dir, "test", "down")
	if code == 0 || !strings.Contains(out, "Unreachable") || !strings.Contains(out, "Connection refused") {
		t.Errorf("test: %d %q", code, out)
	}
}

// Removing a worker that still has jobs is refused, naming them.
func TestWorkersCommandRemoveWithJobs(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1}]}`)
	store, err := state.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(state.Job{ID: "1", Repo: "o/r", Name: "o-r-12", Status: state.Working, Worker: "mini"}); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runWorkers(t, dir, "remove", "mini")
	if code == 0 || !strings.Contains(errOut, "o-r-12") {
		t.Errorf("remove: %d %q", code, errOut)
	}
	cfg, _ := config.Load(filepath.Join(dir, "config.json"))
	if len(cfg.WorkerList()) != 1 {
		t.Error("removed anyway")
	}
}

// Removing a worker that still has a blank terminal is refused, naming it.
func TestWorkersCommandRemoveWithTerminals(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1}]}`)
	store, err := state.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutTerminal(state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermShell, Name: "shell-1", Worker: "mini"}); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runWorkers(t, dir, "remove", "mini")
	if code == 0 || !strings.Contains(errOut, "terminal shell-1") {
		t.Errorf("remove: %d %q", code, errOut)
	}
	cfg, _ := config.Load(filepath.Join(dir, "config.json"))
	if len(cfg.WorkerList()) != 1 {
		t.Error("removed anyway")
	}
}

// A job that ended while its worker couldn't be reached (a window there still to kill) doesn't hold the worker.
func TestWorkersCommandRemoveWithOnlyEndedJobs(t *testing.T) {
	for _, status := range []state.Status{state.Stopped, state.Failed, state.Merged} {
		dir := t.TempDir()
		writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1}]}`)
		store, err := state.Open(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(state.Job{ID: "1", Repo: "o/r", Name: "o-r-12", Status: status, Worker: "mini", KillOnReach: "@4"}); err != nil {
			t.Fatal(err)
		}
		if code, _, errOut := runWorkers(t, dir, "remove", "mini"); code != 0 {
			t.Errorf("%s: remove: %d %q", status, code, errOut)
		}
		if cfg, _ := config.Load(filepath.Join(dir, "config.json")); len(cfg.WorkerList()) != 0 {
			t.Errorf("%s: not removed", status)
		}
	}
}

// -implementers sets a worker's implementers at once on add and set, and the Mac's on machine, keeping what a
// command leaves out; list shows each.
func TestWorkersCommandImplementers(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	if code, out, errOut := runWorkers(t, dir, "add", "mini", "-sessions", "2", "-implementers", "3"); code != 0 || !strings.Contains(out, "3 implementers at once") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	if code, _, errOut := runWorkers(t, dir, "set", "mini", "-sessions", "6"); code != 0 {
		t.Errorf("set sessions: %d %q", code, errOut)
	}
	if code, _, errOut := runWorkers(t, dir, "machine", "-sessions", "4"); code != 0 {
		t.Errorf("machine sessions: %d %q", code, errOut)
	}
	if code, _, errOut := runWorkers(t, dir, "machine", "-implementers", "7"); code != 0 {
		t.Errorf("machine implementers: %d %q", code, errOut)
	}
	cfg, _ := config.Load(filepath.Join(dir, "config.json"))
	if w, _ := cfg.Worker("mini"); w.SessionsAtOnce != 6 || w.Implementers() != 3 || cfg.MachineSessionsAtOnce() != 4 || cfg.ImplementersOn("") != 7 {
		t.Errorf("after: %+v, the Mac %d sessions, %d implementers", w, cfg.MachineSessionsAtOnce(), cfg.ImplementersOn(""))
	}
	if code, _, errOut := runWorkers(t, dir, "set", "mini", "-implementers", "1"); code != 0 {
		t.Errorf("set implementers: %d %q", code, errOut)
	}
	code, out, _ := runWorkers(t, dir, "list")
	if code != 0 || !strings.Contains(out, "IMPLEMENTERS AT ONCE") || !strings.Contains(out, "The Mac's implementers at once: 7") {
		t.Errorf("list: %d %q", code, out)
	}
	if code, _, errOut := runWorkers(t, dir, "set", "mini", "-implementers", "11"); code == 0 || !strings.Contains(errOut, "1 to 10") {
		t.Errorf("set 11: %d %q", code, errOut)
	}
	if code, _, _ := runWorkers(t, dir, "add", "box", "-sessions", "1", "-implementers", "-5"); code != 2 {
		t.Errorf("add -5: %d", code)
	}
	if code, _, errOut := runWorkers(t, dir, "add", "box", "-sessions", "1", "-implementers", "11"); code == 0 || !strings.Contains(errOut, "1 to 10") {
		t.Errorf("add 11: %d %q", code, errOut)
	}
	if cfg, _ := config.Load(filepath.Join(dir, "config.json")); len(cfg.WorkerList()) != 1 {
		t.Errorf("a bad add added: %+v", cfg.WorkerList())
	}
	if code, _, _ := runWorkers(t, dir, "set", "mini"); code != 2 {
		t.Errorf("set with no flag: %d", code)
	}
	cfg, _ = config.Load(filepath.Join(dir, "config.json"))
	if w, _ := cfg.Worker("mini"); w.Implementers() != 1 || w.SessionsAtOnce != 6 {
		t.Errorf("mini at the end: %+v", w)
	}
}

// The CLI has no Sign in button, so its Not ready line keeps the command that signs a signed-out account in,
// though the check's missing item, which the console shows, leaves it out.
func TestReadinessLineKeepsTheSignInCommand(t *testing.T) {
	r := workers.Readiness{
		Status: workers.NotReady,
		Problems: []workers.Problem{{Kind: workers.ProblemGitHubSignIn, Blocks: true, Text: "gh sign-in"},
			{Kind: workers.ProblemSignIn, Blocks: true, Text: "claude sign-in for the default account (~/.claude on cf-sprite)"}},
		Accounts: []workers.AccountCheck{
			{Name: "", Dir: "~/.claude", SignIn: "ssh -t cf-sprite '~/.local/bin/claude auth login'"},
		},
	}
	want := "Not ready: missing gh sign-in, claude sign-in for the default account (~/.claude on cf-sprite; sign in there with: ssh -t cf-sprite '~/.local/bin/claude auth login')"
	if got := readinessLine("cf-sprite", r); got != want {
		t.Errorf("readinessLine = %q, want %q", got, want)
	}
}

// A machine that lacks something of its own still says which account holds back only its own repos: printNotes leaves
// that to this line.
func TestReadinessLineNotReadyNamesTheAccountsHeldBack(t *testing.T) {
	r := workers.Readiness{
		Status: workers.NotReady,
		Problems: []workers.Problem{{Kind: workers.ProblemTool, Blocks: true, Tools: []string{"tmux"}, Text: "tmux"},
			{Kind: workers.ProblemSignIn, Account: "work", Repos: []string{"acme/api"}, Text: "claude sign-in for the work account"}},
		Accounts: []workers.AccountCheck{{Name: "work", Dir: "~/.claude-work", SignIn: "ssh -t mini claude auth login"}},
	}
	want := "Not ready: missing tmux; also missing claude sign-in for the work account (~/.claude-work on mini; sign in there with: ssh -t mini claude auth login), which holds back acme/api"
	if got := readinessLine("mini", r); got != want {
		t.Errorf("readinessLine = %q, want %q", got, want)
	}
}

// The CLI reaches workers with code-factory's own ssh config file in its folder, owner-only, never writing
// ~/.ssh/config.
func TestWorkersCommandUsesItsOwnSSHConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	if code, out, errOut := runWorkers(t, dir, "add", "mini"); code != 0 || !strings.Contains(out, "Ready") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	fi, err := os.Stat(filepath.Join(dir, workers.SSHConfigName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("code-factory's ssh config: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".ssh")); !os.IsNotExist(err) {
		t.Errorf("~/.ssh was touched: %v", err)
	}
}

// The CLI writes code-factory's ssh config as the app does at its start, so it reaches workers as the app does:
// a file another run left, including another config, is replaced, and -ssh-config is included as the app's is.
func TestWorkersCommandWritesTheSSHConfigTheAppWould(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	stale := filepath.Join(t.TempDir(), "other_config")
	if _, err := workers.WriteSSHConfig(dir, stale); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runWorkers(t, dir, "list"); code != 0 {
		t.Fatalf("list: %d %q %q", code, out, errOut)
	}
	want, err := workers.WriteSSHConfig(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	wantB, _ := os.ReadFile(want)
	got, _ := os.ReadFile(filepath.Join(dir, workers.SSHConfigName))
	if string(got) != string(wantB) || strings.Contains(string(got), stale) {
		t.Errorf("after the CLI, code-factory's ssh config is\n%s\nwant the app's own:\n%s", got, wantB)
	}
	if code, out, errOut := runWorkers(t, dir, "list", "-ssh-config", stale); code != 0 {
		t.Fatalf("list -ssh-config: %d %q %q", code, out, errOut)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, workers.SSHConfigName)); !strings.Contains(string(got), `Include "`+stale+`"`) ||
		strings.Contains(string(got), filepath.Join(home, ".ssh", "config")) {
		t.Errorf("with -ssh-config, code-factory's ssh config is\n%s", got)
	}
}

// The CLI reaches a worker added by its address through its entry in code-factory's ssh config, and removing it takes the
// entry and its host key away.
func TestWorkersCommandRemovesAnAddressedWorkersEntry(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1, "address": {"host": "192.168.1.20",
		"user": "me", "hostKey": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ3KhXdTwQp0kCRZrWXHwH9sBLhGRYhUfBCtbdNTPR4P"}}]}`)
	known := filepath.Join(dir, "worker_known_hosts.mini")
	if code, out, errOut := runWorkers(t, dir, "test", "mini"); code != 0 {
		t.Fatalf("test: %d %q %q", code, out, errOut)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, workers.SSHConfigName)); !strings.Contains(string(b), "Host mini\n  HostName 192.168.1.20\n") {
		t.Errorf("its entry:\n%s", b)
	}
	if b, _ := os.ReadFile(known); !strings.HasPrefix(string(b), "code-factory-mini ssh-ed25519 ") {
		t.Errorf("its host key: %q", b)
	}
	if code, out, errOut := runWorkers(t, dir, "set", "mini", "-sessions", "3"); code != 0 {
		t.Fatalf("set: %d %q %q", code, out, errOut)
	}
	if cfg, _ := config.Load(filepath.Join(dir, "config.json")); cfg.WorkerList()[0].Address == nil {
		t.Error("set lost its address")
	}
	if code, out, errOut := runWorkers(t, dir, "remove", "mini"); code != 0 {
		t.Fatalf("remove: %d %q %q", code, out, errOut)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, workers.SSHConfigName)); strings.Contains(string(b), "Host mini") {
		t.Errorf("its entry is left:\n%s", b)
	}
	if _, err := os.Stat(known); !os.IsNotExist(err) {
		t.Errorf("its host key is left: %v", err)
	}
}

// Removing a cloud worker from the CLI is refused, pointing at Settings › Workers: removing it here would leave it at
// Code Factory Cloud, billed. The config keeps it.
func TestWorkersCommandWontRemoveACloudWorker(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "forge", "sessionsAtOnce": 1,
		"cloud": {"id": "cw_1", "host": "sprites.dev", "user": "forge--default--cfc-alice"}}]}`)
	code, out, errOut := runWorkers(t, dir, "remove", "forge")
	if code == 0 || !strings.Contains(errOut, "cloud worker") || !strings.Contains(errOut, "Settings › Workers") {
		t.Errorf("remove: %d %q %q", code, out, errOut)
	}
	cfg, _ := config.Load(filepath.Join(dir, "config.json"))
	if w, ok := cfg.Worker("forge"); !ok || w.Cloud == nil || w.Cloud.ID != "cw_1" {
		t.Errorf("after the refusal: %+v %t", w, ok)
	}
}

// Removing a worker with a wall display says that it stays there, and how to remove it: the CLI doesn't reach the worker.
func TestRemovingAWorkerSaysItsWallDisplayStays(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "workers": [{"alias": "pi", "sessionsAtOnce": 1, "wallDisplay": {}}, {"alias": "mini", "sessionsAtOnce": 1}]}`)
	if code, out, errOut := runWorkers(t, dir, "remove", "pi"); code != 0 || !strings.Contains(out, "Its wall display is still on pi.") || !strings.Contains(out, "rm -rf ~/.code-factory/wall-display") {
		t.Errorf("pi: %d %q %q", code, out, errOut)
	}
	if code, out, errOut := runWorkers(t, dir, "remove", "mini"); code != 0 || strings.Contains(out, "wall display") {
		t.Errorf("mini: %d %q %q", code, out, errOut)
	}
}
