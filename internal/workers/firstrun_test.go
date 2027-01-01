package workers_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// firstRunHome is a worker's home and PATH with a claude that says it started, ignores a hang-up and a polite kill, and
// stays; run runs a script there, start one in a terminal of its own, as ssh -t does.
type firstRunHome struct {
	t    *testing.T
	home string
	env  []string
}

func newFirstRunHome(t *testing.T) *firstRunHome {
	home, bin := t.TempDir(), t.TempDir()
	if err := writeScript(filepath.Join(bin, "claude"), []byte("#!/bin/sh\ntrap '' HUP TERM\necho $$ >\"$HOME/claude-pid\"\nwhile :; do sleep 1; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &firstRunHome{t, home, []string{"HOME=" + home, "PATH=" + bin + ":/usr/bin:/bin"}}
}

func (h *firstRunHome) start(script string) *os.File {
	h.t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = h.env
	f, err := pty.Start(cmd)
	if err != nil {
		h.t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { defer close(reaped); _ = cmd.Wait() }() // as sshd does, or it would still be there to the watchdog
	h.t.Cleanup(func() { _ = f.Close(); _ = cmd.Process.Kill(); <-reaped })
	h.within(5*time.Second, "claude to start", h.claudeRuns)
	return f
}

func (h *firstRunHome) run(script string) string {
	h.t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = h.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		h.t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

func (h *firstRunHome) claudeRuns() bool {
	pid, err := os.ReadFile(filepath.Join(h.home, "claude-pid"))
	return err == nil && exec.Command("kill", "-0", strings.TrimSpace(string(pid))).Run() == nil
}

func (h *firstRunHome) folders() []string {
	m, _ := filepath.Glob(filepath.Join(h.home, ".code-factory", "first-run", "*"))
	return m
}

func (h *firstRunHome) within(d time.Duration, what string, ok func() bool) {
	h.t.Helper()
	for deadline := time.Now().Add(d); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			h.t.Fatalf("still waiting for %s", what)
		}
	}
}

// Whatever ends the terminal, the watchdog on the worker leaves no claude and no folder, even when nothing on this
// machine is left to ask.
func TestTheFirstRunWatchdogLeavesNothing(t *testing.T) {
	t.Parallel()
	gone := func(h *firstRunHome) func() bool {
		return func() bool { return !h.claudeRuns() && len(h.folders()) == 0 }
	}
	t.Run("hung up", func(t *testing.T) {
		t.Parallel()
		h := newFirstRunHome(t)
		f := h.start(workers.FirstRunScript("a1", ""))
		_ = f.Close()
		h.within(15*time.Second, "nothing to be left", gone(h))
	})
	t.Run("asked to end", func(t *testing.T) {
		t.Parallel()
		h := newFirstRunHome(t)
		h.start(workers.FirstRunScript("a1", ""))
		h.run(workers.FirstRunEndScript("a1", "")) // returns once it is gone
		if len(h.folders()) != 0 {
			t.Errorf("left %v", h.folders())
		}
		h.within(2*time.Second, "claude to be gone", gone(h))
	})
	t.Run("not heard from", func(t *testing.T) {
		t.Parallel()
		h := newFirstRunHome(t)
		script := strings.Replace(workers.FirstRunScript("a1", ""), `"$n" -lt 60`, `"$n" -lt 4`, 1)
		h.start(script)
		for range 6 { // heard from, it stays
			h.run(workers.FirstRunCheckScript("a1", ""))
			time.Sleep(time.Second)
		}
		if !h.claudeRuns() {
			t.Fatal("it ended though it was heard from")
		}
		h.within(15*time.Second, "nothing to be left", gone(h))
	})
}

// A folder left by a worker that crashed goes at the next start; one whose terminal is still open stays.
func TestAFirstRunSweepsWhatACrashLeft(t *testing.T) {
	t.Parallel()
	h := newFirstRunHome(t)
	base := filepath.Join(h.home, ".code-factory", "first-run")
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	for id, pid := range map[string]int{"dead": dead.Process.Pid, "open": os.Getpid()} {
		if err := os.MkdirAll(filepath.Join(base, id, "work"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, id, "pid"), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.start(workers.FirstRunScript("a1", ""))
	for id, want := range map[string]bool{"dead": false, "open": true, "a1": true} {
		if _, err := os.Stat(filepath.Join(base, id)); (err == nil) != want {
			t.Errorf("%s there: %v, want %v", id, err == nil, want)
		}
	}
}

// The check and the end say whether the account's setup is finished, of the file Claude Code reads, and write nothing.
func TestAFirstRunCheckOnlyReadsTheAccount(t *testing.T) {
	t.Parallel()
	h := newFirstRunHome(t)
	dir := filepath.Join(h.home, "it's work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ".claude.json")
	for body, want := range map[string]bool{"": false, `{"hasCompletedOnboarding": false}`: false, "{\n  \"hasCompletedOnboarding\": true\n}": true} {
		if body != "" {
			if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, script := range []string{workers.FirstRunCheckScript("a1", dir), workers.FirstRunEndScript("a1", dir)} {
			if got := workers.FirstRunFinished([]byte(h.run(script))); got != want {
				t.Errorf("%q: finished %v, want %v", body, got, want)
			}
		}
		if b, _ := os.ReadFile(file); string(b) != body {
			t.Errorf("the file is now %q, want %q", b, body)
		}
		_ = os.Remove(file)
	}
	if m, _ := os.ReadDir(filepath.Join(h.home, ".code-factory")); len(m) != 0 {
		t.Errorf("left %v", m)
	}
}

// Without claude on the worker the script says so with its exit code, and leaves nothing.
func TestAFirstRunWithoutClaudeSaysSo(t *testing.T) {
	t.Parallel()
	cmd := exec.Command("/bin/sh", "-c", workers.FirstRunScript("a1", ""))
	home := t.TempDir()
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	_ = cmd.Run()
	if why := workers.FirstRunFailure(cmd.ProcessState.ExitCode()); why != "claude isn't installed there" {
		t.Errorf("exit %d: %q", cmd.ProcessState.ExitCode(), why)
	}
	if m, _ := os.ReadDir(home); len(m) != 0 {
		t.Errorf("left %v", m)
	}
}
