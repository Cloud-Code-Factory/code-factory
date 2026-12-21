package server_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const internetName = "cf.example.net"

// writeCert writes a self-signed certificate for cf.example.net and its key to cert.pem and key.pem in dir, and
// returns the certificate, its serial number telling one from another.
func writeCert(t *testing.T, dir string, serial int64) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: internetName},
		DNSNames: []string{internetName}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kder, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		t.Fatal(err)
	}
	// A later write gets a later time, as a renewal does.
	at := time.Now().Add(time.Duration(serial) * time.Minute)
	for _, p := range []string{certPath, keyPath} {
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func remoteListener(t *testing.T) (*server.RemoteListener, string) {
	t.Helper()
	dir := t.TempDir()
	s := server.New(&config.Config{}, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))})
	l := &server.RemoteListener{Server: s, Dir: dir, Bind: "127.0.0.1"}
	t.Cleanup(l.Close)
	return l, dir
}

func internetConfig(port int, certDir string) config.Remote {
	r := config.Remote{LAN: config.LAN{Port: config.DefaultLANPort},
		Internet: config.Internet{Enabled: true, Hostname: internetName, Port: port}}
	if certDir != "" {
		r.Internet.CertFile, r.Internet.KeyFile = filepath.Join(certDir, "cert.pem"), filepath.Join(certDir, "key.pem")
	}
	return r
}

// handshake is the certificate the listener on port serves for name.
func handshake(t *testing.T, port int, name string) (*x509.Certificate, error) {
	t.Helper()
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", fmt.Sprintf("127.0.0.1:%d", port),
		&tls.Config{ServerName: name, InsecureSkipVerify: true})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.ConnectionState().PeerCertificates[0], nil
}

func TestInternetLevelRefusesToStartWithoutAHostnameOrItsCertificate(t *testing.T) {
	testharness.Parallel(t)
	missing := filepath.Join(t.TempDir(), "nowhere")
	for name, c := range map[string]struct {
		change func(*config.Remote)
		want   string
	}{
		"no hostname":        {func(r *config.Remote) { r.Internet.Hostname = "" }, "hostname"},
		"unreadable files":   {func(r *config.Remote) { r.Internet.CertFile, r.Internet.KeyFile = missing, missing }, "nowhere"},
		"a cert with no key": {func(r *config.Remote) { r.Internet.CertFile = missing }, "keyFile"},
		"a URL, not a name":  {func(r *config.Remote) { r.Internet.Hostname = "https://cf.example.net" }, "hostname"},
	} {
		l, _ := remoteListener(t)
		port := freePort(t)
		r := internetConfig(port, "")
		c.change(&r)
		err := l.Apply(r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if l.Level() != "" {
			t.Errorf("%s: level %q", name, l.Level())
		}
		if listening(port) {
			t.Errorf("%s: something listens", name)
		}
	}
}

// With cert files, it serves them over TLS only, by the hostname, to any peer with the remote token; a replaced
// file is served without a restart.
func TestInternetLevelServesTheCertFiles(t *testing.T) {
	testharness.Parallel(t)
	l, dir := remoteListener(t)
	certs := t.TempDir()
	first := writeCert(t, certs, 1)
	port := freePort(t)
	if err := l.Apply(internetConfig(port, certs)); err != nil {
		t.Fatal(err)
	}
	if l.Level() != "Internet" {
		t.Errorf("level %q", l.Level())
	}
	got, err := handshake(t, port, internetName)
	if err != nil || got.SerialNumber.Cmp(first.SerialNumber) != 0 {
		t.Fatalf("the certificate: %v %v", got, err)
	}

	// An API call through TLS, from the Mac (any peer will do), with the remote token.
	pool := x509.NewCertPool()
	pool.AddCert(first)
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
		},
	}}
	tok, _ := server.ReadRemoteToken(dir)
	get := func(host string) int {
		req, _ := http.NewRequest("GET", fmt.Sprintf("https://%s:%d/api/state", internetName, port), nil)
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+string(tok))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	// No passkey yet: locked, the remote token or not.
	if code := get(fmt.Sprintf("%s:%d", internetName, port)); code != http.StatusNotFound {
		t.Errorf("by the hostname, locked: %d", code)
	}
	if code := get(fmt.Sprintf("127.0.0.1:%d", port)); code != http.StatusForbidden {
		t.Errorf("by another name: %d", code)
	}

	// Plain HTTP to the port isn't served.
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/state", port))
	if err == nil {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || strings.Contains(string(body), "{") {
			t.Errorf("plain HTTP: %d %s", resp.StatusCode, body)
		}
	}

	// The remote link is https, by the hostname, with no token: a passkey signs in there.
	links, err := l.Links()
	if want := fmt.Sprintf("[{Internet https://%s:%d}]", internetName, port); err != nil || fmt.Sprint(links) != want {
		t.Errorf("links %v %v, want %s", links, err, want)
	}

	second := writeCert(t, certs, 2)
	got, err = handshake(t, port, internetName)
	if err != nil || got.SerialNumber.Cmp(second.SerialNumber) != 0 {
		t.Errorf("after replacing the files: %v %v", got.SerialNumber, err)
	}
}

