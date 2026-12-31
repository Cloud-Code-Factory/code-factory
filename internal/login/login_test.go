package login_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// The sign-in link claude prints, inside an OSC 8 hyperlink, as `claude auth login` does with no terminal attached.
const link = "https://claude.ai/oauth/authorize?code=true&client_id=abc&state=xyz"

// fakeClaude writes a stand-in for claude into a new folder and returns it. Each run appends a line to runs (its
// CLAUDE_CONFIG_DIR) and writes its pid to pid. body is the shell after that.
func fakeClaude(t *testing.T, body string) (bin, runs, pid string) {
	t.Helper()
	dir := t.TempDir()
	runs, pid = filepath.Join(dir, "runs"), filepath.Join(dir, "pid")
	script := "#!/bin/sh\necho \"${CLAUDE_CONFIG_DIR-unset} $*\" >> '" + runs + "'\necho $$ > '" + pid + "'\n" + body
	bin = filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, runs, pid
}

// prompt is what claude auth login prints before it waits for a code.
const prompt = `printf 'Opening browser to sign in\342\200\246\nIf the browser didn'"'"'t open, visit: \033]8;;` + link + `\007` + link + `\033]8;;\007\nPaste code here if prompted > '
`

// waitsForCode signs in when the code typed is good#code, and fails otherwise.
const waitsForCode = prompt + `read code
if [ "$code" = "good#code" ]; then echo 'Login successful.'; exit 0; fi
echo "Invalid code: $code" >&2
exit 1
`

func manager(bin string) *login.Manager {
	return &login.Manager{Claude: func() string { return bin }, Env: []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=/not/this", "ANTHROPIC_API_KEY=sk"},
		Dir: os.TempDir(), Timeout: time.Minute, LinkTimeout: 10 * time.Second}
}

// waitPhase polls the login for folder until it reaches phase, failing the test after about five seconds.
func waitPhase(t *testing.T, m *login.Manager, folder string, phase login.Phase) login.State {
	t.Helper()
	var st login.State
	for range 250 {
		st, _ = m.State(folder)
		if st.Phase == phase {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("login for %q never reached %s: %+v", folder, phase, st)
	return st
}

func gone(pidFile string) bool {
	b, err := os.ReadFile(pidFile)
	if err != nil {
		return false
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func TestTheLinkComesFromTheOSC8OutputAndAGoodCodeSignsIn(t *testing.T) {
	bin, runs, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := filepath.Join(t.TempDir(), ".claude-work")
	var signedIn []string
	var mu sync.Mutex
	m.OnSignedIn = func(dir string) { mu.Lock(); signedIn = append(signedIn, dir); mu.Unlock() }
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	st := waitPhase(t, m, folder, login.Waiting)
	if st.URL != link {
		t.Fatalf("the link is %q, want %q", st.URL, link)
	}
	if err := m.Code(folder, "good#code"); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Done)
	mu.Lock()
	defer mu.Unlock()
	if len(signedIn) != 1 || signedIn[0] != folder {
		t.Fatalf("OnSignedIn got %v, want [%s]", signedIn, folder)
	}
	b, _ := os.ReadFile(runs)
	if got := strings.TrimSpace(string(b)); got != folder+" auth login" {
		t.Fatalf("claude ran as %q, want %q (with the account's own CLAUDE_CONFIG_DIR)", got, folder+" auth login")
	}
}

func TestTheConfigFolderIsCreatedPrivate(t *testing.T) {
	bin, _, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := filepath.Join(t.TempDir(), "new", ".claude-new")
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(folder)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("the folder's mode is %v, want 0700", fi.Mode().Perm())
	}
}

func TestTheDefaultAccountSignsInWithCLAUDE_CONFIG_DIRUnset(t *testing.T) {
	bin, runs, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	if _, err := m.Start(""); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, "", login.Waiting)
	b, _ := os.ReadFile(runs)
	if got := strings.TrimSpace(string(b)); got != "unset auth login" {
		t.Fatalf("claude ran as %q, want CLAUDE_CONFIG_DIR unset", got)
	}
}

func TestASecondSignInForTheSameFolderRejoinsTheFirst(t *testing.T) {
	bin, runs, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Waiting)
	st, err := m.Start(folder)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != login.Waiting || st.URL != link {
		t.Fatalf("the second Sign in got %+v, want the first one's login", st)
	}
	b, _ := os.ReadFile(runs)
	if n := strings.Count(string(b), "\n"); n != 1 {
		t.Fatalf("claude auth login ran %d times, want 1", n)
	}
}

