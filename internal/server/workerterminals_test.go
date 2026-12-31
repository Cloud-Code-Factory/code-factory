package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Blank terminals on a worker: the repo panel's By hand on menu decides where Shell, Claude and Start triage
// open, against the fake ssh the worker job tests use (onWorker).

type workerTerminal struct {
	blankTerminal
	Issue       int    `json:"issue"`
	Worker      string `json:"worker"`
	Unreachable string `json:"unreachable"`
}

func openOn(t *testing.T, s *testharness.Server, body string) workerTerminal {
	t.Helper()
	code, b := s.Post("/api/terminal", body)
	if code != http.StatusOK {
		t.Fatalf("open %s: %d %s", body, code, b)
	}
	var out struct {
		Terminal workerTerminal `json:"terminal"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out.Terminal
}

func workerTerminalsNow(t *testing.T, s *testharness.Server) []workerTerminal {
	t.Helper()
	var st struct {
		Terminals []workerTerminal `json:"terminals"`
	}
	s.StateNow(&st)
	return st.Terminals
}

// workerPaneDir is the current folder of the pane in the worker's window named name.
func workerPaneDir(t *testing.T, s *testharness.Server, name string) string {
	t.Helper()
	ctx := context.Background()
	ws, err := s.WorkerTmux.Windows(ctx, "code-factory")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		if w.Name == name {
			out, err := s.WorkerTmux.Run(ctx, "display-message", "-p", "-t", w.Pane, "#{pane_current_path}")
			if err != nil {
				t.Fatal(err)
			}
			d, _ := filepath.EvalSymlinks(strings.TrimSpace(out))
			return d
		}
	}
	return ""
}

func workerClone(s *testharness.Server) string {
	return filepath.Join(s.WorkerHome, "code-factory", "acme", "widgets")
}

// A Shell on a worker is the worker's shell in the repo's clone there, cloned on first use; a later one fetches the
// clone, and leaves its checked-out branch and working tree as they are. Its window is on the worker's tmux, not this
// machine's, and the list names the worker. It holds no slot.
func TestABlankShellOnAWorkerOpensInItsClone(t *testing.T) {
	testharness.Parallel(t)
	s, src := onWorker(t, testharness.Options{})
	a := openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	if a.Worker != "cf-test" {
		t.Fatalf("terminal: %+v", a)
	}
	clone := workerClone(s)
	s.WaitFor("the shell to settle in the clone", func() bool { return workerPaneDir(t, s, a.Name) == clone })
	if slices.Contains(windowNames(t, s, false), a.Name) {
		t.Errorf("the shell's window is on the Mac: %q", windowNames(t, s, false))
	}
	ts := workerTerminalsNow(t, s)
	if len(ts) != 1 || ts[0].Worker != "cf-test" || ts[0].Unreachable != "" {
		t.Errorf("terminals: %+v", ts)
	}

	// The clone has a branch checked out by hand and an unsaved file; the source moves on.
	git(t, clone, "checkout", "-q", "-b", "mine")
	writeFile(t, clone, "unsaved.txt", "x\n")
	git(t, src, "commit", "-q", "--allow-empty", "-m", "later")
	tip, _ := git(t, src, "rev-parse", "HEAD")
	head, _ := git(t, clone, "rev-parse", "HEAD")
	openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	if got, _ := git(t, clone, "rev-parse", "origin/HEAD"); got != tip {
		t.Errorf("the clone wasn't fetched: origin/HEAD %s, want %s", got, tip)
	}
	if br, _ := git(t, clone, "branch", "--show-current"); br != "mine" {
		t.Errorf("the clone's branch is now %q", br)
	}
	if now, _ := git(t, clone, "rev-parse", "HEAD"); now != head {
		t.Errorf("the clone's HEAD moved: %s, was %s", now, head)
	}
	if _, err := os.Stat(filepath.Join(clone, "unsaved.txt")); err != nil {
		t.Errorf("the unsaved file went: %v", err)
	}
	if w := ghWrites(s); len(w) != 0 {
		t.Errorf("gh writes: %q", w)
	}
}

// A Claude on a worker runs claude there with Remote Control under its window name, in a worktree of its own,
// <clone>/.claude/worktrees/term-<id4> on branch code-factory/term-<id4>, as on the Mac, from the default branch. It
// opens through code-factory's launcher, copied there as for a job, so it starts without the forbidden variables and
// with a color terminal type. How it ends is Machine's End, the same on both machines (internal/machine's contract
// test), and tested on the Mac.
func TestABlankClaudeOnAWorkerHasAWorktreeOfItsOwnThere(t *testing.T) {
	testharness.Parallel(t)
	s, src := onWorker(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	run := s.ClaudeRuns()[0]
	wt, branch := filepath.Join(workerClone(s), ".claude", "worktrees", "term-"+bt.ID[:4]), "code-factory/term-"+bt.ID[:4]
	if d, _ := filepath.EvalSymlinks(run.Dir); d != wt {
		t.Errorf("claude ran in %s, want %s", run.Dir, wt)
	}
	if want := []string{"-n", bt.Name, "--remote-control", bt.Name, "--model", "opus",
		"--append-system-prompt", sessions.BuiltInInstructions}; !slices.Equal(run.Args, want) {
		t.Errorf("claude's arguments: %q, want %q", run.Args, want)
	}
	if run.Env["HOME"] != s.WorkerHome || run.Env["FAKE_ON_WORKER"] == "" {
		t.Errorf("claude didn't run on the worker: HOME %q", run.Env["HOME"])
	}
	for k := range testharness.Forbidden {
		if v, ok := run.Env[k]; ok {
			t.Errorf("claude saw %s=%s", k, v)
		}
	}
	if br, _ := git(t, wt, "branch", "--show-current"); br != branch {
		t.Errorf("the worktree is on %q, want %s", br, branch)
	}
	tip, _ := git(t, src, "rev-parse", "HEAD")
	if base, _ := git(t, wt, "rev-parse", "HEAD"); base != tip {
		t.Errorf("the worktree starts at %s, want the default branch's %s", base, tip)
	}
	if !slices.Contains(windowNames(t, s, true), bt.Name) {
		t.Errorf("no window %s on the worker: %q", bt.Name, windowNames(t, s, true))
	}
	if cmd := workerWindowCommand(t, s, bt.Name); !strings.Contains(cmd, filepath.Join(s.WorkerHome, ".code-factory", "bin")) || !strings.Contains(cmd, " launch ") {
		t.Errorf("the window's command isn't the copied launcher: %q", cmd)
	}
	if run.Env["COLORTERM"] == "" {
		t.Errorf("no color terminal type: COLORTERM %q", run.Env["COLORTERM"])
	}
	if files, _ := filepath.Glob(filepath.Join(s.WorkerHome, ".code-factory", "launch", "*")); len(files) != 0 {
		t.Errorf("launch files left on the worker: %q", files)
	}
}

// workerWindowCommand is the command the worker's window named name started with.
func workerWindowCommand(t *testing.T, s *testharness.Server, name string) string {
	t.Helper()
	out, err := s.WorkerTmux.Run(context.Background(), "list-windows", "-t", "=code-factory", "-F", "#{window_name} #{pane_start_command}")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(out, "\n") {
		if n, cmd, _ := strings.Cut(l, " "); n == name {
			return cmd
		}
	}
	return ""
}

// code-factory's binary and plugin are copied to a worker once per version, and reused by jobs and blank terminals
// alike: a terminal after a job copies nothing, and its shell is the worker's login shell, through the launcher.
func TestABlankTerminalOnAWorkerReusesAJobsCopies(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	startOnWorker(t, s)
	before, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	after, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	if n := strings.Count(string(after[len(before):]), "tar -x"); n != 0 {
		t.Errorf("the plugin was copied again: %d times", n)
	}
	if n := strings.Count(string(after[len(before):]), "chmod 755"); n != 0 {
		t.Errorf("the binary was copied again: %d times", n)
	}
	if bins, _ := filepath.Glob(filepath.Join(s.WorkerHome, ".code-factory", "bin", "*", "code-factory")); len(bins) != 1 {
		t.Errorf("code-factory's binary on the worker: %q", bins)
	}
	if cmd := workerWindowCommand(t, s, bt.Name); !strings.Contains(cmd, " launch ") {
		t.Errorf("the shell's window command isn't the launcher's: %q", cmd)
	}
}

// A Claude on a worker whose readiness check fails for the repo's account is refused with a job's refusal, and a
// Shell on a worker that can't be reached is refused as unreachable: nothing opens, and nothing is left there.
func TestBlankTerminalsOnAWorkerThatIsntReadyAreRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{WorkerAuth: signedOut})
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "isn't ready") {
		t.Errorf("claude on a signed-out worker: %d %s", code, b)
	}
	if _, err := os.Stat(filepath.Join(workerClone(s), ".claude", "worktrees")); !os.IsNotExist(err) {
		t.Errorf("a worktree was made: %v", err)
	}
	s.WorkerDown(true)
	code, b = s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "unreachable") {
		t.Errorf("shell on an unreachable worker: %d %s", code, b)
	}
	code, b = s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"nope"}`)
	if code != http.StatusConflict {
		t.Errorf("shell on an unknown worker: %d %s", code, b)
	}
	s.WorkerDown(false)
	if len(workerTerminalsNow(t, s)) != 0 || len(s.ClaudeRuns()) != 0 {
		t.Error("something opened")
	}
	if slices.ContainsFunc(windowNames(t, s, true), func(n string) bool { return n != "home" }) {
		t.Errorf("windows on the worker: %q", windowNames(t, s, true))
	}
}

