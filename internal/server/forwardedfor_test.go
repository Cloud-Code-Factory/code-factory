package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// tunnelled is the Internet level as a tunnel on the Mac reaches it, trusting X-Forwarded-For or not.
func tunnelled(t *testing.T, trust bool) *inet {
	t.Helper()
	in := startInternet(t, 443, false)
	in.guard.TrustForwardedFor = trust
	return in
}

// badEnroll is a failed enrollment attempt (a code that is no link's) from loopback, with headers set by set: its
// status. It counts against the client address, as a bad token does.
func badEnroll(in *inet, set func(http.Header)) int {
	r := in.request("POST", "/api/passkey/enroll/begin", "")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Body = ioNopCloser(`{"code":"0123456789abcdef0123456789abcdef"}`)
	r.Header.Set("Content-Type", "application/json")
	set(r.Header)
	return serve(in.h, r).Code
}

func forwarded(xff string) func(http.Header) {
	return func(h http.Header) { h.Set("X-Forwarded-For", xff) }
}

// strikeOut sends five failed attempts with set's headers, each refused but not yet blocked.
func strikeOut(t *testing.T, in *inet, set func(http.Header)) {
	t.Helper()
	for i := range 5 {
		if code := badEnroll(in, set); code != http.StatusForbidden {
			t.Fatalf("attempt %d: %d, want 403", i+1, code)
		}
	}
}

// With the setting on, the lockout falls on the address the tunnel forwards, the last X-Forwarded-For entry: one
// stranger's failures don't lock out everyone else coming through the same tunnel.
func TestForwardedForBlocksTheClientAddress(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	strikeOut(t, in, forwarded("203.0.113.5"))
	for xff, want := range map[string]int{
		"203.0.113.5":              http.StatusTooManyRequests,
		"1.2.3.4, 203.0.113.5":     http.StatusTooManyRequests, // the last entry is the one the tunnel added
		"1.2.3.4 ,  203.0.113.5  ": http.StatusTooManyRequests,
		"203.0.113.5, 1.2.3.4":     http.StatusForbidden,
		"198.51.100.7":             http.StatusForbidden,
	} {
		if code := badEnroll(in, forwarded(xff)); code != want {
			t.Errorf("X-Forwarded-For %q: %d, want %d", xff, code, want)
		}
	}
	// Nor is the tunnel itself blocked: a request with no header is counted against the peer, which has no strikes.
	if code := badEnroll(in, func(http.Header) {}); code != http.StatusForbidden {
		t.Errorf("no header: %d", code)
	}
}

// Several X-Forwarded-For headers: the last entry of the last one.
func TestForwardedForTakesTheLastHeaderLine(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	strikeOut(t, in, forwarded("203.0.113.5"))
	if code := badEnroll(in, func(h http.Header) {
		h.Add("X-Forwarded-For", "198.51.100.7")
		h.Add("X-Forwarded-For", "10.0.0.1, 203.0.113.5")
	}); code != http.StatusTooManyRequests {
		t.Errorf("two header lines: %d, want 429", code)
	}
}

// With the setting on but no header, or a last entry that isn't an address, the peer address counts.
func TestForwardedForFallsBackToThePeer(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	strikeOut(t, in, func(http.Header) {})
	for xff, want := range map[string]int{
		"":                        http.StatusTooManyRequests,
		"not-an-address":          http.StatusTooManyRequests,
		"203.0.113.5, unknown":    http.StatusTooManyRequests,
		"203.0.113.5,":            http.StatusTooManyRequests,
		"198.51.100.7":            http.StatusForbidden,
		"[2001:db8::1]:443":       http.StatusTooManyRequests, // with a port, it isn't an address alone
		"2001:db8::1":             http.StatusForbidden,
		"::ffff:127.0.0.1":        http.StatusTooManyRequests, // the peer's own address, mapped
		"203.0.113.5, 127.0.0.1 ": http.StatusTooManyRequests,
	} {
		set := forwarded(xff)
		if xff == "" {
			set = func(http.Header) {}
		}
		if code := badEnroll(in, set); code != want {
			t.Errorf("X-Forwarded-For %q: %d, want %d", xff, code, want)
		}
	}
}

