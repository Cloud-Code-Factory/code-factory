// Package testenv holds what tests need of the machine they run on.
package testenv

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
)

// RequireTmuxEnv, when set, makes RequireTmux fail a test rather than skip it. CI sets it
// (.github/workflows/test.yml), so a runner without tmux can't pass by skipping the end-to-end tests.
const RequireTmuxEnv = "CODE_FACTORY_REQUIRE_TMUX"

// RequireTmux skips the test when tmux isn't on PATH, or fails it when RequireTmuxEnv is set. Every test that starts a
// tmux server or a console calls it before it does: it also starts the test binary's watcher (testwatch.Start), which
// ends them when the binary is gone.
func RequireTmux(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err == nil {
		if err := testwatch.Start(); err != nil {
			t.Fatal("starting the test binary's watcher: " + err.Error())
		}
		return
	}
	if os.Getenv(RequireTmuxEnv) != "" {
		t.Fatal("no tmux, and " + RequireTmuxEnv + " is set")
		return
	}
	t.Skip("no tmux")
}

// RequireTmuxRefusesKeysEnv, when set, makes SkipTmuxTakesKeys fail a test rather than skip it. CI sets it in the one job
// that runs a pinned newer tmux (.github/workflows/test.yml), so what only that tmux shows can't go untested unnoticed.
const RequireTmuxRefusesKeysEnv = "CODE_FACTORY_REQUIRE_TMUX_REFUSES_KEYS"

// SkipTmuxTakesKeys skips a test that needs tmux to refuse keys while a read-only client is attached, or fails it when
// RequireTmuxRefusesKeysEnv is set. The test calls it once it has seen its tmux take them, as versions before 3.7 do.
func SkipTmuxTakesKeys(t testing.TB) {
	t.Helper()
	const takes = "this tmux takes keys with a read-only client attached"
	if os.Getenv(RequireTmuxRefusesKeysEnv) != "" {
		t.Fatal(takes + ", and " + RequireTmuxRefusesKeysEnv + " is set")
		return
	}
	t.Skip(takes)
}

// RequireWorkerEnv, when set, makes RequireWorker fail a test rather than skip it. CI sets it
// (.github/workflows/test.yml), so a runner without Docker can't pass by skipping the worker tests (internal/testworker).
const RequireWorkerEnv = "CODE_FACTORY_REQUIRE_WORKER"

// RequireCloudSSH skips the test when ssh isn't on PATH or lacks the one key exchange cloud workers are reached with (OpenSSH
// has it from 9.9). With RequireWorkerEnv set it fails instead.
func RequireCloudSSH(t testing.TB) {
	t.Helper()
	const kex = "mlkem768x25519-sha256"
	out, err := exec.Command("ssh", "-Q", "kex").Output()
	if err == nil && slices.Contains(strings.Fields(string(out)), kex) {
		return
	}
	missing := "no ssh with " + kex
	if os.Getenv(RequireWorkerEnv) != "" {
		t.Fatal(missing + ", and " + RequireWorkerEnv + " is set")
		return
	}
	t.Skip(missing)
}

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
