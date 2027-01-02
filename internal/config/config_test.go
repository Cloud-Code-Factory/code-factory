package config_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// capPtr is n as an AccountEdit takes a usage cap.
func capPtr(n int) *int { return &n }

// write saves v as a config file and returns its path.
func write(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// load loads v as a config file.
func load(t *testing.T, v any) *config.Config {
	t.Helper()
	c, err := config.Load(write(t, v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// capOf is the usage cap of the account named name.
func capOf(t *testing.T, c *config.Config, name string) int {
	t.Helper()
	n, ok := c.UsageCap(name)
	if !ok {
		t.Fatalf("no account %q", name)
	}
	return n
}

// A config that sets no cap has 70% on every account, the default one too.
func TestUsageCapDefaultsToSeventy(t *testing.T) {
	c := load(t, map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "/w"}}})
	if got := capOf(t, c, ""); got != 70 {
		t.Errorf("default account: %d", got)
	}
	if got := capOf(t, c, "work"); got != 70 {
		t.Errorf("work: %d", got)
	}
	if _, ok := c.UsageCap("nope"); ok {
		t.Error("an unknown account has a cap")
	}
}

// Each account's cap is its own: usageCap on a named account, defaultAccountUsageCap for the default one.
func TestUsageCapIsPerAccount(t *testing.T) {
	c := load(t, map[string]any{
		"defaultAccountUsageCap": 50,
		"accounts": []map[string]any{
			{"name": "work", "configDir": "/w", "usageCap": 85},
			{"name": "play", "configDir": "/p"},
		},
	})
	for name, want := range map[string]int{"": 50, "work": 85, "play": 70} {
		if got := capOf(t, c, name); got != want {
			t.Errorf("%q: %d, want %d", name, got, want)
		}
	}
}

// A cap outside 1–100 doesn't load, naming the account.
func TestUsageCapOutOfRangeIsInvalid(t *testing.T) {
	for _, c := range []struct {
		cfg  map[string]any
		name string
	}{
		{map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "/w", "usageCap": 101}}}, "work"},
		{map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "/w", "usageCap": -5}}}, "work"},
		{map[string]any{"defaultAccountUsageCap": 101}, "default account"},
		{map[string]any{"defaultAccountUsageCap": -1}, "default account"},
	} {
		_, err := config.Load(write(t, c.cfg))
		var invalid config.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), c.name) || !strings.Contains(err.Error(), "usage cap") {
			t.Errorf("%v: %v", c.cfg, err)
		}
	}
}

// Setting a cap saves it to the file, for a named account and for the default one; 0, 101 and an unknown account
// are refused and change nothing.
func TestEditTheUsageCap(t *testing.T) {
	path := write(t, map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "/w"}}})
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.EditAccount("work", config.AccountEdit{UsageCap: capPtr(85)}); err != nil {
		t.Fatal(err)
	}
	if err := c.EditAccount("", config.AccountEdit{UsageCap: capPtr(60)}); err != nil {
		t.Fatal(err)
	}
	if capOf(t, c, "work") != 85 || capOf(t, c, "") != 60 {
		t.Errorf("caps now %d, %d", capOf(t, c, "work"), capOf(t, c, ""))
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if capOf(t, again, "work") != 85 || capOf(t, again, "") != 60 {
		t.Errorf("caps saved %d, %d", capOf(t, again, "work"), capOf(t, again, ""))
	}

	for _, n := range []int{0, 101, -1} {
		var invalid config.Invalid
		if err := c.EditAccount("work", config.AccountEdit{UsageCap: capPtr(n)}); !errors.As(err, &invalid) {
			t.Errorf("cap %d: %v", n, err)
		}
	}
	if err := c.EditAccount("work", config.AccountEdit{UsageCap: capPtr(101)}); err == nil || !strings.Contains(err.Error(), "the work account") {
		t.Errorf("the refusal doesn't name the account: %v", err)
	}
	if err := c.EditAccount("", config.AccountEdit{ConfigDir: "/d", UsageCap: capPtr(50)}); err == nil {
		t.Error("moved the default account")
	}
	var notFound config.NotFound
	if err := c.EditAccount("nope", config.AccountEdit{UsageCap: capPtr(80)}); !errors.As(err, &notFound) {
		t.Errorf("unknown account: %v", err)
	}
	if capOf(t, c, "work") != 85 || capOf(t, c, "") != 60 {
		t.Errorf("a refused cap changed it: %d, %d", capOf(t, c, "work"), capOf(t, c, ""))
	}
}

