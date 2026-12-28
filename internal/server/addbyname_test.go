package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A repo is added by its GitHub name or a link to it, with no folder: it uses its own clone, which adding doesn't make.

// Each way to write the name adds the repo under the name GitHub gives, with no folder.
func TestAddRepoByEachFormOfItsName(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{RepoNames: map[string]string{"ACME/Gears": "acme/gears", "acme/cogs": "acme/gears"}})
	for _, typed := range []string{
		"acme/gears",
		"  acme/gears \n",
		"ACME/Gears", // another letter case
		"acme/cogs",  // its name before it was renamed
		"https://github.com/acme/gears",
		"https://github.com/acme/gears/",
		"https://www.github.com/acme/gears/issues/4?q=is%3Aopen#top",
		"HTTPS://GitHub.com/acme/gears?tab=readme-ov-file",
		"github.com/acme/gears",
		"https://github.com/acme/gears.git",
		"git@github.com:acme/gears.git",
		"ssh://git@github.com/acme/gears.git",
	} {
		b, _ := json.Marshal(map[string]any{"name": typed})
		if code, out := s.Post("/api/repos", string(b)); code != http.StatusOK {
			t.Errorf("%q: %d %s", typed, code, out)
			continue
		}
		if rs := reposOf(s); len(rs) != 1 || rs[0].Name != "acme/gears" || rs[0].Folder != "" {
			t.Errorf("%q: repos %+v", typed, rs)
		}
		mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/gears"})
	}
}

// A repo added by name takes the dialog's other fields, starts with Auto off and Merge set to Ask, and has its queue
// read straight away; no clone is made.
func TestAddRepoByNameShowsItsQueueAndMakesNoClone(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Issues: map[string][]testharness.Issue{"acme/gears": withTickets(
			testharness.Issue{Number: 4, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}, Assignees: []string{"me"}},
		)},
		Me: "me",
	})
	mustPost(t, s, "/api/repos", map[string]any{"name": "acme/gears", "sessionsAtOnce": 2, "account": "work", "onlyAssignedToMe": true})
	r := repoOf(t, s, "acme/gears")
	if r.SessionsAtOnce != 2 || r.Account != "work" || !r.OnlyAssignedToMe || r.Auto || r.Merge != "ask" {
		t.Errorf("added repo %+v", r)
	}
	if got := specNumbers(r.Queue); !slices.Equal(got, []int{4}) || r.Error != "" {
		t.Errorf("queue %v (error %q), want spec 4", got, r.Error)
	}
	noMacClone(t, s, "adding a repo by name")
	if n := ghClones(s); n != 0 {
		t.Errorf("%d clones", n)
	}
	if strings.Contains(string(readConfig(t, s)), `"folder"`) {
		t.Errorf("a folder was saved: %s", readConfig(t, s))
	}
	s.Restart()
	if r := repoOf(t, s, "acme/gears"); r.Folder != "" || r.Account != "work" {
		t.Errorf("after a restart: %+v", r)
	}
}

// A name GitHub or the config refuses says why, and nothing is saved.
func TestAddRepoByNameRefusals(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Me:         "me",
		Repos:      []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		RepoNames:  map[string]string{"Acme/Widgets": "acme/widgets", "acme/gadgets": "acme/widgets"},
		Archived:   []string{"acme/attic"},
		GhFailures: map[string]string{"acme/offline": "error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com"},
		Permissions: map[string]map[string]string{"me": {
			"acme/typo": "", "acme/readable": "READ", "acme/triaged": "TRIAGE", "acme/attic": "ADMIN",
		}},
	})
	was := string(readConfig(t, s))
	for name, c := range map[string]struct {
		body   map[string]any
		code   int
		says   string
		record string
	}{
		"missing":             {map[string]any{"name": "acme/typo"}, http.StatusBadRequest, "doesn't exist", "addRepoNotOnGitHub"},
		"only reads":          {map[string]any{"name": "acme/readable"}, http.StatusBadRequest, "can't push to acme/readable", ""},
		"only triages":        {map[string]any{"name": "acme/triaged"}, http.StatusBadRequest, "can't push to acme/triaged", ""},
		"archived":            {map[string]any{"name": "acme/attic"}, http.StatusBadRequest, "archived", ""},
		"GitHub unreachable":  {map[string]any{"name": "acme/offline"}, http.StatusBadGateway, "error connecting to api.github.com", ""},
		"already added":       {map[string]any{"name": "acme/widgets"}, http.StatusConflict, "acme/widgets is already in the config", ""},
		"added, another case": {map[string]any{"name": "Acme/Widgets"}, http.StatusConflict, "acme/widgets is already in the config", ""},
		"added, an old name":  {map[string]any{"name": "https://github.com/acme/gadgets"}, http.StatusConflict, "acme/widgets is already in the config", ""},
		"no name in it":       {map[string]any{"name": "widgets"}, http.StatusBadRequest, "owner/name", ""},
		"only an owner":       {map[string]any{"name": "https://github.com/acme"}, http.StatusBadRequest, "owner/name", ""},
		"another host":        {map[string]any{"name": "https://gitlab.com/acme/x"}, http.StatusBadRequest, "owner/name", ""},
		"a host like it":      {map[string]any{"name": "https://github.com.evil.example/acme/x"}, http.StatusBadRequest, "owner/name", ""},
		"dots":                {map[string]any{"name": "acme/.."}, http.StatusBadRequest, "owner/name", ""},
		"unknown account":     {map[string]any{"name": "acme/other", "account": "nope"}, http.StatusBadRequest, "nope", ""},
		"neither":             {map[string]any{"sessionsAtOnce": 1}, http.StatusBadRequest, "GitHub name or its folder", ""},
		"both":                {map[string]any{"name": "acme/other", "folder": checkout(t, "git@github.com:acme/other.git")}, http.StatusBadRequest, "not both", ""},
	} {
		b, _ := json.Marshal(c.body)
		code, out := s.Post("/api/repos", string(b))
		if code != c.code || !strings.Contains(string(out), c.says) {
			t.Errorf("%s: %d %s, want %d and %q", name, code, out, c.code, c.says)
		}
		if c.record != "" {
			refusals.Check(t, c.record, code, out)
		}
	}
	if now := string(readConfig(t, s)); now != was {
		t.Errorf("the config changed: %s", now)
	}
}

// Finish setup takes the first repo by name too, and writes no config when GitHub refuses it.
func TestFinishSetupByName(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Me: "me",
		Permissions: map[string]map[string]string{"me": {"acme/typo": ""}}})
	if code, out := s.Post("/api/setup", `{"repo": {"name": "acme/typo"}}`); code != http.StatusBadRequest || !strings.Contains(string(out), "doesn't exist") {
		t.Errorf("a repo that isn't there: %d %s", code, out)
	}
	if _, err := os.Stat(s.ConfigPath); !os.IsNotExist(err) {
		t.Errorf("a config file after a refusal: %v", err)
	}
	mustPost(t, s, "/api/setup", map[string]any{"repo": map[string]any{"name": "https://github.com/acme/gears"}})
	if r := repoOf(t, s, "acme/gears"); r.Folder != "" {
		t.Errorf("the first repo: %+v", r)
	}
	noMacClone(t, s, "finishing setup")
}
