package workers_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// revoke revokes every token there is, with no shared connection left to forge.
func (r *certRig) revoke() {
	r.fake.RevokeSSHTokens()
	r.ssh.Close(context.Background(), "forge")
}

func (r *certRig) wantTokens(t *testing.T, when string, want int) {
	t.Helper()
	if n := len(r.fake.SSHTokens()); n != want {
		t.Errorf("%s: %d tokens, not %d", when, n, want)
	}
}

// A certificate whose token was revoked, as when the account's access to cloud workers ended, still signs in, and the host
// then closes the connection. The next command, Run's or any other, gets another certificate and goes through.
func TestARevokedCertificateIsReplaced(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.revoke()
	if err := r.run(t); err != nil {
		t.Errorf("a Run: %v", err)
	}
	r.wantTokens(t, "after a Run", 2)
	r.forward(time.Minute)
	r.revoke()
	if out, err := r.ssh.Cmd(context.Background(), "forge", "echo hello", false).Output(); err != nil || string(out) != "hello\n" {
		t.Errorf("a Cmd: %q %v", out, err)
	}
	r.wantTokens(t, "after a Cmd", 3)
}

// So it is with no folder to keep a shared connection in, where each command makes its own.
func TestARevokedCertificateIsReplacedWithNoSharedConnection(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := os.Chmod(r.ssh.ControlDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.fake.RevokeSSHTokens()
	if err := r.run(t); err != nil {
		t.Error(err)
	}
	r.wantTokens(t, "after it", 2)
}

// So it is when the host takes the session before it closes the connection: ssh then says nothing at all. A command that
// comes while the connection is still being tried waits for that, rather than be sent on one about to close.
func TestARevokedCertificateIsReplacedWhenTheHostClosesLate(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.host.set(func(h *cloudHost) { h.lingers = time.Second })
	_, before := r.host.seen()
	r.revoke()
	first := make(chan error, 1)
	go func() {
		_, err := r.ssh.Run(context.Background(), "forge", "true")
		first <- err
	}()
	eventually(t, "the host let the revoked certificate in", func() bool { _, n := r.host.seen(); return n > before })
	time.Sleep(200 * time.Millisecond) // for its shared connection to listen
	if err := r.run(t); err != nil {
		t.Errorf("while it is tried: %v", err)
	}
	if err := <-first; err != nil {
		t.Errorf("the first: %v", err)
	}
	r.wantTokens(t, "after both", 2)
}

// So it is on the first connection to a worker, when all ssh says is that it took the host's key.
func TestARevokedCertificateIsReplacedOnAFirstConnection(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	if err := r.cfg.AddWorker(config.Worker{Alias: "anvil", SessionsAtOnce: 1,
		Cloud: &config.CloudWorker{ID: "cw_2", Host: "localhost", User: "me", Port: r.host.port}}); err != nil {
		t.Fatal(err)
	}
	if err := r.certs.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	r.certs.Workers = func() []string { return []string{"forge", "anvil"} }
	r.ssh.Cloud = func(a string) bool { return a == "forge" || a == "anvil" }
	defer r.ssh.Close(context.Background(), "anvil")
	r.host.set(func(h *cloudHost) { h.lingers = time.Second })
	r.revoke()
	if _, err := r.ssh.Run(context.Background(), "anvil", "true"); err != nil {
		t.Error(err)
	}
	r.wantTokens(t, "after it", 2)
}

// So it is when the host has a banner, which ssh prints beside the closure it says nothing of.
func TestARevokedCertificateIsReplacedWhenTheHostHasABanner(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	r.host.set(func(h *cloudHost) { h.banner = "Welcome to this host.\n" })
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.host.set(func(h *cloudHost) { h.lingers = time.Second })
	r.revoke()
	if err := r.run(t); err != nil {
		t.Error(err)
	}
	r.wantTokens(t, "after it", 2)
}

// Commands that find the token revoked at once share one new certificate, to one cloud worker or to several.
func TestConnectionsThatFailTogetherShareOneNewCertificate(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.cfg.AddWorker(config.Worker{Alias: "anvil", SessionsAtOnce: 1,
		Cloud: &config.CloudWorker{ID: "cw_2", Host: "127.0.0.1", User: "me", Port: r.host.port}}); err != nil {
		t.Fatal(err)
	}
	if err := r.certs.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	r.certs.Workers = func() []string { return []string{"forge", "anvil"} }
	r.ssh.Cloud = func(a string) bool { return a == "forge" || a == "anvil" }
	defer r.ssh.Close(context.Background(), "anvil")
	all := func() {
		t.Helper()
		var wg sync.WaitGroup
		for range 6 {
			for _, alias := range []string{"forge", "anvil"} {
				wg.Go(func() {
					if _, err := r.ssh.Run(context.Background(), alias, "true"); err != nil {
						t.Errorf("%s: %v", alias, err)
					}
				})
			}
		}
		wg.Wait()
	}
	all()
	r.wantTokens(t, "at first", 1)
	r.revoke()
	r.ssh.Close(context.Background(), "anvil")
	all()
	r.wantTokens(t, "revoked", 2)
}

// A host that closes every connection, whatever the token, can't be reached, and gets one new certificate per wait, each
// wait longer than the last, however often it is tried.
func TestAWorkerThatKeepsClosingCostsOneCertificatePerWait(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	r.host.set(func(h *cloudHost) { h.closes = true })
	tries := func(when string, want int) {
		t.Helper()
		for range 4 {
			if err := r.run(t); !workers.IsUnreachable(err) {
				t.Fatalf("%s: %v", when, err)
			}
		}
		r.wantTokens(t, when, want)
	}
	tries("at first", 2) // the first there is, and one in its place
	r.forward(16 * time.Second)
	tries("after 15 seconds", 3)
	r.forward(16 * time.Second)
	tries("within the next 30", 3)
	r.forward(16 * time.Second)
	tries("after them", 4)
	if why := r.certs.Why(context.Background(), false); why != "" {
		t.Errorf("why %q", why)
	}
	r.host.set(func(h *cloudHost) { h.closes = false })
	if err := r.run(t); err != nil {
		t.Errorf("once it stays open: %v", err)
	}
	r.wantTokens(t, "once it stays open", 4)
}

// While the account has no access, the revoked certificate goes, and the refusal is what a command and Why say. Access given
// back, the next command goes through.
func TestARevokedCertificateWithNoAccess(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.fake.RefuseSSHTokens(cloud.CodeWorkersNotIncluded)
	r.revoke()
	if err := r.run(t); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), cloud.WhyNotIncluded) {
		t.Errorf("with no access: %v", err)
	}
	if why := r.certs.Why(context.Background(), false); why != cloud.WhyNotIncluded || r.cert(t) != "" {
		t.Errorf("why %q", why)
	}
	r.fake.RefuseSSHTokens("")
	if why := r.certs.Why(context.Background(), true); why != "" {
		t.Errorf("given back, why %q", why)
	}
	if err := r.run(t); err != nil {
		t.Errorf("given back: %v", err)
	}
}