// With the setting off, X-Forwarded-For means nothing: the peer is counted.
func TestForwardedForIsIgnoredWhenOff(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, false)
	for i := range 5 {
		if code := badEnroll(in, forwarded(fmt.Sprintf("203.0.113.%d", i+1))); code != http.StatusForbidden {
			t.Fatalf("attempt %d: %d", i+1, code)
		}
	}
	if code := badEnroll(in, forwarded("198.51.100.7")); code != http.StatusTooManyRequests {
		t.Errorf("another forwarded address from the same peer: %d, want 429", code)
	}
}

// Cf-Connecting-IP and X-Real-IP are never read: X-Forwarded-For is the one rule for every proxy.
func TestOtherForwardingHeadersAreIgnored(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	for i := range 5 {
		if code := badEnroll(in, func(h http.Header) {
			h.Set("X-Forwarded-For", "198.51.100.7")
			h.Set("Cf-Connecting-IP", fmt.Sprintf("203.0.113.%d", i+1))
			h.Set("X-Real-IP", fmt.Sprintf("192.0.2.%d", i+1))
		}); code != http.StatusForbidden {
			t.Fatalf("attempt %d: %d", i+1, code)
		}
	}
	if code := badEnroll(in, forwarded("198.51.100.7")); code != http.StatusTooManyRequests {
		t.Errorf("the forwarded address: %d, want 429", code)
	}
	// Without X-Forwarded-For, the peer counts, whatever the others say.
	if code := badEnroll(in, func(h http.Header) {
		h.Set("Cf-Connecting-IP", "198.51.100.7")
		h.Set("X-Real-IP", "198.51.100.7")
	}); code != http.StatusForbidden {
		t.Errorf("Cf-Connecting-IP and X-Real-IP alone: %d, want 403 (the peer, not blocked)", code)
	}
}

// Forwarding headers never decide admission: a bad Host or Origin is refused whatever they say, and at the LAN level
// the peer alone decides, the setting or not.
func TestForwardedForNeverAdmits(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	in.enroll(t, "phone")
	session := in.signIn(t, "phone")
	spoof := func(r *http.Request) {
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
		r.Header.Set("Cf-Connecting-IP", "192.168.1.20")
	}
	for name, change := range map[string]func(*http.Request){
		"another name":       func(r *http.Request) { r.Host = "evil.example" },
		"a loopback address": func(r *http.Request) { r.Host = "127.0.0.1:443" },
		"another site":       func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"a plain http site":  func(r *http.Request) { r.Header.Set("Origin", "http://cf.example.net") },
	} {
		r := in.request("GET", "/api/state", session)
		spoof(r)
		change(r)
		if w := serve(in.h, r); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, w.Code)
		}
	}
	// And no session is a session, whatever the address.
	r := in.request("GET", "/api/state", "")
	spoof(r)
	if w := serve(in.h, r); w.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d, want 401", w.Code)
	}

	rm := startRemote(t, false)
	lan := &server.RemoteGuard{Port: 7391, Dir: rm.dir, Hosts: func() []string { return []string{"192.168.1.10"} },
		TrustForwardedFor: true}
	req := httptestRequest("GET", "/api/state", "192.168.1.10:7391")
	req.RemoteAddr = "203.0.113.9:50000"
	req.Header.Set("X-Forwarded-For", "192.168.1.20")
	req.Header.Set("Authorization", "Bearer "+rm.remoteToken)
	if w := serve(rm.server.RemoteHandler(lan), req); w.Code != http.StatusForbidden {
		t.Errorf("a public peer at the LAN level with a LAN X-Forwarded-For: %d, want 403", w.Code)
	}
}

