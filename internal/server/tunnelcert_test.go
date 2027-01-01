package server_test

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const day = 24 * time.Hour

// testClock is a clock the test moves, read by the listener's handshakes too.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *testClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }

func (c *testClock) add(d time.Duration) { c.mu.Lock(); defer c.mu.Unlock(); c.at = c.at.Add(d) }

// tunnelConfig is the Internet level behind a tunnel on the Mac, with no certificate files.
func tunnelConfig(port int) config.Remote {
	r := internetConfig(port, "")
	r.Internet.TrustForwardedFor = true
	return r
}

// tunnelListener is a remote listener up behind a tunnel with no certificate files, its clock in the test's hands.
func tunnelListener(t *testing.T) (l *server.RemoteListener, dir string, port int, clock *testClock) {
	t.Helper()
	l, dir = remoteListener(t)
	clock = &testClock{at: time.Now()}
	l.Now = clock.now
	port = freePort(t)
	if err := l.Apply(tunnelConfig(port)); err != nil {
		t.Fatal(err)
	}
	return l, dir, port, clock
}

// asCloudflared connects as cloudflared does with the ingress entry: trusting only the CA file caPEM, asking for name.
// It is the certificate served.
func asCloudflared(t *testing.T, port int, caPEM []byte, name string, now time.Time) (*x509.Certificate, error) {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("the CA file holds no certificate")
	}
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", fmt.Sprintf("127.0.0.1:%d", port),
		&tls.Config{ServerName: name, RootCAs: pool, Time: func() time.Time { return now }})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.ConnectionState().PeerCertificates[0], nil
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Behind a tunnel with no certificate files the Internet level starts with a certificate Code Factory made: a client
// that trusts only the CA file, asking for the hostname, connects before and after a renewal, the CA file unchanged.
func TestTunnelCertificateIsMadeAndRenewed(t *testing.T) {
	testharness.Parallel(t)
	l, dir, port, clock := tunnelListener(t)
	if l.Level() != config.LevelInternet || l.Err() != "" || l.Notice() != "" {
		t.Fatalf("level %q, error %q, notice %q", l.Level(), l.Err(), l.Notice())
	}
	ca := readFile(t, server.TunnelCAFile(dir))
	first, err := asCloudflared(t, port, ca, internetName, clock.now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := asCloudflared(t, port, ca, "evil.example", clock.now()); err == nil {
		t.Error("the certificate is good for another name")
	}

	// Well before its expiry the same certificate is served, and by the next start too.
	clock.add(day)
	l.Close()
	if err := l.Apply(tunnelConfig(port)); err != nil {
		t.Fatal(err)
	}
	if got, err := asCloudflared(t, port, ca, internetName, clock.now()); err != nil || !got.Equal(first) {
		t.Errorf("a day later: another certificate, or %v", err)
	}

	// Near its expiry it is renewed with nothing restarted.
	clock.add(first.NotAfter.Add(-day).Sub(clock.now()))
	second, err := asCloudflared(t, port, ca, internetName, clock.now())
	if err != nil {
		t.Fatal(err)
	}
	if second.Equal(first) || !second.NotAfter.After(first.NotAfter) {
		t.Errorf("near expiry: valid until %v, was %v", second.NotAfter, first.NotAfter)
	}
	if !bytes.Equal(ca, readFile(t, server.TunnelCAFile(dir))) {
		t.Error("the renewal changed the CA file")
	}
	if n := l.Notice(); n != "" {
		t.Errorf("a renewal's notice: %q", n)
	}
}

func TestTunnelCALastsAndSignsOneCertificateOnly(t *testing.T) {
	testharness.Parallel(t)
	_, dir, _, clock := tunnelListener(t)
	ca, err := tls.X509KeyPair(readFile(t, server.TunnelCAFile(dir)), readFile(t, filepath.Join(dir, "tunnel-ca-key.pem")))
	if err != nil {
		t.Fatal(err)
	}
	if !ca.Leaf.IsCA || !ca.Leaf.MaxPathLenZero || ca.Leaf.NotAfter.Before(clock.now().AddDate(10, 0, 0)) {
		t.Errorf("the CA: %+v", ca.Leaf)
	}
	names, err := filepath.Glob(filepath.Join(dir, "tunnel-*"))
	if err != nil || len(names) != 4 {
		t.Fatalf("its files: %v %v", names, err)
	}
	for _, p := range names {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", p, fi.Mode(), err)
		}
	}
}

