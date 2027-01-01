package workers_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// cloudHost is a cloud worker's host, reached with the real ssh: it lets a key in only with a certificate whose token
// the fake Code Factory Cloud gave, closes a connection when the token it was opened with ends, or as soon as it is signed
// in when that was revoked, and runs what it is asked.
type cloudHost struct {
	port int
	ln   net.Listener
	kex  []string // nil: the ssh package's own

	mu    sync.Mutex
	bare  int // keys offered with no certificate
	conns int // connections let in
	// closes has it close every connection once signed in, whatever its token.
	closes bool
	// lingers is how long a connection it is to close stays open first, taking sessions and running nothing.
	lingers time.Duration
	// banner is what it says before a sign-in.
	banner string
	// drops has it close the connection after running a command with this in it, before saying how that ended.
	drops string
}

func (h *cloudHost) set(change func(*cloudHost)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change(h)
}

func startCloudHost(t *testing.T, fake *testharness.Cloud, kex ...string) *cloudHost {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	h := &cloudHost{ln: ln, port: ln.Addr().(*net.TCPAddr).Port, kex: kex}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go h.serve(c, signer, fake)
		}
	}()
	return h
}

func (h *cloudHost) serve(c net.Conn, key ssh.Signer, fake *testharness.Cloud) {
	defer c.Close()
	var ends time.Time
	revoked := false
	cfg := &ssh.ServerConfig{Config: ssh.Config{KeyExchanges: h.kex}, PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if _, ok := k.(*ssh.Certificate); !ok {
			h.mu.Lock()
			h.bare++
			h.mu.Unlock()
		}
		var err error
		ends, err = fake.CheckSSHCertificate(k)
		if revoked = errors.Is(err, testharness.ErrSSHTokenRevoked); revoked {
			err = nil
		}
		return nil, err
	}}
	cfg.BannerCallback = func(ssh.ConnMetadata) string {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.banner
	}
	cfg.AddHostKey(key)
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	h.mu.Lock()
	h.conns++
	closes, lingers, drops := h.closes || revoked, h.lingers, h.drops
	h.mu.Unlock()
	if closes {
		if lingers > 0 {
			go ssh.DiscardRequests(reqs)
			time.AfterFunc(lingers, func() { conn.Close() })
			for nc := range chans {
				if _, reqs, err := nc.Accept(); err == nil {
					go ssh.DiscardRequests(reqs)
				}
			}
		}
		conn.Close()
		return
	}
	defer time.AfterFunc(time.Until(ends), func() { conn.Close() }).Stop()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, reqs, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range reqs {
				_ = r.Reply(true, nil)
				if r.Type != "exec" {
					continue
				}
				var cmd struct{ Line string }
				_ = ssh.Unmarshal(r.Payload, &cmd)
				go func() {
					run := exec.Command("/bin/sh", "-c", cmd.Line)
					run.Stdout, run.Stderr = ch, ch.Stderr()
					code := uint32(0)
					if run.Run() != nil {
						code = 1
					}
					if drops != "" && strings.Contains(cmd.Line, drops) {
						conn.Close()
						return
					}
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{code}))
					ch.Close()
				}()
			}
		}()
	}
}

func (h *cloudHost) seen() (bare, conns int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.bare, h.conns
}

// certRig is a Mac signed in to a fake Code Factory Cloud, with one cloud worker, forge, at host.
type certRig struct {
	fake  *testharness.Cloud
	host  *cloudHost
	dir   string
	certs *workers.CloudCerts
	ssh   *workers.SSH
	cfg   *config.Config

	mu    sync.Mutex
	ahead time.Duration // how far the Mac's clock runs ahead
}