func TestABadCodeFailsWithClaudesLastOutput(t *testing.T) {
	bin, _, pid := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Waiting)
	if err := m.Code(folder, "nope#code"); err != nil {
		t.Fatal(err)
	}
	st := waitPhase(t, m, folder, login.Failed)
	if !strings.Contains(st.Error, "Invalid code: nope#code") {
		t.Fatalf("the error is %q, want claude's last output", st.Error)
	}
	if !gone(pid) {
		t.Fatal("claude auth login is still running")
	}
}

func TestACodeIsRefusedWhenNoLoginWaits(t *testing.T) {
	bin, _, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	if err := m.Code(t.TempDir(), "good#code"); err == nil {
		t.Fatal("a code with no login running was taken")
	}
}

// A code that can't be the whole one is refused with what to do, and claude is given none of it: it still waits, and the
// good code sent afterwards is the first it reads.
func TestACodeOfTheWrongShapeIsRefusedAndTheLoginKeepsWaiting(t *testing.T) {
	bin, _, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Waiting)
	for _, code := range []string{"", " ", "abc", "#", "#abc", "abc#", "a#b#c", "a##b", "a b#c", "a#b c", "a #b", "a#\tb", "a\n#b", "a\u00a0b#c"} {
		if err := m.Code(folder, code); !errors.Is(err, login.ErrPartialCode) {
			t.Errorf("the code %q: %v, want ErrPartialCode", code, err)
		}
	}
	for _, code := range []string{"a\x00b#c", "a#" + strings.Repeat("b", 2000)} {
		if err := m.Code(folder, code); err == nil {
			t.Errorf("the code %.10q was taken", code)
		}
	}
	if st, _ := m.State(folder); st.Phase != login.Waiting {
		t.Fatalf("after the refused codes the login is %+v, want still waiting", st)
	}
	if err := m.Code(folder, " good#code\n"); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Done)
}

func TestCancelKillsTheLogin(t *testing.T) {
	bin, _, pid := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Waiting)
	st := m.Cancel(folder)
	if st.Phase != login.Failed || !strings.Contains(st.Error, "canceled") {
		t.Fatalf("after Cancel the login is %+v, want failed, canceled", st)
	}
	if !gone(pid) {
		t.Fatal("claude auth login is still running after Cancel")
	}
}

func TestALoginPastItsTimeoutIsKilled(t *testing.T) {
	bin, _, pid := fakeClaude(t, waitsForCode)
	m := manager(bin)
	m.Timeout = 300 * time.Millisecond
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	st := waitPhase(t, m, folder, login.Failed)
	if !strings.Contains(st.Error, "timed out") {
		t.Fatalf("the error is %q, want a timeout", st.Error)
	}
	if !gone(pid) {
		t.Fatal("claude auth login is still running past its timeout")
	}
}

func TestNoLinkInTimeFailsWithTheOutput(t *testing.T) {
	bin, _, pid := fakeClaude(t, "echo 'Something went wrong starting the login'\nsleep 30\n")
	m := manager(bin)
	m.LinkTimeout = 300 * time.Millisecond
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	st := waitPhase(t, m, folder, login.Failed)
	if !strings.Contains(st.Error, "no sign-in link") || !strings.Contains(st.Error, "Something went wrong starting the login") {
		t.Fatalf("the error is %q, want no link, with claude's output", st.Error)
	}
	if !gone(pid) {
		t.Fatal("claude auth login is still running")
	}
}

