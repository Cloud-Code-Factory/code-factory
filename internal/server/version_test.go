package server_test

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// `code-factory -version` prints the version (dev, for a build -ldflags gave none) and the page's state carries the
// same one.
func TestVersion(t *testing.T) {
	testharness.Parallel(t)
	out, err := exec.Command(testharness.Binary(t), "-version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "dev" {
		t.Fatalf("-version printed %q, %v", out, err)
	}
	s := testharness.Start(t, testharness.Options{})
	var st struct {
		Version string `json:"version"`
	}
	s.GetJSON("/api/state", &st)
	if st.Version != "dev" {
		t.Fatalf("state's version %q, want dev", st.Version)
	}
}

// Without -plugin, the plugin built in is written to <dir>/plugin/<version> and the jobs' sessions get that folder;
// older versions' folders go, but not one a live job still runs with.
func TestJobsGetTheWrittenOutPlugin(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{EmbeddedPlugin: true})
	if _, err := os.Stat(filepath.Join(s.PluginDir, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatalf("the plugin isn't written out: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.PluginDir, "skills", "merge", "SKILL.md")); err != nil {
		t.Fatalf("the skills aren't written out: %v", err)
	}
	code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	if got := flagValue(s.ClaudeRuns()[0].Args, "--plugin-dir"); got != s.PluginDir {
		t.Fatalf("--plugin-dir %q, want %q", got, s.PluginDir)
	}

	// An old version nobody uses goes on the next start; the dev folder the live job runs with stays.
	old := filepath.Join(s.Dir, "plugin", "v0.0.1")
	if err := os.MkdirAll(filepath.Join(old, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if _, err := os.Stat(old); err == nil {
		t.Error("an old version's plugin folder is still there")
	}
	if _, err := os.Stat(filepath.Join(s.PluginDir, ".claude-plugin", "plugin.json")); err != nil {
		t.Errorf("the live job's plugin folder is gone: %v", err)
	}
}

// -plugin with a folder that isn't a plugin refuses to start, saying so.
func TestABadPluginFlagIsRefused(t *testing.T) {
	testharness.Parallel(t)
	bad := filepath.Join(t.TempDir(), "nothing")
	cfg := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfg, []byte(`{"repos":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(testharness.Binary(t), "-dir", t.TempDir(), "-config", cfg, "-listen", "127.0.0.1:0", "-plugin", bad)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "no Code Factory plugin at "+bad) {
		t.Fatalf("code-factory -plugin %s: %v\n%s", bad, err, out)
	}
}