// A new hostname gets a new certificate from the same CA, so the tunnel's caPool still holds.
func TestTunnelCertificateFollowsTheHostname(t *testing.T) {
	testharness.Parallel(t)
	l, dir, port, clock := tunnelListener(t)
	ca := readFile(t, server.TunnelCAFile(dir))
	r := tunnelConfig(port)
	r.Internet.Hostname = "new.example.net"
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if _, err := asCloudflared(t, port, ca, "new.example.net", clock.now()); err != nil {
		t.Error(err)
	}
	if _, err := asCloudflared(t, port, ca, internetName, clock.now()); err == nil {
		t.Error("still good for the old hostname")
	}
	if !bytes.Equal(ca, readFile(t, server.TunnelCAFile(dir))) || l.Notice() != "" {
		t.Errorf("the CA changed, or a notice: %q", l.Notice())
	}
}

// Files deleted or spoiled are made again. Only a new CA needs the tunnel restarted, which a notice says.
func TestTunnelFilesAreMadeAgain(t *testing.T) {
	testharness.Parallel(t)
	remove := func(path string) error { return os.Remove(path) }
	spoil := func(path string) error { return os.WriteFile(path, []byte("spoiled"), 0o600) }
	lock := func(path string) error { return os.Chmod(path, 0) }
	for name, c := range map[string]struct {
		files string
		do    func(string) error
		newCA bool
	}{
		"the certificate deleted": {"tunnel-cert.pem", remove, false},
		"its key spoiled":         {"tunnel-key.pem", spoil, false},
		"the CA deleted":          {"tunnel-ca.pem", remove, true},
		"the CA's key deleted":    {"tunnel-ca-key.pem", remove, true},
		"the CA's key unreadable": {"tunnel-ca-key.pem", lock, true},
		"every file deleted":      {"tunnel-*", remove, true},
	} {
		for _, running := range []bool{true, false} {
			if !running && c.files == "tunnel-*" {
				continue // nothing left to tell it from a first start
			}
			l, dir, port, clock := tunnelListener(t)
			before := readFile(t, server.TunnelCAFile(dir))
			if !running {
				l.Close()
			}
			paths, _ := filepath.Glob(filepath.Join(dir, c.files))
			for _, p := range paths {
				if err := c.do(p); err != nil {
					t.Fatal(err)
				}
			}
			if running {
				l.CheckTunnelCertificate() // before any handshake: a tunnel that is starting reads the CA file first
			} else if err := l.Apply(tunnelConfig(port)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			after := readFile(t, server.TunnelCAFile(dir))
			if _, err := asCloudflared(t, port, after, internetName, clock.now()); err != nil {
				t.Errorf("%s, running %v: %v", name, running, err)
			}
			if bytes.Equal(before, after) == c.newCA {
				t.Errorf("%s, running %v: a new CA %v, want %v", name, running, !c.newCA, c.newCA)
			}
			if n := l.Notice(); strings.Contains(n, "restart the tunnel") != c.newCA {
				t.Errorf("%s, running %v: the notice %q", name, running, n)
			}
			if on := " on " + clock.now().Format("2 January at 3:04 PM") + ","; c.newCA && !strings.Contains(l.Notice(), on) {
				t.Errorf("%s, running %v: the notice %q, want it to say%s", name, running, l.Notice(), on)
			}
			if c.newCA {
				// It stays through a change that starts the level again, and goes with the tunnel.
				r := tunnelConfig(port)
				r.AllowTerminal = true
				if err := l.Apply(r); err != nil || !strings.Contains(l.Notice(), "restart the tunnel") {
					t.Errorf("%s: after another change: %q %v", name, l.Notice(), err)
				}
				r.Internet.TrustForwardedFor = false
				if err := l.Apply(r); err != nil || l.Notice() != "" {
					t.Errorf("%s: without the tunnel: %q %v", name, l.Notice(), err)
				}
			}
		}
	}
}

// While the certificate can't be made, each try fails with the same words, so Retry logs it once.
func TestTunnelCertificateFailureStaysTheSame(t *testing.T) {
	testharness.Parallel(t)
	l, dir, port, _ := tunnelListener(t) // which makes the remote token too
	l.Close()
	paths, _ := filepath.Glob(filepath.Join(dir, "tunnel-*"))
	for _, p := range paths {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := l.Apply(tunnelConfig(port)); err == nil {
		t.Skip("this user writes to a read-only folder")
	}
	first := l.Err()
	l.Retry()
	if first == "" || l.Err() != first || !strings.Contains(first, filepath.Join(dir, "tunnel-ca-key.pem")+":") {
		t.Errorf("the first try: %q\nthe next: %q", first, l.Err())
	}
}

// Without a tunnel, no files still means Let's Encrypt, and with files behind one they are served: neither makes a CA.
func TestOnlyATunnelWithoutFilesMakesACA(t *testing.T) {
	testharness.Parallel(t)
	certs := t.TempDir()
	own := writeCert(t, certs, 7)
	withFiles := internetConfig(freePort(t), certs)
	withFiles.Internet.TrustForwardedFor = true
	for name, r := range map[string]config.Remote{"no tunnel": internetConfig(freePort(t), ""), "own files": withFiles} {
		l, dir := remoteListener(t)
		if err := l.Apply(r); err != nil {
			t.Fatal(err)
		}
		if got, err := handshake(t, r.Internet.Port, internetName); name == "own files" && (err != nil || !got.Equal(own)) {
			t.Errorf("%s: not the operator's certificate: %v", name, err)
		}
		if made, _ := filepath.Glob(filepath.Join(dir, "tunnel-*")); len(made) != 0 {
			t.Errorf("%s: made %v", name, made)
		}
	}
}

// The console proposes a tunnel with no files, the Mac confirms it, and the level starts; the Mac's console then gets the
// cloudflared entry, and no line of the change says Let's Encrypt makes the certificate.
func TestConsoleSetsUpATunnelWithNoFiles(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	port := freePort(t)
	body := fmt.Sprintf(`{"level": "Internet", "hostname": "cf.example.net", "port": 443, "listenPort": %d, "trustForwardedFor": true}`, port)
	if w := serve(rig.h, rig.post("/api/remote-access", body)); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// The entry is there before the level is on, for the console to fill in as the hostname and port are typed.
	template := fmt.Sprintf(`  - hostname: {hostname}
    service: https://localhost:{port}
    originRequest:
      originServerName: {hostname}
      caPool: %s
`, filepath.Join(rig.dir, "tunnel-ca.pem"))
	if got := rig.get()["tunnelIngress"]; got != template {
		t.Errorf("before the level is on:\n%v\nwant:\n%s", got, template)
	}
	ch, _ := rig.sw.PendingChange()
	if d := ch.Describe(); !strings.Contains(d, "Certificate: Let's Encrypt → made by Code Factory") {
		t.Errorf("described:\n%s", d)
	}
	if err := rig.sw.Confirm(ch.ID); err != nil {
		t.Fatal(err)
	}
	if got := rig.get()["tunnelIngress"]; got != template {
		t.Errorf("once on:\n%v\nwant:\n%s", got, template)
	}
	// Filled in, it is the entry the CLI prints.
	in := config.Internet{Hostname: "cf.example.net", Port: 443, ListenPort: port, TrustForwardedFor: true}
	filled := strings.NewReplacer("{hostname}", "cf.example.net", "{port}", fmt.Sprint(port)).Replace(template)
	if got := server.TunnelIngress(rig.dir, in); got != filled {
		t.Errorf("the CLI's:\n%v\nwant:\n%s", got, filled)
	}
	if _, err := asCloudflared(t, port, readFile(t, server.TunnelCAFile(rig.dir)), "cf.example.net", time.Now()); err != nil {
		t.Error(err)
	}
	// The running code-factory puts a deleted CA file back by itself, and the console says to restart the tunnel.
	if err := os.Remove(server.TunnelCAFile(rig.dir)); err != nil {
		t.Fatal(err)
	}
	rig.sw.Sync()
	readFile(t, server.TunnelCAFile(rig.dir))
	if n, _ := rig.get()["notice"].(string); !strings.Contains(n, "restart the tunnel") {
		t.Errorf("the notice: %q", n)
	}
}

// With the operator's own files, or no tunnel, there is no entry; a path YAML would misread is quoted.
func TestTunnelIngress(t *testing.T) {
	testharness.Parallel(t)
	in := config.Internet{Hostname: "cf.example.net", Port: 443, ListenPort: 8443, TrustForwardedFor: true}
	if got := server.TunnelIngress("/Users/me/a #1: x", in); !strings.Contains(got, `caPool: "/Users/me/a #1: x/tunnel-ca.pem"`) {
		t.Errorf("a path with a # and a colon:\n%s", got)
	}
	files, off, unnamed := in, in, in
	files.CertFile, files.KeyFile = "/c.pem", "/k.pem"
	off.TrustForwardedFor = false
	unnamed.Hostname = ""
	for name, in := range map[string]config.Internet{"own files": files, "no tunnel": off, "no hostname": unnamed} {
		if got := server.TunnelIngress("/d", in); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A remote device is told neither the CA file's path nor of a new CA.
func TestRemoteDeviceGetsNoTunnelPath(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"repos": [], "remote": {"lan": {"enabled": true}, "internet": {"enabled": true,
		"hostname": "cf.example.net", "listenPort": 8443, "trustForwardedFor": true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	rm.server.RemoteAccess = &server.RemoteSwitch{Cfg: cfg, Listener: &server.RemoteListener{Server: rm.server, Dir: rm.dir}}
	w := serve(rm.lan, rm.request("GET", "/api/remote-access"))
	var v map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
		t.Fatalf("%d %v", w.Code, err)
	}
	if v["tunnelIngress"] != nil || strings.Contains(w.Body.String(), rm.dir) || strings.Contains(w.Body.String(), ".pem") {
		t.Errorf("a remote GET: %s", w.Body)
	}
}
