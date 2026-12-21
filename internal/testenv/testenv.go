// Package testenv holds what tests need of the machine they run on.
package testenv

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// RequireTmuxEnv, when set, makes RequireTmux fail a test rather than skip it. CI sets it
// (.github/workflows/test.yml), so a runner without tmux can't pass by skipping the end-to-end tests.
const RequireTmuxEnv = "CODE_FACTORY_REQUIRE_TMUX"

// RequireTmux skips the test when tmux isn't on PATH, or fails it when RequireTmuxEnv is set.
func RequireTmux(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err == nil {
		return
	}
	if os.Getenv(RequireTmuxEnv) != "" {
		t.Fatal("no tmux, and " + RequireTmuxEnv + " is set")
		return
	}
	t.Skip("no tmux")
}

// RequireWorkerEnv, when set, makes RequireWorker fail a test rather than skip it. CI sets it
// (.github/workflows/test.yml), so a runner without Docker can't pass by skipping the worker tests (internal/testworker).
const RequireWorkerEnv = "CODE_FACTORY_REQUIRE_WORKER"

// RequireWorker skips the test when it can't start a worker container (internal/testworker): Docker isn't on PATH or
// its daemon doesn't answer, or ssh or ssh-keygen isn't on PATH. With RequireWorkerEnv set it fails instead.
func RequireWorker(t testing.TB) {
	t.Helper()
	missing := ""
	for _, bin := range []string{"docker", "ssh", "ssh-keygen"} {
		if _, err := exec.LookPath(bin); err != nil {
			missing = "no " + bin
			break
		}
	}
	if missing == "" {
		if out, err := exec.Command("docker", "version", "--format", "{{.Server.Version}}").CombinedOutput(); err != nil {
			missing = "docker doesn't answer: " + strings.TrimSpace(string(out))
		}
	}
	if missing == "" {
		return
	}
	if os.Getenv(RequireWorkerEnv) != "" {
		t.Fatal(missing + ", and " + RequireWorkerEnv + " is set")
		return
	}
	t.Skip(missing)
}
