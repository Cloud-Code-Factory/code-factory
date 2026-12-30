package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The Mac's mattpocock-skills plugin on a worker: copied to code-factory's own folder there for the session's account,
// and loaded with a --plugin-dir of its own.

// installSkills installs mattpocock-skills in the account's config folder, as claude does, with triage as the triage
// skill's text, and returns the plugin's folder.
func installSkills(t *testing.T, configDir, triage string) string {
	t.Helper()
	const at = "plugins/cache/mattpocock/mattpocock-skills/1.3.1"
	dir := filepath.Join(configDir, at)
	for name, content := range map[string]string{
		".claude-plugin/plugin.json":           `{"name":"mattpocock-skills","skills":["./skills/engineering/triage"]}`,
		"skills/engineering/triage/SKILL.md":   triage,
		"skills/engineering/triage/scripts/go": "#!/bin/sh\n",
		"skills/node_modules/dep/index.js":     "nested",
		"LICENSE":                              "MIT",
		"README.md":                            "readme",
		"node_modules/dep/index.js":            "dep",
		".in_use/123":                          "123",
	} {
		writeFile(t, dir, name, content)
	}
	if err := os.Chmod(filepath.Join(dir, "skills/engineering/triage/scripts/go"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, configDir, "plugins/installed_plugins.json",
		`{"version":2,"plugins":{"other@x":[{"installPath":"/nope"}],"mattpocock-skills@anywhere":[{"scope":"user","installPath":"`+dir+`"}]}}`)
	return dir
}

// pluginDirs is every --plugin-dir in args.
func pluginDirs(args []string) []string {
	var out []string
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == "--plugin-dir" {
			out = append(out, args[i+1])
		}
	}
	return out
}

// skillsCopies are the copies of the plugin on the worker.
func skillsCopies(t *testing.T, s *testharness.Server) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(s.WorkerHome, ".code-factory", "mattpocock-skills", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// filesIn is every file under dir, by its path there.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// runArgs waits for claude's nth session (from 0) and returns its arguments.
func runArgs(t *testing.T, s *testharness.Server, n int) []string {
	t.Helper()
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) > n })
	return s.ClaudeRuns()[n].Args
}