func TestAnExitWithAnErrorFails(t *testing.T) {
	bin, _, _ := fakeClaude(t, "echo 'claude: not able to sign in here' >&2\nexit 3\n")
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	st := waitPhase(t, m, folder, login.Failed)
	if !strings.Contains(st.Error, "not able to sign in here") {
		t.Fatalf("the error is %q, want claude's output", st.Error)
	}
}

func TestCloseKillsEveryLogin(t *testing.T) {
	bin, _, pid := fakeClaude(t, waitsForCode)
	m := manager(bin)
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Waiting)
	m.Close()
	if !gone(pid) {
		t.Fatal("claude auth login is still running after Close")
	}
	if _, err := m.Start(folder); err == nil {
		t.Fatal("a login started after Close")
	}
}

func TestAPlainLinkIsFoundWithoutOSC8(t *testing.T) {
	bin, _, _ := fakeClaude(t, "printf 'visit: \\033[1m"+link+"\\033[0m\\n'\nread code\n")
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	if st := waitPhase(t, m, folder, login.Waiting); st.URL != link {
		t.Fatalf("the link is %q, want %q", st.URL, link)
	}
}

// Once claude exits signed in, the login takes no more code and no Cancel while OnSignedIn checks the account: it
// says checking, a code is refused, and Cancel leaves it signed in. It says done once the check is over.
func TestASignedInExitTakesEffectBeforeTheCheck(t *testing.T) {
	bin, _, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	folder := t.TempDir()
	checking, release := make(chan struct{}), make(chan struct{})
	m.OnSignedIn = func(string) { close(checking); <-release }
	if _, err := m.Start(folder); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, m, folder, login.Waiting)
	if err := m.Code(folder, "good#code"); err != nil {
		t.Fatal(err)
	}
	<-checking
	if st, _ := m.State(folder); st.Phase != login.Checking {
		t.Fatalf("while the account is checked the login is %+v, want checking", st)
	}
	if err := m.Code(folder, "again#code"); !errors.Is(err, login.ErrNotWaiting) {
		t.Errorf("a code after claude exited: %v, want ErrNotWaiting", err)
	}
	if st := m.Cancel(folder); st.Phase != login.Checking || st.Error != "" {
		t.Errorf("Cancel after claude exited signed in: %+v, want it still checking, not canceled", st)
	}
	close(release)
	waitPhase(t, m, folder, login.Done)
}

// remote is a Manager's Remote that runs bin here as a worker would, with the folder it was given as its
// CLAUDE_CONFIG_DIR ("" unset), and records each worker it was asked for in workers.
func remote(bin string, workers *[]string, mu *sync.Mutex) func(ctx context.Context, worker, configDir string) *exec.Cmd {
	return func(ctx context.Context, worker, configDir string) *exec.Cmd {
		mu.Lock()
		*workers = append(*workers, worker)
		mu.Unlock()
		cmd := exec.CommandContext(ctx, bin, "auth", "login")
		cmd.Env = sessions.CleanEnv([]string{"PATH=" + os.Getenv("PATH")}, configDir)
		return cmd
	}
}