// Sign-in shares: two devices behind the same tunnel hold a share each, so one beginning sign-ins over and over
// doesn't push out the other's.
func TestForwardedForSplitsSignInShares(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	in.enroll(t, "phone")
	begin := func(xff string) string {
		in.tunnel = xff
		w := serve(in.h, in.request("POST", "/api/passkey/login/begin", ""))
		if w.Code != http.StatusOK {
			t.Fatalf("begin from %s: %d", xff, w.Code)
		}
		var c ceremony
		if err := jsonDecode(w.Body, &c); err != nil {
			t.Fatal(err)
		}
		return c.Ceremony
	}
	mine := begin("203.0.113.5")
	for range 10 {
		begin("198.51.100.7")
	}
	in.tunnel = "203.0.113.5"
	r := in.request("POST", "/api/passkey/login/finish?ceremony="+mine, "")
	r.Body = ioNopCloser("{}")
	w := serve(in.h, r)
	if strings.Contains(w.Body.String(), "lapsed") {
		t.Errorf("another device behind the tunnel pushed out this one's sign-in: %d %s", w.Code, w.Body)
	}
}

// The passkey list and the new-device notice name the forwarded address, not the tunnel's loopback one.
func TestForwardedForNamesTheDevice(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	f.guard.TrustForwardedFor = true
	sent := &notes{}
	f.guard.Notify = sent
	f.tunnel = "203.0.113.5"
	phone := newAuthenticator(t, "https://cf.example.net")
	id, code := f.register(phone, f.enrollLink())
	if code != http.StatusOK {
		t.Fatalf("register: %d", code)
	}
	if err := f.passkeys.Approve(id); err != nil {
		t.Fatal(err)
	}
	list, _ := f.passkeys.List()
	if len(list) != 1 || list[0].Address != "203.0.113.5" {
		t.Errorf("the passkey's address: %+v", list)
	}
	ck, code := f.login(phone)
	if code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	if w := serve(f.h, f.request("GET", "/api/state", ck.Value)); w.Code != http.StatusOK {
		t.Fatalf("state: %d", w.Code)
	}
	// The passkey's approval notice comes first: wait for the new-device one itself.
	signedIn := func() bool {
		for _, n := range sent.all() {
			if strings.Contains(n, "a new device signed in") {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(5 * time.Second)
	for !signedIn() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var found bool
	for _, n := range sent.all() {
		if strings.Contains(n, "a new device signed in") {
			found = strings.Contains(n, "203.0.113.5")
			if !found {
				t.Errorf("the notice: %s", n)
			}
		}
	}
	if !found {
		t.Errorf("no new-device notice naming 203.0.113.5: %q", sent.all())
	}
}

// With the setting on, the Internet level listens on loopback only: only a tunnel on the Mac reaches it, so nobody
// else can send it an X-Forwarded-For.
func TestForwardedForListensOnLoopbackOnly(t *testing.T) {
	testharness.Parallel(t)
	l, _ := remoteListener(t)
	l.Bind = "" // every interface, as the app runs it
	certs := t.TempDir()
	writeCert(t, certs, 1)
	port := freePort(t)
	r := internetConfig(port, certs)
	r.Internet.TrustForwardedFor = true
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if _, err := handshake(t, port, internetName); err != nil {
		t.Fatalf("not on 127.0.0.1: %v", err)
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("[::1]:%d", port), time.Second); err == nil {
		c.Close()
	} else if ln, lerr := net.Listen("tcp", "[::1]:0"); lerr == nil {
		ln.Close()
		t.Errorf("not on ::1: %v", err)
	}
	// The LAN's IPv4 addresses: an IPv6 link-local one needs its zone to dial.
	var lan []string
	for _, ip := range server.LANAddrs() {
		if ip.Is4() {
			lan = append(lan, ip.String())
		}
	}
	for _, ip := range lan {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, fmt.Sprint(port)), time.Second)
		if err == nil {
			c.Close()
			t.Errorf("reachable at %s", ip)
		}
	}

	// Turned off, it listens on every interface again.
	r.Internet.TrustForwardedFor = false
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	for _, ip := range lan {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, fmt.Sprint(port)), time.Second)
		if err != nil {
			t.Errorf("off, not reachable at %s: %v", ip, err)
			continue
		}
		c.Close()
	}
	if len(lan) == 0 {
		t.Log("no LAN address here: only loopback checked")
	}
}

