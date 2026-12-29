package config_test

import (
	"errors"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// A repo's install commands are kept for the names on its list alone: taking a name off drops its command. They are
// refused for what Code Factory installs its own way.
func TestWorkerToolInstalls(t *testing.T) {
	path := write(t, map[string]any{"repos": []map[string]any{{"name": "acme/api", "workerTools": []string{"just", "cargo", "docker", "tmux"},
		"workerToolInstalls": map[string]string{"just": " curl x |\r\n  sh\n", "cargo": "  ", "gone": "get gone"}}}})
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := c.Repo("acme/api")
	if want := map[string]string{"just": "curl x |\n  sh"}; !maps.Equal(r.WorkerToolInstalls, want) {
		t.Errorf("loaded %q, want %q", r.WorkerToolInstalls, want)
	}
	for _, tool := range []string{"docker", "tmux", "git", "gh", "node", "npm", "npx", "claude"} {
		_, err := c.UpdateRepo("acme/api", func(r *config.Repo) error {
			r.WorkerTools = append(r.WorkerTools, tool)
			r.WorkerToolInstalls = map[string]string{tool: "get it"}
			return nil
		})
		var invalid config.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), tool+" can't have an install command: ") {
			t.Errorf("one for %s: %v", tool, err)
		}
	}
	r, err = c.UpdateRepo("acme/api", func(r *config.Repo) error { r.WorkerTools = []string{"cargo"}; return nil })
	if err != nil || len(r.WorkerToolInstalls) != 0 {
		t.Errorf("with just off the list: %q, %v", r.WorkerToolInstalls, err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "workerToolInstalls") {
		t.Errorf("a config with none has the field:\n%s", b)
	}
}
