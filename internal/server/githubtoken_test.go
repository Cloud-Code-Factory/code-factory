package server_test

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A worker's GitHub sign-in with a pasted token, and which repos the sign-in can push to.

// Made-up tokens: GitHub takes the first and refuses the second.
const (
	goodToken = "github_pat_madeup0000good"
	badToken  = "github_pat_madeup0000bad"
)

func postToken(t *testing.T, s *testharness.Server, token string) (int, []byte) {
	t.Helper()
	return s.Post("/api/worker/github/token", `{"alias":"cf-test","token":"`+token+`"}`)
}

// A pasted token signs the worker in, and is in no answer, command line, log or file. One GitHub refuses says so and
// leaves the sign-in there as it was.
func TestAWorkerSignsInToGitHubWithAToken(t *testing.T) {
	testharness.Parallel(t)
	s := gitHubWorker(t, testharness.Options{WorkerGhSignedOut: true, WorkerTokens: map[string]string{goodToken: "octocat"}})
	var answers []string
	post := func(token string) int {
		t.Helper()
		code, b := postToken(t, s, token)
		answers = append(answers, string(b))
		return code
	}
	if code := post(goodToken); code != http.StatusOK {
		t.Fatalf("sign in with a token: %d %s", code, answers)
	}
	waitGitHubSignIn(t, s, "done")
	if r := gitHubReady(t, s); r.Status != "ready" || r.GitHubLogin != "octocat" {
		t.Fatalf("after the sign-in the worker is %+v, want ready as octocat", r)
	}
	if !slices.ContainsFunc(s.Calls(), func(c []string) bool {
		return slices.Equal(c, []string{"auth", "setup-git", "--hostname", "github.com"})
	}) {
		t.Error("git wasn't set to use gh")
	}

	if code := post(badToken); code != http.StatusOK {
		t.Fatalf("a token GitHub refuses: %d %s", code, answers)
	}
	if st := waitGitHubSignIn(t, s, "failed"); !strings.HasPrefix(st.Error, "GitHub refused the token") {
		t.Errorf("refused: %q", st.Error)
	}
	if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, b)
	}
	if r := gitHubReady(t, s); r.Status != "ready" || r.GitHubLogin != "octocat" {
		t.Errorf("after a refused token the worker is %+v, want still ready as octocat", r)
	}
	for _, bad := range []string{"", " ", "two words", strings.Repeat("x", 2000)} {
		if code := post(bad); code != http.StatusBadRequest {
			t.Errorf("token %.20q: %d, want 400", bad, code)
		}
	}
	for _, path := range []string{"/api/worker/github?alias=cf-test", "/api/workers", "/api/state"} {
		_, b := s.Do(s.Request("GET", path, nil))
		answers = append(answers, string(b))
	}
	// The one waiting for a code goes on: a token doesn't replace it unseen.
	startGitHubSignIn(t, s)
	waitGitHubSignIn(t, s, "waiting")
	if code := post(goodToken); code != http.StatusConflict {
		t.Errorf("a token while a sign-in runs: %d, want 409", code)
	}

	answers = append(answers, s.KillAndLog())
	for _, a := range answers {
		if strings.Contains(a, "madeup0000") {
			t.Errorf("a token is in: %s", a)
		}
	}
	// Everything the server, its ssh and the worker wrote, but the fake GitHub's own list of the tokens it takes.
	seen := 0
	_ = filepath.WalkDir(filepath.Dir(s.WorkerHome), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() == "issues.json" {
			return nil
		}
		seen++
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "madeup0000") {
			t.Errorf("a token is in %s", p)
		}
		return nil
	})
	if seen == 0 {
		t.Error("no files were looked at")
	}
}

// A repo the sign-in can't push to holds back its own jobs there, by Auto and by hand, and no other's; a sign-in that can
// push to it, checked at once, lets them go.
func TestARepoTheWorkersGitHubCantPushTo(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{
			{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
			{Name: "acme/gadgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
			{Name: "acme/private", Folder: testharness.GitRepo(t)},
		},
		Issues:     map[string][]testharness.Issue{"acme/widgets": specs(3), "acme/gadgets": specs(7)},
		FakeWorker: true, Me: "worker",
		Workers:      []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 4}},
		Clones:       map[string]string{"acme/widgets": testharness.GitRepo(t), "acme/gadgets": testharness.GitRepo(t)},
		WorkerTokens: map[string]string{goodToken: "octocat"},
		Permissions:  map[string]map[string]string{"worker": {"acme/gadgets": "", "acme/private": ""}},
	})
	workerChecked(t, s)
	if r := workerAccountsNow(t, s); r.Status != "ready" || len(r.Problems) != 1 || r.Problems[0].Kind != "github-push" ||
		r.Problems[0].Blocks || !slices.Equal(r.Problems[0].Repos, []string{"acme/gadgets"}) {
		t.Errorf("readiness %+v, want ready, with acme/gadgets held back", r)
	}
	why := func(name string) string {
		for _, repo := range placementNow(t, s).Repos {
			if repo.Name == name {
				return repo.Machines[1].Why
			}
		}
		return "no such repo"
	}
	if w := why("acme/gadgets"); !strings.Contains(w, "can't push to this repo") {
		t.Errorf("acme/gadgets on the worker: %q", w)
	}
	if w := why("acme/widgets"); w != "" {
		t.Errorf("acme/widgets on the worker: %q", w)
	}
	if code, b := s.Post("/api/start", `{"repo":"acme/gadgets","number":7,"worker":"cf-test"}`); code != http.StatusConflict || !strings.Contains(string(b), "can't push to this repo") {
		t.Errorf("start by hand: %d %s", code, b)
	}
	openOn(t, s, `{"repo":"acme/gadgets","kind":"claude","worker":"cf-test"}`)
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("acme/widgets's job: %+v", j)
	}
	if code, out := s.Workers("test", "cf-test"); code != 0 || !strings.Contains(out, "cf-test: Ready") || strings.Count(out, "can't push to acme/gadgets") != 1 {
		t.Errorf("workers test: %d\n%s", code, out)
	}

	if code, b := postToken(t, s, goodToken); code != http.StatusOK {
		t.Fatalf("sign in with a token: %d %s", code, b)
	}
	waitGitHubSignIn(t, s, "done")
	if w := why("acme/gadgets"); w != "" {
		t.Errorf("acme/gadgets once the sign-in can push to it: %q", w)
	}
}
