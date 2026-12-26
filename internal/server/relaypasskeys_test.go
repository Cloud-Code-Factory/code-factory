package server_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/push"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// relayOrigin is the page's origin at the relay hostname, as a device's browser sends it.
const relayOrigin = "https://" + relayName

// relayDevice is a phone on the Internet reaching the console at the relay hostname through the fake relay, as its
// browser would: the page's Origin, a phone's User-Agent, and its passkey session's cookie once it has one.
type relayDevice struct {
	t       *testing.T
	rig     *relayRig
	session string
	// header are extra request headers, such as a forged X-Forwarded-For.
	header http.Header
}

func (rig *relayRig) phone(t *testing.T) *relayDevice {
	return &relayDevice{t: t, rig: rig, header: http.Header{}}
}

// call is one request from the device: its status and body.
func (d *relayDevice) call(method, path, body string) (int, []byte, *http.Response) {
	d.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, "https://"+relayName+path, r)
	if err != nil {
		d.t.Fatal(err)
	}
	req.Header.Set("Origin", relayOrigin)
	req.Header.Set("User-Agent", phoneUA)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range d.header {
		req.Header[k] = v
	}
	if d.session != "" {
		req.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: d.session})
	}
	client := d.rig.fake.DeviceClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		d.t.Fatalf("%s %s through the relay: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp
}

// register opens the enrollment link's code on the device and makes a passkey with a: the pending passkey's ID, or
// the status that refused it.
func (d *relayDevice) register(a *authenticator, code string) (string, int) {
	d.t.Helper()
	st, b, _ := d.call("POST", "/api/passkey/enroll/begin", `{"code":"`+code+`"}`)
	if st != http.StatusOK {
		return "", st
	}
	var c ceremony
	if err := json.Unmarshal(b, &c); err != nil {
		d.t.Fatal(err)
	}
	st, b, _ = d.call("POST", "/api/passkey/enroll/finish?ceremony="+c.Ceremony, string(a.create(d.t, c)))
	if st != http.StatusOK {
		return "", st
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b, &out)
	return out.ID, st
}

// login signs in with a, keeping the session it gets: the status.
func (d *relayDevice) login(a *authenticator) int {
	d.t.Helper()
	st, b, _ := d.call("POST", "/api/passkey/login/begin", "")
	if st != http.StatusOK {
		return st
	}
	var c ceremony
	if err := json.Unmarshal(b, &c); err != nil {
		d.t.Fatal(err)
	}
	uid, _ := d.rig.passkeys.UserID()
	st, _, resp := d.call("POST", "/api/passkey/login/finish?ceremony="+c.Ceremony, string(a.get(d.t, c, uid)))
	if st != http.StatusOK {
		return st
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == server.SessionCookie {
			d.session = ck.Value
		}
	}
	return st
}