// The setting is a remote change like the others: the console's settings carry it, it never narrows (turning it on
// trusts a header; turning it off moves the listener back to every interface), and the confirmation names it.
func TestForwardedForIsAPendingChange(t *testing.T) {
	testharness.Parallel(t)
	certs := t.TempDir()
	writeCert(t, certs, 1)
	cur := config.Remote{Internet: config.Internet{Enabled: true, Hostname: internetName, Port: 443, ListenPort: 8443,
		CertFile: filepath.Join(certs, "cert.pem"), KeyFile: filepath.Join(certs, "key.pem")}}
	s := server.SettingsOf(cur)
	if s.TrustForwardedFor {
		t.Fatal("on by default")
	}
	s.TrustForwardedFor = true
	ch, err := server.PlanRemoteChange(cur, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ch.Remote.Internet.TrustForwardedFor || !ch.To.TrustForwardedFor || ch.From.TrustForwardedFor {
		t.Errorf("the change: %+v", ch)
	}
	if server.Narrows(cur, ch.Remote) {
		t.Error("turning it on narrows")
	}
	if server.Narrows(ch.Remote, cur) {
		t.Error("turning it off narrows")
	}
	if d := ch.Describe(); !strings.Contains(d, "Client address from X-Forwarded-For: not trusted → trusted") {
		t.Errorf("described:\n%s", d)
	}
}

func jsonDecode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }

// A zoned IPv6 entry counts as the same device as the unzoned one, and a loopback or unspecified entry (which every
// device behind the tunnel would share) falls back to the peer.
func TestForwardedForDropsTheZoneAndSharedAddresses(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	strikeOut(t, in, forwarded("fe80::1%en0"))
	if code := badEnroll(in, forwarded("fe80::1")); code != http.StatusTooManyRequests {
		t.Errorf("the unzoned form of a blocked zoned address: %d, want 429", code)
	}
	if code := badEnroll(in, forwarded("fe80::1%en1")); code != http.StatusTooManyRequests {
		t.Errorf("another zone of a blocked address: %d, want 429", code)
	}

	in = tunnelled(t, true)
	strikeOut(t, in, func(http.Header) {}) // the peer, 127.0.0.1
	for _, xff := range []string{"::1", "127.0.0.2", "0.0.0.0", "::", "203.0.113.5, ::1"} {
		if code := badEnroll(in, forwarded(xff)); code != http.StatusTooManyRequests {
			t.Errorf("X-Forwarded-For %q: %d, want 429 (the peer's)", xff, code)
		}
	}
}

// A config file edited by hand with trustForwardedFor and no certificate files keeps the Internet level off, saying
// why, as the console's settings refuse it: Let's Encrypt could never reach a loopback-only listener.
func TestForwardedForNeedsCertFilesWhenApplied(t *testing.T) {
	testharness.Parallel(t)
	l, _ := remoteListener(t)
	port := freePort(t)
	r := internetConfig(port, "")
	r.Internet.TrustForwardedFor = true
	err := l.Apply(r)
	if err == nil || !strings.Contains(err.Error(), "trustForwardedFor needs certFile and keyFile") {
		t.Errorf("applied: %v", err)
	}
	if l.Level() != "" {
		t.Errorf("level %q", l.Level())
	}
	if !strings.Contains(l.Err(), "trustForwardedFor") {
		t.Errorf("the status: %q", l.Err())
	}
}