// A login on a worker runs through Remote, is kept apart from a local login for the same folder and from the same
// folder on another worker, and runs OnWorkerSignedIn, not OnSignedIn, once signed in.
func TestALoginOnAWorkerIsKeptApartAndChecksTheWorker(t *testing.T) {
	bin, runs, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	var mu sync.Mutex
	var asked, local []string
	var checked []login.Target
	m.Remote = remote(bin, &asked, &mu)
	m.OnSignedIn = func(dir string) { mu.Lock(); local = append(local, dir); mu.Unlock() }
	m.OnWorkerSignedIn = func(w, dir string) {
		mu.Lock()
		checked = append(checked, login.Target{Worker: w, ConfigDir: dir})
		mu.Unlock()
	}
	folder := filepath.Join(t.TempDir(), ".claude-work")
	a, b := login.Target{Worker: "mini", ConfigDir: folder}, login.Target{Worker: "studio", ConfigDir: folder}
	for _, tg := range []login.Target{{ConfigDir: folder}, a, b} {
		if _, err := m.StartAt(tg); err != nil {
			t.Fatal(err)
		}
	}
	for _, tg := range []login.Target{{ConfigDir: folder}, a, b} {
		waitPhaseAt(t, m, tg, login.Waiting)
	}
	if st, _ := m.StartAt(a); st.Worker != "mini" || st.ConfigDir != folder {
		t.Fatalf("rejoining the login on mini got %+v", st)
	}
	if err := m.CodeAt(a, "good#code"); err != nil {
		t.Fatal(err)
	}
	waitPhaseAt(t, m, a, login.Done)
	if st, _ := m.StateAt(b); st.Phase != login.Waiting {
		t.Errorf("the login on studio is %+v after mini's signed in, want still waiting", st)
	}
	if st, _ := m.State(folder); st.Phase != login.Waiting {
		t.Errorf("the local login is %+v after mini's signed in, want still waiting", st)
	}
	mu.Lock()
	if !slices.Equal(asked, []string{"mini", "studio"}) || len(local) != 0 || !slices.Equal(checked, []login.Target{a}) {
		t.Errorf("Remote asked for %v, OnSignedIn got %v, OnWorkerSignedIn got %v", asked, local, checked)
	}
	mu.Unlock()
	if b, _ := os.ReadFile(runs); strings.Count(string(b), "\n") != 3 {
		t.Errorf("claude auth login ran:\n%s\nwant 3 times", b)
	}
	if st := m.CancelAt(b); st.Phase != login.Failed || !strings.Contains(st.Error, "canceled") {
		t.Errorf("Cancel on studio: %+v", st)
	}
}

// A sign-in on a Sprite stopped at its spend limit says so; a command that ran and ended with the same words is one that
// failed, and the mark that it ran isn't shown.
func TestASignInOnASpriteStoppedAtItsSpendLimit(t *testing.T) {
	const spent = "echo 'SSH exec failed: This Sprite reached its spend limit of $2.00, so it is stopped.' >&2\nexit 1\n"
	for name, c := range map[string]struct {
		script  string
		stopped bool
	}{
		"stopped":            {spent, true},
		"stopped, warned":    {"echo 'a warning' >&2\n" + spent, true},
		"a command that ran": {sshrefusal.RanScript + spent, false},
	} {
		ssh, _, _ := fakeClaude(t, c.script)
		m := manager(ssh)
		var mu sync.Mutex
		var asked []string
		m.Remote = remote(ssh, &asked, &mu)
		m.Stopped = func(worker string, _ sshrefusal.Error) string { return worker + " is stopped" }
		tg := login.Target{Worker: "mini"}
		if _, err := m.StartAt(tg); err != nil {
			t.Fatal(err)
		}
		st := waitPhaseAt(t, m, tg, login.Failed)
		if (st.Error == "mini is stopped") != c.stopped || strings.Contains(st.Error, "code-factory:") {
			t.Errorf("%s: %q", name, st.Error)
		}
		m.Close()
	}
}

// A worker ssh can't reach fails at once with what ssh said.
func TestAnUnreachableWorkerFailsWithWhatSSHSaid(t *testing.T) {
	ssh, _, _ := fakeClaude(t, "echo 'ssh: connect to host mini port 22: Connection refused' >&2\nexit 255\n")
	m := manager(ssh)
	defer m.Close()
	var mu sync.Mutex
	var asked []string
	m.Remote = remote(ssh, &asked, &mu)
	tg := login.Target{Worker: "mini"}
	if _, err := m.StartAt(tg); err != nil {
		t.Fatal(err)
	}
	st := waitPhaseAt(t, m, tg, login.Failed)
	if !strings.Contains(st.Error, "ssh mini didn't get through") || !strings.Contains(st.Error, "Connection refused") {
		t.Fatalf("the error is %q, want ssh's", st.Error)
	}
}