// mac is a call to the Mac's own console, on loopback with the local token.
func (rig *relayRig) mac(t *testing.T, method, path, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, rig.local.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	req.Header.Set("Origin", "http://127.0.0.1:7390")
	req.Header.Set("Content-Type", "application/json")
	req.Host = "127.0.0.1:7390"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// enrollLink is Add a passkey on the Mac's console: the link's code, which must be for the relay hostname.
func (rig *relayRig) enrollLink(t *testing.T) string {
	t.Helper()
	st, b := rig.mac(t, "POST", "/api/passkeys/enroll", "")
	if st != http.StatusOK {
		t.Fatalf("Add a passkey: %d %s", st, b)
	}
	var got struct {
		Link string `json:"link"`
	}
	_ = json.Unmarshal(b, &got)
	code, ok := strings.CutPrefix(got.Link, relayOrigin+"/enroll#")
	if !ok {
		t.Fatalf("the enrollment link %q isn't the relay hostname's", got.Link)
	}
	return code
}

// relayOn is a Mac signed in to the fake with the Relay level on (the config's remote block extra, as startRelay).
func relayOn(t *testing.T, extra string) *relayRig {
	t.Helper()
	rig := startRelay(t, relayAccount, extra)
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	return rig
}

// A device signs in at the relay hostname as at the Internet level, end to end through the relay: an enrollment link
// from the Mac's console, the passkey approved on the Mac by its ID, sign-in, the console, sign-out on the device,
// Sign out its devices and Revoke on the Mac.
func TestRelayLevelPasskeyEndToEnd(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	d := rig.phone(t)
	if st, _, _ := d.call("GET", "/api/state", ""); st != http.StatusNotFound {
		t.Fatalf("before any passkey: %d, want 404", st)
	}
	if st, b, _ := d.call("GET", "/enroll", ""); st != http.StatusOK || !strings.Contains(string(b), relayName) {
		t.Fatalf("the enroll page: %d %s", st, b)
	}
	phone := newAuthenticator(t, relayOrigin)
	id, st := d.register(phone, rig.enrollLink(t))
	if st != http.StatusOK || id == "" {
		t.Fatalf("register: %d", st)
	}
	if st := d.login(phone); st == http.StatusOK {
		t.Fatal("signed in before the Mac approved the passkey")
	}
	list, err := rig.passkeys.List()
	if err != nil || len(list) != 1 || list[0].ID != id || list[0].Hostname != relayName || list[0].Approved {
		t.Fatalf("the Mac's passkeys: %+v, %v", list, err)
	}
	if err := rig.passkeys.Approve(id); err != nil { // the menu bar or `code-factory remote approve`, by the ID
		t.Fatal(err)
	}
	if st := d.login(phone); st != http.StatusOK {
		t.Fatalf("sign in: %d", st)
	}
	if st, b, _ := d.call("GET", "/api/state", ""); st != http.StatusOK {
		t.Fatalf("the console signed in: %d %s", st, b)
	}

	// Sign out on the device.
	if st, _, _ := d.call("POST", "/api/passkey/signout", ""); st != http.StatusOK {
		t.Fatalf("sign out: %d", st)
	}
	if st, _, _ := d.call("GET", "/api/state", ""); st != http.StatusUnauthorized {
		t.Errorf("after sign-out: %d, want 401", st)
	}
	// Sign out its devices, on the Mac.
	if st := d.login(phone); st != http.StatusOK {
		t.Fatalf("sign in again: %d", st)
	}
	if st, b := rig.mac(t, "POST", "/api/passkeys/signout", `{"id":"`+id+`"}`); st != http.StatusOK {
		t.Fatalf("Sign out its devices: %d %s", st, b)
	}
	if st, _, _ := d.call("GET", "/api/state", ""); st != http.StatusUnauthorized {
		t.Errorf("after Sign out its devices: %d, want 401", st)
	}
	// Revoke, on the Mac.
	if st := d.login(phone); st != http.StatusOK {
		t.Fatalf("sign in once more: %d", st)
	}
	if st, b := rig.mac(t, "POST", "/api/passkeys/revoke", `{"id":"`+id+`"}`); st != http.StatusOK {
		t.Fatalf("revoke: %d %s", st, b)
	}
	if st, _, _ := d.call("GET", "/api/state", ""); st == http.StatusOK {
		t.Errorf("after revoke: %d", st)
	}
	if st := d.login(phone); st == http.StatusOK {
		t.Error("a revoked passkey signed in")
	}
}

// enrollDirect adds an approved passkey for hostname made by a, as a device and then the menu bar would.
func enrollDirect(t *testing.T, rig *relayRig, a *authenticator, hostname string) string {
	t.Helper()
	code, err := rig.passkeys.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	p, err := rig.passkeys.AddPending(code, hostname, webauthn.Credential{ID: a.id, PublicKey: a.coseKey(t),
		AttestationType: "none"}, "Safari on iPhone", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.passkeys.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// Passkeys belong to their hostname: one made for the Internet hostname signs nothing in at the relay hostname, and
// neither does a session it started there.
func TestInternetPasskeyIsRefusedAtTheRelayHostname(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	enrollDirect(t, rig, newAuthenticator(t, relayOrigin), relayName) // the Relay level isn't locked
	old := newAuthenticator(t, relayOrigin)
	enrollDirect(t, rig, old, "cf.example.net")
	d := rig.phone(t)
	if st := d.login(old); st != http.StatusUnauthorized {
		t.Errorf("the Internet hostname's passkey at the relay hostname: %d, want 401", st)
	}
	tok, _, err := rig.passkeys.SignIn("cf.example.net", old.id, 9)
	if err != nil {
		t.Fatal(err)
	}
	d.session = tok
	if st, _, _ := d.call("GET", "/api/state", ""); st != http.StatusUnauthorized {
		t.Errorf("the Internet hostname's session at the relay hostname: %d, want 401", st)
	}
	st, b := rig.mac(t, "GET", "/api/passkeys", "")
	var listed struct {
		Hostname string `json:"hostname"`
		Passkeys []struct {
			Hostname string `json:"hostname"`
			Current  bool   `json:"current"`
		} `json:"passkeys"`
	}
	if err := json.Unmarshal(b, &listed); err != nil || st != http.StatusOK || listed.Hostname != relayName {
		t.Fatalf("the Mac's passkeys: %d %s", st, b)
	}
	for _, p := range listed.Passkeys {
		if p.Current != (p.Hostname == relayName) {
			t.Errorf("passkey for %s: current %v", p.Hostname, p.Current)
		}
	}
}

// The remote token opens nothing at the Relay level, a passkey there or not.
func TestRemoteTokenIsRefusedAtTheRelayLevel(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	enrollDirect(t, rig, newAuthenticator(t, relayOrigin), relayName)
	tok, _ := server.ReadRemoteToken(rig.dir)
	d := rig.phone(t)
	d.header.Set("Authorization", "Bearer "+string(tok))
	for _, p := range []string{"/api/state", "/api/jobs"} {
		if st, _, _ := d.call("GET", p, ""); st != http.StatusUnauthorized {
			t.Errorf("GET %s with the remote token: %d, want 401", p, st)
		}
	}
}

// The failed sign-in block counts the device's address from the stream's PROXY header: a forged X-Forwarded-For
// neither escapes it nor blocks someone else, even with trustForwardedFor left in the config.
func TestRelayLevelBlocksTheProxyHeadersAddress(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, `, "internet": {"trustForwardedFor": true}`)
	enrollDirect(t, rig, newAuthenticator(t, relayOrigin), relayName)
	rig.fake.DeviceFrom(netip.MustParseAddrPort("198.51.100.7:40000"))
	d := rig.phone(t)
	for i := range 5 {
		d.header.Set("X-Forwarded-For", "192.0.2."+string(rune('1'+i)))
		if st, _, _ := d.call("POST", "/api/passkey/enroll/begin", `{"code":"wrong"}`); st != http.StatusForbidden {
			t.Fatalf("wrong code %d: %d, want 403", i, st)
		}
	}
	d.header.Set("X-Forwarded-For", "192.0.2.200")
	if st, _, _ := d.call("GET", "/login", ""); st != http.StatusTooManyRequests {
		t.Errorf("after 5 wrong codes, with another forged address: %d, want 429", st)
	}
	rig.fake.DeviceFrom(netip.MustParseAddrPort("198.51.100.8:40000"))
	d.header.Set("X-Forwarded-For", "198.51.100.7")
	if st, _, _ := d.call("GET", "/login", ""); st != http.StatusOK {
		t.Errorf("another device, forging the blocked one's address: %d, want 200", st)
	}
	list, _ := rig.passkeys.List()
	if len(list) != 1 || list[0].Address != "203.0.113.9" {
		t.Fatalf("passkeys %+v", list)
	}
}

// A passkey made through the relay is kept with the PROXY header's address, whatever X-Forwarded-For says.
func TestRelayPasskeyKeepsTheProxyHeadersAddress(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	rig.fake.DeviceFrom(netip.MustParseAddrPort("198.51.100.9:40000"))
	d := rig.phone(t)
	d.header.Set("X-Forwarded-For", "192.0.2.1")
	if _, st := d.register(newAuthenticator(t, relayOrigin), rig.enrollLink(t)); st != http.StatusOK {
		t.Fatalf("register: %d", st)
	}
	list, _ := rig.passkeys.List()
	if len(list) != 1 || list[0].Address != "198.51.100.9" {
		t.Errorf("the passkey's address: %+v", list)
	}
}

// The live terminal at the Relay level follows "allow the terminal for other devices", as at the other levels.
func TestRelayLevelTerminalFollowsAllowTerminal(t *testing.T) {
	testharness.Parallel(t)
	for _, allow := range []bool{false, true} {
		extra := ""
		if allow {
			extra = `, "allowTerminal": true`
		}
		rig := relayOn(t, extra)
		phone := newAuthenticator(t, relayOrigin)
		enrollDirect(t, rig, phone, relayName)
		d := rig.phone(t)
		if st := d.login(phone); st != http.StatusOK {
			t.Fatalf("sign in: %d", st)
		}
		st, b, _ := d.call("GET", "/api/state", "")
		var state struct {
			Remote struct {
				Remote   bool `json:"remote"`
				Terminal bool `json:"terminal"`
				Push     bool `json:"push"`
			} `json:"remote"`
		}
		if err := json.Unmarshal(b, &state); err != nil || st != http.StatusOK {
			t.Fatalf("state: %d %s", st, b)
		}
		if !state.Remote.Remote || state.Remote.Terminal != allow || !state.Remote.Push {
			t.Errorf("allowTerminal %v: the page is told %+v", allow, state.Remote)
		}
		st, _, _ = d.call("GET", "/api/term?job=j1&cols=80&rows=24", "")
		if (st == http.StatusForbidden) == allow {
			t.Errorf("allowTerminal %v: the live terminal answered %d", allow, st)
		}
	}
}

// pushService is a browser's push service: it takes each push it's sent and answers 201.
type pushService struct {
	mu   sync.Mutex
	sent []string // the endpoints pushed to
}

func (p *pushService) RoundTrip(r *http.Request) (*http.Response, error) {
	p.mu.Lock()
	p.sent = append(p.sent, r.URL.String())
	p.mu.Unlock()
	return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{},
		Request: r}, nil
}

// A device signed in at the Relay level turns push notifications on, and the Mac's notifications reach its
// subscription, kept with its passkey at the relay hostname.
func TestPushAtTheRelayLevel(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	keys, err := push.LoadKeys(rig.dir)
	if err != nil {
		t.Fatal(err)
	}
	rig.srv.PushKeys = keys
	phone := newAuthenticator(t, relayOrigin)
	id := enrollDirect(t, rig, phone, relayName)
	d := rig.phone(t)
	if st := d.login(phone); st != http.StatusOK {
		t.Fatalf("sign in: %d", st)
	}
	const endpoint = "https://fcm.googleapis.com/fcm/send/relay-phone"
	browserKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	body := `{"endpoint":"` + endpoint + `","keys":{"p256dh":"` + b64.EncodeToString(browserKey.PublicKey().Bytes()) +
		`","auth":"` + b64.EncodeToString(auth) + `"}}`
	if st, b, _ := d.call("POST", "/api/push/subscribe", body); st != http.StatusOK {
		t.Fatalf("subscribe: %d %s", st, b)
	}
	st, b, _ := d.call("GET", "/api/push?endpoint="+url.QueryEscape(endpoint), "")
	if st != http.StatusOK || !strings.Contains(string(b), `"on":true`) {
		t.Fatalf("GET /api/push: %d %s", st, b)
	}
	devices := rig.passkeys.PushDevices(relayName)
	if len(devices) != 1 || devices[0].Passkey != id {
		t.Fatalf("devices at the relay hostname: %+v", devices)
	}
	if n := len(rig.passkeys.PushDevices("cf.example.net")); n != 0 {
		t.Errorf("%d devices at the Internet hostname", n)
	}
	svc := &pushService{}
	n := &push.Notifier{Sender: &push.Sender{Keys: keys, Client: &http.Client{Transport: svc}}, Devices: rig.passkeys,
		Hostname: rig.l.PublicHostname}
	if err := n.Notify(context.Background(), "code-factory: j1 needs you", "it asked a question", notify.Target{Job: "j1"}); err != nil {
		t.Fatal(err)
	}
	if len(svc.sent) != 1 || svc.sent[0] != endpoint {
		t.Errorf("pushed to %v, want %s", svc.sent, endpoint)
	}
}

// The Mac's Remote access settings count the approved passkeys of the relay hostname while the Relay level is up: the
// ones that sign in there. Passkeys still counts the Internet hostname's, which a change of it would stop.
func TestRemoteAccessCountsTheRelayHostnamesPasskeys(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	rig.srv.RemoteAccess = &rig.sw
	enrollDirect(t, rig, newAuthenticator(t, relayOrigin), relayName)
	enrollDirect(t, rig, newAuthenticator(t, relayOrigin), "cf.example.net")
	enrollDirect(t, rig, newAuthenticator(t, relayOrigin), "cf.example.net")
	st, b := rig.mac(t, "GET", "/api/remote-access", "")
	var v struct {
		Internet         bool `json:"internet"`
		Passkeys         int  `json:"passkeys"`
		ApprovedPasskeys int  `json:"approvedPasskeys"`
	}
	if err := json.Unmarshal(b, &v); err != nil || st != http.StatusOK {
		t.Fatalf("%d %s", st, b)
	}
	if !v.Internet || v.ApprovedPasskeys != 1 {
		t.Errorf("remote access %s: want the passkeys offered and 1 approved", b)
	}
}