// A loopback address the Internet level can't listen on (::1 on a Mac without IPv6) is left out, and the status says
// so, so a tunnel pointed at it isn't refused with nothing to say why.
// Serial: it swaps the package's loopbackBind, which parallel tests read.
func TestForwardedForSaysWhichAddressItLeftOut(t *testing.T) {
	defer server.SetLoopbackBind([]string{"127.0.0.1", "192.0.2.1"})() // TEST-NET: never this machine's
	l, _ := remoteListener(t)
	certs := t.TempDir()
	writeCert(t, certs, 1)
	port := freePort(t)
	r := internetConfig(port, certs)
	r.Internet.TrustForwardedFor = true
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if l.Level() != config.LevelInternet || l.Err() != "" {
		t.Fatalf("level %q, error %q", l.Level(), l.Err())
	}
	want := fmt.Sprintf("doesn't listen on 192.0.2.1:%d", port)
	if n := l.Notice(); !strings.Contains(n, want) || !strings.Contains(n, fmt.Sprintf("127.0.0.1:%d", port)) {
		t.Errorf("the notice: %q", n)
	}
	// Turned off, the listener binds as before and the notice goes.
	r.Internet.TrustForwardedFor = false
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if n := l.Notice(); n != "" {
		t.Errorf("after turning it off: %q", n)
	}
}

// The console's Remote access settings show both: a hand-edited block with no certificate files says why the
// Internet level is off, and a left-out loopback address says which.
// Serial: it swaps the package's loopbackBind, which parallel tests read.
func TestForwardedForProblemsReachTheConsole(t *testing.T) {
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	next := rig.sw.Cfg.RemoteAccess()
	next.Internet = config.Internet{Enabled: true, Hostname: "cf.example.net", Port: freePort(t), TrustForwardedFor: true}
	if err := rig.sw.SetRemote(next); err == nil {
		t.Error("no error")
	}
	if e, _ := rig.get()["error"].(string); !strings.Contains(e, "trustForwardedFor needs certFile and keyFile") {
		t.Errorf("the console's error: %v", rig.get())
	}

	defer server.SetLoopbackBind([]string{"127.0.0.1", "192.0.2.1"})()
	certs := t.TempDir()
	writeCert(t, certs, 1)
	next.Internet.CertFile, next.Internet.KeyFile = filepath.Join(certs, "cert.pem"), filepath.Join(certs, "key.pem")
	if err := rig.sw.SetRemote(next); err != nil {
		t.Fatal(err)
	}
	v := rig.get()
	if n, _ := v["notice"].(string); !strings.Contains(n, "192.0.2.1") || v["error"] != nil {
		t.Errorf("the console's view: %v", v)
	}
}

// With the setting on, an IPv6 client's network is worked out from the forwarded address: failures from one /64
// block all of it, not the tunnel, and not another /64.
func TestForwardedForBlocksTheClientsIPv6Network(t *testing.T) {
	testharness.Parallel(t)
	in := tunnelled(t, true)
	for i := range 5 {
		if code := badEnroll(in, forwarded(fmt.Sprintf("2001:db8:5:6::%x", i+1))); code != http.StatusForbidden {
			t.Fatalf("attempt %d: %d, want 403", i+1, code)
		}
	}
	for xff, want := range map[string]int{
		"2001:db8:5:6::99": http.StatusTooManyRequests,
		"2001:db8:5:7::1":  http.StatusForbidden,
		"203.0.113.5":      http.StatusForbidden,
	} {
		if code := badEnroll(in, forwarded(xff)); code != want {
			t.Errorf("X-Forwarded-For %q: %d, want %d", xff, code, want)
		}
	}
	if code := badEnroll(in, func(http.Header) {}); code != http.StatusForbidden {
		t.Errorf("no header: %d", code)
	}
}
