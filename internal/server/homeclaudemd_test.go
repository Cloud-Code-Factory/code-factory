package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A named account runs with CLAUDE_CONFIG_DIR set, so Claude Code skips ~/.claude/CLAUDE.md and its rules. Each
// named account has a switch for the Mac and one for workers: with the switch for where a job runs on, its
// claude gets that machine's files through --append-system-prompt, after the built-in instructions every Claude
// session gets. The account's own folder is never written to.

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

// homeClaudeMdServer is a server whose acme/widgets runs on the work account (with the two switches as given), with
// the worker cf-test, and the Mac's and the worker's ~/.claude/CLAUDE.md and rules written. It returns the
// server and work's config folder.
func homeClaudeMdServer(t *testing.T, here, onWorkers bool) (*testharness.Server, string) {
	t.Helper()
	home := t.TempDir()
	writeFiles(t, home, map[string]string{
		".claude/CLAUDE.md":     "MAC MAIN",
		".claude/rules/b.md":    "MAC RULE B",
		".claude/rules/a.md":    "MAC RULE A",
		".claude-work/keep.txt": "the account's own",
	})
	work := filepath.Join(home, ".claude-work")
	s := testharness.Start(t, testharness.Options{
		Home: home, FakeWorker: true, Me: "worker",
		Workers:  []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 2}},
		Clones:   map[string]string{"acme/widgets": testharness.GitRepo(t)},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: work, LoadHomeClaudeMd: here, LoadHomeClaudeMdOnWorkers: onWorkers}},
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work",
			WhereJobsRun: config.WorkersFirst, SessionsAtOnce: 2}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3, 5)},
	})
	// The work account's first-run setup is finished on the worker too, so the worker is ready for its jobs.
	writeFiles(t, s.WorkerHome, map[string]string{".claude/CLAUDE.md": "WORKER MAIN", ".claude/rules/w.md": "WORKER RULE",
		".claude-work/.claude.json": testharness.Onboarded})
	return s, work
}

// appendedBy starts job number here (worker "") or on the worker, and returns what its claude's one
// --append-system-prompt has after the built-in instructions ("" for nothing).
func appendedBy(t *testing.T, s *testharness.Server, number int, worker string) string {
	t.Helper()
	before := len(s.ClaudeRuns())
	body := `{"repo":"acme/widgets","number":` + map[int]string{3: "3", 5: "5"}[number]
	if worker != "" {
		body += `,"worker":"` + worker + `"`
	}
	if code, j, msg := start(t, s, body+"}"); code != http.StatusOK || j.Account != "work" {
		t.Fatalf("start %s: %d %q %+v", body, code, msg, j)
	}
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) > before })
	args := s.ClaudeRuns()[before].Args
	home, ok := strings.CutPrefix(flagValue(args, "--append-system-prompt"), sessions.BuiltInInstructions)
	if n := len(slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a != "--append-system-prompt" })); !ok || n != 1 {
		t.Errorf("job %d (worker %q): %d --append-system-prompt in %q, want one that starts with the built-in instructions", number, worker, n, args)
	}
	return home
}

// accountFolderUntouched fails when anything but the fake claude's own transcripts was written to the account's
// folder, or a CLAUDE.md changed.
func accountFolderUntouched(t *testing.T, s *testharness.Server, work string) {
	t.Helper()
	for _, f := range []string{filepath.Join(work, "CLAUDE.md"), filepath.Join(s.WorkerHome, ".claude-work", "CLAUDE.md")} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s was written", f)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(work), ".claude", "CLAUDE.md")); string(b) != "MAC MAIN" {
		t.Errorf("~/.claude/CLAUDE.md is now %q", b)
	}
}

