package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The list of repos to add (GET /api/github-repos): those gh's sign-in can push to.

type gitHubRepoView struct {
	Name  string `json:"name"`
	Added bool   `json:"added"`
}

func gitHubRepos(s *testharness.Server) []gitHubRepoView {
	var list []gitHubRepoView
	s.GetJSON("/api/github-repos", &list)
	return list
}

func pushed(day int) time.Time { return time.Date(2026, 5, day, 9, 0, 0, 0, time.UTC) }

// The operator's own repos, their organizations' and those they collaborate on are listed, the last pushed to first,
// without those archived or that can't be pushed to; one in the config is marked, whatever its letter case there.
func TestGitHubReposListsThoseThatCanBePushedTo(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Me:    "me",
		Repos: []testharness.Repo{{Name: "Acme/Widgets", Folder: t.TempDir()}},
		MyRepos: []testharness.MyRepo{
			{Name: "me/dotfiles", Pushed: pushed(3)},
			{Name: "acme/widgets", Affiliation: "organization_member", Pushed: pushed(9)},
			{Name: "acme/handbook", Affiliation: "organization_member", Pushed: pushed(8)},
			{Name: "acme/triaged", Affiliation: "organization_member", Pushed: pushed(8)},
			{Name: "friend/game", Affiliation: "collaborator", Pushed: pushed(5)},
			{Name: "me/attic", Pushed: pushed(7)},
			{Name: "me/owned", Pushed: pushed(1)},
		},
		Archived:    []string{"me/attic"},
		Permissions: map[string]map[string]string{"me": {"acme/handbook": "READ", "acme/triaged": "TRIAGE", "me/owned": "ADMIN"}},
	})
	want := []gitHubRepoView{{"acme/widgets", true}, {"friend/game", false}, {"me/dotfiles", false}, {"me/owned", false}}
	if got := gitHubRepos(s); !slices.Equal(got, want) {
		t.Errorf("listed %+v, want %+v", got, want)
	}
}

// Every page of the list is read.
func TestGitHubReposReadsEveryPage(t *testing.T) {
	testharness.Parallel(t)
	var mine []testharness.MyRepo
	for i := range 230 {
		mine = append(mine, testharness.MyRepo{Name: fmt.Sprintf("me/repo-%d", i), Pushed: pushed(1).Add(-time.Duration(i) * time.Hour)})
	}
	s := testharness.Start(t, testharness.Options{Me: "me", MyRepos: mine})
	got := gitHubRepos(s)
	if len(got) != 230 || got[0].Name != "me/repo-0" || got[229].Name != "me/repo-229" {
		t.Errorf("%d repos listed", len(got))
	}
}

// The setup wizard can ask for it: it needs no config, and writes none. A sign-in with no repos has an empty list.
func TestGitHubReposNeedsNoConfig(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Me: "me", MyRepos: []testharness.MyRepo{{Name: "me/dotfiles", Pushed: pushed(1)}}})
	if got := gitHubRepos(s); !slices.Equal(got, []gitHubRepoView{{"me/dotfiles", false}}) {
		t.Errorf("listed %+v", got)
	}
	none := testharness.Start(t, testharness.Options{NoConfig: true, Me: "me"})
	if code, b := none.Do(none.Request("GET", "/api/github-repos", nil)); code != http.StatusOK || strings.TrimSpace(string(b)) != "[]" {
		t.Errorf("with no repos: %d %s", code, b)
	}
}

// A list that can't be read says what gh said.
func TestGitHubReposSaysWhatGhSaid(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{MyReposError: "gh: Bad credentials (HTTP 401)\nTry authenticating with:  gh auth login"})
	code, b := s.Do(s.Request("GET", "/api/github-repos", nil))
	if code != http.StatusBadGateway || !strings.Contains(string(b), "Bad credentials (HTTP 401)") {
		t.Errorf("%d %s", code, b)
	}
	refusals.Check(t, "gitHubReposBadCredentials", code, b)
}

// It is the Mac's alone, as adding a repo is (ADR 0009).
func TestRemoteCantListGitHubRepos(t *testing.T) {
	testharness.Parallel(t)
	for _, allow := range []bool{false, true} {
		rig := startFolders(t, allow)
		for _, where := range remoteLevels {
			if code, msg := rig.get(where, "/api/github-repos"); code != http.StatusForbidden || !strings.Contains(msg, "only from the Mac") {
				t.Errorf("allowTerminal %v, %s: %d %s", allow, where, code, msg)
			}
		}
	}
}