// A worker at its session cap, which Start by hand can't pick for a job, still opens a terminal: terminals hold no
// slot.
func TestAWorkerAtItsCapStillOpensATerminal(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Workers: []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 1}}})
	startOnWorker(t, s)
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	if bt.Worker != "cf-test" {
		t.Errorf("terminal: %+v", bt)
	}
}

// Start triage on a worker starts claude there with /triage <n>; Start triage for the issue from the Mac then
// answers the one open on the worker rather than open a second.
func TestATriageTerminalOnAWorkerIsTheIssuesOnlyOne(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	installSkills(t, filepath.Join(s.Home, ".claude"), "triage")
	a := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9,"worker":"cf-test"}`)
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	args := s.ClaudeRuns()[0].Args
	if want := []string{"-n", "widgets-triage-9", "--remote-control", "widgets-triage-9"}; !slices.Equal(args[:4], want) {
		t.Errorf("claude's arguments: %q, want them to start %q", args, want)
	}
	if !slices.Equal(args[len(args)-4:], []string{"--append-system-prompt", sessions.BuiltInInstructions, "--", "/triage 9"}) {
		t.Errorf("claude's arguments: %q", args)
	}
	if ws := windowNames(t, s, true); !slices.Contains(ws, "widgets-triage-9") {
		t.Errorf("windows on the worker: %q", ws)
	}
	b := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9}`)
	if b.ID != a.ID || b.Worker != "cf-test" {
		t.Errorf("a second triage terminal: %+v, want %+v", b, a)
	}
	if n := len(workerTerminalsNow(t, s)); n != 1 {
		t.Errorf("%d terminals, want 1", n)
	}
}

