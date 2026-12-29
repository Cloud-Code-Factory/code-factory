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

// signedOutGh is what gh says when nobody is signed in to it.
const signedOutGh = "To get started with GitHub CLI, please run:  gh auth login\nAlternatively, populate the GH_TOKEN environment variable with a GitHub API authentication token."

// Finish setup takes the first repo by name, with the wizard's accounts and numbers, and makes no clone. A name that
// Add repo refuses it refuses for the same reason, with no config written.
func TestFinishSetupByName(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Me: "me",
		RepoNames:  map[string]string{"ACME/Gears": "acme/gears"},
		Archived:   []string{"acme/attic"},
		GhFailures: map[string]string{"acme/offline": "error connecting to api.github.com"},
		Permissions: map[string]map[string]string{"me": {
			"acme/typo": "", "acme/readable": "READ", "acme/attic": "ADMIN",
		}}})
	for name, c := range map[string]struct {
		repo map[string]any
		code int
		says string
	}{
		"missing":            {map[string]any{"name": "acme/typo"}, http.StatusBadRequest, "doesn't exist"},
		"only reads":         {map[string]any{"name": "acme/readable"}, http.StatusBadRequest, "can't push to acme/readable"},
		"archived":           {map[string]any{"name": "acme/attic"}, http.StatusBadRequest, "archived"},
		"no name in it":      {map[string]any{"name": "gears"}, http.StatusBadRequest, "owner/name"},
		"GitHub unreachable": {map[string]any{"name": "acme/offline"}, http.StatusBadGateway, "error connecting to api.github.com"},
		"unknown account":    {map[string]any{"name": "acme/gears", "account": "nope"}, http.StatusBadRequest, "nope"},
		"neither":            {map[string]any{"name": " "}, http.StatusBadRequest, "GitHub name or its folder"},
		"both":               {map[string]any{"name": "acme/gears", "folder": checkout(t, "git@github.com:acme/gears.git")}, http.StatusBadRequest, "not both"},
	} {
		b, _ := json.Marshal(map[string]any{"repo": c.repo})
		if code, out := s.Post("/api/setup", string(b)); code != c.code || !strings.Contains(string(out), c.says) {
			t.Errorf("%s: %d %s, want %d and %q", name, code, out, c.code, c.says)
		}
		if _, err := os.Stat(s.ConfigPath); !os.IsNotExist(err) {
			t.Fatalf("%s: a config file after a refusal: %v", name, err)
		}
	}
	if st := setupStateOf(s); st.Config.Status != "missing" {
		t.Errorf("status after the refusals: %q", st.Config.Status)
	}

	mustPost(t, s, "/api/setup", map[string]any{
		"accounts":       []map[string]any{{"name": "work", "configDir": t.TempDir()}},
		"repo":           map[string]any{"name": "https://github.com/ACME/Gears", "account": "work"},
		"sessionsAtOnce": 2, "implementersAtOnce": 3,
	})
	if st := setupStateOf(s); st.Config.Status != "loaded" {
		t.Errorf("status after Finish: %q", st.Config.Status)
	}
	if r := repoOf(t, s, "acme/gears"); r.Folder != "" || r.Account != "work" || r.Auto || r.Merge != "ask" {
		t.Errorf("the first repo: %+v", r)
	}
	noMacClone(t, s, "finishing setup")
	if n := ghClones(s); n != 0 {
		t.Errorf("%d clones", n)
	}
}

// Start fresh takes a name too: the file that failed to load is replaced only once GitHub has the repo.
func TestStartFreshByName(t *testing.T) {
	testharness.Parallel(t)
	bad := `{"repos": [`
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(bad), Me: "me",
		Permissions: map[string]map[string]string{"me": {"acme/typo": ""}}})
	for body, want := range map[string]int{
		`{"repo": {"name": "acme/gears"}}`:                    http.StatusConflict, // not said to start fresh
		`{"startFresh": true, "repo": {"name": "acme/typo"}}`: http.StatusBadRequest,
	} {
		if code, out := s.Post("/api/setup", body); code != want {
			t.Errorf("%s: %d %s, want %d", body, code, out, want)
		}
		if now := string(readConfig(t, s)); now != bad {
			t.Fatalf("%s: the config file changed: %s", body, now)
		}
	}
	mustPost(t, s, "/api/setup", map[string]any{"startFresh": true, "repo": map[string]any{"name": "acme/gears"}})
	if r := repoOf(t, s, "acme/gears"); r.Folder != "" {
		t.Errorf("the first repo: %+v", r)
	}
}

// A config file that appeared since the wizard opened is never replaced by one with a name.
func TestFinishSetupByNameRefusesWhenAFileAppeared(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Me: "me"})
	hand := `{"repos":[{"name":"acme/hand","folder":"/tmp"}]}` + "\n"
	if err := os.WriteFile(s.ConfigPath, []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := s.Post("/api/setup", `{"repo": {"name": "acme/gears"}}`); code != http.StatusConflict || !strings.Contains(string(out), "reload") {
		t.Errorf("%d %s, want 409 saying reload", code, out)
	}
	if now := string(readConfig(t, s)); now != hand {
		t.Errorf("the hand-made file changed: %s", now)
	}
}

// With gh signed out, the list and a name both say so, and setup still finishes with a folder.
func TestFinishSetupWithGhSignedOut(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, MyReposError: signedOutGh,
		GhFailures: map[string]string{"acme/gears": signedOutGh}})
	code, out := s.Do(s.Request("GET", "/api/github-repos", nil))
	if code != http.StatusBadGateway || !strings.Contains(string(out), "gh isn't signed in to GitHub") || !strings.Contains(string(out), "gh auth login") {
		t.Errorf("the list: %d %s", code, out)
	}
	refusals.Check(t, "gitHubReposSignedOut", code, out)
	if code, out := s.Post("/api/setup", `{"repo": {"name": "acme/gears"}}`); code != http.StatusBadGateway || !strings.Contains(string(out), "gh isn't signed in to GitHub") {
		t.Errorf("by name: %d %s", code, out)
	}
	folder := checkout(t, "git@github.com:acme/gears.git")
	mustPost(t, s, "/api/setup", map[string]any{"repo": map[string]any{"folder": folder}})
	if r := repoOf(t, s, "acme/gears"); r.Folder != folder {
		t.Errorf("by folder: %+v", r)
	}
}