func triageSkill(t *testing.T, copied string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(copied, "skills", "engineering", "triage", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Start triage, a blank Claude terminal and a job on a worker each load the Mac's plugin, a job alongside
// code-factory's own. Only the plugin's manifest, skills and license are copied, once, and nothing is written to the
// worker's Claude config folder.
func TestSessionsOnAWorkerLoadTheMacsSkills(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	src := installSkills(t, filepath.Join(s.Home, ".claude"), "triage v1")
	before := ls(filepath.Join(s.WorkerHome, ".claude"))

	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9,"worker":"cf-test"}`)
	args := runArgs(t, s, 0)
	copies := skillsCopies(t, s)
	if len(copies) != 1 || !slices.Equal(pluginDirs(args), copies) {
		t.Fatalf("a triage terminal's plugins %q, want the one copy of %q", pluginDirs(args), copies)
	}
	if args[len(args)-1] != "/triage 9" {
		t.Errorf("first prompt %q", args[len(args)-1])
	}
	want := []string{".claude-plugin/plugin.json", ".complete", "LICENSE", "skills/engineering/triage/SKILL.md", "skills/engineering/triage/scripts/go"}
	if got := filesIn(t, copies[0]); !slices.Equal(got, want) {
		t.Errorf("copied %q, want %q", got, want)
	}
	if got := triageSkill(t, copies[0]); got != "triage v1" {
		t.Errorf("the copied skill says %q", got)
	}
	if st, err := os.Stat(filepath.Join(copies[0], "skills/engineering/triage/scripts/go")); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("the copied script can't be run: %v %v", st, err)
	}

	// What changes as sessions run, or isn't the plugin's, makes no new copy.
	writeFile(t, src, ".in_use/456", "456")
	writeFile(t, src, "node_modules/new/index.js", "new")
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	if got := pluginDirs(runArgs(t, s, 1)); !slices.Equal(got, copies) {
		t.Errorf("a blank terminal's plugins %q, want %q", got, copies)
	}
	startOnWorker(t, s)
	got := pluginDirs(runArgs(t, s, 2))
	if len(got) != 2 || !strings.HasPrefix(got[0], filepath.Join(s.WorkerHome, ".code-factory", "plugin")+"/") || got[1] != copies[0] {
		t.Errorf("a job's plugins %q, want code-factory's own and %q", got, copies)
	}
	if now := skillsCopies(t, s); !slices.Equal(now, copies) {
		t.Errorf("copies on the worker %q, want still %q", now, copies)
	}
	log, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	if n := strings.Count(string(log), "tar -x"); n != 2 {
		t.Errorf("%d copies made, want 2: code-factory's plugin and this one", n)
	}
	if after := ls(filepath.Join(s.WorkerHome, ".claude")); !slices.Equal(after, before) {
		t.Errorf("the worker's config folder has %q, had %q", after, before)
	}
}

// An update on the Mac reaches the next session, in a folder of its own: a running session's isn't touched.
func TestUpdatedSkillsReachTheNextSessionOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	configDir := filepath.Join(s.Home, ".claude")
	installSkills(t, configDir, "triage v1")
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	first := pluginDirs(runArgs(t, s, 0))
	installSkills(t, configDir, "triage v2")
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	second := pluginDirs(runArgs(t, s, 1))
	if len(first) != 1 || len(second) != 1 || first[0] == second[0] {
		t.Fatalf("plugins %q, then %q", first, second)
	}
	if a, b := triageSkill(t, first[0]), triageSkill(t, second[0]); a != "triage v1" || b != "triage v2" {
		t.Errorf("the copies say %q and %q", a, b)
	}
}

// The plugin is the session's own account's, never the default account's for a named one.
func TestTheSkillsOnAWorkerAreTheSessionsAccounts(t *testing.T) {
	testharness.Parallel(t)
	named := t.TempDir()
	s, _ := onWorker(t, testharness.Options{
		Accounts: []testharness.Account{{Name: "work", ConfigDir: named}},
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, Account: "work"}}})
	installSkills(t, filepath.Join(s.Home, ".claude"), "the default account's")
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","issue":9,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "account work") {
		t.Errorf("without the plugin in the repo's account: %d %s", code, b)
	}
	installSkills(t, named, "work's")
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9,"worker":"cf-test"}`)
	got := pluginDirs(runArgs(t, s, 0))
	if len(got) != 1 || triageSkill(t, got[0]) != "work's" {
		t.Errorf("plugins %q, want the copy of work's", got)
	}
}

// Without the plugin on the Mac, or with its folder gone, a triage terminal on a worker is refused, saying what to
// install, with nothing made there; a blank terminal and a job open without it, and Start triage on the Mac still does.
func TestWithoutTheSkillsOnTheMacOnlyTriageOnAWorkerIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	refused := func(when, says string) {
		t.Helper()
		code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","issue":9,"worker":"cf-test"}`)
		if code != http.StatusConflict || !strings.Contains(string(b), "mattpocock-skills") || !strings.Contains(string(b), says) ||
			!strings.Contains(string(b), "the default account on this Mac") {
			t.Errorf("%s: %d %s", when, code, b)
		}
	}
	refused("never installed", "isn't installed")
	dir := installSkills(t, filepath.Join(s.Home, ".claude"), "triage v1")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	refused("its folder gone", "install it again")
	if _, err := os.Stat(workerClone(s)); !os.IsNotExist(err) {
		t.Errorf("a refused triage terminal made a clone: %v", err)
	}
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	if got := pluginDirs(runArgs(t, s, 0)); len(got) != 0 {
		t.Errorf("a blank terminal's plugins %q, want none", got)
	}
	startOnWorker(t, s)
	if got := pluginDirs(runArgs(t, s, 1)); len(got) != 1 {
		t.Errorf("a job's plugins %q, want code-factory's alone", got)
	}
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9}`)
	if got := pluginDirs(runArgs(t, s, 2)); len(got) != 0 {
		t.Errorf("a triage terminal's plugins on the Mac %q, want none", got)
	}
}

// Without the plugin on the Mac, a worker whose own account has it still triages, with its own.
func TestAWorkersOwnSkillsTriageWithoutTheMacs(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	installSkills(t, filepath.Join(s.WorkerHome, ".claude"), "the worker's")
	openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9,"worker":"cf-test"}`)
	if got := pluginDirs(runArgs(t, s, 0)); len(got) != 0 {
		t.Errorf("plugins %q, want none: the account's own is there", got)
	}
}
