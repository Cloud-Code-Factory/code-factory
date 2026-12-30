package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A named account runs with CLAUDE_CONFIG_DIR set, so Claude Code skips ~/.claude/CLAUDE.md and ~/.claude/rules. Its
// jobs get the built-in instructions every Claude session gets, and none of those files' text: a user who wants it
// imports it from the account's own CLAUDE.md.

// writeFiles writes each file (by path under dir).
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		f := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A job on a named account, on the Mac and on a worker, gets the built-in instructions and nothing else, though
// both machines have a ~/.claude/CLAUDE.md and rules.
func TestANamedAccountsJobsGetOnlyTheBuiltInInstructions(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	writeFiles(t, home, map[string]string{".claude/CLAUDE.md": "MAC MAIN", ".claude/rules/a.md": "MAC RULE"})
	s := testharness.Start(t, testharness.Options{
		Home: home, FakeWorker: true, Me: "worker",
		Workers:  []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 2}},
		Clones:   map[string]string{"acme/widgets": testharness.GitRepo(t)},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: filepath.Join(home, ".claude-work")}},
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work",
			AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, SessionsAtOnce: 2}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3, 5)},
	})
	// The work account's first-run setup is finished on the worker too, so the worker is ready for its jobs.
	writeFiles(t, s.WorkerHome, map[string]string{".claude/CLAUDE.md": "WORKER MAIN", ".claude/rules/w.md": "WORKER RULE",
		".claude-work/.claude.json": testharness.Onboarded})
	for _, body := range []string{`{"repo":"acme/widgets","number":3}`, `{"repo":"acme/widgets","number":5,"worker":"cf-test"}`} {
		before := len(s.ClaudeRuns())
		if code, j, msg := start(t, s, body); code != http.StatusOK || j.Account != "work" {
			t.Fatalf("start %s: %d %q %+v", body, code, msg, j)
		}
		s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) > before })
		args := s.ClaudeRuns()[before].Args
		n := len(slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a != "--append-system-prompt" }))
		if got := flagValue(args, "--append-system-prompt"); n != 1 || got != sessions.BuiltInInstructions {
			t.Errorf("start %s: %d --append-system-prompt in %q, want one with the built-in instructions only", body, n, args)
		}
	}
}
