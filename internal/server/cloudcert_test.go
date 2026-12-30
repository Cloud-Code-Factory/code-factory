package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The app and `code-factory workers` each get a cloud worker's certificate before they reach it. Its token is never on a
// command line of ssh's, nor in the ssh config.
func TestTheAppAndTheCLIGetACloudWorkersCertificate(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	cert := filepath.Join(s.Dir, workers.CloudKeyName+"-cert.pub")
	if fi, err := os.Stat(cert); err != nil || fi.Mode().Perm() != 0o600 || len(fake.SSHTokens()) != 1 {
		t.Fatalf("the app's certificate: %v %v, %d tokens", fi, err, len(fake.SSHTokens()))
	}
	s.Kill() // so that it is the CLI that gets the next one
	if err := os.Remove(cert); err != nil {
		t.Fatal(err)
	}
	if code, out := s.Workers("test", "cf-test"); code != 0 || !strings.Contains(out, "Ready") {
		t.Errorf("workers test: %d %s", code, out)
	}
	if _, err := os.Stat(cert); err != nil || len(fake.SSHTokens()) != 2 {
		t.Errorf("the CLI's certificate: %v, %d tokens", err, len(fake.SSHTokens()))
	}
	conf, _ := os.ReadFile(filepath.Join(s.Dir, workers.SSHConfigName))
	for _, tok := range fake.SSHTokens() {
		if strings.Contains(strings.Join(sshLog(s), "\n"), tok.Token) || strings.Contains(string(conf), tok.Token) {
			t.Error("a token is on a command line or in the ssh config")
		}
	}
}

// With an ssh that lacks cloud workers' key exchange, a cloud worker's card says to update macOS, its entry is left out of
// the ssh config, no other can be added, and nothing asks for a certificate. The other worker is reached as before.
func TestCloudWorkersWithAnOldSSH(t *testing.T) {
	testharness.Parallel(t)
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 2})
	fake.SignInAfter(0)
	s := testharness.Start(t, testharness.Options{FakeWorker: true, OldSSH: true, ConfigBytes: []byte(`{"repos": [], "remote": ` + string(fake.CloudConfig()) + `,
		"workers": [{"alias": "forge", "sessionsAtOnce": 1, "cloud": {"id": "cw_1", "host": "sprites.dev", "user": "forge"}}, {"alias": "mini", "sessionsAtOnce": 1}]}`)})
	if code, b := s.Post("/api/cloud/sign-in", ""); code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", code, b)
	}
	card := func(alias string) server.WorkerView {
		var v struct{ Workers []server.WorkerView }
		s.GetJSON("/api/workers", &v)
		for _, w := range v.Workers {
			if w.Alias == alias {
				return w
			}
		}
		return server.WorkerView{}
	}
	s.WaitFor("forge's card to say why", func() bool { return card("forge").Unavailable == workers.WhyOldSSH })
	s.WaitFor("mini to be checked", func() bool { return card("mini").Readiness != nil })
	if w := card("mini"); w.Unavailable != "" || w.Readiness.Status == workers.Unreachable {
		t.Errorf("mini: %+v %+v", w, w.Readiness)
	}
	if b, err := os.ReadFile(filepath.Join(s.Dir, workers.SSHConfigName)); err != nil || strings.Contains(string(b), "forge") {
		t.Errorf("the ssh config: %v\n%s", err, b)
	}
	if code, b := s.Post("/api/workers/cloud", `{"name":"anvil","sessionsAtOnce":1}`); code != http.StatusConflict || !strings.Contains(string(b), "update macOS") {
		t.Errorf("adding another: %d %s", code, b)
	}
	if n := len(fake.SSHTokens()); n != 0 {
		t.Errorf("%d tokens", n)
	}
}