// The console's terminal view on a worker's blank terminal attaches to its window there, over ssh.
func TestTheTerminalViewOfABlankTerminalOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?cols=100&rows=30&terminal=" + bt.ID
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
		Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageBinary, []byte("hello-worker-blank\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "got: hello-worker-blank") {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading: %v (got %q)", err, seen.String())
		}
		seen.Write(data)
	}
}

// After a restart, a worker's terminal whose worker can't be reached stays on the list, shown unreachable; once the
// worker is back it stays while its window is there, and comes off once the window is gone.
func TestWorkerTerminalsAcrossARestartWithTheWorkerUnreachable(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	s.WorkerDown(true)
	s.Restart()
	ts := workerTerminalsNow(t, s)
	if len(ts) != 1 || ts[0].ID != bt.ID {
		t.Fatalf("after a restart with the worker down: %+v", ts)
	}
	s.WaitFor("the terminal to show its worker unreachable", func() bool {
		ts := workerTerminalsNow(t, s)
		return len(ts) == 1 && ts[0].Unreachable != ""
	})
	s.WorkerDown(false)
	s.WaitFor("the terminal to show its worker back", func() bool {
		ts := workerTerminalsNow(t, s)
		return len(ts) == 1 && ts[0].Unreachable == ""
	})
	s.Restart()
	if ts := workerTerminalsNow(t, s); len(ts) != 1 {
		t.Fatalf("after a restart with the worker back: %+v", ts)
	}
	s.Kill()
	if _, err := s.WorkerTmux.Run(context.Background(), "kill-window", "-t", "=code-factory:"+bt.Name); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if ts := workerTerminalsNow(t, s); len(ts) != 0 {
		t.Errorf("after a restart with its window gone: %+v", ts)
	}
}

