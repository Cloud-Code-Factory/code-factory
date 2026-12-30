package testharness

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// GitHubCode is the one-time code the fake `gh auth login` prints (fakegithub's authLogin).
const GitHubCode = "ABCD-1234"

// SetGitHubLoginMode says what the fake `gh auth login` does from now on: "nocode" never gets a code, "old" waits for
// Enter and opens a browser as a gh from before 2.5 does, "" prints the code and waits for GitHub.
func (s *Server) SetGitHubLoginMode(mode string) { s.writeGh("github-login-mode", mode) }

// ApproveGitHubCode enters the fake `gh auth login`'s code at GitHub as login: gh on the worker is signed in as it.
func (s *Server) ApproveGitHubCode(login string) { s.writeGh("github-device", "approve "+login) }

// DenyGitHubCode refuses the fake `gh auth login`'s code at GitHub.
func (s *Server) DenyGitHubCode() { s.writeGh("github-device", "deny") }

// writeGh writes a file the fake gh reads, whole.
func (s *Server) writeGh(name, body string) {
	s.t.Helper()
	p := filepath.Join(s.ghDir, name)
	if err := os.WriteFile(p+".new", []byte(body), 0o600); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Rename(p+".new", p); err != nil {
		s.t.Fatal(err)
	}
}

// GitHubLogins is how many times the fake `gh auth login` ran, and how many of those still run.
func (s *Server) GitHubLogins() (ran, live int) {
	b, _ := os.ReadFile(filepath.Join(s.ghDir, "github-login-pids.txt"))
	for _, f := range strings.Fields(string(b)) {
		ran++
		if pid, err := strconv.Atoi(f); err == nil && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			live++
		}
	}
	return ran, live
}

// WorkerBrowsers is what the fake `gh auth login` opened a browser on the worker with; empty when it opened none.
func (s *Server) WorkerBrowsers() string {
	b, _ := os.ReadFile(filepath.Join(s.ghDir, "github-browser.txt"))
	return string(b)
}
