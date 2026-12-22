package testharness

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/relay"
)

// fakeRelay is the fake Code Factory Cloud's relay: a test CA, the tunnel's listener (TLS with a certificate from the
// CA, for 127.0.0.1) and the devices' listener (raw TCP, routed by SNI, never decrypted).
type fakeRelay struct {
	ca     *x509.Certificate
	caKey  *ecdsa.PrivateKey
	caPEM  []byte
	pool   *x509.CertPool
	tunnel net.Listener
	device net.Listener

	// Guarded by the Cloud's mu.
	tunnelTokens map[string]tunnelGrant // by tunnel token
	sessions     map[string]heldTunnel  // relay hostname → the tunnel that holds it
	refusals     []TunnelRefusal
	signFor      []string // the names certificates are signed for in place of the CSR's; nil: its own
	routeAny     bool
	refuse       string // the code the relay refuses tunnels with; "": none
	lapsed       bool
	hostnameOff  bool
	deviceFrom   netip.AddrPort   // the device address the PROXY headers name; zero: the device's own
	now          func() time.Time // the clock relay certificates' expiry is reckoned from; nil: time.Now
}

// tunnelGrant is what a tunnel token was issued for: a relay hostname, and the Mac (by its Code Factory Cloud token)
// that asked.
type tunnelGrant struct{ hostname, mac string }

// heldTunnel is an open tunnel and the Mac (by its Code Factory Cloud token) that opened it.
type heldTunnel struct {
	*yamux.Session
	mac string
}

// TunnelRefusal is one tunnel the relay refused: with which code, and when.
type TunnelRefusal struct {
	Code string
	At   time.Time
}

func startRelay(t *testing.T, c *Cloud) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "code-factory test relay CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(10 * 365 * 24 * time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(der)
	r := &fakeRelay{ca: ca, caKey: caKey, caPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pool: x509.NewCertPool(), tunnelTokens: map[string]tunnelGrant{}, sessions: map[string]heldTunnel{}}
	r.pool.AddCert(ca)

	// The relay's own certificate, for the tunnel: the Mac verifies it normally, against the test CA.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf, err := r.sign(&key.PublicKey, nil, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.tunnel = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf}, PrivateKey: key}},
		NextProtos: []string{relay.ALPN}})
	if r.device, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	c.relay = r
	go c.acceptTunnels()
	go c.acceptDevices()
	t.Cleanup(func() {
		r.tunnel.Close()
		r.device.Close()
		c.DropTunnel()
	})
}

// sign is a certificate from the test CA for pub, naming names and ips, PEM-less DER.
func (r *fakeRelay) sign(pub *ecdsa.PublicKey, names []string, ips []net.IP, until time.Time) ([]byte, error) {
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	cn := ""
	if len(names) > 0 {
		cn = names[0]
	}
	// From before now, whichever clock the test reckons expiry by (SetClock).
	notBefore := time.Now().Add(-time.Hour)
	if from := until.Add(-90*24*time.Hour - time.Hour); from.Before(notBefore) {
		notBefore = from
	}
	tmpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, DNSNames: names, IPAddresses: ips,
		NotBefore: notBefore, NotAfter: until, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	return x509.CreateCertificate(rand.Reader, tmpl, r.ca, pub, r.caKey)
}

// CAPool is the test CA the fake signs relay certificates with, and its relay's own: what a test's device trusts, and
// the Mac's RemoteListener.RelayRoots.
func (c *Cloud) CAPool() *x509.CertPool { return c.relay.pool }

// DeviceClient is a device on the Internet: an HTTPS client that trusts the test CA and reaches every name through
// the fake relay, as DNS would send the relay hostname there.
func (c *Cloud) DeviceClient() *http.Client {
	addr := c.relay.device.Addr().String()
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: c.relay.pool},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}}
}