// Closing a terminal on a worker that can't be reached takes it off the list at once; its window there is killed,
// and its worktree seen to, once the worker is back.
func TestCloseABlankTerminalOnAnUnreachableWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	wt := filepath.Join(workerClone(s), ".claude", "worktrees", "term-"+bt.ID[:4])
	s.WorkerDown(true)
	if code, body := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, body)
	}
	if ts := workerTerminalsNow(t, s); len(ts) != 0 {
		t.Errorf("still listed: %+v", ts)
	}
	if !slices.Contains(windowNames(t, s, true), bt.Name) {
		t.Fatal("its window went while the worker couldn't be reached")
	}
	if code, _ := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusNotFound {
		t.Errorf("closing it again: %d", code)
	}
	s.WorkerDown(false)
	s.WaitFor("its window to be killed once the worker is back", func() bool { return !slices.Contains(windowNames(t, s, true), bt.Name) })
	s.WaitFor("its worktree to go", func() bool {
		_, err := os.Stat(wt)
		return os.IsNotExist(err)
	})
}

// A repo with Never use workers on opens no terminal on a worker, Shell or Claude, though the console offers
// none there: the server refuses it too, naming the setting.
func TestBlankTerminalsOnAWorkerForARepoOffWorkersAreRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	for _, kind := range []string{"shell", "claude"} {
		code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"`+kind+`","worker":"cf-test"}`)
		if code != http.StatusConflict || !strings.Contains(string(b), "may not run on workers") {
			t.Errorf("%s: %d %s", kind, code, b)
		}
	}
	if _, err := os.Stat(workerClone(s)); !os.IsNotExist(err) {
		t.Errorf("cloned anyway: %v", err)
	}
	openOn(t, s, `{"repo":"acme/widgets","kind":"shell"}`)
}

// A first-use clone that fails on the worker is refused naming the clone on the worker, with what gh said.
func TestAFailedCloneOnAWorkerSaysSo(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Repos: []testharness.Repo{
		{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
		{Name: "acme/gadgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
	}})
	for _, kind := range []string{"shell", "claude"} {
		code, b := s.Post("/api/terminal", `{"repo":"acme/gadgets","kind":"`+kind+`","worker":"cf-test"}`)
		if code != http.StatusConflict || !strings.Contains(string(b), "the clone on cf-test failed") || !strings.Contains(string(b), "Could not resolve") {
			t.Errorf("%s: %d %s", kind, code, b)
		}
	}
}
