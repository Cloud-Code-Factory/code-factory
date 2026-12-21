package server_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// authenticator is a software passkey, as a phone's would answer the browser: ES256, no attestation.
type authenticator struct {
	key    *ecdsa.PrivateKey
	id     []byte
	origin string
	count  uint32
	// verified is the user-verified flag its answers carry: a fingerprint, a face or a PIN checked; a security key
	// with no PIN answers without it.
	verified bool
}

func newAuthenticator(t *testing.T, origin string) *authenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &authenticator{key: key, id: id, origin: origin, verified: true}
}

var b64 = base64.RawURLEncoding

// ceremony is what a begin call answers: the ceremony's ID and the options for navigator.credentials.
type ceremony struct {
	Ceremony string `json:"ceremony"`
	Options  struct {
		PublicKey struct {
			Challenge        string `json:"challenge"`
			RPID             string `json:"rpId"`
			UserVerification string `json:"userVerification"`
			AllowCredentials []any  `json:"allowCredentials"`
			Selection        struct {
				UserVerification string `json:"userVerification"`
				ResidentKey      string `json:"residentKey"`
				RequireResident  bool   `json:"requireResidentKey"`
			} `json:"authenticatorSelection"`
			RP struct {
				ID string `json:"id"`
			} `json:"rp"`
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"publicKey"`
	} `json:"options"`
}

func (a *authenticator) clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": a.origin, "crossOrigin": false})
	return b
}

// flags are the authenticator data's flags: user present, user verified when it is, and extra.
func (a *authenticator) flags(extra byte) byte {
	f := byte(0x01) | extra
	if a.verified {
		f |= 0x04
	}
	return f
}

// coseKey is its public key as COSE, as a registration carries it.
func (a *authenticator) coseKey(t *testing.T) []byte {
	t.Helper()
	pub := a.key.PublicKey
	x, y := make([]byte, 32), make([]byte, 32)
	pub.X.FillBytes(x)
	pub.Y.FillBytes(y)
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	if err != nil {
		t.Fatal(err)
	}
	return cose
}

func (a *authenticator) authData(rpID string, flags byte, attested []byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	var b bytes.Buffer
	b.Write(h[:])
	b.WriteByte(flags)
	_ = binary.Write(&b, binary.BigEndian, a.count)
	b.Write(attested)
	return b.Bytes()
}

// create is navigator.credentials.create's answer to c, as JSON.
func (a *authenticator) create(t *testing.T, c ceremony) []byte {
	t.Helper()
	cose := a.coseKey(t)
	var att bytes.Buffer
	att.Write(make([]byte, 16)) // AAGUID
	_ = binary.Write(&att, binary.BigEndian, uint16(len(a.id)))
	att.Write(a.id)
	att.Write(cose)
	authData := a.authData(c.Options.PublicKey.RP.ID, a.flags(0x40), att.Bytes()) // UP, AT, and UV when verified
	obj, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(map[string]any{"id": b64.EncodeToString(a.id), "rawId": b64.EncodeToString(a.id), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64.EncodeToString(a.clientData("webauthn.create", c.Options.PublicKey.Challenge)),
			"attestationObject": b64.EncodeToString(obj)}})
	return out
}

// get is navigator.credentials.get's answer to c, as JSON.
func (a *authenticator) get(t *testing.T, c ceremony, userHandle []byte) []byte {
	t.Helper()
	a.count++
	authData := a.authData(c.Options.PublicKey.RPID, a.flags(0), nil) // UP, and UV when verified
	cd := a.clientData("webauthn.get", c.Options.PublicKey.Challenge)
	h := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte(nil), authData...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(map[string]any{"id": b64.EncodeToString(a.id), "rawId": b64.EncodeToString(a.id), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64.EncodeToString(cd), "authenticatorData": b64.EncodeToString(authData),
			"signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(userHandle)}})
	return out
}

// phoneUA is the phone's User-Agent: Safari on an iPhone.
const phoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) " +
	"Version/18.2 Mobile/15E148 Safari/604.1"

// flow is the Internet level and the Mac's console on one server, sharing a folder.
type flow struct {
	*inet
	t *testing.T
}

func startFlow(t *testing.T) *flow {
	in := startInternet(t, 443, false)
	in.server.Passkeys = in.passkeys
	in.server.InternetHost = func() string { return "cf.example.net" }
	return &flow{inet: in, t: t}
}

// post is a POST from the phone to the Internet level, with body, and the session ("": none).
func (f *flow) post(path, body, session string) *http.Response {
	r := f.request("POST", path, session)
	r.Body = ioNopCloser(body)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", phoneUA)
	return serve(f.h, r).Result()
}

// local is a call to the Mac's console with the local token.
func (f *flow) local(method, path, body string) *http.Response {
	r := httptestRequest(method, path, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+f.inet.local)
	if body != "" {
		r.Body = ioNopCloser(body)
	}
	return serve(f.server, r).Result()
}

func decode[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatalf("%d: %v", resp.StatusCode, err)
	}
	return v
}

// enrollLink is Add a passkey on the Mac's console: the enrollment link's code.
func (f *flow) enrollLink() string {
	f.t.Helper()
	resp := f.local("POST", "/api/passkeys/enroll", "")
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("enroll: %d", resp.StatusCode)
	}
	got := decode[struct {
		Link string `json:"link"`
		QR   string `json:"qr"`
	}](f.t, resp)
	code, ok := strings.CutPrefix(got.Link, "https://cf.example.net/enroll#")
	if !ok || len(code) != 32 || !strings.HasPrefix(got.QR, "<svg") {
		f.t.Fatalf("link %q, qr %.20q", got.Link, got.QR)
	}
	return code
}

// register opens the link on the phone and makes a passkey: the pending passkey's ID.
func (f *flow) register(a *authenticator, code string) (string, int) {
	f.t.Helper()
	resp := f.post("/api/passkey/enroll/begin", `{"code":"`+code+`"}`, "")
	if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode
	}
	c := decode[ceremony](f.t, resp)
	resp = f.post("/api/passkey/enroll/finish?ceremony="+c.Ceremony, string(a.create(f.t, c)), "")
	if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode
	}
	return decode[struct {
		ID string `json:"id"`
	}](f.t, resp).ID, http.StatusOK
}

// login signs in with a: the session cookie, or the status that refused it.
func (f *flow) login(a *authenticator) (*http.Cookie, int) {
	f.t.Helper()
	uid, _ := f.passkeys.UserID()
	return f.loginAs(a, uid)
}

// loginAs signs in with a, its answer carrying userHandle.
func (f *flow) loginAs(a *authenticator, userHandle []byte) (*http.Cookie, int) {
	f.t.Helper()
	resp := f.post("/api/passkey/login/begin", "", "")
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	c := decode[ceremony](f.t, resp)
	uid := userHandle
	resp = f.post("/api/passkey/login/finish?ceremony="+c.Ceremony, string(a.get(f.t, c, uid)), "")
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == server.SessionCookie {
			return ck, http.StatusOK
		}
	}
	f.t.Fatal("no session cookie")
	return nil, 0
}

type passkeyRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Approved bool   `json:"approved"`
	Hostname string `json:"hostname"`
	Current  bool   `json:"current"`
}

func (f *flow) list() []passkeyRow {
	f.t.Helper()
	resp := f.local("GET", "/api/passkeys", "")
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("list: %d", resp.StatusCode)
	}
	return decode[struct {
		Passkeys []passkeyRow `json:"passkeys"`
	}](f.t, resp).Passkeys
}

func TestPasskeyEnrollApproveSignInRevoke(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	phone := newAuthenticator(t, "https://cf.example.net")
	id, code := f.register(phone, f.enrollLink())
	if code != http.StatusOK {
		t.Fatalf("register: %d", code)
	}
	// Registered but not approved: it can't sign in, and the Internet level stays locked.
	if _, code := f.login(phone); code != http.StatusNotFound {
		t.Fatalf("login before approval: %d, want 404", code)
	}
	rows := f.list()
	if len(rows) != 1 || rows[0].ID != id || rows[0].Approved || !strings.Contains(rows[0].Name, "iPhone") ||
		rows[0].Address != "203.0.113.9" || !rows[0].Current {
		t.Fatalf("list: %+v", rows)
	}
	// The page's API has no way to approve.
	for _, p := range []string{"/api/passkeys/approve", "/api/passkey/approve"} {
		if resp := f.local("POST", p, `{"id":"`+id+`"}`); resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: %d", p, resp.StatusCode)
		}
	}
	if err := f.passkeys.Approve(id); err != nil { // the menu bar or `code-factory remote approve`
		t.Fatal(err)
	}
	cookie, code := f.login(phone)
	if code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" ||
		cookie.MaxAge != 7*24*60*60 {
		t.Errorf("cookie %+v", cookie)
	}
	if w := serve(f.h, f.request("GET", "/api/state", cookie.Value)); w.Code != http.StatusOK {
		t.Fatalf("signed in: %d", w.Code)
	}
	// Revoking it from the console ends its session at once.
	if resp := f.local("POST", "/api/passkeys/revoke", `{"id":"`+id+`"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if w := serve(f.h, f.request("GET", "/api/state", cookie.Value)); w.Code == http.StatusOK {
		t.Errorf("after revoke: %d", w.Code)
	}
}

func TestEnrollmentLinkFromTheConsoleWorksOnceAndIsReplaced(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	old := f.enrollLink()
	fresh := f.enrollLink()
	if _, code := f.register(newAuthenticator(t, "https://cf.example.net"), old); code != http.StatusForbidden {
		t.Errorf("the replaced link: %d, want 403", code)
	}
	if _, code := f.register(newAuthenticator(t, "https://cf.example.net"), fresh); code != http.StatusOK {
		t.Errorf("the new link: %d", code)
	}
	if _, code := f.register(newAuthenticator(t, "https://cf.example.net"), fresh); code != http.StatusForbidden {
		t.Errorf("the link a second time: %d, want 403", code)
	}
	late := f.enrollLink()
	f.now = f.now.Add(5*time.Minute + time.Second)
	if _, code := f.register(newAuthenticator(t, "https://cf.example.net"), late); code != http.StatusForbidden {
		t.Errorf("after 5 minutes: %d, want 403", code)
	}
}

// Add a passkey needs the Internet level on; a remote session can't add, list or revoke passkeys.
func TestPasskeyManagementIsThisMachines(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	f.server.InternetHost = func() string { return "" }
	if resp := f.local("POST", "/api/passkeys/enroll", ""); resp.StatusCode != http.StatusConflict {
		t.Errorf("enroll with the Internet level off: %d, want 409", resp.StatusCode)
	}
	f.server.InternetHost = func() string { return "cf.example.net" }
	f.enroll(t, "phone")
	s := f.signIn(t, "phone")
	for _, c := range []struct{ method, path string }{{"GET", "/api/passkeys"}, {"POST", "/api/passkeys/enroll"}, {"POST", "/api/passkeys/revoke"}} {
		if w := serve(f.h, f.request(c.method, c.path, s)); w.Code != http.StatusForbidden {
			t.Errorf("%s %s from a passkey session: %d", c.method, c.path, w.Code)
		}
	}
	// And a session can't start an enrollment of its own without a link.
	if resp := f.post("/api/passkey/enroll/begin", `{"code":""}`, s); resp.StatusCode != http.StatusForbidden {
		t.Errorf("enroll begin with no code from a session: %d", resp.StatusCode)
	}
}

// Failed sign-ins and enrollment attempts count toward the per-address limit, as bad remote tokens do.
func TestPasskeyAttemptsAreRateLimited(t *testing.T) {
	testharness.Parallel(t)
	t.Run("enrollment", func(t *testing.T) {
		f := startFlow(t)
		for i := range 5 {
			if resp := f.post("/api/passkey/enroll/begin", `{"code":"0123456789abcdef0123456789abcdef"}`, ""); resp.StatusCode != http.StatusForbidden {
				t.Fatalf("bad code %d: %d", i+1, resp.StatusCode)
			}
		}
		if resp := f.post("/api/passkey/enroll/begin", `{"code":"0123456789abcdef0123456789abcdef"}`, ""); resp.StatusCode != http.StatusTooManyRequests {
			t.Errorf("the sixth: %d, want 429", resp.StatusCode)
		}
	})
	t.Run("sign-in", func(t *testing.T) {
		f := startFlow(t)
		phone := newAuthenticator(t, "https://cf.example.net")
		id, _ := f.register(phone, f.enrollLink())
		_ = f.passkeys.Approve(id)
		stranger := newAuthenticator(t, "https://cf.example.net")
		for i := range 5 {
			if _, code := f.login(stranger); code != http.StatusUnauthorized {
				t.Fatalf("a stranger's passkey %d: %d", i+1, code)
			}
		}
		if _, code := f.login(phone); code != http.StatusTooManyRequests {
			t.Errorf("the right passkey while blocked: %d, want 429", code)
		}
	})
}

// A passkey made at another origin (a phishing site) doesn't sign in.
func TestPasskeyFromAnotherOriginIsRefused(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	phone := newAuthenticator(t, "https://cf.example.net")
	id, _ := f.register(phone, f.enrollLink())
	_ = f.passkeys.Approve(id)
	phone.origin = "https://evil.example"
	if _, code := f.login(phone); code != http.StatusUnauthorized {
		t.Errorf("an assertion for another origin: %d", code)
	}
}

// A link replaced between begin and finish refuses the passkey without counting a strike against the address:
// the phone had the right code, and the operator made a new link.
func TestEnrollmentLinkReplacedMidCeremonyIsNoStrike(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	for i := range 6 {
		code := f.enrollLink()
		resp := f.post("/api/passkey/enroll/begin", `{"code":"`+code+`"}`, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("begin %d: %d", i+1, resp.StatusCode)
		}
		c := decode[ceremony](t, resp)
		f.enrollLink() // replaces the link mid-ceremony
		phone := newAuthenticator(t, "https://cf.example.net")
		resp = f.post("/api/passkey/enroll/finish?ceremony="+c.Ceremony, string(phone.create(t, c)), "")
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("finish %d with the link replaced: %d, want 403", i+1, resp.StatusCode)
		}
	}
	if _, code := f.register(newAuthenticator(t, "https://cf.example.net"), f.enrollLink()); code != http.StatusOK {
		t.Errorf("a fresh link after six replaced ones: %d, want 200", code)
	}
}

// A passkey waiting for approval is named by its ID and the device's short name, never its user agent: in the
// console's list and in the notification that asks for approval, which says where to approve it.
func TestPendingPasskeyIsNamedByItsIDAndShortDeviceName(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	sent := &notes{}
	f.guard.Notify = sent
	id, code := f.register(newAuthenticator(t, "https://cf.example.net"), f.enrollLink())
	if code != http.StatusOK {
		t.Fatalf("register: %d", code)
	}
	if len(id) != 8 || strings.Trim(id, "0123456789abcdef") != "" {
		t.Errorf("the ID %q isn't 8 hex characters", id)
	}
	if rows := f.list(); len(rows) != 1 || rows[0].Name != "Safari on iPhone" {
		t.Errorf("list: %+v", rows)
	}
	var got []string
	for range 200 {
		if got = sent.all(); len(got) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(got) != 1 {
		t.Fatalf("notifications: %q", got)
	}
	for _, want := range []string{"a device wants to add a passkey", id, "Safari on iPhone", "code-factory remote approve " + id} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the notification lacks %q: %q", want, got[0])
		}
	}
	if strings.Contains(got[0], "Mozilla") {
		t.Errorf("the notification shows the user agent: %q", got[0])
	}
}

// A device that finds its enrollment link already used is told to deny what waits on the computer if it wasn't
// the one that used it: someone else got there first.
func TestUsedEnrollmentLinkSaysToDenyWhatWaits(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	link := f.enrollLink()
	if _, code := f.register(newAuthenticator(t, "https://cf.example.net"), link); code != http.StatusOK {
		t.Fatalf("register: %d", code)
	}
	resp := f.post("/api/passkey/enroll/begin", `{"code":"`+link+`"}`, "")
	got := decode[struct {
		Error string `json:"error"`
	}](t, resp)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(got.Error, "used") ||
		!strings.Contains(got.Error, "deny any passkey waiting") {
		t.Errorf("%d %q", resp.StatusCode, got.Error)
	}
}