// DialDevice dials the fake relay as a device, with TLS for name (cfg's other fields as given; its RootCAs the test CA
// unless set), and finishes the handshake.
func (c *Cloud) DialDevice(name string, cfg *tls.Config) (*tls.Conn, error) {
	if cfg == nil {
		cfg = &tls.Config{}
	}
	cfg = cfg.Clone()
	cfg.ServerName = name
	if cfg.RootCAs == nil {
		cfg.RootCAs = c.relay.pool
	}
	return tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", c.relay.device.Addr().String(), cfg)
}

// SignInMac signs the Mac whose folder is dir in to the fake, as a finished sign-in would: a live token in its token
// file. It sends no name, so the relay's refusals name it by the order Macs signed in: "Mac 1", "Mac 2".
func (c *Cloud) SignInMac(t *testing.T, dir string) string {
	t.Helper()
	c.mu.Lock()
	tok := c.newToken("")
	c.mu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, cloud.TokenFile), []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return tok
}

// SignCertificateFor makes the certificate endpoint sign for names in place of the hostname the request names, as a
// compromised or broken control plane might.
func (c *Cloud) SignCertificateFor(names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.relay.signFor = names
}

// RouteAnyName makes the relay route a device with any name in its SNI to a tunnel, so a test sees the Mac refuse a
// name itself.
func (c *Cloud) RouteAnyName() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.relay.routeAny = true
}

// DeviceFrom makes the relay's PROXY headers name addr as the device's address, as a device from there would.
func (c *Cloud) DeviceFrom(addr netip.AddrPort) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.relay.deviceFrom = addr
}

// Tunnels is how many relay tunnels are open.
func (c *Cloud) Tunnels() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, s := range c.relay.sessions {
		if !s.IsClosed() {
			n++
		}
	}
	return n
}

// DropTunnel drops every open relay tunnel, as a relay restart or a network drop does.
func (c *Cloud) DropTunnel() {
	c.mu.Lock()
	sessions := c.relay.sessions
	c.relay.sessions = map[string]heldTunnel{}
	c.mu.Unlock()
	for _, s := range sessions {
		_ = s.Close()
	}
}

// ExpireTunnelTokens expires every tunnel token issued so far: the relay refuses them from now on, as it does a token
// past its expiry, and only new tunnel credentials open a tunnel.
func (c *Cloud) ExpireTunnelTokens() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.relay.tunnelTokens = map[string]tunnelGrant{}
}

// SetClock makes relay certificates expire 90 days after now's time rather than the real one, so a test that moves the
// Mac's clock gets certificates that are fresh by it. They are valid from before the real time all the same, so a
// device on the real clock takes them.
func (c *Cloud) SetClock(now func() time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.relay.now = now
}

// RefuseTunnel makes the relay refuse tunnels with code (one of cloud's), or take them again with "".
func (c *Cloud) RefuseTunnel(code string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.relay.refuse = code
}

// TunnelRefusals are the tunnels the relay refused, in order.
func (c *Cloud) TunnelRefusals() []TunnelRefusal {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]TunnelRefusal(nil), c.relay.refusals...)
}

// LapseSubscription lapses the account's subscription: the relay endpoints answer subscription_lapsed, and the open
// tunnels drop.
func (c *Cloud) LapseSubscription() {
	c.mu.Lock()
	c.relay.lapsed = true
	c.mu.Unlock()
	c.DropTunnel()
}

// SwitchHostnameOff switches the relay hostname off, as abuse handling does: the relay endpoints answer hostname_off,
// and the open tunnels drop.
func (c *Cloud) SwitchHostnameOff() {
	c.mu.Lock()
	c.relay.hostnameOff = true
	c.mu.Unlock()
	c.DropTunnel()
}

// relayRefusal is the error the relay endpoints answer the account with, c.mu held; code "" when there's none.
func (c *Cloud) relayRefusal() (status int, code, message string) {
	switch {
	case !c.account.Relay || c.account.RelayHostname == "":
		return http.StatusForbidden, cloud.CodeNoRelay, "This Code Factory Cloud account doesn't include the relay."
	case c.relay.lapsed:
		return http.StatusPaymentRequired, cloud.CodeLapsed, "The Code Factory Cloud subscription has lapsed: renew it on the account page."
	case c.relay.hostnameOff:
		return http.StatusForbidden, cloud.CodeHostnameOff, "This relay hostname has been switched off: see the account page."
	}
	return 0, "", ""
}

