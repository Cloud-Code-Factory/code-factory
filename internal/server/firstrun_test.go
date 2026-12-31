package server_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The first-run terminal: claude on a worker for an account that hasn't finished its first-run setup, in Settings.

// firstRunTerm is one open first-run terminal, as the page holds it.
type firstRunTerm struct {
	t    *testing.T
	c    *websocket.Conn
	seen strings.Builder
}

func openFirstRun(t *testing.T, s *testharness.Server, configDir string) *firstRunTerm {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://"+s.Host+"/api/term/first-run?worker=cf-test&cols=100&rows=30&configDir="+url.QueryEscape(configDir),
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"http://" + s.Host}}, Subprotocols: []string{term.Subprotocol, "token." + s.Token}})
	if err != nil {
		t.Fatalf("opening the first-run terminal: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	c.SetReadLimit(1 << 20)
	return &firstRunTerm{t: t, c: c}
}

// shows waits until text is drawn.
func (f *firstRunTerm) shows(text string) {
	f.t.Helper()
	if code := f.read(func() bool { return strings.Contains(f.seen.String(), text) }); code != 0 {
		f.t.Fatalf("closed with %d before it showed %q; it showed:\n%s", code, text, f.seen.String())
	}
}

// ends waits for the server to close it, and returns the code.
func (f *firstRunTerm) ends() websocket.StatusCode {
	f.t.Helper()
	return f.read(func() bool { return false })
}

func (f *firstRunTerm) read(until func() bool) websocket.StatusCode {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	for !until() {
		_, b, err := f.c.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				f.t.Fatalf("the terminal is still open; it showed:\n%s", f.seen.String())
			}
			return websocket.CloseStatus(err)
		}
		f.seen.Write(b)
	}
	return 0
}

func (f *firstRunTerm) types(line string) {
	f.t.Helper()
	if err := f.c.Write(context.Background(), websocket.MessageBinary, []byte(line+"\r")); err != nil {
		f.t.Fatalf("typing: %v", err)
	}
}

// workDir is the work account's config folder in twoAccounts, the same full path on the worker.
func workDir(t *testing.T, s *testharness.Server) string {
	t.Helper()
	workerChecked(t, s)
	for _, a := range workerReadiness(t, s).Workers[0].Readiness.Accounts {
		if a.Name == "work" {
			return a.Dir
		}
	}
	t.Fatal("no work account on the worker")
	return ""
}

// nothingLeft waits until no claude of a first-run terminal runs, and its folder on the worker is gone.
func nothingLeft(t *testing.T, s *testharness.Server) {
	t.Helper()
	s.WaitFor("nothing of the terminal to be left on the worker", func() bool {
		_, err := os.Stat(filepath.Join(s.WorkerHome, ".code-factory", "first-run"))
		return s.LiveFirstRuns() == 0 && os.IsNotExist(err)
	})
}