func TestNoRemoteNoWorkerLogin(t *testing.T) {
	m := manager("/bin/false")
	defer m.Close()
	if _, err := m.StartAt(login.Target{Worker: "mini"}); !errors.Is(err, login.ErrNoWorkers) {
		t.Fatalf("a worker login with no Remote: %v, want ErrNoWorkers", err)
	}
}

func waitPhaseAt(t *testing.T, m *login.Manager, tg login.Target, phase login.Phase) login.State {
	t.Helper()
	var st login.State
	for range 250 {
		st, _ = m.StateAt(tg)
		if st.Phase == phase {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("login for %+v never reached %s: %+v", tg, phase, st)
	return st
}

// A login has its worker until the worker was checked again, or it failed; one that rejoins it asks for nothing, and one
// that couldn't start gives it back.
func TestALoginHasItsWorkerUntilItIsOver(t *testing.T) {
	bin, _, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	var mu sync.Mutex
	var workers []string
	m.Remote = remote(bin, &workers, &mu)
	var asked, given atomic.Int32
	m.Use = func(worker string) (func(), error) {
		if worker != "mini" {
			t.Errorf("asked for %q", worker)
		}
		asked.Add(1)
		given.Add(1)
		return func() { given.Add(-1) }, nil
	}
	m.OnWorkerSignedIn = func(string, string) {
		if given.Load() != 1 {
			t.Error("the worker was given back before it was checked")
		}
	}
	tg := login.Target{Worker: "mini"}
	for range 2 {
		if _, err := m.StartAt(tg); err != nil {
			t.Fatal(err)
		}
	}
	waitPhaseAt(t, m, tg, login.Waiting)
	if asked.Load() != 1 || given.Load() != 1 {
		t.Errorf("asked %d times, given %d, want once", asked.Load(), given.Load())
	}
	if err := m.CodeAt(tg, "good#code"); err != nil {
		t.Fatal(err)
	}
	waitPhaseAt(t, m, tg, login.Done)
	if given.Load() != 0 {
		t.Error("it still has the worker once signed in")
	}
	if _, err := m.StartAt(tg); err != nil {
		t.Fatal(err)
	}
	if m.CancelAt(tg); given.Load() != 0 {
		t.Error("it still has the worker once canceled")
	}
	m.Remote = func(ctx context.Context, _, _ string) *exec.Cmd { return exec.CommandContext(ctx, "/no/such/ssh") }
	if _, err := m.StartAt(tg); err == nil || asked.Load() != 3 || given.Load() != 0 {
		t.Errorf("one that couldn't start: %v, asked %d times, given %d", err, asked.Load(), given.Load())
	}
}

// A worker added again under the alias doesn't take up the old one's sign-in, and ending that leaves its own.
func TestAWorkerAddedAgainKeepsItsOwnLogin(t *testing.T) {
	bin, _, _ := fakeClaude(t, waitsForCode)
	m := manager(bin)
	defer m.Close()
	var mu sync.Mutex
	var workers []string
	m.Remote = remote(bin, &workers, &mu)
	added := "first"
	m.Worker = func(alias string) (uses.Worker, error) { return uses.Worker{Alias: alias, Added: added}, nil }
	tg := login.Target{Worker: "mini"}
	if _, err := m.StartAt(tg); err != nil {
		t.Fatal(err)
	}
	waitPhaseAt(t, m, tg, login.Waiting)
	added = "second"
	if st, ok := m.StateAt(tg); ok {
		t.Errorf("the new worker has the old one's sign-in: %+v", st)
	}
	if err := m.CodeAt(tg, "good#code"); !errors.Is(err, login.ErrNotWaiting) {
		t.Errorf("a code for the new worker went to the old one: %v", err)
	}
	if _, err := m.StartAt(tg); err != nil {
		t.Fatal(err)
	}
	waitPhaseAt(t, m, tg, login.Waiting)
	m.CancelOn("mini")
	if st, _ := m.StateAt(tg); st.Phase != login.Waiting {
		t.Errorf("the new worker's sign-in was ended: %+v", st)
	}
	added = "first"
	if st, ok := m.StateAt(tg); ok {
		t.Errorf("the old one's is kept: %+v", st)
	}
}
