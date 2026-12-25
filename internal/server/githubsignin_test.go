package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A worker's GitHub sign-in: `gh auth login` over the worker's connection, its one-time code entered at GitHub.

type gitHubSignIn struct {
	Worker string `json:"worker"`
	Phase  string `json:"phase"`
	URL    string `json:"url"`
	Code   string `json:"code"`
	Error  string `json:"error"`
}

func postGitHubSignIn(t *testing.T, s *testharness.Server, path, alias string) (int, gitHubSignIn, string) {
	t.Helper()
	code, out := s.Post(path, `{"alias":"`+alias+`"}`)
	var v struct {
		Login gitHubSignIn `json:"login"`
		Error string       `json:"error"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("POST %s: %d %s", path, code, out)
	}
	return code, v.Login, v.Error
}

func startGitHubSignIn(t *testing.T, s *testharness.Server) {
	t.Helper()
	if code, st, msg := postGitHubSignIn(t, s, "/api/worker/github", "cf-test"); code != http.StatusOK || st.Worker != "cf-test" {
		t.Fatalf("sign in to GitHub: %d %+v %q", code, st, msg)
	}
}

func waitGitHubSignIn(t *testing.T, s *testharness.Server, phase string) gitHubSignIn {
	t.Helper()
	var v struct {
		Login gitHubSignIn `json:"login"`
	}
	s.WaitFor("the GitHub sign-in to be "+phase, func() bool {
		s.GetJSON("/api/worker/github?alias="+url.QueryEscape("cf-test"), &v)
		return v.Login.Phase == phase || v.Login.Phase == "failed"
	})
	if v.Login.Phase != phase {
		t.Fatalf("the GitHub sign-in is %+v, want %s", v.Login, phase)
	}
	return v.Login
}

type gitHubReadiness struct {
	Status      string   `json:"status"`
	Missing     []string `json:"missing"`
	GitHubLogin string   `json:"githubLogin"`
}

func gitHubReady(t *testing.T, s *testharness.Server) gitHubReadiness {
	t.Helper()
	var v struct {
		Workers []struct {
			Readiness *gitHubReadiness `json:"readiness"`
		} `json:"workers"`
	}
	s.WaitFor("the worker's check", func() bool {
		s.GetJSON("/api/workers", &v)
		return len(v.Workers) == 1 && v.Workers[0].Readiness != nil
	})
	return *v.Workers[0].Readiness
}

// gitHubWorker is a server with the worker cf-test, whose gh is as o says.
func gitHubWorker(t *testing.T, o testharness.Options) *testharness.Server {
	t.Helper()
	o.FakeWorker, o.Me = true, "operator"
	o.Workers = []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 1}}
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}
	return testharness.Start(t, o)
}

// Signed out or expired alike: the page gets the code and GitHub's own page, no browser opens on the worker, and once
// GitHub approves, git there uses gh over HTTPS and the worker, checked again, is ready and says its login.
func TestAWorkerSignsInToGitHubWithACode(t *testing.T) {
	testharness.Parallel(t)
	for name, c := range map[string]struct {
		o    testharness.Options
		mode string
	}{
		"signed out":                       {testharness.Options{WorkerGhSignedOut: true}, ""},
		"expired":                          {testharness.Options{WorkerGhExpired: true}, ""},
		"a gh that opens a browser itself": {testharness.Options{WorkerGhSignedOut: true}, "old"},
	} {
		t.Run(name, func(t *testing.T) {
			testharness.Parallel(t)
			s := gitHubWorker(t, c.o)
			s.SetGitHubLoginMode(c.mode)
			if r := gitHubReady(t, s); r.Status != "not-ready" || !slices.Equal(r.Missing, []string{"gh sign-in"}) || r.GitHubLogin != "" {
				t.Fatalf("before the sign-in the worker is %+v", r)
			}
			startGitHubSignIn(t, s)
			st := waitGitHubSignIn(t, s, "waiting")
			if st.Code != testharness.GitHubCode || st.URL != login.GitHubDeviceURL {
				t.Fatalf("waiting: %+v, want the code and GitHub's page", st)
			}
			// A second Sign in rejoins the one running.
			if code, again, _ := postGitHubSignIn(t, s, "/api/worker/github", "cf-test"); code != http.StatusOK || again.Code != st.Code {
				t.Fatalf("a second sign-in: %d %+v", code, again)
			}
			if ran, _ := s.GitHubLogins(); ran != 1 {
				t.Fatalf("gh auth login ran %d times, want 1", ran)
			}
			s.ApproveGitHubCode("octocat")
			waitGitHubSignIn(t, s, "done")
			if r := gitHubReady(t, s); r.Status != "ready" || r.GitHubLogin != "octocat" {
				t.Errorf("after the sign-in the worker is %+v, want ready as octocat", r)
			}
			if b := s.WorkerBrowsers(); b != "" {
				t.Errorf("a browser opened on the worker: %s", b)
			}
			for _, host := range []string{"https://github.com", "https://gist.github.com"} {
				out, err := exec.Command("git", "config", "--file", filepath.Join(s.WorkerHome, ".gitconfig"), "--get-all", "credential."+host+".helper").Output()
				if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "gh auth git-credential") {
					t.Errorf("git's credential helper for %s on the worker: %q %v, want gh", host, out, err)
				}
			}
			if !slices.ContainsFunc(s.Calls(), func(c []string) bool {
				return slices.Equal(c, []string{"config", "set", "--host", "github.com", "git_protocol", "https"})
			}) {
				t.Error("gh wasn't set to clone over HTTPS")
			}
		})
	}
}

// Canceled, refused at GitHub or unreachable, the sign-in fails saying so, without the code it no longer needs, and
// another can start.
func TestAWorkersGitHubSignInThatFailsSaysWhy(t *testing.T) {
	testharness.Parallel(t)
	s := gitHubWorker(t, testharness.Options{WorkerGhSignedOut: true})
	startGitHubSignIn(t, s)
	waitGitHubSignIn(t, s, "waiting")
	if code, st, _ := postGitHubSignIn(t, s, "/api/worker/github/cancel", "cf-test"); code != http.StatusOK || st.Phase != "failed" ||
		st.Error != "the sign-in was canceled" || st.Code != "" {
		t.Fatalf("cancel: %d %+v", code, st)
	}
	s.WaitFor("gh auth login to be gone", func() bool { _, live := s.GitHubLogins(); return live == 0 })

	startGitHubSignIn(t, s)
	waitGitHubSignIn(t, s, "waiting")
	s.DenyGitHubCode()
	if st := waitGitHubSignIn(t, s, "failed"); !strings.Contains(st.Error, "The authorization request was denied") || strings.Contains(st.Error, testharness.GitHubCode) {
		t.Errorf("denied: %q, want gh's reason alone", st.Error)
	}

	s.WorkerDown(true)
	startGitHubSignIn(t, s)
	if st := waitGitHubSignIn(t, s, "failed"); !strings.Contains(st.Error, "ssh cf-test didn't get through") || !strings.Contains(st.Error, "Connection refused") {
		t.Errorf("unreachable: %q, want what ssh said", st.Error)
	}
	if code, _, msg := postGitHubSignIn(t, s, "/api/worker/github", "elsewhere"); code != http.StatusNotFound {
		t.Errorf("a worker that isn't there: %d %q, want 404", code, msg)
	}
}

// A worker removed while its code waits ends the sign-in there: the code would still sign in a machine that is no longer
// a worker, and with the worker gone the page has no Cancel for it.
func TestRemovingAWorkerEndsItsGitHubSignIn(t *testing.T) {
	testharness.Parallel(t)
	s := gitHubWorker(t, testharness.Options{WorkerGhSignedOut: true})
	startGitHubSignIn(t, s)
	waitGitHubSignIn(t, s, "waiting")
	if code, out := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, out)
	}
	s.WaitFor("gh auth login to be gone", func() bool { _, live := s.GitHubLogins(); return live == 0 })
}

// Only the Mac's console signs a worker in to GitHub: a remote device is refused at both levels, even with the live
// terminal allowed.
func TestARemoteDeviceSignsNoWorkerInToGitHub(t *testing.T) {
	testharness.Parallel(t)
	for _, where := range remoteLevels {
		rig := startSignIn(t, true)
		rig.h.GitHubLogins = &login.Manager{GitHub: true}
		for _, c := range []struct{ method, path, body string }{
			{"POST", "/api/worker/github", `{"alias":"mini"}`},
			{"POST", "/api/worker/github/token", `{"alias":"mini","token":"made-up"}`},
			{"GET", "/api/worker/github?alias=mini", ""},
			{"POST", "/api/worker/github/cancel", `{"alias":"mini"}`},
		} {
			if code, msg := rig.do(where, c.method, c.path, c.body); code != http.StatusForbidden {
				t.Errorf("%s: %s %s: %d %s, want 403", where, c.method, c.path, code, msg)
			}
		}
		if code, msg := rig.do("mac", "GET", "/api/worker/github?alias=mini", ""); code != http.StatusOK {
			t.Errorf("the Mac: %d %s, want 200", code, msg)
		}
	}
}

// A cloud worker has no GitHub sign-in: its jobs reach GitHub through the Code Factory GitHub App.
func TestACloudWorkerSignsInToNoGitHub(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.h.GitHubLogins = &login.Manager{GitHub: true}
	rig.signIn(t)
	if code, b := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, b)
	}
	if resp := rig.do("POST", "/api/worker/github/token", `{"alias":"forge","token":"made-up"}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("sign in to GitHub with a token on a cloud worker: %d, want 403", resp.StatusCode)
	}
	if resp := rig.do("POST", "/api/worker/github", `{"alias":"forge"}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("sign in to GitHub on a cloud worker: %d, want 403", resp.StatusCode)
	}
}