// The terminal runs claude with the account's folder and a job's environment, in an empty folder of its own. It is in no
// list of windows or terminals. Once claude has written that its setup is finished, and not before, it closes by itself,
// nothing is left there, and the worker, checked again, no longer lacks the setup.
func TestTheFirstRunTerminalFinishesAnAccountsSetupOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	dir := workDir(t, s)
	f := openFirstRun(t, s, dir)
	f.shows("Choose the text style")

	runs := s.ClaudeRuns()
	run := runs[len(runs)-1]
	if run.Env["CLAUDE_CONFIG_DIR"] != dir || run.Env["FAKE_ON_WORKER"] == "" || len(run.Args) != 0 {
		t.Errorf("claude ran as %q with CLAUDE_CONFIG_DIR %q, want bare, on the worker, with %q", run.Args, run.Env["CLAUDE_CONFIG_DIR"], dir)
	}
	if run.Env["TERM"] != "xterm-256color" || run.Env["COLORTERM"] == "" {
		t.Errorf("claude's terminal is TERM %q, COLORTERM %q", run.Env["TERM"], run.Env["COLORTERM"])
	}
	for name := range testharness.Forbidden {
		if v, set := run.Env[name]; set && name != "CLAUDE_CONFIG_DIR" {
			t.Errorf("claude got %s=%s, which no job's does", name, v)
		}
	}
	if !strings.HasPrefix(run.Dir, filepath.Join(s.WorkerHome, ".code-factory", "first-run")+"/") {
		t.Errorf("claude ran in %s", run.Dir)
	}
	if left, err := os.ReadDir(run.Dir); err != nil || len(left) != 0 {
		t.Errorf("its folder holds %v (%v), want nothing", left, err)
	}
	var st struct {
		Terminals, UnknownWindows []any
	}
	s.StateNow(&st)
	if len(st.Terminals)+len(st.UnknownWindows) != 0 {
		t.Errorf("the state lists it: %+v", st)
	}

	// Two looks pass with the setup unfinished: the terminal stays, and code-factory writes nothing.
	time.Sleep(7 * time.Second)
	if n := s.LiveFirstRuns(); n != 1 {
		t.Fatalf("%d claudes on their setup, want 1", n)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".claude.json")); strings.Contains(string(b), "hasCompletedOnboarding") {
		t.Fatalf("the setup was marked finished: %s", b)
	}
	f.types("1")
	if code := f.ends(); code != term.CloseEnded {
		t.Errorf("closed with %d, want %d", code, term.CloseEnded)
	}
	if !strings.Contains(f.seen.String(), "Setup finished. Checking cf-test again") {
		t.Errorf("it showed:\n%s", f.seen.String())
	}
	if r := workerAccountsNow(t, s); r.Status != "ready" || len(r.Problems) != 0 {
		t.Errorf("once it closed the worker is %+v, want ready with no problem", r)
	}
	nothingLeft(t, s)
}

// A worker that refuses the terminal's SSH session closes it as one that can't be reached, so the page tries again, and
// draws nothing, which the page would take for claude's screen. It opens once sessions are accepted.
func TestAFirstRunTerminalWhoseSessionIsRefusedIsTriedAgain(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	dir := workDir(t, s)
	s.WorkerRefuses(true)
	f := openFirstRun(t, s, dir)
	if code := f.ends(); code != term.CloseUnreachable || f.seen.Len() != 0 {
		t.Errorf("closed with %d, want %d; it showed %q", code, term.CloseUnreachable, f.seen.String())
	}
	s.WorkerRefuses(false)
	openFirstRun(t, s, dir).shows("Choose the text style")
}

// However the terminal goes, nothing of it is left on the worker, even of a claude that ignores the hang-up, and it can
// be opened again.
func TestAFirstRunTerminalClosedEarlyLeavesNothingOnTheWorker(t *testing.T) {
	testharness.Parallel(t)
	for name, end := range map[string]func(t *testing.T, s *testharness.Server, f *firstRunTerm){
		"closed": func(_ *testing.T, _ *testharness.Server, f *firstRunTerm) {
			_ = f.c.Close(websocket.StatusNormalClosure, "")
		},
		"the browser dropped": func(_ *testing.T, _ *testharness.Server, f *firstRunTerm) { _ = f.c.CloseNow() },
		"claude quit": func(t *testing.T, _ *testharness.Server, f *firstRunTerm) {
			f.types("!exit")
			if code := f.ends(); code != term.CloseEnded {
				t.Errorf("closed with %d, want %d", code, term.CloseEnded)
			}
		},
		"Code Factory quit": func(t *testing.T, s *testharness.Server, _ *firstRunTerm) {
			s.Stop()
			if n := s.LiveFirstRuns(); n != 0 {
				t.Errorf("%d claudes outlived Code Factory", n)
			}
			s.Restart()
		},
		"Code Factory crashed": func(_ *testing.T, s *testharness.Server, _ *firstRunTerm) { s.Restart() },
	} {
		t.Run(name, func(t *testing.T) {
			testharness.Parallel(t)
			s := twoAccounts(t, testharness.Options{})
			dir := workDir(t, s)
			if name != "claude quit" {
				s.StubbornFirstRuns()
			}
			f := openFirstRun(t, s, dir)
			f.shows("Choose the text style")
			end(t, s, f)
			nothingLeft(t, s)
			again := openFirstRun(t, s, dir)
			again.shows("Choose the text style")
			if n := s.LiveFirstRuns(); n != 1 {
				t.Errorf("%d claudes once it was opened again, want 1", n)
			}
		})
	}
}