func startCerts(t *testing.T, kex ...string) *certRig {
	t.Helper()
	testenv.RequireCloudSSH(t)
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 2})
	fake.SignInAfter(0)
	r := &certRig{fake: fake, host: startCloudHost(t, fake, kex...), dir: t.TempDir()}
	r.signIn(t)
	path := filepath.Join(r.dir, "config.json")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"repos": [], "workers": [{"alias": "forge", "sessionsAtOnce": 1,
		"cloud": {"id": "cw_1", "host": "127.0.0.1", "user": "me", "port": %d}}]}`, r.host.port)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	operators := filepath.Join(r.dir, "operators")
	if err := os.WriteFile(operators, []byte("Host mini\n  HostName mini.local\nHost *\n  CertificateFile "+filepath.Join(r.dir, "theirs-cert.pub")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.cfg = cfg
	write := func() error { _, err := workers.WriteWorkersSSHConfig(cfg, r.dir, operators, ""); return err }
	if err := write(); err != nil {
		t.Fatal(err)
	}
	ctl, err := os.MkdirTemp("/tmp", "cf-cert")
	if err != nil {
		t.Fatal(err)
	}
	r.ssh = &workers.SSH{Config: filepath.Join(r.dir, workers.SSHConfigName), ControlDir: ctl, Cloud: func(a string) bool { return a == "forge" }}
	r.certs = &workers.CloudCerts{Dir: r.dir, Client: r.client, Workers: func() []string { return []string{"forge"} },
		WriteConfig: write, SSH: r.ssh, Every: 50 * time.Millisecond, Now: func() time.Time {
			r.mu.Lock()
			defer r.mu.Unlock()
			return time.Now().Add(r.ahead)
		}}
	r.ssh.Certify = r.certs.Connect
	t.Cleanup(func() {
		r.ssh.Close(context.Background(), "forge")
		_ = os.RemoveAll(ctl)
	})
	return r
}

func (r *certRig) client() *cloud.Client { return &cloud.Client{Address: r.fake.URL, Dir: r.dir} }

func (r *certRig) signIn(t *testing.T) {
	t.Helper()
	s, err := r.client().StartSignIn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.client().FinishSignIn(context.Background(), s); err != nil {
		t.Fatal(err)
	}
}

// forward moves the Mac's clock on, as a sleep does.
func (r *certRig) forward(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ahead += d
}

func (r *certRig) watch(t *testing.T) { t.Cleanup(r.watching()) }

// watching starts the watch; what it returns ends it and waits for that.
func (r *certRig) watching() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.certs.Watch(ctx) }()
	return func() { cancel(); <-done }
}

func (r *certRig) run(t *testing.T) error {
	t.Helper()
	out, err := r.ssh.Run(context.Background(), "forge", "echo hello")
	if err == nil && string(out) != "hello\n" {
		t.Errorf("it answered %q", out)
	}
	return err
}

func (r *certRig) certPath() string { return filepath.Join(r.dir, workers.CloudKeyName+"-cert.pub") }

func (r *certRig) cert(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(r.certPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

// The first command to a cloud worker gets a certificate, and connects with it: the host is never offered the key by
// itself. The certificate is as the contract has it, its file the owner's alone, and its token in no log.
// Not in parallel: it reads the log every test shares.
func TestACloudWorkerIsReachedWithACertificate(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)
	r := startCerts(t)
	for range 2 {
		if err := r.run(t); err != nil {
			t.Fatal(err)
		}
	}
	tokens := r.fake.SSHTokens()
	if bare, conns := r.host.seen(); bare != 0 || conns != 1 || len(tokens) != 1 {
		t.Errorf("%d bare keys offered, %d connections, %d tokens", bare, conns, len(tokens))
	}
	if fi, err := os.Stat(r.certPath()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the certificate's file: %v %v", fi, err)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(r.cert(t)))
	if err != nil {
		t.Fatal(err)
	}
	cert := pub.(*ssh.Certificate)
	want := map[string]string{"permit-X11-forwarding": "", "permit-agent-forwarding": "", "permit-port-forwarding": "", "permit-pty": "",
		"permit-user-rc": "", testharness.CloudSSHExtension: tokens[0].Token}
	if fmt.Sprint(cert.Extensions) != fmt.Sprint(want) || len(cert.CriticalOptions) != 0 || cert.ValidBefore != ssh.CertTimeInfinity ||
		fmt.Sprint(cert.ValidPrincipals) != "["+testharness.CloudSSHPrincipal+"]" {
		t.Errorf("the certificate: %+v", cert)
	}
	if strings.Contains(log.String(), tokens[0].Token) || !strings.Contains(log.String(), "a new certificate") {
		t.Errorf("the log:\n%s", log.String())
	}
	conf, _ := os.ReadFile(r.ssh.Config)
	if strings.Contains(string(conf), tokens[0].Token) || !strings.Contains(string(conf), "CertificateFile \""+strings.TrimSuffix(r.certPath(), ".pub")+"\"") {
		t.Errorf("the ssh config:\n%s", conf)
	}
	// A certificate the host refuses, and none at all: still not the key by itself.
	for _, b := range []string{strings.Replace(r.cert(t), "obtained", "x", 1), ""} {
		if err := os.WriteFile(r.certPath(), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		r.fake.RefuseSSHTokens("unavailable")
		_ = exec.Command("ssh", "-F", r.ssh.Config, "-o", "BatchMode=yes", "-o", "ControlPath=none", "forge", "true").Run()
		if bare, _ := r.host.seen(); bare != 0 {
			t.Errorf("the key was offered by itself")
		}
	}
}

// Halfway through its life the certificate is renewed. What runs on the old connection carries on until the token it was
// opened with ends; new commands go to a new one, before that and after.
func TestARenewedCertificateMovesToANewConnection(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	r.fake.SSHTokenLife(12 * time.Second) // its spare is 5 s; halfway is 6 s
	r.watch(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.fake.SSHTokenLife(time.Hour)
	first := r.fake.SSHTokens()[0]
	open := r.ssh.Cmd(context.Background(), "forge", "sleep 60", false) // as an open terminal
	if err := open.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- open.Wait() }()
	eventually(t, "renewed", func() bool { return len(r.fake.SSHTokens()) == 2 })
	if !time.Now().Before(first.Expires) {
		t.Error("renewed only once it had ended")
	}
	eventually(t, "a new connection", func() bool {
		if err := r.run(t); err != nil {
			t.Fatal(err)
		}
		_, conns := r.host.seen()
		return conns == 2
	})
	select {
	case err := <-ended:
		t.Fatalf("what was open ended with the renewal: %v", err)
	default:
	}
	select {
	case err := <-ended:
		if !workers.IsUnreachable(err) { // so an open terminal connects again (term.CloseUnreachable)
			t.Errorf("what was open ended with %v", err)
		}
		if time.Now().Before(first.Expires.Add(-time.Second)) {
			t.Error("it ended before its token did")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the host never closed the old connection")
	}
	if err := r.run(t); err != nil {
		t.Errorf("after the first token ended: %v", err)
	}
}

// After a sleep longer than the token's life, the next command gets a new certificate first; so does the watch by itself.
func TestACertificateIsRenewedAfterALongSleep(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.fake.SSHTokenLife(72 * time.Hour)
	r.forward(25 * time.Hour)
	if err := r.run(t); err != nil || len(r.fake.SSHTokens()) != 2 {
		t.Errorf("after 25 hours: %v, %d tokens", err, len(r.fake.SSHTokens()))
	}
	r.forward(40 * time.Hour)
	r.watch(t)
	eventually(t, "renewed by itself", func() bool { return len(r.fake.SSHTokens()) == 3 })
}

// A renewal that fails keeps the certificate there is, and is tried again later, not at once.
func TestAFailedRenewalKeepsTheCertificate(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	had := r.cert(t)
	r.fake.RefuseSSHTokens("unavailable")
	r.fake.SSHTokenLife(48 * time.Hour)
	r.forward(13 * time.Hour)
	before := len(r.fake.Requests())
	r.watch(t)
	eventually(t, "tried", func() bool { return len(r.fake.Requests()) > before })
	time.Sleep(300 * time.Millisecond)
	if n := len(r.fake.Requests()) - before; n != 1 {
		t.Errorf("tried %d times at once", n)
	}
	if err := r.run(t); err != nil || r.cert(t) != had || r.certs.Why(context.Background(), false) != "" {
		t.Errorf("after a failed renewal: %v, the same certificate %v, why %q", err, r.cert(t) == had, r.certs.Why(context.Background(), false))
	}
	r.fake.RefuseSSHTokens("")
	r.forward(time.Minute)
	eventually(t, "renewed later", func() bool { return len(r.fake.SSHTokens()) == 2 })
}

// Refused because the Mac is signed out or the account has no cloud workers, the certificate goes, nothing connects, and
// it says why; put right, the workers are reached again.
func TestARefusedCertificateStopsCloudWorkers(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.watch(t)
	r.fake.RefuseSSHTokens(cloud.CodeWorkersNotIncluded)
	r.fake.SSHTokenLife(48 * time.Hour)
	r.forward(13 * time.Hour)
	eventually(t, "dropped", func() bool {
		return r.cert(t) == "" && r.certs.Why(context.Background(), false) == cloud.WhyNotIncluded
	})
	_, conns := r.host.seen()
	if err := r.run(t); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), cloud.WhyNotIncluded) {
		t.Errorf("not included: %v", err)
	}
	r.fake.RefuseSSHTokens("")
	r.forward(2 * time.Minute)
	eventually(t, "back", func() bool { return r.certs.Why(context.Background(), false) == "" && r.run(t) == nil })

	if err := r.client().SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.run(t); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), cloud.WhySignedOut) || r.cert(t) != "" || r.certs.Why(context.Background(), false) != cloud.WhySignedOut {
		t.Errorf("signed out: %v, why %q", err, r.certs.Why(context.Background(), false))
	}
	r.signIn(t) // at once, with no wait for the last try's
	if err := r.run(t); err != nil || r.certs.Why(context.Background(), false) != "" {
		t.Errorf("signed in again: %v, why %q", err, r.certs.Why(context.Background(), false))
	}
	if bare, now := r.host.seen(); bare != 0 || now != conns+2 {
		t.Errorf("%d bare keys offered, %d connections after %d", bare, now, conns)
	}
}

// A host with no post-quantum key exchange isn't connected to.
func TestACloudWorkerTakesOnlyThePostQuantumKeyExchange(t *testing.T) {
	t.Parallel()
	r := startCerts(t, "curve25519-sha256")
	err := r.run(t)
	if _, conns := r.host.seen(); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), "no matching key exchange method") || conns != 0 {
		t.Errorf("%v, %d connections", err, conns)
	}
}

// With an ssh that lacks the key exchange, cloud workers' entries are left out of the ssh config, which it would refuse
// whole, and nothing connects to one: it says that ssh is too old. The other workers are reached as before.
func TestAnOldSSHLeavesCloudWorkersOut(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	old := filepath.Join(t.TempDir(), "ssh")
	if err := writeScript(old, []byte("#!/bin/sh\nif [ \"$1\" = -Q ]; then echo curve25519-sha256; exit 0; fi\necho \"$*\" >> \"$0.log\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(r.dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	path, err := workers.WriteWorkersSSHConfig(cfg, r.dir, filepath.Join(r.dir, "operators"), old)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "forge") || strings.Contains(string(b), "KexAlgorithms") || !strings.Contains(string(b), "Include") {
		t.Errorf("the ssh config:\n%s", b)
	}
	r.ssh.Bin = old
	r.watch(t)
	if err := r.run(t); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), "update macOS") || r.certs.Why(context.Background(), false) != workers.WhyOldSSH {
		t.Errorf("%v, why %q", err, r.certs.Why(context.Background(), false))
	}
	if _, err := r.ssh.Run(context.Background(), "mini", "true"); err != nil {
		t.Errorf("another worker: %v", err)
	}
	if b, _ := os.ReadFile(old + ".log"); strings.Contains(string(b), "forge") || !strings.Contains(string(b), "mini") {
		t.Errorf("ssh was run as:\n%s", b)
	}
	if n := len(r.fake.SSHTokens()); n != 0 {
		t.Errorf("%d tokens got", n)
	}
}

// The CLI writes the same ssh config, with an ssh that may not be the app's. Left without the cloud worker's entry, the
// config is written again before the worker is connected to: its name would go to the operator's own ssh config. Left with
// one this ssh can't read, it is written again without.
func TestACloudWorkersEntryIsPutRight(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	operators := filepath.Join(r.dir, "operators")
	if _, err := workers.WriteSSHConfig(r.dir, operators); err != nil {
		t.Fatal(err)
	}
	if err := r.run(t); err != nil || len(r.fake.SSHTokens()) != 1 {
		t.Errorf("with its entry gone: %v, %d tokens", err, len(r.fake.SSHTokens()))
	}

	old := filepath.Join(t.TempDir(), "ssh")
	if err := writeScript(old, []byte("#!/bin/sh\necho curve25519-sha256\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(r.dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.ssh.Bin = old
	r.certs.WriteConfig = func() error { _, err := workers.WriteWorkersSSHConfig(cfg, r.dir, operators, old); return err }
	r.watch(t)
	eventually(t, "its entry taken out", func() bool {
		b, _ := os.ReadFile(r.ssh.Config)
		return !strings.Contains(string(b), "KexAlgorithms")
	})
}

// A Code Factory Cloud that doesn't answer holds up neither a command past its own time nor the end of the watch.
func TestACertificateIsWaitedForNoLongerThanAsked(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0") // takes connections and says nothing
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var silent atomic.Bool
	silent.Store(true)
	r.certs.Client = func() *cloud.Client {
		if silent.Load() {
			return &cloud.Client{Address: "http://" + ln.Addr().String(), Dir: r.dir}
		}
		return r.client()
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.certs.Watch(ctx) }()
	time.Sleep(200 * time.Millisecond) // it is asking
	start := time.Now()
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := r.ssh.Run(short, "forge", "true"); !workers.IsUnreachable(err) {
		t.Errorf("a command: %v", err)
	}
	silent.Store(false) // for the command's own try, once the watch lets it
	stop()
	<-done
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("it took %v", d)
	}
	if err := r.run(t); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}

// With no cloud worker left, the certificate goes: signed out after that, this Mac would otherwise keep a live token.
func TestTheCertificateGoesWithTheLastCloudWorker(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	r.certs.Workers = func() []string { return nil }
	var wrote atomic.Bool
	r.certs.WriteConfig = func() error { wrote.Store(true); return nil }
	stop := r.watching()
	eventually(t, "removed", func() bool { return r.cert(t) == "" })
	stop()
	// The one being removed may still have commands to come: without its entry they would go to the operator's own alias.
	if wrote.Load() {
		t.Error("the ssh config was written again")
	}
}

// Signed in again while a certificate was being got, the answer that the old sign-in is dead isn't held against the new one:
// its workers are reached at once.
func TestARefusedSignInSaysNothingOfANewerOne(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	path := filepath.Join(r.dir, cloud.TokenFile)
	older, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r.signIn(t)
	newer, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, older, 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := os.WriteFile(path, newer, 0o600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"signed_out","message":"signed out"}}`))
	}))
	defer srv.Close()
	r.certs.Client = func() *cloud.Client { return &cloud.Client{Address: srv.URL, Dir: r.dir} }
	if err := r.run(t); !workers.IsUnreachable(err) {
		t.Errorf("with the old sign-in: %v", err)
	}
	r.certs.Client = r.client
	if why := r.certs.Why(context.Background(), false); why != "" {
		t.Errorf("signed in again, why %q", why)
	}
	if err := r.run(t); err != nil {
		t.Errorf("signed in again: %v", err)
	}
}