// While Code Factory Cloud gives none, it isn't asked at every command, but soon again.
func TestARevokedCertificateWhileNoneIsGiven(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.fake.RefuseSSHTokens("unavailable")
	r.revoke()
	before := len(r.fake.Requests())
	for range 3 {
		if err := r.run(t); !workers.IsUnreachable(err) {
			t.Fatalf("it answered: %v", err)
		}
	}
	if n := len(r.fake.Requests()) - before; n != 1 {
		t.Errorf("asked %d times", n)
	}
	r.fake.RefuseSSHTokens("")
	r.forward(16 * time.Second)
	if err := r.run(t); err != nil {
		t.Errorf("once it gives one: %v", err)
	}
}

// A command that ran, and whose connection then closed as a revoked token's does, isn't run again.
func TestACommandThatMayHaveRunIsntRunAgain(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	r.host.set(func(h *cloudHost) { h.drops = "ran.log" })
	for _, shared := range []bool{false, true} { // whether there is a connection already
		log := filepath.Join(t.TempDir(), "ran.log")
		r.ssh.Close(context.Background(), "forge")
		if shared {
			if err := r.run(t); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.ssh.Run(context.Background(), "forge", "echo ran >> "+log); !workers.IsUnreachable(err) {
			t.Errorf("shared %v: %v", shared, err)
		}
		if b, _ := os.ReadFile(log); string(b) != "ran\n" {
			t.Errorf("shared %v: it left %q", shared, b)
		}
	}
	r.wantTokens(t, "after both", 1)
}

// A worker that is down asks for no other certificate: only a connection that closed once signed in does.
func TestAWorkerThatIsDownGetsNoNewCertificate(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.ssh.Close(context.Background(), "forge")
	r.host.ln.Close()
	if err := r.run(t); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), "Connection refused") {
		t.Errorf("down: %v", err)
	}
	r.wantTokens(t, "down", 1)
}

// So it is when the operator's ssh config has ssh say nothing (LogLevel QUIET): that isn't taken for a host that closed one.
func TestAQuietWorkerThatIsDownGetsNoNewCertificate(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.ssh.Close(context.Background(), "forge")
	if err := os.WriteFile(filepath.Join(r.dir, "operators"), []byte("Host *\n  LogLevel QUIET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.host.ln.Close()
	if err := r.run(t); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), "Connection refused") {
		t.Errorf("down: %v", err)
	}
	r.wantTokens(t, "down", 1)
}