// The Mac's switch on, the workers' off: a job here gets the Mac's CLAUDE.md, then its rules in name order;
// a job on the worker gets only the built-in instructions.
func TestThisMachinesSwitchGivesJobsHereTheHomeClaudeMd(t *testing.T) {
	testharness.Parallel(t)
	s, work := homeClaudeMdServer(t, true, false)
	text := appendedBy(t, s, 3, "")
	main, a, b := strings.Index(text, "MAC MAIN"), strings.Index(text, "MAC RULE A"), strings.Index(text, "MAC RULE B")
	if main < 0 || a < main || b < a {
		t.Errorf("the job here appended %q, want CLAUDE.md, rules/a.md, rules/b.md in order", text)
	}
	if text := appendedBy(t, s, 5, "cf-test"); text != "" {
		t.Errorf("the job on the worker appended %q, want no home files", text)
	}
	accountFolderUntouched(t, s, work)
}

// The workers' switch on, the Mac's off: a job on the worker gets the worker's own files, not the Mac's; a
// job here gets only the built-in instructions.
func TestTheWorkersSwitchGivesJobsThereTheWorkersHomeClaudeMd(t *testing.T) {
	testharness.Parallel(t)
	s, work := homeClaudeMdServer(t, false, true)
	text := appendedBy(t, s, 3, "cf-test")
	if !strings.Contains(text, "WORKER MAIN") || !strings.Contains(text, "WORKER RULE") || strings.Contains(text, "MAC") {
		t.Errorf("the job on the worker appended %q, want the worker's files only", text)
	}
	if text := appendedBy(t, s, 5, ""); text != "" {
		t.Errorf("the job here appended %q, want no home files", text)
	}
	accountFolderUntouched(t, s, work)
}

// Both switches off (the default): each job gets only the built-in instructions.
func TestWithTheSwitchesOffNoJobGetsTheHomeClaudeMd(t *testing.T) {
	testharness.Parallel(t)
	s, _ := homeClaudeMdServer(t, false, false)
	for n, worker := range map[int]string{3: "", 5: "cf-test"} {
		if text := appendedBy(t, s, n, worker); text != "" {
			t.Errorf("job %d (worker %q) appended %q", n, worker, text)
		}
	}
}

// The switches save through the account edit, show in the state for named accounts, and are refused for the default
// account.
func TestSetAnAccountsHomeClaudeMdSwitches(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	if strings.Contains(string(configFile(t, s)), "loadHomeClaudeMd") {
		t.Fatalf("the config starts with a switch: %s", configFile(t, s))
	}
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "work", "loadHomeClaudeMd": true}); code != http.StatusOK {
		t.Fatalf("the Mac's switch: %d %s", code, out)
	}
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "work", "loadHomeClaudeMdOnWorkers": true}); code != http.StatusOK {
		t.Fatalf("the workers' switch: %d %s", code, out)
	}
	if a := savedAccounts(t, s); len(a) != 1 || !a[0].LoadHomeClaudeMd || !a[0].LoadHomeClaudeMdOnWorkers {
		t.Errorf("saved %+v", a)
	}
	var st struct {
		Accounts []testharness.Account `json:"accounts"`
	}
	s.WaitFor("work to show both switches on", func() bool {
		s.GetJSON("/api/state", &st)
		i := slices.IndexFunc(st.Accounts, func(a testharness.Account) bool { return a.Name == "work" })
		return i >= 0 && st.Accounts[i].LoadHomeClaudeMd && st.Accounts[i].LoadHomeClaudeMdOnWorkers
	})
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "work", "loadHomeClaudeMd": false}); code != http.StatusOK {
		t.Fatalf("the Mac's switch off: %d %s", code, out)
	}
	if a := savedAccounts(t, s); a[0].LoadHomeClaudeMd || !a[0].LoadHomeClaudeMdOnWorkers {
		t.Errorf("after turning the Mac's off, saved %+v", a)
	}
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "", "loadHomeClaudeMd": true}); code != http.StatusBadRequest {
		t.Errorf("the default account's switch: %d %s", code, out)
	}
}