// Once the account is seen to be good again, a refusal is asked about again at once: no wait, though the last try failed a
// moment ago. While it still holds, it is what Why says.
func TestARefusalIsAskedAboutAgain(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	r.fake.RefuseSSHTokens(cloud.CodeWorkersNotIncluded)
	if err := r.run(t); !workers.IsUnreachable(err) {
		t.Fatalf("not included: %v", err)
	}
	if why := r.certs.Why(context.Background(), true); why != cloud.WhyNotIncluded {
		t.Errorf("still not included: %q", why)
	}
	r.fake.RefuseSSHTokens("")
	if why := r.certs.Why(context.Background(), false); why != cloud.WhyNotIncluded {
		t.Errorf("not asked again: %q", why)
	}
	if why := r.certs.Why(context.Background(), true); why != "" || r.cert(t) == "" {
		t.Errorf("asked again: %q", why)
	}
}

// An ssh that couldn't be asked which key exchanges it has isn't called too old: it is asked again, and the workers' entries
// left out meanwhile are put back.
func TestAnSSHThatCouldntBeAskedIsAskedAgain(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	dir := t.TempDir()
	flaky := filepath.Join(dir, "ssh")
	if err := writeScript(flaky, []byte("#!/bin/sh\nif [ \"$1\" = -Q ] && [ -e \"$0.busy\" ]; then exit 1; fi\nexec ssh \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flaky+".busy", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(r.dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	write := func() error {
		_, err := workers.WriteWorkersSSHConfig(cfg, r.dir, filepath.Join(r.dir, "operators"), flaky)
		return err
	}
	r.ssh.Bin, r.certs.WriteConfig = flaky, write
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if err := r.run(t); !workers.IsUnreachable(err) || strings.Contains(err.Error(), "too old") || !strings.Contains(err.Error(), "couldn't be asked") {
		t.Errorf("not asked: %v", err)
	}
	if why := r.certs.Why(context.Background(), false); why == "" || why == workers.WhyOldSSH {
		t.Errorf("not asked, why %q", why)
	}
	if err := os.Remove(flaky + ".busy"); err != nil {
		t.Fatal(err)
	}
	r.watch(t)
	eventually(t, "its entry back", func() bool {
		b, _ := os.ReadFile(r.ssh.Config)
		return strings.Contains(string(b), "Host forge\n")
	})
	if err := r.run(t); err != nil || r.certs.Why(context.Background(), false) != "" {
		t.Errorf("asked again: %v", err)
	}
}

// Wait returns once a renewal has ended the shared connection it moved the workers off.
func TestWaitEndsTheOldConnection(t *testing.T) {
	t.Parallel()
	r := startCerts(t)
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	socks := func() int { l, _ := os.ReadDir(r.ssh.ControlDir); return len(l) }
	if n := socks(); n != 1 {
		t.Fatalf("%d shared connections", n)
	}
	r.fake.SSHTokenLife(72 * time.Hour)
	r.forward(25 * time.Hour)
	if err := r.certs.Ready(context.Background(), "forge"); err != nil {
		t.Fatal(err)
	}
	r.certs.Wait()
	if n := socks(); n != 0 {
		t.Errorf("%d shared connections left", n)
	}
}
