package server_test

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The login claude auth status --json reports, here and on a worker, as the real binary reads it: the same
// email and organization name but another organization id is another login, which only the orgId field tells. The
// warning names both logins by email and organization name, so a misread email, orgId or orgName fails here.
const (
	authHere  = `{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "email": "me@acme.com", "orgId": "org-1", "orgName": "Acme"}`
	authThere = `{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "email": "me@acme.com", "orgId": "org-2", "orgName": "Acme"}`
	loginWarn = "the default account is signed in as me@acme.com (Acme) on cf-test but me@acme.com (Acme) on the Mac: its jobs there run, and count usage, as me@acme.com (Acme)"
)

func otherLoginOnWorker(t *testing.T, workerAuth string) *testharness.Server {
	t.Helper()
	return testharness.Start(t, testharness.Options{FakeWorker: true, Me: "worker", Auth: authHere, WorkerAuth: workerAuth,
		Workers: []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 1}},
		Repos:   []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
}

type workerAccountsView struct {
	Workers []struct {
		Readiness *struct {
			Status   string   `json:"status"`
			Warnings []string `json:"warnings"`
			Accounts []struct {
				SignedIn bool   `json:"signedIn"`
				Login    string `json:"login"`
				Differs  string `json:"differs"`
			} `json:"accounts"`
		} `json:"readiness"`
	} `json:"workers"`
}

// The console warns of a worker signed in to another organization than here, even when the worker's first check ran
// before the Mac's logins were read: the check runs again once they are.
func TestConsoleWarnsOfAnotherLoginOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s := otherLoginOnWorker(t, authThere)
	var v workerAccountsView
	s.WaitFor("the different-login warning", func() bool {
		v = workerAccountsView{}
		s.GetJSON("/api/workers", &v)
		return len(v.Workers) == 1 && v.Workers[0].Readiness != nil && len(v.Workers[0].Readiness.Warnings) == 1
	})
	r := v.Workers[0].Readiness
	if r.Status != "ready" || r.Warnings[0] != loginWarn {
		t.Errorf("readiness %+v, want Ready warning %q", r, loginWarn)
	}
	if len(r.Accounts) != 1 || !r.Accounts[0].SignedIn || r.Accounts[0].Login != "me@acme.com (Acme)" || r.Accounts[0].Differs != "me@acme.com (Acme)" {
		t.Errorf("accounts %+v", r.Accounts)
	}
}

// The workers CLI prints the same: each account's warning, and none when the worker is signed in as the Mac.
func TestWorkersCLIWarnsOfAnotherLogin(t *testing.T) {
	testharness.Parallel(t)
	s := otherLoginOnWorker(t, authThere)
	code, out := s.Workers("test", "cf-test")
	if code != 0 || !strings.Contains(out, "cf-test: Ready") || !strings.Contains(out, "Warning: "+loginWarn+"\n") {
		t.Errorf("workers test: %d\n%s", code, out)
	}
	same := otherLoginOnWorker(t, authHere)
	if code, out := same.Workers("test", "cf-test"); code != 0 || !strings.Contains(out, "Ready") || strings.Contains(out, "Warning") {
		t.Errorf("workers test, the same login: %d\n%s", code, out)
	}
}
