package server_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// inet is the Internet level's guard for cf.example.net on a port, its clock and its passkeys in the test's hands.
type inet struct {
	h        http.Handler
	guard    *server.RemoteGuard
	server   *server.Server
	dir      string
	host     string
	token    string // the remote token
	local    string // the local token
	now      time.Time
	passkeys *passkey.Store
	// tunnel, when set, makes each request arrive as a tunnel on the Mac passes it on: from loopback, with this as its
	// X-Forwarded-For.
	tunnel string
}

func startInternet(t *testing.T, port int, allowTerminal bool) *inet {
	t.Helper()
	return startInternetPage(t, port, allowTerminal, os.DirFS(pwaPage(t)))
}

// startInternetPage is startInternet with page as the built page.
func startInternetPage(t *testing.T, port int, allowTerminal bool, page fs.FS) *inet {
	t.Helper()
	dir := t.TempDir()
	tok, err := server.ReadRemoteToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := &inet{dir: dir, host: "cf.example.net", token: string(tok), local: strings.Repeat("a", 64),
		now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	if port != 443 {
		in.host += ":" + strconv.Itoa(port)
	}
	clock := func() time.Time { return in.now }
	in.passkeys = &passkey.Store{Dir: dir, Now: clock}
	in.guard = &server.RemoteGuard{Port: port, Hostname: "cf.example.net", Dir: dir, AllowTerminal: allowTerminal, Now: clock}
	in.server = server.New(&config.Config{}, page, &server.Guard{Port: 7390, Token: []byte(in.local)})
	in.h = in.server.RemoteHandler(in.guard)
	return in
}

// enroll adds an approved passkey for cf.example.net, as a device and then the menu bar would; its ID.
func (in *inet) enroll(t *testing.T, credID string) string {
	t.Helper()
	code, err := in.passkeys.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	p, err := in.passkeys.AddPending(code, "cf.example.net", webauthn.Credential{ID: []byte(credID)}, "Safari", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := in.passkeys.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// signIn is a passkey session for the passkey credID, as a passkey sign-in makes one.
func (in *inet) signIn(t *testing.T, credID string) string {
	t.Helper()
	tok, _, err := in.passkeys.SignIn("cf.example.net", []byte(credID), 1)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// request is a request from a phone on cellular (a public address), addressed as a browser addresses the port,
// with the passkey session session ("": none).
func (in *inet) request(method, path, session string) *http.Request {
	r := httptestRequest(method, path, in.host)
	r.RemoteAddr = "203.0.113.9:50000"
	if in.tunnel != "" {
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("X-Forwarded-For", in.tunnel)
	}
	r.Header.Set("Origin", "https://"+in.host)
	if session != "" {
		r.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: session})
	}
	return r
}

func TestInternetGuardAdmitsAnyPeerByTheHostnameOnly(t *testing.T) {
	testharness.Parallel(t)
	cases := map[string]struct {
		port   int
		change func(*http.Request)
		code   int
	}{
		"a phone on cellular":         {443, func(r *http.Request) {}, http.StatusOK},
		"a LAN peer":                  {443, func(r *http.Request) { r.RemoteAddr = "192.168.1.20:5000" }, http.StatusOK},
		"the name in capitals":        {443, func(r *http.Request) { r.Host = "CF.example.net" }, http.StatusOK},
		"the name with :443":          {443, func(r *http.Request) { r.Host = "cf.example.net:443" }, http.StatusOK},
		"another port, with the port": {8443, func(r *http.Request) {}, http.StatusOK},
		"another port, without it": {8443, func(r *http.Request) {
			r.Host = "cf.example.net"
			r.Header.Set("Origin", "https://cf.example.net")
		}, http.StatusForbidden},
		"another name":         {443, func(r *http.Request) { r.Host = "evil.example" }, http.StatusForbidden},
		"its IP address":       {443, func(r *http.Request) { r.Host = "198.51.100.7" }, http.StatusForbidden},
		"a LAN address":        {443, func(r *http.Request) { r.Host = "192.168.1.10:443" }, http.StatusForbidden},
		"a plain http origin":  {443, func(r *http.Request) { r.Header.Set("Origin", "http://cf.example.net") }, http.StatusForbidden},
		"another site":         {443, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		"the remote link page": {443, func(r *http.Request) { r.URL.Path = "/remote-link" }, http.StatusForbidden},
	}
	for name, c := range cases {
		in := startInternet(t, c.port, false)
		in.enroll(t, "phone")
		r := in.request("GET", "/api/state", in.signIn(t, "phone"))
		c.change(r)
		if w := serve(in.h, r); w.Code != c.code {
			t.Errorf("%s: %d, want %d (%s)", name, w.Code, c.code, w.Body)
		}
	}
}

// The Internet level takes a passkey session only: never the remote token or the local token in its place.
func TestInternetGuardRefusesWithoutAPasskeySession(t *testing.T) {
	testharness.Parallel(t)
	in := startInternet(t, 443, false)
	id := in.enroll(t, "phone")
	in.enroll(t, "laptop")
	live := in.signIn(t, "phone")
	cases := map[string]func(*http.Request){
		"no session cookie": func(r *http.Request) {},
		"a made-up session": func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: strings.Repeat("f", 64)})
		},
		"the remote token":     func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+in.token) },
		"the local token":      func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+in.local) },
		"the remote token, ws": func(r *http.Request) { r.Header.Set("Sec-WebSocket-Protocol", "code-factory.v1, token."+in.token) },
	}
	for name, change := range cases {
		r := in.request("GET", "/api/state", "")
		change(r)
		if w := serve(in.h, r); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401 (%s)", name, w.Code, w.Body)
		}
	}
	if w := serve(in.h, in.request("GET", "/api/state", live)); w.Code != http.StatusOK {
		t.Fatalf("a live session: %d %s", w.Code, w.Body)
	}
	// A session older than 7 days.
	in.now = in.now.Add(7*24*time.Hour + time.Minute)
	if w := serve(in.h, in.request("GET", "/api/state", live)); w.Code != http.StatusUnauthorized {
		t.Errorf("a session over 7 days old: %d", w.Code)
	}
	// A session whose passkey was revoked.
	fresh := in.signIn(t, "phone")
	if err := in.passkeys.Revoke(id); err != nil {
		t.Fatal(err)
	}
	if w := serve(in.h, in.request("GET", "/api/state", fresh)); w.Code != http.StatusUnauthorized {
		t.Errorf("a revoked passkey's session: %d", w.Code)
	}
	// The page itself sends a device with no session to sign in.
	w := serve(in.h, in.request("GET", "/", ""))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" {
		t.Errorf("the page without a session: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// A passkey session gets what the remote token gets at the LAN level: the terminal only with allowTerminal, never
// the Mac's own actions or the passkeys' management.
func TestInternetGuardWithASession(t *testing.T) {
	testharness.Parallel(t)
	for _, allow := range []bool{false, true} {
		in := startInternet(t, 443, allow)
		in.enroll(t, "phone")
		s := in.signIn(t, "phone")
		want := http.StatusForbidden
		if allow {
			want = 0 // past the guard: the handler answers
		}
		if w := serve(in.h, in.request("GET", "/api/term?job=x", s)); (want != 0 && w.Code != want) || (want == 0 && w.Code == http.StatusForbidden) {
			t.Errorf("allowTerminal %v, the terminal: %d %s", allow, w.Code, w.Body)
		}
		for _, p := range []string{"/api/choose-folder", "/api/setup", "/api/passkeys", "/api/passkeys/enroll", "/api/passkeys/revoke"} {
			if w := serve(in.h, in.request("POST", p, s)); w.Code != http.StatusForbidden {
				t.Errorf("%s from a passkey session: %d", p, w.Code)
			}
		}
		r := in.request("POST", "/api/pause", s)
		r.Header.Del("Origin")
		if w := serve(in.h, r); w.Code != http.StatusForbidden {
			t.Errorf("a change with no Origin: %d", w.Code)
		}
	}
}

// With no passkey yet the Internet level is locked: the console and the API answer 404, while enrollment works.
func TestInternetLevelIsLockedWithoutAPasskey(t *testing.T) {
	testharness.Parallel(t)
	in := startInternet(t, 443, true)
	for _, p := range []string{"/", "/api/state", "/assets/index.js", "/login", "/api/term?job=x"} {
		if w := serve(in.h, in.request("GET", p, "")); w.Code != http.StatusNotFound {
			t.Errorf("GET %s while locked: %d, want 404", p, w.Code)
		}
		r := in.request("GET", p, "")
		r.Header.Set("Authorization", "Bearer "+in.token)
		if w := serve(in.h, r); w.Code != http.StatusNotFound {
			t.Errorf("GET %s with the remote token while locked: %d, want 404", p, w.Code)
		}
	}
	for _, p := range []string{"/api/passkey/login/begin", "/api/pause"} {
		if w := serve(in.h, in.request("POST", p, "")); w.Code != http.StatusNotFound {
			t.Errorf("POST %s while locked: %d, want 404", p, w.Code)
		}
	}
	for _, p := range []string{"/enroll", "/passkey.js"} {
		if w := serve(in.h, in.request("GET", p, "")); w.Code != http.StatusOK {
			t.Errorf("GET %s while locked: %d, want 200", p, w.Code)
		}
	}
	// A session for a passkey made on another hostname doesn't count, and doesn't unlock it.
	code, _ := in.passkeys.NewEnrollment()
	p, _ := in.passkeys.AddPending(code, "old.example.net", webauthn.Credential{ID: []byte("old")}, "x", "y")
	_ = in.passkeys.Approve(p.ID)
	if w := serve(in.h, in.request("GET", "/", "")); w.Code != http.StatusNotFound {
		t.Errorf("with a passkey for another hostname: %d", w.Code)
	}
}

// Rotating the remote token leaves passkey sessions working.
func TestRotateLeavesPasskeySessions(t *testing.T) {
	testharness.Parallel(t)
	in := startInternet(t, 443, false)
	in.enroll(t, "phone")
	s := in.signIn(t, "phone")
	if _, err := server.RotateRemoteToken(in.dir); err != nil {
		t.Fatal(err)
	}
	if w := serve(in.h, in.request("GET", "/api/state", s)); w.Code != http.StatusOK {
		t.Errorf("after rotate: %d", w.Code)
	}
}

// At the Internet level the remote link page names the level, doesn't send the reader to the same network, and
// says a passkey signs in there (the remote token doesn't).
func TestRemoteLinkPageAtTheInternetLevel(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	rm.server.RemoteLevel = func() string { return "Internet" }
	rm.server.RemoteLinks = func() ([]server.RemoteLink, error) {
		return []server.RemoteLink{{Level: "Internet", URL: "https://cf.example.net"}}, nil
	}
	r := httptestRequest("GET", "/remote-link?token="+rm.localToken, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Sec-Fetch-Dest", "document")
	w := serve(rm.local, r)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Remote access is on: Internet") ||
		!strings.Contains(body, `href="https://cf.example.net"`) || strings.Contains(body, "same network") ||
		!strings.Contains(body, "passkey") || strings.Contains(body, "remote rotate") ||
		strings.Contains(body, "unencrypted") || strings.Contains(body, "network you trust") {
		t.Errorf("%d %s", w.Code, body)
	}
}

// With both levels on, the page shows both links: the LAN one with its token and QR code, for a device on the same
// network, and the Internet one with none, which a passkey signs in at.
func TestRemoteLinkPageAtBothLevels(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	rm.server.RemoteLevel = func() string { return "LAN and Internet" }
	lan := "http://192.168.1.10:7391/#token=" + rm.remoteToken
	rm.server.RemoteLinks = func() ([]server.RemoteLink, error) {
		return []server.RemoteLink{{Level: "LAN", URL: lan}, {Level: "Internet", URL: "https://cf.example.net"}}, nil
	}
	r := httptestRequest("GET", "/remote-link?token="+rm.localToken, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Sec-Fetch-Dest", "document")
	w := serve(rm.local, r)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Remote access is on: LAN and Internet") ||
		!strings.Contains(body, `href="`+lan+`"`) || !strings.Contains(body, `href="https://cf.example.net"`) ||
		strings.Count(body, "<svg") != 2 || !strings.Contains(body, "same network") || !strings.Contains(body, "passkey") {
		t.Errorf("%d %s", w.Code, body)
	}
	if strings.Index(body, lan) > strings.Index(body, "https://cf.example.net") {
		t.Error("the Internet link before the LAN one")
	}
	// The LAN link says it sends the remote token unencrypted, for a network you trust; the Internet one doesn't.
	if strings.Count(body, "unencrypted") != 1 || strings.Count(body, "network you trust") != 1 ||
		strings.Index(body, "unencrypted") > strings.Index(body, "<h2>The Internet link") {
		t.Errorf("the LAN warning: %s", body)
	}
}

// A device whose passkey session ended is told where to sign in again; the Mac's console is told the Internet
// level listens, for its Passkeys.
func TestInternetLevelTellsThePage(t *testing.T) {
	testharness.Parallel(t)
	in := startInternet(t, 443, false)
	in.enroll(t, "phone")
	w := serve(in.h, in.request("GET", "/api/state", ""))
	var refused struct {
		SignIn string `json:"signIn"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &refused); err != nil || w.Code != http.StatusUnauthorized || refused.SignIn != "/login" {
		t.Errorf("no session: %d %s", w.Code, w.Body)
	}
	in.server.InternetHost = func() string { return "cf.example.net" }
	in.server.RemoteLevel = func() string { return "Internet" }
	var st struct {
		Remote struct {
			Internet bool `json:"internet"`
		} `json:"remote"`
	}
	local := httptestRequest("GET", "/api/state", "127.0.0.1:7390")
	local.RemoteAddr = "127.0.0.1:5000"
	local.Header.Set("Authorization", "Bearer "+in.local)
	if err := json.Unmarshal(serve(in.server, local).Body.Bytes(), &st); err != nil || !st.Remote.Internet {
		t.Errorf("the Mac's console: %+v %v", st, err)
	}
	st.Remote.Internet = false
	if err := json.Unmarshal(serve(in.h, in.request("GET", "/api/state", in.signIn(t, "phone"))).Body.Bytes(), &st); err != nil || st.Remote.Internet {
		t.Errorf("a remote device: %+v %v", st, err)
	}
}
