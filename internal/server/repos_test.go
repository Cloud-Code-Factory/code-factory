package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// repoView is a repo as GET /api/state shows its settings.
type repoView struct {
	Name             string      `json:"name"`
	Folder           string      `json:"folder"`
	CloneFolder      string      `json:"cloneFolder"`
	Account          string      `json:"account"`
	SessionsAtOnce   int         `json:"sessionsAtOnce"`
	OnlyAssignedToMe bool        `json:"onlyAssignedToMe"`
	Labels           labelsView  `json:"labels"`
	SkipLabels       []string    `json:"skipLabels"`
	Auto             bool        `json:"auto"`
	Merge            string      `json:"merge"`
	Queue            []queueItem `json:"queue"`
	Error            string      `json:"error"`
}

type labelsView struct {
	Ready      string `json:"ready"`
	InProgress string `json:"inProgress"`
}

func reposOf(s *testharness.Server) []repoView {
	var st struct {
		Repos []repoView `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	return st.Repos
}

func repoOf(t *testing.T, s *testharness.Server, name string) repoView {
	t.Helper()
	for _, r := range reposOf(s) {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no repo %s in the state", name)
	return repoView{}
}

// checkout is a git checkout whose remote is remote (none when empty).
func checkout(t *testing.T, remote string) string {
	t.Helper()
	dir := testharness.GitRepo(t)
	if remote != "" {
		cmd := exec.Command("git", "remote", "add", "origin", remote)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git remote add: %v\n%s", err, b)
		}
	}
	return dir
}

func specNumbers(q []queueItem) []int {
	var out []int
	for _, it := range q {
		if it.Kind == "spec" {
			out = append(out, it.Number)
		}
	}
	return out
}

func mustPost(t *testing.T, s *testharness.Server, path string, body any) {
	t.Helper()
	b, _ := json.Marshal(body)
	if code, out := s.Post(path, string(b)); code != http.StatusOK {
		t.Fatalf("POST %s %s: %d %s", path, b, code, out)
	}
}

// Add repo takes a folder, sessions at once, an account and only assigned to me; the repo's owner/name comes from
// the checkout's GitHub remote, and it starts with Auto off and Merge set to Ask, its queue showing once it is read.
func TestAddRepoShowsItsQueueWithAutoOffAndMergeAsk(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Issues: map[string][]testharness.Issue{"acme/gears": withTickets(
			testharness.Issue{Number: 4, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}, Assignees: []string{"me"}},
		)},
		Me: "me",
	})
	folder := checkout(t, "git@github.com:acme/gears.git")
	mustPost(t, s, "/api/repos", map[string]any{"folder": folder, "sessionsAtOnce": 2, "account": "work", "onlyAssignedToMe": true})

	r := repoOf(t, s, "acme/gears")
	if r.Folder != folder || r.SessionsAtOnce != 2 || r.Account != "work" || !r.OnlyAssignedToMe {
		t.Errorf("added repo %+v", r)
	}
	if r.Auto || r.Merge != "ask" {
		t.Errorf("a new repo has Auto %v and Merge %q, want off and ask", r.Auto, r.Merge)
	}
	if r.Labels != (labelsView{"ready-for-agent", "in-progress"}) {
		t.Errorf("labels %+v, want the defaults", r.Labels)
	}
	if got := specNumbers(r.Queue); !slices.Equal(got, []int{4}) || r.Error != "" {
		t.Errorf("queue %v (error %q), want spec 4", got, r.Error)
	}

	s.Restart()
	if r := repoOf(t, s, "acme/gears"); r.SessionsAtOnce != 2 || r.Account != "work" || !r.OnlyAssignedToMe {
		t.Errorf("after a restart: %+v", r)
	}
}

// Add repo refuses a folder that isn't a git checkout, one with no GitHub remote, a repo already added, and an
// account the config doesn't name; nothing is added.
func TestAddRepoRefusesWhatItCannotServe(t *testing.T) {
	testharness.Parallel(t)
	existing := checkout(t, "https://github.com/acme/widgets.git")
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: existing}}})
	notACheckout := t.TempDir()
	for name, c := range map[string]struct {
		body map[string]any
		code int
	}{
		"not a checkout":   {map[string]any{"folder": notACheckout}, http.StatusBadRequest},
		"no github remote": {map[string]any{"folder": checkout(t, "https://gitlab.com/acme/x.git")}, http.StatusBadRequest},
		"no remote":        {map[string]any{"folder": checkout(t, "")}, http.StatusBadRequest},
		"already added":    {map[string]any{"folder": checkout(t, "git@github.com:acme/widgets")}, http.StatusConflict},
		"unknown account":  {map[string]any{"folder": checkout(t, "git@github.com:acme/other.git"), "account": "nope"}, http.StatusBadRequest},
	} {
		b, _ := json.Marshal(c.body)
		code, out := s.Post("/api/repos", string(b))
		if code != c.code {
			t.Errorf("%s: %d %s, want %d", name, code, out, c.code)
		}
		if name == "not a checkout" {
			refusals.Check(t, "addRepoNotACheckout", code, out, renamed(notACheckout, "/tmp/not-a-repo")...)
		}
	}
	if rs := reposOf(s); len(rs) != 1 {
		t.Errorf("repos %+v, want only acme/widgets", rs)
	}
}

// Every field of a repo is editable in its panel, and the edits survive a restart.
func TestEditEveryRepoFieldSurvivesARestart(t *testing.T) {
	testharness.Parallel(t)
	folder := checkout(t, "git@github.com:acme/widgets.git")
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	mustPost(t, s, "/api/repo", map[string]any{
		"name": "acme/widgets", "folder": folder, "sessionsAtOnce": 3, "account": "work", "onlyAssignedToMe": true,
		"labels":     map[string]string{"ready": "agent-ready", "inProgress": "doing"},
		"skipLabels": []string{"waiting", "blocked"}, "merge": "auto",
	})
	mustPost(t, s, "/api/auto", map[string]any{"repo": "acme/widgets", "on": true})
	want := func(when string) {
		r := repoOf(t, s, "acme/widgets")
		if r.Folder != folder || r.SessionsAtOnce != 3 || r.Account != "work" || !r.OnlyAssignedToMe || !r.Auto || r.Merge != "auto" ||
			r.Labels != (labelsView{"agent-ready", "doing"}) || !slices.Equal(r.SkipLabels, []string{"waiting", "blocked"}) {
			t.Errorf("%s: %+v", when, r)
		}
	}
	want("after the edit")
	s.Restart()
	want("after a restart")

	// An empty label name goes back to its default; a field left out stays.
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "labels": map[string]string{"ready": "", "inProgress": "doing"}})
	if r := repoOf(t, s, "acme/widgets"); r.Labels.Ready != "ready-for-agent" || r.Merge != "auto" {
		t.Errorf("after resetting a label: %+v", r)
	}
}

// A folder edit is checked as Add repo checks it, and must be a checkout of the same repo.
func TestEditRepoFolderMustBeACheckoutOfTheSameRepo(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}}})
	for name, folder := range map[string]string{
		"not a checkout": t.TempDir(),
		"another repo":   checkout(t, "git@github.com:acme/gears.git"),
	} {
		b, _ := json.Marshal(map[string]any{"name": "acme/widgets", "folder": folder})
		code, out := s.Post("/api/repo", string(b))
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, code, out)
		}
		if name == "another repo" {
			refusals.Check(t, "editRepoAnotherCheckout", code, out, renamed(folder, "/code/other")...)
		}
	}
	for name, body := range map[string]map[string]any{
		"merge":            {"name": "acme/widgets", "merge": "sometimes"},
		"sessions at once": {"name": "acme/widgets", "sessionsAtOnce": -1},
	} {
		b, _ := json.Marshal(body)
		if code, out := s.Post("/api/repo", string(b)); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, code, out)
		}
	}
}

// Custom label names and skip labels change what the queue holds, and the claim uses the custom in-progress label. The
// specs' tickets are ready under both ready labels, so a spec's own ready label makes no difference.
func TestCustomLabelsAndSkipLabelsChangeTheQueue(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Issues: map[string][]testharness.Issue{"acme/widgets": withTickets(
			testharness.Issue{Number: 1, Title: "Spec: default labels", Labels: []string{"ready-for-agent"}},
			testharness.Issue{Number: 2, Title: "Spec: custom labels", Labels: []string{"agent-ready"}},
			testharness.Issue{Number: 3, Title: "Spec: custom, claimed", Labels: []string{"agent-ready", "doing"}},
			testharness.Issue{Number: 4, Title: "Spec: custom, blocked", Labels: []string{"agent-ready", "blocked"}},
		)},
	})
	if got := specNumbers(repoOf(t, s, "acme/widgets").Queue); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Fatalf("default labels: queue %v, want [1 2 3 4]", got)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets",
		"labels": map[string]string{"ready": "agent-ready", "inProgress": "doing"}})
	if got := specNumbers(repoOf(t, s, "acme/widgets").Queue); !slices.Equal(got, []int{1, 2, 4}) {
		t.Errorf("custom labels: queue %v, want [1 2 4]", got)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "skipLabels": []string{"blocked"}})
	if got := specNumbers(repoOf(t, s, "acme/widgets").Queue); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("skip label blocked: queue %v, want [1 2]", got)
	}
}

// The state lists the repos by owner/name with letter case ignored, not the config's order, and a repo added
// takes its place among them straight away; the config file keeps its own order.
func TestStateListsReposAlphabetically(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "zeta/b", Folder: t.TempDir()}, {Name: "Beta/x", Folder: t.TempDir()}, {Name: "alpha/y", Folder: t.TempDir()}},
	})
	names := func() []string {
		var out []string
		for _, r := range reposOf(s) {
			out = append(out, r.Name)
		}
		return out
	}
	if got, want := names(), []string{"alpha/y", "Beta/x", "zeta/b"}; !slices.Equal(got, want) {
		t.Errorf("repos %v, want %v", got, want)
	}
	mustPost(t, s, "/api/repos", map[string]any{"folder": checkout(t, "git@github.com:Beta/z.git")})
	if got, want := names(), []string{"alpha/y", "Beta/x", "Beta/z", "zeta/b"}; !slices.Equal(got, want) {
		t.Errorf("after Add repo: repos %v, want %v", got, want)
	}
	b, err := os.ReadFile(s.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Repos []struct {
			Name string `json:"name"`
		} `json:"repos"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	var inFile []string
	for _, r := range file.Repos {
		inFile = append(inFile, r.Name)
	}
	if want := []string{"zeta/b", "Beta/x", "alpha/y", "Beta/z"}; !slices.Equal(inFile, want) {
		t.Errorf("the config file lists %v, want its own order %v", inFile, want)
	}
}
