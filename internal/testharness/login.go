package testharness

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// LoginURL is the sign-in link the fake `claude auth login` prints (fakeclaude's LoginURL).
const LoginURL = "https://claude.ai/oauth/authorize?code=true&client_id=fake&state=fake-state"

// SetLoginMode says what the fake `claude auth login` does from now on: "fail" exits with an error at once, "nolink"
// prints no sign-in link, "" prints it and waits for a code (or FinishLoginInBrowser).
func (s *Server) SetLoginMode(mode string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.claudeDir, "login-mode"), []byte(mode), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// FinishLoginInBrowser finishes every fake `claude auth login` waiting now, as a sign-in finished in a browser on
// this machine does (claude's localhost callback): no code.
func (s *Server) FinishLoginInBrowser() {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.claudeDir, "callback"), nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// LoginRuns is every `claude auth login` the server ran, so far.
func (s *Server) LoginRuns() []ClaudeCall { return s.claudeCalls("login.jsonl") }

// LoginCodes is every code the fake `claude auth login` read on its stdin, so far.
func (s *Server) LoginCodes() []string {
	b, _ := os.ReadFile(filepath.Join(s.claudeDir, "login-codes.txt"))
	return strings.Fields(string(b))
}

// LiveLogins is how many `claude auth login` processes the server started are still running.
func (s *Server) LiveLogins() int {
	return s.live("login-pids.txt")
}

// LiveFirstRuns is how many claudes on their first-run setup are still running.
func (s *Server) LiveFirstRuns() int { return s.live("first-run-pids.txt") }

// StubbornFirstRuns has the claudes started from now on ignore a hang-up and a polite kill during their first-run setup.
func (s *Server) StubbornFirstRuns() {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.claudeDir, "first-run-stubborn"), nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// live is how many of the processes in the fake claude's file of pids are still running.
func (s *Server) live(file string) int {
	b, _ := os.ReadFile(filepath.Join(s.claudeDir, file))
	n := 0
	for _, f := range strings.Fields(string(b)) {
		pid, err := strconv.Atoi(f)
		if err == nil && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			n++
		}
	}
	return n
}

// Stop ends the code-factory process as a shutdown does (SIGTERM), and waits for it to exit.
func (s *Server) Stop() {
	s.t.Helper()
	if s.cmd == nil {
		return
	}
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	_ = s.cmd.Wait()
	s.cancel()
	s.cancel, s.cmd = nil, nil
}
