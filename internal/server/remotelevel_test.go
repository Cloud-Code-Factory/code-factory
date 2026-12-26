package server_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// handedIn is a listener the test opens itself and hands to the remote listener, as a relay tunnel would hand it its
// streams. With device set, each connection it accepts carries that device's address itself.
type handedIn struct {
	net.Listener
	mu     sync.Mutex
	device netip.Addr
}

func (h *handedIn) setDevice(a netip.Addr) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.device = a
}

func (h *handedIn) Accept() (net.Conn, error) {
	c, err := h.Listener.Accept()
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.device.IsValid() {
		return deviceConn{Conn: c, addr: h.device}, nil
	}
	return c, nil
}

// deviceConn is a connection that names its device's address, as a relay stream's PROXY header does.
type deviceConn struct {
	net.Conn
	addr netip.Addr
}

func (c deviceConn) DeviceAddr() netip.Addr { return c.addr }

var _ server.DeviceConn = deviceConn{}

// handedLevel serves an Internet-like level for cf.example.net, over TLS, from a listener the test opened on
// loopback, behind a guard that trusts X-Forwarded-For (so only the connection's own address can keep the header
// out). It returns the listener, a client that dials it for each request, and the passkey store.
func handedLevel(t *testing.T) (*handedIn, *http.Client, *passkey.Store) {
	t.Helper()
	l, dir := remoteListener(t)
	certDir := t.TempDir()
	writeCert(t, certDir, 1)
	cert, err := tls.LoadX509KeyPair(filepath.Join(certDir, "cert.pem"), filepath.Join(certDir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := &handedIn{Listener: raw}
	g := &server.RemoteGuard{Port: 443, Hostname: internetName, Dir: dir, TrustForwardedFor: true}
	srv := l.ServeLevel("Handed", ln, g, &tls.Config{Certificates: []tls.Certificate{cert}})
	t.Cleanup(func() { _ = srv.Close() })
	addr := raw.Addr().String()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true, // a connection per request, so each takes the device address set before it
		TLSClientConfig:   &tls.Config{ServerName: internetName, InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}}}
	return ln, client, &passkey.Store{Dir: dir}
}

func handedRequest(t *testing.T, c *http.Client, method, path, session string, set func(*http.Request)) (int, string) {
	t.Helper()
	body := strings.NewReader("")
	if method == http.MethodPost {
		body = strings.NewReader(`{"code":"0123456789abcdef0123456789abcdef"}`)
	}
	r, err := http.NewRequest(method, "https://"+internetName+path, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Origin", "https://"+internetName)
	r.Header.Set("Content-Type", "application/json")
	if session != "" {
		r.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: session})
	}
	if set != nil {
		set(r)
	}
	resp, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// A level served from a listener handed in, not a port the remote listener opened: a request through it reaches the
// guard (the wrong name is refused, no session is refused) and, signed in, the console, which knows it is remote.
func TestALevelServesFromAListenerHandedIn(t *testing.T) {
	testharness.Parallel(t)
	_, c, store := handedLevel(t)
	code, err := store.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.AddPending(code, internetName, webauthn.Credential{ID: []byte("cred")}, "Safari", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	session, _, err := store.SignIn(internetName, []byte("cred"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := handedRequest(t, c, "GET", "/api/state", "", func(r *http.Request) { r.Host = "other.example.net" }); code != http.StatusForbidden {
		t.Errorf("another name: %d %s", code, body)
	}
	if code, body := handedRequest(t, c, "GET", "/api/state", "", nil); code != http.StatusUnauthorized {
		t.Errorf("no passkey session: %d %s", code, body)
	}
	code2, body := handedRequest(t, c, "GET", "/api/state", session, nil)
	if code2 != http.StatusOK {
		t.Fatalf("signed in: %d %s", code2, body)
	}
	var st struct {
		Remote struct {
			Remote bool `json:"remote"`
		} `json:"remote"`
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil || !st.Remote.Remote {
		t.Errorf("the console's state: %v %s", err, body)
	}
}

// A connection that carries its device's address: the failed sign-in block counts that address, and X-Forwarded-For
// changes nothing, though the guard trusts it and the connection comes from loopback.
func TestAConnectionsOwnDeviceAddressCounts(t *testing.T) {
	testharness.Parallel(t)
	ln, c, _ := handedLevel(t)
	stranger, other := netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("198.51.100.7")
	xff := func(a netip.Addr) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("X-Forwarded-For", a.String()) }
	}
	ln.setDevice(stranger)
	for i := range 5 {
		// Each forges another address in the header, so only the connection's own one can gather the strikes.
		forged := netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)})
		if code, body := handedRequest(t, c, "POST", "/api/passkey/enroll/begin", "", xff(forged)); code != http.StatusForbidden {
			t.Fatalf("attempt %d: %d %s", i+1, code, body)
		}
	}
	if code, _ := handedRequest(t, c, "POST", "/api/passkey/enroll/begin", "", xff(other)); code != http.StatusTooManyRequests {
		t.Errorf("the stranger, forging yet another address: %d, want 429", code)
	}
	// Naming the blocked stranger in the header blocks nobody else.
	ln.setDevice(other)
	if code, _ := handedRequest(t, c, "POST", "/api/passkey/enroll/begin", "", xff(stranger)); code != http.StatusForbidden {
		t.Errorf("another device, naming the stranger in the header: %d, want 403", code)
	}
}

// The public hostname, where passkeys sign in, has one answer: the Internet level's address while it listens, which
// its remote link names, and without the port, the hostname passkeys and push subscriptions are bound to. Off, none.
func TestThePublicHostIsTheInternetLevels(t *testing.T) {
	testharness.Parallel(t)
	l, _ := remoteListener(t)
	if l.PublicHost() != "" || l.PublicHostname() != "" {
		t.Errorf("off: %q %q", l.PublicHost(), l.PublicHostname())
	}
	certDir := t.TempDir()
	writeCert(t, certDir, 1)
	port := freePort(t)
	r := internetConfig(port, certDir)
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	want := internetName + ":" + strconv.Itoa(port)
	if l.PublicHost() != want || l.PublicHostname() != internetName || server.PublicAddress(r) != want {
		t.Errorf("on: %q %q %q, want %q", l.PublicHost(), l.PublicHostname(), server.PublicAddress(r), want)
	}
	if links, _ := l.Links(); len(links) != 1 || links[0].URL != "https://"+want {
		t.Errorf("links %v", links)
	}
	r.Internet.Enabled = false
	if server.PublicAddress(r) != "" {
		t.Errorf("the Internet level off: %q", server.PublicAddress(r))
	}
}