// Renaming an account keeps its cap; a rename and a new cap save together.
func TestRenameKeepsTheCap(t *testing.T) {
	c := load(t, map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "/w", "usageCap": 90}}})
	if err := c.EditAccount("work", config.AccountEdit{NewName: "job"}); err != nil {
		t.Fatal(err)
	}
	if got := capOf(t, c, "job"); got != 90 {
		t.Errorf("cap after the rename: %d", got)
	}
	if err := c.EditAccount("job", config.AccountEdit{NewName: "work", UsageCap: capPtr(101)}); err == nil {
		t.Error("a bad cap with a rename was accepted")
	}
	if _, ok := c.UsageCap("job"); !ok {
		t.Error("a refused cap still renamed the account")
	}
	if err := c.EditAccount("job", config.AccountEdit{NewName: "work", UsageCap: capPtr(40)}); err != nil || capOf(t, c, "work") != 40 {
		t.Errorf("rename and cap: %v", err)
	}
}

// An account at the default account's folder (~/.claude, however it's spelled) doesn't load: claude takes an
// explicitly set CLAUDE_CONFIG_DIR as another login even when it's the same folder. Any other folder loads.
func TestAccountAtTheDefaultFolderIsInvalid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "claude-link")
	if err := os.Symlink(filepath.Join(home, ".claude"), link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"~/.claude", home + "/.claude", home + "/.claude/", home + "/./.claude", link} {
		_, err := config.Load(write(t, map[string]any{"accounts": []map[string]any{{"name": "personal", "configDir": dir}}}))
		var invalid config.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "default account") {
			t.Errorf("%s: %v", dir, err)
		}
	}
	for _, dir := range []string{"~/.claude-work", home + "/.claude/sub", "/elsewhere/.claude"} {
		if _, err := config.Load(write(t, map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": dir}}})); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

// A sign-in's config folder: ~ expanded and cleaned; ~/.claude (and none) is the default account's login, "".
func TestLoginFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for in, want := range map[string]string{
		"":                       "",
		"  ":                     "",
		"~/.claude":              "",
		home + "/.claude/":       "",
		"~/.claude-work":         home + "/.claude-work",
		" /tmp/x/../.claude-y/ ": "/tmp/.claude-y",
	} {
		got, err := config.LoginFolder(in)
		if err != nil || got != want {
			t.Errorf("LoginFolder(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := config.LoginFolder("relative/folder"); err == nil {
		t.Error("a relative folder was taken")
	}
}

// A config saved when repos had a spec label still loads, and the next save drops it: sub-issues, not a label, say
// which issues are specs.
func TestAnOldSpecLabelLoadsAndGoesAtTheNextSave(t *testing.T) {
	path := write(t, map[string]any{"repos": []map[string]any{{"name": "acme/widgets", "folder": "/w",
		"labels": map[string]string{"ready": "agent-ready", "spec": "epic", "inProgress": "doing"}}}})
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := c.Repo("acme/widgets")
	if !ok || r.Labels != (config.Labels{Ready: "agent-ready", InProgress: "doing", Triage: "needs-triage", Human: "ready-for-human", Waiting: "waiting"}) {
		t.Fatalf("repo %+v", r)
	}
	if _, err := c.UpdateRepo("acme/widgets", func(r *config.Repo) error { r.SessionsAtOnce = 2; return nil }); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"spec"`) || strings.Contains(string(b), "epic") {
		t.Errorf("saved with the spec label:\n%s", b)
	}
}

// Two accounts on one config folder don't load: one folder is one login. The folders are compared once ~ is
// expanded and cleaned, and without regard to case (macOS doesn't tell ~/.claude-Work from ~/.claude-work). The
// error names both accounts and the folder; Add and Edit refuse it the same way.
func TestTwoAccountsOnOneFolderAreInvalid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := filepath.Join(home, ".claude-work")
	for _, other := range []string{work, "~/.claude-work", "~/.claude-work/", filepath.Join(home, ".claude-Work"), "~/.CLAUDE-WORK"} {
		_, err := config.Load(write(t, map[string]any{"accounts": []map[string]any{
			{"name": "work", "configDir": work},
			{"name": "job", "configDir": other},
		}}))
		var invalid config.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "work") || !strings.Contains(err.Error(), "job") ||
			!strings.Contains(strings.ToLower(err.Error()), ".claude-work") {
			t.Errorf("%s: %v, want invalid naming work, job and the folder", other, err)
		}
	}

	c := load(t, map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "~/.claude-work"}}})
	var invalid config.Invalid
	if err := c.AddAccount(config.Account{Name: "job", ConfigDir: "~/.Claude-Work"}); !errors.As(err, &invalid) ||
		!strings.Contains(err.Error(), "work") || !strings.Contains(err.Error(), "job") {
		t.Errorf("add on work's folder: %v", err)
	}
	if err := c.AddAccount(config.Account{Name: "job", ConfigDir: "~/.claude-job"}); err != nil {
		t.Fatal(err)
	}
	if err := c.EditAccount("job", config.AccountEdit{ConfigDir: work}); !errors.As(err, &invalid) ||
		!strings.Contains(err.Error(), "work") || !strings.Contains(err.Error(), "job") {
		t.Errorf("edit onto work's folder: %v", err)
	}
	if a, _ := c.Account("job"); a.ConfigDir != filepath.Join(home, ".claude-job") {
		t.Errorf("a refused edit moved job to %s", a.ConfigDir)
	}
}

// Renaming an account leaves its config folder where it is: work → job keeps ~/.claude-work.
func TestRenameKeepsTheConfigFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := load(t, map[string]any{"accounts": []map[string]any{{"name": "work", "configDir": "~/.claude-work"}}})
	if err := c.EditAccount("work", config.AccountEdit{NewName: "job"}); err != nil {
		t.Fatal(err)
	}
	if a, ok := c.Account("job"); !ok || a.ConfigDir != filepath.Join(home, ".claude-work") {
		t.Errorf("job after the rename: %+v %v", a, ok)
	}
}

// Issues per group: 5 for a repo that doesn't set it (an old config loads as before), its own when it does,
// and a value outside 1 to 10 doesn't load, naming the repo. One not set stays unset, so a later save doesn't pin 5.
func TestIssuesPerGroup(t *testing.T) {
	path := write(t, map[string]any{"repos": []map[string]any{{"name": "o/old", "folder": "/a"}, {"name": "o/two", "folder": "/b", "issuesPerGroup": 2}}})
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := c.Repo("o/old"); r.IssuesPerGroup != 0 || r.GroupSize() != 5 {
		t.Errorf("o/old: %+v", r)
	}
	if _, err := c.UpdateRepo("o/old", func(r *config.Repo) error { r.SessionsAtOnce = 2; return nil }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Count(string(b), "issuesPerGroup") != 1 {
		t.Errorf("saved with o/old's issues per group pinned: %s", b)
	}
	if r, _ := c.Repo("o/two"); r.GroupSize() != 2 {
		t.Errorf("o/two: %+v", r)
	}
	if (config.Repo{}).GroupSize() != 5 {
		t.Error("a repo not loaded has no default group size")
	}
	for _, n := range []int{11, -1} {
		_, err := config.Load(write(t, map[string]any{"repos": []map[string]any{{"name": "o/r", "folder": "/a", "issuesPerGroup": n}}}))
		var invalid config.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "repo o/r: issues per group") || !strings.Contains(err.Error(), "1 to 10") {
			t.Errorf("%d: %v", n, err)
		}
	}
}

// A config from before the switches that loaded ~/.claude/CLAUDE.md were removed loads with both on: they are ignored,
// and go at the next save.
func TestTheOldHomeClaudeMdSwitchesGoAtTheNextSave(t *testing.T) {
	path := write(t, map[string]any{"accounts": []map[string]any{
		{"name": "work", "configDir": "/w", "loadHomeClaudeMd": true, "loadHomeClaudeMdOnWorkers": true}}})
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.EditAccount("work", config.AccountEdit{UsageCap: capPtr(80)}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "loadHomeClaudeMd") {
		t.Errorf("saved with the old switches: %s", b)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := again.Account("work"); a.ConfigDir != "/w" || a.UsageCap != 80 {
		t.Errorf("after the save: %+v", a)
	}
}

// names is each repo's name, in order.
func names(rs []config.Repo) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Name
	}
	return out
}

// ReposByName lists the repos by owner/name with letter case ignored, names differing only in case in the same
// order every time; RepoList, which the scheduler fills by, keeps the config's order, and so does the file.
func TestReposByNameIgnoresCaseAndKeepsTheConfigsOrder(t *testing.T) {
	path := write(t, map[string]any{"repos": []map[string]any{
		{"name": "zeta/b", "folder": "/z"}, {"name": "Beta/x", "folder": "/b"}, {"name": "alpha/y", "folder": "/a"},
		{"name": "beta/a", "folder": "/b2"}, {"name": "acme/Gears", "folder": "/g1"}, {"name": "acme/gears", "folder": "/g2"},
	}})
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"acme/Gears", "acme/gears", "alpha/y", "beta/a", "Beta/x", "zeta/b"}
	if got := names(c.ReposByName()); !slices.Equal(got, want) {
		t.Errorf("ReposByName %v, want %v", got, want)
	}
	if got, want := names(c.RepoList()), []string{"zeta/b", "Beta/x", "alpha/y", "beta/a", "acme/Gears", "acme/gears"}; !slices.Equal(got, want) {
		t.Errorf("RepoList %v, want the config's order %v", got, want)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("the config file changed: %s (%v)", after, err)
	}
}

// Where a repo's jobs run: the settings before autoRunsOn load as the kinds of machine they used, a cloud worker's
// too when the config has one then, and a save writes autoRunsOn alone. With no neverUseWorkers, it is on where nothing
// went to workers and off where something did; once in the file, it is as saved.
func TestWhereJobsRun(t *testing.T) {
	mac, mine, cloud := config.TheMac, config.MyWorkers, config.CloudWorkers
	kinds := func(k ...config.MachineKind) []config.MachineKind { return k }
	for _, c := range []struct {
		name            string
		set             map[string]any
		want, withCloud []config.MachineKind // in a config with no cloud worker, and with one
		may             bool
	}{
		{"unset", map[string]any{}, kinds(mac), kinds(mac), false},
		{"the box off", map[string]any{"mayRunOnWorkers": false}, kinds(mac), kinds(mac), false},
		{"the box on", map[string]any{"mayRunOnWorkers": true}, kinds(mine, mac), kinds(mine, cloud, mac), true},
		{"the Mac only", map[string]any{"whereJobsRun": "mac"}, kinds(mac), kinds(mac), false},
		{"workers first", map[string]any{"whereJobsRun": "workers-first"}, kinds(mine, mac), kinds(mine, cloud, mac), true},
		{"workers only", map[string]any{"whereJobsRun": "workers-only"}, kinds(mine), kinds(mine, cloud), true},
		{"the box and the choice after it", map[string]any{"whereJobsRun": "mac", "mayRunOnWorkers": true}, kinds(mac), kinds(mac), false},
		{"the Mac only, workers by hand", map[string]any{"whereJobsRun": "mac", "neverUseWorkers": false}, kinds(mac), kinds(mac), true},
		{"unset, workers by hand", map[string]any{"neverUseWorkers": false}, kinds(mac), kinds(mac), true},
		{"never", map[string]any{"whereJobsRun": "mac", "neverUseWorkers": true}, kinds(mac), kinds(mac), false},
		{"workers first, not never", map[string]any{"whereJobsRun": "workers-first", "neverUseWorkers": false}, kinds(mine, mac), kinds(mine, cloud, mac), true},
		{"an order", map[string]any{"autoRunsOn": kinds(cloud, mac, mine)}, kinds(cloud, mac, mine), kinds(cloud, mac, mine), true},
		{"an order with no cloud", map[string]any{"autoRunsOn": kinds(mine, mac)}, kinds(mine, mac), kinds(mine, mac), true},
		{"an order beside the old choice", map[string]any{"autoRunsOn": kinds(mine), "whereJobsRun": "workers-first"}, kinds(mine), kinds(mine), true},
	} {
		for _, hasCloud := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, cloud worker %t", c.name, hasCloud), func(t *testing.T) {
				c.set["name"], c.set["folder"] = "acme/widgets", "/w"
				file, want := map[string]any{"repos": []any{c.set}}, c.want
				if hasCloud {
					file["workers"], want = []any{cloudWorker}, c.withCloud
				}
				path := write(t, file)
				cfg, err := config.Load(path)
				if err != nil {
					t.Fatal(err)
				}
				check := func(cfg *config.Config) {
					t.Helper()
					r, _ := cfg.Repo("acme/widgets")
					if !slices.Equal(r.AutoRunsOn, want) || r.MayRunOnWorkers() != c.may {
						t.Errorf("%q, may run on workers %t; want %q, %t", r.AutoRunsOn, r.MayRunOnWorkers(), want, c.may)
					}
				}
				check(cfg)
				if _, err := cfg.UpdateRepo("acme/widgets", func(r *config.Repo) error { r.SessionsAtOnce = 2; return nil }); err != nil {
					t.Fatal(err)
				}
				check(cfg)
				again, err := config.Load(path)
				if err != nil {
					t.Fatal(err)
				}
				check(again)
				b, _ := os.ReadFile(path)
				for _, old := range []string{"mayRunOnWorkers", "whereJobsRun"} {
					if strings.Contains(string(b), old) {
						t.Errorf("the saved file still has %s: %s", old, b)
					}
				}
				if !strings.Contains(string(b), fmt.Sprintf(`"neverUseWorkers": %t`, !c.may)) {
					t.Errorf("the saved file doesn't say whether it never uses workers: %s", b)
				}
				// Saved, it no longer follows Where jobs run.
				if _, err := again.UpdateRepo("acme/widgets", func(r *config.Repo) error { r.AutoRunsOn = kinds(mac); return nil }); err != nil {
					t.Fatal(err)
				}
				if again, err = config.Load(path); err != nil {
					t.Fatal(err)
				}
				if r, _ := again.Repo("acme/widgets"); r.MayRunOnWorkers() != c.may {
					t.Errorf("set to the Mac alone, may run on workers %t, want %t still", r.MayRunOnWorkers(), c.may)
				}
			})
		}
	}
}

// cloudWorker is a cloud worker as the config file has it.
var cloudWorker = map[string]any{"alias": "forge", "sessionsAtOnce": 1, "cloud": map[string]any{"id": "cw_1", "host": "sprites.dev", "user": "forge"}}

// A cloud worker added later turns Cloud workers on in no repo: not in one loaded from an older setting and not saved
// since, in memory or in the file, nor in one whose order leaves it out.
func TestAddingACloudWorkerTurnsItOnInNoRepo(t *testing.T) {
	path := write(t, map[string]any{"repos": []any{
		map[string]any{"name": "acme/old", "folder": "/a", "whereJobsRun": "workers-first"},
		map[string]any{"name": "acme/older", "folder": "/b", "mayRunOnWorkers": true},
		map[string]any{"name": "acme/new", "folder": "/c", "autoRunsOn": []string{"my-workers", "mac"}},
	}})
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddWorker(config.Worker{Alias: "forge", SessionsAtOnce: 1, Cloud: &config.CloudWorker{ID: "cw_1", Host: "sprites.dev", User: "forge"}}); err != nil {
		t.Fatal(err)
	}
	check := func(when string, cfg *config.Config) {
		t.Helper()
		if len(cfg.WorkerList()) != 1 {
			t.Fatalf("%s: workers %+v", when, cfg.WorkerList())
		}
		for _, r := range cfg.RepoList() {
			if r.AutoUses(config.CloudWorkers) {
				t.Errorf("%s, %s runs on %q", when, r.Name, r.AutoRunsOn)
			}
		}
	}
	check("added", cfg)
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	check("loaded again", loaded)
	if _, err := cfg.UpdateRepo("acme/old", func(r *config.Repo) error { r.SessionsAtOnce = 2; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	check("saved and reloaded", cfg)
}

// A list of kinds that can't be is refused as the file loads and as it is edited, and so is Never use workers beside one
// with workers.
func TestABadWhereJobsRunIsRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		set  map[string]any
		says string
	}{
		{"empty", map[string]any{"autoRunsOn": []string{}}, "autoRunsOn"},
		{"unknown", map[string]any{"autoRunsOn": []string{"mac", "moon"}}, `"moon"`},
		{"twice", map[string]any{"autoRunsOn": []string{"mac", "my-workers", "mac"}}, "mac twice"},
		{"an unknown old choice", map[string]any{"whereJobsRun": "moon"}, "whereJobsRun"},
		{"never, with workers", map[string]any{"autoRunsOn": []string{"my-workers"}, "neverUseWorkers": true}, "neverUseWorkers"},
		{"never, with the Mac and the cloud", map[string]any{"autoRunsOn": []string{"mac", "cloud-workers"}, "neverUseWorkers": true}, "neverUseWorkers"},
		{"never, with old workers first", map[string]any{"whereJobsRun": "workers-first", "neverUseWorkers": true}, "neverUseWorkers"},
		{"never, with old workers only", map[string]any{"whereJobsRun": "workers-only", "neverUseWorkers": true}, "neverUseWorkers"},
		{"never, with the older box", map[string]any{"mayRunOnWorkers": true, "neverUseWorkers": true}, "neverUseWorkers"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.set["name"], c.set["folder"] = "acme/widgets", "/w"
			_, err := config.Load(write(t, map[string]any{"repos": []any{c.set}}))
			var invalid config.Invalid
			if !errors.As(err, &invalid) || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "acme/widgets") {
				t.Errorf("load: %v", err)
			}
		})
	}
	cfg, err := config.Load(write(t, map[string]any{"repos": []any{map[string]any{"name": "acme/widgets", "folder": "/w", "autoRunsOn": []string{"my-workers"}}}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]config.MachineKind{{}, {"moon"}, {config.TheMac, config.TheMac}} {
		var invalid config.Invalid
		if _, err := cfg.UpdateRepo("acme/widgets", func(r *config.Repo) error { r.AutoRunsOn = bad; return nil }); !errors.As(err, &invalid) {
			t.Errorf("edit to %q: %v", bad, err)
		}
	}
	if r, _ := cfg.Repo("acme/widgets"); !slices.Equal(r.AutoRunsOn, []config.MachineKind{config.MyWorkers}) {
		t.Errorf("now %q", r.AutoRunsOn)
	}
}

// A repo with no folder has its own clone, under the home folder at its name's place; one with a folder keeps it.
func TestTheFolderARepoUsesOnTheMac(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"repos":[{"name":"acme/widgets"},{"name":"acme/gears","folder":"~/code/gears"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]struct {
		own    bool
		folder string
	}{
		"acme/widgets": {true, home + "/code-factory/acme/widgets"},
		"acme/gears":   {false, home + "/code/gears"},
	} {
		if r, _ := c.Repo(name); r.OwnClone() != want.own || r.MacFolder("") != want.folder {
			t.Errorf("%s: own clone %v at %s", name, r.OwnClone(), r.MacFolder(""))
		}
	}
	// The clone's place is worked out, never saved.
	if err := c.SetDefaultModel(config.ModelSonnet); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "code-factory") || strings.Count(string(b), `"folder"`) != 1 {
		t.Errorf("saved: %s", b)
	}
	for _, name := range []string{"../widgets", "acme/..", "./widgets"} {
		if err := os.WriteFile(path, []byte(`{"repos":[{"name":"`+name+`"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := config.Load(path); err == nil {
			t.Errorf("%s loads: its clone would be outside ~/code-factory", name)
		}
	}
}
