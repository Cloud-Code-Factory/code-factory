package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A cloud worker holds itself awake while it has jobs, with no fly login on the Mac: a job's start gets the
// hold's token from Code Factory Cloud, narrowed to that worker, and starts the loop, which holds it awake with that
// token; fly here is never called, and the row has no note for want of a fly login. After refused holds, it gets a
// new token from Code Factory Cloud while the job runs.
func TestACloudWorkerHoldsItselfAwakeWithATokenFromCodeFactoryCloud(t *testing.T) {
	testharness.Parallel(t)
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.SignInAfter(0)
	fake.InstallApp("acme/widgets") // its jobs reach GitHub there through the Code Factory GitHub App
	s, _ := onWorker(t, testharness.Options{Workers: []testharness.Worker{}, Remote: fake.CloudConfig(), FlySignedOut: true,
		WorkerHostname: "cf-test.sprites.dev", WorkerUser: "cf-test--default--cfc-alice"})
	fake.ServeGitHub(s) // its jobs' clones use tokens from their grants
	if code, b := s.Post("/api/cloud/sign-in", ""); code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", code, b)
	}
	s.WaitFor("the sign-in", func() bool {
		var cs struct{ SignedIn bool }
		s.GetJSON("/api/cloud", &cs)
		return cs.SignedIn
	})
	if code, b := s.Post("/api/workers/cloud", `{"name":"cf-test","sessionsAtOnce":2}`); code != http.StatusOK {
		t.Fatalf("add cloud worker: %d %s", code, b)
	}
	s.WaitFor("the cloud worker", func() bool { return workerStatus(t, s, "cf-test") != "" })
	s.WaitFor("its setup to be finished", func() bool {
		code, _ := s.Post("/api/worker/finish", `{"alias":"cf-test"}`)
		return code == http.StatusOK
	})

	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	t.Cleanup(func() {
		if t.Failed() {
			held, _ := os.ReadFile(filepath.Join(s.WorkerHome, ".code-factory", "keep-awake.log"))
			t.Logf("%d tokens given; fly's calls %q; the hold's log %q", len(fake.KeepAwakeTokens()), s.FlyLog(), held)
		}
	})
	s.WaitFor("the hold with Code Factory Cloud's token", func() bool {
		toks := fake.KeepAwakeTokens()
		return len(toks) == 1 && slices.Contains(s.FlyLog(), toks[0].Token+" sprites keep-awake --for 1h cf-test")
	})
	first := fake.KeepAwakeTokens()[0]
	if first.Worker != "cf-test" {
		t.Errorf("the token is narrowed to %q", first.Worker)
	}
	tok := filepath.Join(s.WorkerHome, ".code-factory", "sprite-token")
	if b, err := os.ReadFile(tok); err != nil || string(b) != first.Token+"\n" {
		t.Errorf("token %q %v", b, err)
	}
	for _, c := range s.FlyLog() {
		if strings.Contains(c, "auth whoami") || strings.Contains(c, "tokens create") {
			t.Errorf("fly here was called: %q", c)
		}
	}
	s.WaitFor("the worker to show Ready while it has a job", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	var v struct {
		Workers []struct {
			Alias     string `json:"alias"`
			Readiness *struct {
				Notes []string `json:"notes"`
			} `json:"readiness"`
		} `json:"workers"`
	}
	s.GetJSON("/api/workers", &v)
	for _, w := range v.Workers {
		if w.Alias == "cf-test" && (w.Readiness == nil || len(w.Readiness.Notes) != 0) {
			t.Errorf("readiness %+v", w.Readiness)
		}
	}

	// The loop's holds are refused while its job runs: the worker gets a new token from Code Factory Cloud, and holds
	// itself awake with it, with no other job started.
	refuseHold(t, s)
	s.WaitFor("a hold with a new token from Code Factory Cloud", func() bool {
		toks := fake.KeepAwakeTokens()
		return len(toks) == 2 && slices.Contains(s.FlyLog(), toks[1].Token+" sprites keep-awake --for 1h cf-test")
	})
	second := fake.KeepAwakeTokens()[1]
	if second.Token == first.Token || second.Worker != "cf-test" {
		t.Errorf("the second token %+v", second)
	}
	if b, _ := os.ReadFile(tok); string(b) != second.Token+"\n" {
		t.Errorf("token %q", b)
	}
	for _, c := range s.FlyLog() {
		if strings.Contains(c, "auth whoami") || strings.Contains(c, "tokens create") {
			t.Errorf("fly here was called: %q", c)
		}
	}
}
