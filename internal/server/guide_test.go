package server_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// guideView is GET /api/guide: the getting-started guide's live checklist.
type guideView struct {
	Accounts []struct {
		Name      string `json:"name"`
		ConfigDir string `json:"configDir"`
		Installed bool   `json:"installed"`
	} `json:"accounts"`
	Repos []struct {
		Name          string         `json:"name"`
		Folder        string         `json:"folder"`
		SetUp         bool           `json:"setUp"`
		MissingLabels []missingLabel `json:"missingLabels"`
		Error         string         `json:"error"`
	} `json:"repos"`
}

// writeFile writes content to path under root, making its folders.
func writeFile(t *testing.T, root, path, content string) {
	t.Helper()
	p := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The plugin check is per account: the default account's config folder is ~/.claude (CLAUDE_CONFIG_DIR unset, even
// though code-factory's own environment sets it), a named one's is its own. Only an account whose
// plugins/installed_plugins.json has a mattpocock-skills@… key has it installed; a folder with no such file doesn't.
func TestGuideReportsThePluginPerAccount(t *testing.T) {
	testharness.Parallel(t)
	home, named := t.TempDir(), t.TempDir()
	writeFile(t, named, "plugins/installed_plugins.json",
		`{"version":2,"plugins":{"other@x":[{}],"mattpocock-skills@mattpocock":[{"scope":"user"}]}}`)
	writeFile(t, home, ".claude/plugins/installed_plugins.json", `{"version":2,"plugins":{"other@x":[{}]}}`)
	s := testharness.Start(t, testharness.Options{Home: home, Accounts: []testharness.Account{{Name: "work", ConfigDir: named}}})
	var g guideView
	s.GetJSON("/api/guide", &g)
	if len(g.Accounts) != 2 {
		t.Fatalf("accounts %+v, want the default and work", g.Accounts)
	}
	if a := g.Accounts[0]; a.Name != "" || a.Installed {
		t.Errorf("default account %+v, want it first and not installed", a)
	}
	if a := g.Accounts[1]; a.Name != "work" || a.ConfigDir != named || !a.Installed {
		t.Errorf("work account %+v, want installed in %s", a, named)
	}

	// Each check runs again when the guide opens: installed in the default account now, and the named account's
	// file gone (unreadable counts as not installed, never an error).
	writeFile(t, home, ".claude/plugins/installed_plugins.json", `{"version":2,"plugins":{"mattpocock-skills@mattpocock":[]}}`)
	writeFile(t, named, "plugins/installed_plugins.json", `not json`)
	s.GetJSON("/api/guide", &g)
	if !g.Accounts[0].Installed || g.Accounts[1].Installed {
		t.Errorf("after the change: %+v, want only the default account installed", g.Accounts)
	}
}

// A repo whose checkout has docs/agents/issue-tracker.md and triage-labels.md is set up for the skills; one without
// them (or with only one) isn't. Missing labels come from the missing-label check.
func TestGuideReportsEachRepo(t *testing.T) {
	testharness.Parallel(t)
	ready, bare, half := testharness.GitRepo(t), testharness.GitRepo(t), testharness.GitRepo(t)
	writeFile(t, ready, "docs/agents/issue-tracker.md", "GitHub")
	writeFile(t, ready, "docs/agents/triage-labels.md", "defaults")
	writeFile(t, half, "docs/agents/issue-tracker.md", "GitHub")
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/ready", Folder: ready}, {Name: "acme/bare", Folder: bare}, {Name: "acme/half", Folder: half}},
		Labels: map[string][]string{
			"acme/ready": {"ready-for-agent", "in-progress", "needs-triage"},
			"acme/bare":  {"bug"},
		},
	})
	var g guideView
	s.GetJSON("/api/guide", &g)
	if len(g.Repos) != 3 {
		t.Fatalf("repos %+v", g.Repos)
	}
	// By owner/name, as the console lists repos, not the config's order.
	b, h, r := g.Repos[0], g.Repos[1], g.Repos[2]
	if r.Name != "acme/ready" || r.Folder != ready || !r.SetUp || r.Error != "" {
		t.Errorf("acme/ready %+v, want set up", r)
	}
	if len(r.MissingLabels) != 0 {
		t.Errorf("acme/ready missing %+v, want none", r.MissingLabels)
	}
	if b.Name != "acme/bare" || b.SetUp {
		t.Errorf("acme/bare %+v, want not set up", b)
	}
	want := []missingLabel{{"ready", "ready-for-agent"}, {"inProgress", "in-progress"}, {"triage", "needs-triage"}}
	if !slices.Equal(b.MissingLabels, want) {
		t.Errorf("acme/bare missing %+v, want %+v", b.MissingLabels, want)
	}
	if h.SetUp || len(h.MissingLabels) != 0 {
		t.Errorf("acme/half %+v, want not set up with every label", h)
	}
}

func guideSeen(s *testharness.Server) bool {
	var st struct {
		GuideSeen bool `json:"guideSeen"`
	}
	s.GetJSON("/api/state", &st)
	return st.GuideSeen
}

// The guide shows once: until it is marked seen, the state says so, with or without a config; once seen, the state
// file keeps it across a restart.
func TestGuideSeenIsKeptInTheStateFile(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	if guideSeen(s) {
		t.Fatal("guide seen before anyone saw it")
	}
	if code, b := s.Post("/api/guide/seen", `{}`); code != 200 {
		t.Fatalf("mark seen: %d %s", code, b)
	}
	if !guideSeen(s) {
		t.Fatal("guide not seen after marking it")
	}
	s.Restart()
	if !guideSeen(s) {
		t.Error("the restart forgot the guide was seen")
	}
}

// The guide shows after Finish setup only: a code-factory that starts with a config already loaded (an upgrade, or
// a restart after Finish) counts it as seen, and opens on the console.
func TestGuideIsSeenWhenStartedWithAConfig(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	if !guideSeen(s) {
		t.Error("started with a config, yet the guide isn't seen")
	}
}