// Opened again while it is still open (the page connecting again, or another window), the new one takes over: one claude
// at a time sets an account up.
func TestAFirstRunTerminalOpenedAgainTakesOver(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	dir := workDir(t, s)
	first := openFirstRun(t, s, dir)
	first.shows("Choose the text style")
	second := openFirstRun(t, s, dir)
	if code := first.ends(); code != term.CloseEnded {
		t.Errorf("the first closed with %d, want %d", code, term.CloseEnded)
	}
	second.shows("Choose the text style")
	if n := s.LiveFirstRuns(); n != 1 {
		t.Errorf("%d claudes, want 1", n)
	}
}

// It doesn't keep its worker from being removed, which ends it.
func TestAFirstRunTerminalDoesntKeepItsWorker(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	dir := workDir(t, s)
	f := openFirstRun(t, s, dir)
	f.shows("Choose the text style")
	if code, b := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, b)
	}
	if code := f.ends(); code != term.CloseEnded {
		t.Errorf("closed with %d, want %d", code, term.CloseEnded)
	}
	nothingLeft(t, s)
}

// A worker that can't be reached says so, so the page tries again; a worker or an account that isn't there is over.
func TestAFirstRunTerminalThatCantOpenSaysWhy(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	dir := workDir(t, s)
	if code := openFirstRun(t, s, "/somewhere/else").ends(); code != term.CloseEnded {
		t.Errorf("another folder: closed with %d, want %d", code, term.CloseEnded)
	}
	s.WorkerDown(true)
	if code := openFirstRun(t, s, dir).ends(); code != term.CloseUnreachable {
		t.Errorf("an unreachable worker: closed with %d, want %d", code, term.CloseUnreachable)
	}
	if n := s.LiveFirstRuns(); n != 0 {
		t.Errorf("%d claudes ran", n)
	}
}

// Only the Mac's console opens one: a remote device is refused at both levels, even with the live terminal allowed.
func TestARemoteDeviceOpensNoFirstRunTerminal(t *testing.T) {
	testharness.Parallel(t)
	const path = "/api/term/first-run?worker=mini&configDir=~/.claude"
	for _, where := range remoteLevels {
		rig := startSignIn(t, true)
		rig.h.FirstRuns = &firstrun.Manager{}
		if code, msg := rig.do(where, "GET", path, ""); code != http.StatusForbidden || !strings.Contains(msg, "only from the Mac") {
			t.Errorf("%s: %d %s, want 403", where, code, msg)
		}
	}
}

// A cloud worker's account is set up the same way.
func TestTheFirstRunTerminalFinishesTheSetupOnACloudWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := cloudWorkerServer(t)
	if err := os.WriteFile(filepath.Join(s.WorkerHome, ".claude.json"), []byte(testharness.NotOnboarded), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("check: %d %s", code, b)
	}
	if got := workerStatus(t, s, "cf-test"); got == "ready" {
		t.Fatal("the worker is ready with its setup unfinished")
	}
	f := openFirstRun(t, s, "~/.claude")
	f.shows("Choose the text style")
	f.types("1")
	if code := f.ends(); code != term.CloseEnded {
		t.Errorf("closed with %d, want %d", code, term.CloseEnded)
	}
	if got := workerStatus(t, s, "cf-test"); got != "ready" {
		t.Errorf("once it closed the worker is %q, want ready", got)
	}
	nothingLeft(t, s)
}