func (c *Cloud) relayCertificate(w http.ResponseWriter, r *http.Request, _ string) {
	var req struct {
		CSR string `json:"csr"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		cloudError(w, http.StatusBadRequest, "bad_request", "the request isn't JSON")
		return
	}
	c.mu.Lock()
	status, code, msg := c.relayRefusal()
	hostname, signFor, now := c.account.RelayHostname, c.relay.signFor, c.relay.now
	c.mu.Unlock()
	if code != "" {
		cloudError(w, status, code, msg)
		return
	}
	block, _ := pem.Decode([]byte(req.CSR))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		cloudError(w, http.StatusBadRequest, "bad_request", "csr isn't a PEM certificate request")
		return
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		cloudError(w, http.StatusBadRequest, "bad_request", "csr doesn't parse or isn't signed")
		return
	}
	if len(csr.DNSNames) != 1 || csr.DNSNames[0] != hostname {
		cloudError(w, http.StatusBadRequest, "bad_request", "csr must name the relay hostname alone")
		return
	}
	pub, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		cloudError(w, http.StatusBadRequest, "bad_request", "csr's key isn't ECDSA")
		return
	}
	names := []string{hostname}
	if signFor != nil {
		names = signFor
	}
	from := time.Now()
	if now != nil {
		from = now()
	}
	until := from.Add(90 * 24 * time.Hour)
	der, err := c.relay.sign(pub, names, nil, until)
	if err != nil {
		cloudError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), c.relay.caPEM...)
	cloudJSON(w, http.StatusOK, map[string]any{"certificate": string(chain), "expires": until.UTC().Format(time.RFC3339)})
}

func (c *Cloud) tunnelCredentials(w http.ResponseWriter, _ *http.Request, mac string) {
	c.mu.Lock()
	status, code, msg := c.relayRefusal()
	tok := "tun_" + randomHex(20)
	if code == "" {
		c.relay.tunnelTokens[tok] = tunnelGrant{c.account.RelayHostname, mac}
	}
	c.mu.Unlock()
	if code != "" {
		cloudError(w, status, code, msg)
		return
	}
	cloudJSON(w, http.StatusOK, map[string]any{"address": c.relay.tunnel.Addr().String(), "token": tok, "expiresIn": 300})
}

func (c *Cloud) acceptTunnels() {
	for {
		conn, err := c.relay.tunnel.Accept()
		if err != nil {
			return
		}
		go c.serveTunnel(conn)
	}
}

// serveTunnel takes a Mac's tunnel: its token line, the answer, then a yamux session the relay opens streams on.
// The first Mac to open a tunnel keeps the relay hostname while that tunnel is open: another Mac's is refused with
// hostname_in_use, and only the same Mac's replaces it. Were the newest to win, two Macs would keep taking the hostname
// from each other, as one whose tunnel drops dials again.
func (c *Cloud) serveTunnel(conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	line, err := readLine(conn)
	if err != nil {
		conn.Close()
		return
	}
	tok, _ := strings.CutPrefix(line, "TOKEN ")
	c.mu.Lock()
	grant, ok := c.relay.tunnelTokens[tok]
	old, held := c.relay.sessions[grant.hostname]
	_, code, msg := c.relayRefusal()
	switch {
	case c.relay.refuse != "":
		code, msg = c.relay.refuse, "The relay refused the tunnel."
	case code == "" && !ok:
		code, msg = cloud.CodeSignedOut, "The tunnel token isn't one the relay issued."
	case code == "" && held && !old.IsClosed() && old.mac != grant.mac:
		code, msg = cloud.CodeHostnameInUse, "Your relay hostname is in use by "+c.macs[old.mac]+": turn the Relay level off there to use it on this Mac."
	}
	if code != "" {
		c.relay.refusals = append(c.relay.refusals, TunnelRefusal{Code: code, At: time.Now()})
		c.mu.Unlock()
		_, _ = io.WriteString(conn, "ERR "+code+" "+msg+"\n")
		conn.Close()
		return
	}
	// The tunnel routes devices before the Mac hears OK, as a relay's must: a device the test sends the moment the
	// Relay level is up (Dial returned) finds it, rather than racing this goroutine to the session map. The yamux
	// client writes nothing until it opens a stream, so nothing reaches the Mac ahead of the OK. c.mu is held from the
	// check to here, so of two Macs dialing at once only one gets the hostname.
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	sess, err := yamux.Client(conn, cfg)
	if err != nil {
		c.mu.Unlock()
		conn.Close()
		return
	}
	c.relay.sessions[grant.hostname] = heldTunnel{sess, grant.mac}
	c.mu.Unlock()
	if held {
		_ = old.Close()
	}
	if _, err := io.WriteString(conn, "OK\n"); err != nil {
		c.mu.Lock()
		if c.relay.sessions[grant.hostname].Session == sess {
			delete(c.relay.sessions, grant.hostname)
		}
		c.mu.Unlock()
		_ = sess.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})
}

// readLine reads up to a newline a byte at a time, so nothing after it is taken from conn.
func readLine(conn net.Conn) (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < 1024 {
		if _, err := io.ReadFull(conn, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(b), nil
		}
		b = append(b, one[0])
	}
	return "", errors.New("line too long")
}

func (c *Cloud) acceptDevices() {
	for {
		conn, err := c.relay.device.Accept()
		if err != nil {
			return
		}
		go c.routeDevice(conn)
	}
}

// routeDevice passes a device's connection to the tunnel for its SNI, without decrypting it: a stream, a PROXY v2
// header naming the device, then its bytes, the ClientHello read to find the name included. With no tunnel for the
// name the connection is closed.
func (c *Cloud) routeDevice(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	name, hello := peekSNI(conn)
	_ = conn.SetReadDeadline(time.Time{})
	c.mu.Lock()
	sess := c.relay.sessions[name].Session
	if sess == nil && c.relay.routeAny {
		for _, s := range c.relay.sessions {
			sess = s.Session
		}
	}
	from := c.relay.deviceFrom
	c.mu.Unlock()
	if sess == nil || sess.IsClosed() {
		return
	}
	stream, err := sess.OpenStream()
	if err != nil {
		return
	}
	defer stream.Close()
	if !from.IsValid() {
		from, _ = netip.ParseAddrPort(conn.RemoteAddr().String())
	}
	to, _ := netip.ParseAddrPort(conn.LocalAddr().String())
	if relay.WriteProxyHeader(stream, from, to) != nil {
		return
	}
	if _, err := stream.Write(hello); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(stream, conn); _ = stream.Close(); done <- struct{}{} }()
	go func() { _, _ = io.Copy(conn, stream); _ = conn.Close(); done <- struct{}{} }()
	<-done
}

// peekSNI reads a TLS ClientHello from conn and returns its server name and the bytes read, which go on as they came.
func peekSNI(conn net.Conn) (string, []byte) {
	rec := &recordingConn{Conn: conn}
	var name string
	errPeeked := errors.New("peeked")
	_ = tls.Server(rec, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		name = h.ServerName
		return nil, errPeeked
	}}).Handshake()
	return name, rec.read
}

// recordingConn keeps what is read from it, and writes nothing: the handshake that peeks the SNI sends no alert.
type recordingConn struct {
	net.Conn
	read []byte
}

func (r *recordingConn) Read(p []byte) (int, error) {
	n, err := r.Conn.Read(p)
	r.read = append(r.read, p[:n]...)
	return n, err
}

func (r *recordingConn) Write(p []byte) (int, error) { return len(p), nil }