// Without cert files it asks Let's Encrypt, for the hostname only: a handshake for any other name is refused before
// anything is asked of Let's Encrypt.
func TestInternetLevelUsesACMEForTheHostnameOnly(t *testing.T) {
	testharness.Parallel(t)
	l, dir := remoteListener(t)
	port := freePort(t)
	if err := l.Apply(internetConfig(port, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := handshake(t, port, "evil.example"); err == nil {
		t.Error("a handshake for another name")
	}
	m := server.ACMEManager(dir, internetName)
	if err := m.HostPolicy(context.Background(), "evil.example"); err == nil {
		t.Error("the host policy took another name")
	}
	if err := m.HostPolicy(context.Background(), internetName); err != nil {
		t.Errorf("the host policy refused the hostname: %v", err)
	}
	if links, _ := l.Links(); fmt.Sprint(links) != fmt.Sprintf("[{Internet https://%s:%d}]", internetName, port) {
		t.Errorf("links %v", links)
	}
}

// The link leaves out port 443.
func TestInternetLinkLeavesOut443(t *testing.T) {
	testharness.Parallel(t)
	if os.Getuid() != 0 {
		ln, err := net.Listen("tcp", "127.0.0.1:443")
		if err != nil {
			t.Skip("can't listen on 443 here")
		}
		ln.Close()
	}
	l, _ := remoteListener(t)
	if err := l.Apply(internetConfig(443, "")); err != nil {
		t.Skip(err)
	}
	if links, _ := l.Links(); fmt.Sprint(links) != "[{Internet https://"+internetName+"}]" {
		t.Errorf("links %v", links)
	}
}

// With both levels on, the LAN listener is as it was; an Internet level that can't start leaves the LAN one on.
func TestBothLevels(t *testing.T) {
	testharness.Parallel(t)
	l, dir := remoteListener(t)
	lan, internet := freePort(t), freePort(t)
	r := internetConfig(internet, "")
	r.LAN = config.LAN{Enabled: true, Port: lan}
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if l.Level() != "LAN and Internet" {
		t.Errorf("level %q", l.Level())
	}
	// Both links: the LAN one with the remote token, which signs a new LAN device in, then the Internet one with none.
	token, err := server.ReadRemoteToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	links, err := l.Links()
	if err != nil || len(links) != 2 || links[0].Level != config.LevelLAN ||
		!strings.HasPrefix(links[0].URL, "http://") || !strings.HasSuffix(links[0].URL, fmt.Sprintf(":%d/#token=%s", lan, token)) ||
		links[1] != (server.RemoteLink{Level: config.LevelInternet, URL: fmt.Sprintf("https://%s:%d", internetName, internet)}) {
		t.Errorf("links %v %v", links, err)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", lan))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden { // the Mac is no LAN peer
		t.Errorf("the LAN listener: %d", resp.StatusCode)
	}
	r.Internet.Hostname = ""
	if err := l.Apply(r); err == nil {
		t.Error("no hostname started")
	}
	if l.Level() != "LAN" {
		t.Errorf("level %q", l.Level())
	}
	if links, _ := l.Links(); len(links) != 1 || links[0].Level != config.LevelLAN || !strings.Contains(links[0].URL, "#token=") {
		t.Errorf("links %v", links)
	}
}

// A change of level (the menu bar's, or a reload) rebuilds the listeners, but not what they remember: an address
// blocked for wrong tokens stays blocked, and an address already signed in isn't announced again.
func TestApplyKeepsBlocksAndSeenAddresses(t *testing.T) {
	testharness.Parallel(t)
	l, dir := remoteListener(t)
	n := &notes{}
	l.Notify = n
	certs := t.TempDir()
	cert := writeCert(t, certs, 1)
	port := freePort(t)
	r := internetConfig(port, certs)
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
		},
	}}
	ps := &passkey.Store{Dir: dir}
	code, _ := ps.NewEnrollment()
	pk, _ := ps.AddPending(code, internetName, webauthn.Credential{ID: []byte("phone")}, "Safari", "203.0.113.9")
	if err := ps.Approve(pk.ID); err != nil {
		t.Fatal(err)
	}
	session, err := ps.SignIn(internetName, []byte("phone"), 1)
	if err != nil {
		t.Fatal(err)
	}
	do := func(req *http.Request) int {
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	signedIn := func() int {
		req, _ := http.NewRequest("GET", fmt.Sprintf("https://%s:%d/api/state", internetName, port), nil)
		req.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: session})
		return do(req)
	}
	badCode := func() int {
		req, _ := http.NewRequest("POST", fmt.Sprintf("https://%s:%d/api/passkey/enroll/begin", internetName, port),
			strings.NewReader(`{"code":"0123456789abcdef0123456789abcdef"}`))
		req.Header.Set("Origin", fmt.Sprintf("https://%s:%d", internetName, port))
		return do(req)
	}
	reapply := func() {
		t.Helper()
		r.AllowTerminal = !r.AllowTerminal
		if err := l.Apply(r); err != nil {
			t.Fatal(err)
		}
	}

	if code := signedIn(); code != http.StatusOK {
		t.Fatalf("signing in: %d", code)
	}
	reapply()
	if code := signedIn(); code != http.StatusOK {
		t.Fatalf("signing in after the change: %d", code)
	}
	time.Sleep(100 * time.Millisecond)
	if got := n.all(); len(got) != 1 {
		t.Errorf("notifications %q, want one", got)
	}

	for range 5 {
		badCode()
	}
	reapply()
	if code := signedIn(); code != http.StatusTooManyRequests {
		t.Errorf("a blocked address after the change: %d", code)
	}
}
