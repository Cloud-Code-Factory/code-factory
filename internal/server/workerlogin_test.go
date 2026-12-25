package server_test

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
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
		Repos:   []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), WhereJobsRun: config.WorkersFirst}}})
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

const kexWarn = "The SSH connection to cf-test uses an outdated key exchange (diffie-hellman-group14-sha256). " +
	"Update the SSH server on cf-test, or check ~/.ssh/config for a KexAlgorithms setting that forces it."

// A worker's outdated key exchange shows in the console and the CLI's test and add, and goes with the worker: one the
// CLI removes and adds again under its alias at once, now up to date, is checked afresh by the running app.
func TestOutdatedEncryptionShowsAndGoesWithTheWorker(t *testing.T) {
	testharness.Parallel(t)
	s := otherLoginOnWorker(t, authHere)
	warnings := func() (warnings []string, checked bool) {
		var v workerAccountsView
		s.GetJSON("/api/workers", &v)
		if len(v.Workers) != 1 || v.Workers[0].Readiness == nil || v.Workers[0].Readiness.Status != "ready" {
			return nil, false
		}
		return v.Workers[0].Readiness.Warnings, true
	}
	s.WaitFor("a ready worker with no warning", func() bool { w, ok := warnings(); return ok && len(w) == 0 })

	s.WorkerKex("diffie-hellman-group14-sha256")
	if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != 200 || !strings.Contains(string(b), kexWarn) {
		t.Fatalf("Test in the console: %d %s", code, b)
	}
	if w, ok := warnings(); !ok || len(w) != 1 || w[0] != kexWarn {
		t.Fatalf("the console's warnings %q, want %q", w, kexWarn)
	}
	if code, out := s.Workers("test", "cf-test"); code != 0 || !strings.Contains(out, "cf-test: Ready") || !strings.Contains(out, "Warning: "+kexWarn+"\n") {
		t.Errorf("workers test: %d\n%s", code, out)
	}
	if code, out := s.Workers("remove", "cf-test"); code != 0 {
		t.Fatalf("workers remove: %d\n%s", code, out)
	}
	if code, out := s.Workers("add", "cf-test"); code != 0 || !strings.Contains(out, "Warning: "+kexWarn+"\n") {
		t.Errorf("workers add: %d\n%s", code, out)
	}

	s.WorkerKex("curve25519-sha256")
	for _, args := range [][]string{{"remove", "cf-test"}, {"add", "cf-test"}} {
		if code, out := s.Workers(args...); code != 0 || strings.Contains(out, "Warning") {
			t.Fatalf("workers %v: %d\n%s", args, code, out)
		}
	}
	s.WaitFor("the new worker's own check, with no warning", func() bool { w, ok := warnings(); return ok && len(w) == 0 })
}
