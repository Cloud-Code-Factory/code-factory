package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/picker"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// notes records the notifications a test's server posts.
type notes struct {
	mu   sync.Mutex
	sent []string
}

func (n *notes) Notify(_ context.Context, title, body string, _ notify.Target) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, title+": "+body)
	return nil
}

func (n *notes) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.sent...)
}

// remote is a server behind both guards: the loopback one with the local token, and the LAN level's with the
// remote token, its clock in the test's hands.
type remote struct {
	local, lan  http.Handler
	server      *server.Server
	localToken  string
	remoteToken string
	dir         string
	guard       *server.RemoteGuard
	notes       *notes
	now         time.Time
}

const lanHost = "192.168.1.10:7391"

func startRemote(t *testing.T, allowTerminal bool) *remote {
	t.Helper()
	dir := t.TempDir()
	tok, err := server.ReadRemoteToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	rm := &remote{localToken: strings.Repeat("a", 64), remoteToken: string(tok), dir: dir, notes: &notes{},
		now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	rm.guard = &server.RemoteGuard{Port: 7391, Dir: dir, AllowTerminal: allowTerminal, Notify: rm.notes,
		Hosts: func() []string { return []string{"192.168.1.10", "[fd00::10]", "studio.local"} },
		Now:   func() time.Time { return rm.now }}
	s := server.New(&config.Config{}, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rm.localToken)})
	rm.server, rm.local, rm.lan = s, s, s.RemoteHandler(rm.guard)
	return rm
}

// request is an API call from a tablet at 192.168.1.20 to the LAN listener, with the remote token.
func (rm *remote) request(method, path string) *http.Request {
	r := httptestRequest(method, path, lanHost)
	r.RemoteAddr = "192.168.1.20:50000"
	r.Header.Set("Origin", "http://"+lanHost)
	r.Header.Set("Authorization", "Bearer "+rm.remoteToken)
	return r
}

func TestRemoteGuardAdmitsOnlyLANDevicesWithTheRemoteToken(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	cases := map[string]struct {
		change func(*http.Request)
		code   int
	}{
		"a tablet on the LAN": {func(r *http.Request) {}, http.StatusOK},
		"by the machine's .local name": {func(r *http.Request) {
			r.Host = "Studio.local:7391"
			r.Header.Set("Origin", "http://studio.local:7391")
		}, http.StatusOK},
		"an IPv6 ULA peer and host": {func(r *http.Request) {
			r.RemoteAddr = "[fd00::20]:5000"
			r.Host = "[fd00::10]:7391"
			r.Header.Set("Origin", "http://[fd00::10]:7391")
		}, http.StatusOK},
		"a link-local peer":     {func(r *http.Request) { r.RemoteAddr = "169.254.3.4:5000" }, http.StatusOK},
		"a 10/8 peer":           {func(r *http.Request) { r.RemoteAddr = "10.0.0.7:5000" }, http.StatusOK},
		"a public peer":         {func(r *http.Request) { r.RemoteAddr = "203.0.113.9:5000" }, http.StatusForbidden},
		"the Mac":               {func(r *http.Request) { r.RemoteAddr = "127.0.0.1:5000" }, http.StatusForbidden},
		"a rebinding page":      {func(r *http.Request) { r.Host = "evil.example:7391" }, http.StatusForbidden},
		"another LAN address":   {func(r *http.Request) { r.Host = "192.168.1.99:7391" }, http.StatusForbidden},
		"the loopback address":  {func(r *http.Request) { r.Host = "127.0.0.1:7391" }, http.StatusForbidden},
		"another port":          {func(r *http.Request) { r.Host = "192.168.1.10:7390" }, http.StatusForbidden},
		"another site":          {func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		"a POST with no origin": {func(r *http.Request) { r.Method = "POST"; r.Header.Del("Origin") }, http.StatusForbidden},
		"the local token":       {func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+rm.localToken) }, http.StatusUnauthorized},
	}
	for name, c := range cases {
		rm := startRemote(t, false) // a fresh rate limit for each
		r := rm.request("GET", "/api/state")
		c.change(r)
		if w := serve(rm.lan, r); w.Code != c.code {
			t.Errorf("%s: %d, want %d (%s)", name, w.Code, c.code, w.Body)
		}
	}
	// The page itself loads without the token, at a LAN address.
	r := rm.request("GET", "/")
	r.Header.Del("Authorization")
	if w := serve(rm.lan, r); w.Code != http.StatusOK {
		t.Errorf("the page: %d", w.Code)
	}
	// A job's hook and the remote link are the Mac's only.
	for _, path := range []string{"/hook/x", "/remote-link"} {
		if w := serve(rm.lan, rm.request("POST", path)); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

// The loopback listener doesn't take the remote token.
func TestLoopbackGuardRefusesTheRemoteToken(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	r := httptestRequest("GET", "/api/state", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Authorization", "Bearer "+rm.remoteToken)
	if w := serve(rm.local, r); w.Code != http.StatusUnauthorized {
		t.Errorf("the remote token on loopback: %d", w.Code)
	}
}

func TestRemoteTerminalOnlyWhenAllowed(t *testing.T) {
	testharness.Parallel(t)
	for allow, want := range map[bool]int{false: http.StatusForbidden, true: http.StatusNotFound} {
		rm := startRemote(t, allow)
		// 404: the guard let it through, and this server has no terminals.
		if w := serve(rm.lan, rm.request("GET", "/api/term?job=x")); w.Code != want {
			t.Errorf("allowTerminal %v: %d, want %d (%s)", allow, w.Code, want, w.Body)
		}
	}
}

// Typing into a job's session (/api/send), opening a blank terminal (/api/terminal) and adding an image to a Claude
// window's prompt (/api/image) are the terminal too: refused
// from another device unless allowTerminal. The folder picker and setup, which work the Mac's own screen and
// config, are refused from another device always.
func TestRemoteRefusesTerminalAndHostActions(t *testing.T) {
	testharness.Parallel(t)
	for _, allow := range []bool{false, true} {
		rm := startRemote(t, allow)
		for path, refused := range map[string]bool{
			"/api/send":          !allow,
			"/api/terminal":      !allow,
			"/api/image":         !allow,
			"/api/choose-folder": true,
			"/api/setup":         true,
			"/api/update":        true,
			"/api/version/check": true,
			"/api/guide/seen":    false,
		} {
			w := serve(rm.lan, rm.request("POST", path))
			if refused != (w.Code == http.StatusForbidden) {
				t.Errorf("allowTerminal %v, %s: %d (%s)", allow, path, w.Code, w.Body)
			}
		}
	}
}

// The setup wizard's look at the home folder for Claude config folders is the Mac's own: refused from another
// device.
func TestRemoteRefusesClaudeFolders(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	if w := serve(rm.lan, rm.request("GET", "/api/setup/claude-folders")); w.Code != http.StatusForbidden {
		t.Errorf("claude-folders from a remote device: %d (%s)", w.Code, w.Body)
	}
}

// The folder picker shows on the Mac's screen: a remote device isn't offered it.
func TestRemoteStateOffersNoFolderPicker(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	rm.server.Chooser = pickNothing{}
	var st struct {
		CanChooseFolder bool `json:"canChooseFolder"`
	}
	w := serve(rm.lan, rm.request("GET", "/api/state"))
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.CanChooseFolder {
		t.Errorf("canChooseFolder on a remote device: %v %v", st.CanChooseFolder, err)
	}
}

// After 5 wrong or missing tokens from one address within a minute, it gets 429 for 15 minutes, even with the
// right token; another address doesn't.
func TestRemoteRateLimit(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	bad := func() *http.Request {
		r := rm.request("GET", "/api/state")
		r.Header.Set("Authorization", "Bearer "+strings.Repeat("f", 64))
		return r
	}
	for i := range 5 {
		if w := serve(rm.lan, bad()); w.Code != http.StatusUnauthorized {
			t.Fatalf("bad token %d: %d", i+1, w.Code)
		}
		rm.now = rm.now.Add(10 * time.Second)
	}
	if w := serve(rm.lan, bad()); w.Code != http.StatusTooManyRequests {
		t.Errorf("the sixth bad token: %d", w.Code)
	}
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusTooManyRequests {
		t.Errorf("the right token while blocked: %d", w.Code)
	}
	other := rm.request("GET", "/api/state")
	other.RemoteAddr = "192.168.1.21:5000"
	if w := serve(rm.lan, other); w.Code != http.StatusOK {
		t.Errorf("another address: %d", w.Code)
	}
	rm.now = rm.now.Add(14 * time.Minute)
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusTooManyRequests {
		t.Errorf("14 minutes on: %d", w.Code)
	}
	rm.now = rm.now.Add(2 * time.Minute)
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusOK {
		t.Errorf("15 minutes on: %d", w.Code)
	}
}

// Bad tokens spread over more than a minute don't block.
func TestRemoteRateLimitIsPerMinute(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	for i := range 10 {
		r := rm.request("GET", "/api/state")
		r.Header.Del("Authorization")
		if w := serve(rm.lan, r); w.Code != http.StatusUnauthorized {
			t.Fatalf("missing token %d: %d", i+1, w.Code)
		}
		rm.now = rm.now.Add(16 * time.Second) // never 5 within a minute
	}
}

func TestRotatingSignsOutRemoteDevices(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusOK {
		t.Fatalf("before: %d", w.Code)
	}
	next, err := server.RotateRemoteToken(rm.dir)
	if err != nil || string(next) == rm.remoteToken {
		t.Fatalf("rotate: %q %v", next, err)
	}
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusUnauthorized {
		t.Errorf("the old token: %d", w.Code)
	}
	rm.remoteToken = string(next)
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusOK {
		t.Errorf("the new token: %d", w.Code)
	}
	if again, _ := server.ReadRemoteToken(rm.dir); string(again) != string(next) {
		t.Errorf("read after rotate %q", again)
	}
}

// The first sign-in from an address posts one notification naming it; another from the same address posts none.
func TestNewRemoteAddressIsNotified(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	serve(rm.lan, rm.request("GET", "/api/state"))
	serve(rm.lan, rm.request("GET", "/api/state"))
	bad := rm.request("GET", "/api/state")
	bad.RemoteAddr = "192.168.1.30:5000"
	bad.Header.Del("Authorization")
	serve(rm.lan, bad) // no sign-in: no notification
	var got []string
	for range 100 {
		if got = rm.notes.all(); len(got) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	got = rm.notes.all()
	if len(got) != 1 || !strings.Contains(got[0], "192.168.1.20") || !strings.Contains(got[0], "code-factory remote rotate") || !strings.Contains(got[0], "Rotate remote token…") {
		t.Errorf("notifications %q", got)
	}
}

// The state says remote access is on to every device, and which one it is: the remote link is the loopback
// console's only, and the terminal is hidden on a remote device unless allowed.
func TestStateTellsTheBanner(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	rm.server.RemoteLevel = func() string { return "LAN" }
	var st struct {
		Remote struct {
			Level    string `json:"level"`
			Remote   bool   `json:"remote"`
			Terminal bool   `json:"terminal"`
		} `json:"remote"`
	}
	w := serve(rm.lan, rm.request("GET", "/api/state"))
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Remote.Level != "LAN" || !st.Remote.Remote || st.Remote.Terminal {
		t.Errorf("on the LAN: %+v %v", st.Remote, err)
	}
	if strings.Contains(w.Body.String(), rm.remoteToken) {
		t.Error("the state carries the remote token")
	}
}

func TestLoopbackStateShowsTheLink(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	var st struct {
		Remote struct {
			Level    string `json:"level"`
			Remote   bool   `json:"remote"`
			Terminal bool   `json:"terminal"`
		} `json:"remote"`
	}
	local := func() *http.Request {
		r := httptestRequest("GET", "/api/state", "127.0.0.1:7390")
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Authorization", "Bearer "+rm.localToken)
		return r
	}
	w := serve(rm.local, local())
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Remote.Level != "" || st.Remote.Remote || !st.Remote.Terminal {
		t.Errorf("off: %+v %v", st.Remote, err)
	}
	rm.server.RemoteLevel = func() string { return "LAN" }
	w = serve(rm.local, local())
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Remote.Level != "LAN" || st.Remote.Remote || !st.Remote.Terminal {
		t.Errorf("on, here: %+v %v", st.Remote, err)
	}
}

// The remote link, with its QR code, is a page of the loopback listener's own, which only a browser's navigation
// from the Mac's console gets: it takes the local token (the console's link carries it in the query), and
// Sec-Fetch-Dest: document (not the page's scripts). The API never carries the remote token.
func TestRemoteLinkPage(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	link := "http://192.168.1.10:7391/#token=" + rm.remoteToken
	rm.server.RemoteLinks = func() ([]server.RemoteLink, error) { return []server.RemoteLink{{Level: "LAN", URL: link}}, nil }
	get := func(dest, token string) *http.Request {
		path := "/remote-link"
		if token != "" {
			path += "?token=" + token
		}
		r := httptestRequest("GET", path, "127.0.0.1:7390")
		r.RemoteAddr = "127.0.0.1:5000"
		if dest != "" {
			r.Header.Set("Sec-Fetch-Dest", dest)
		}
		return r
	}
	if w := serve(rm.local, get("document", rm.localToken)); w.Code != http.StatusNotFound {
		t.Errorf("remote access off: %d", w.Code)
	}
	rm.server.RemoteLevel = func() string { return "LAN" }
	w := serve(rm.local, get("document", rm.localToken))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), link) || !strings.Contains(w.Body.String(), "<svg") ||
		!strings.Contains(w.Body.String(), "unencrypted") || !strings.Contains(w.Body.String(), "network you trust") {
		t.Errorf("the link page: %d %s", w.Code, w.Body)
	}
	for _, dest := range []string{"", "empty", "iframe"} {
		if w := serve(rm.local, get(dest, rm.localToken)); w.Code != http.StatusForbidden {
			t.Errorf("Sec-Fetch-Dest %q: %d", dest, w.Code)
		}
	}
	// Another process on the Mac, without the local token, gets nothing: no token, a wrong one, the remote
	// one, or the local one as a header (the link takes it in the query only).
	for name, r := range map[string]*http.Request{
		"no token":     get("document", ""),
		"wrong token":  get("document", strings.Repeat("b", 64)),
		"remote token": get("document", rm.remoteToken),
		"curl":         get("", ""),
	} {
		w := serve(rm.local, r)
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
		if strings.Contains(w.Body.String(), rm.remoteToken) {
			t.Errorf("%s: the remote token leaked", name)
		}
	}
}

// pickNothing is a folder picker that is never shown.
type pickNothing struct{}

func (pickNothing) ChooseFolder(context.Context, picker.Kind, string) (string, error) { return "", nil }

// An IPv6 device has a whole /64 of addresses: bad tokens from several of them add up to one block, which covers
// every address in the /64 and no other network's.
func TestRemoteRateLimitCountsAnIPv6Network(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	from := func(addr string, token string) *http.Request {
		r := rm.request("GET", "/api/state")
		r.RemoteAddr = addr
		r.Header.Set("Authorization", "Bearer "+token)
		return r
	}
	wrong := strings.Repeat("f", 64)
	for i, addr := range []string{"[fd00::20]:5000", "[fd00::21]:5000", "[fd00::abcd:1]:5000", "[fd00::ffff:ffff:ffff:fffe]:5000", "[fd00::22]:5000"} {
		if w := serve(rm.lan, from(addr, wrong)); w.Code != http.StatusUnauthorized {
			t.Fatalf("bad token %d from %s: %d", i+1, addr, w.Code)
		}
		rm.now = rm.now.Add(5 * time.Second)
	}
	for addr, want := range map[string]int{
		"[fd00::99]:5000":       http.StatusTooManyRequests, // never sent a token, but in the blocked /64
		"[fd00::20]:5000":       http.StatusTooManyRequests,
		"[fd00:0:0:1::20]:5000": http.StatusOK, // the next /64
		"192.168.1.20:5000":     http.StatusOK,
	} {
		if w := serve(rm.lan, from(addr, rm.remoteToken)); w.Code != want {
			t.Errorf("the right token from %s: %d, want %d", addr, w.Code, want)
		}
	}
	rm.now = rm.now.Add(15 * time.Minute)
	if w := serve(rm.lan, from("[fd00::99]:5000", rm.remoteToken)); w.Code != http.StatusOK {
		t.Errorf("15 minutes on: %d", w.Code)
	}
}

// An IPv4 address is still counted by itself: bad tokens from its neighbours don't add up.
func TestRemoteRateLimitCountsAnIPv4AddressAlone(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	for i := range 8 {
		r := rm.request("GET", "/api/state")
		r.RemoteAddr = fmt.Sprintf("192.168.1.%d:5000", 30+i)
		r.Header.Del("Authorization")
		if w := serve(rm.lan, r); w.Code != http.StatusUnauthorized {
			t.Fatalf("missing token %d: %d", i+1, w.Code)
		}
	}
}

// The new-device notification still counts exact addresses: two in one IPv6 /64 are two new devices.
func TestNewDeviceNotificationCountsExactAddresses(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	for _, addr := range []string{"[fd00::20]:5000", "[fd00::21]:5000", "[fd00::20]:5001"} {
		r := rm.request("GET", "/api/state")
		r.RemoteAddr = addr
		if w := serve(rm.lan, r); w.Code != http.StatusOK {
			t.Fatalf("%s: %d", addr, w.Code)
		}
	}
	var got []string
	for range 100 {
		if got = rm.notes.all(); len(got) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	got = rm.notes.all()
	if len(got) != 2 {
		t.Errorf("notifications %q, want one for each of fd00::20 and fd00::21", got)
	}
}

// Closing a blank terminal goes with opening one: a remote device without allowTerminal is refused it, at the
// LAN level (the remote token) and the Internet level (a passkey session). Open in Claude's Remote Control link isn't
// the terminal: it is admitted either way, so a change to its rule is a deliberate one.
func TestRemoteTerminalCloseOnlyWhenAllowedAndRemoteControlAlways(t *testing.T) {
	testharness.Parallel(t)
	for _, allow := range []bool{false, true} {
		rm := startRemote(t, allow)
		in := startInternet(t, 443, allow)
		in.enroll(t, "phone")
		s := in.signIn(t, "phone")
		levels := map[string]func(method, path string) *httptest.ResponseRecorder{
			"LAN": func(method, path string) *httptest.ResponseRecorder {
				return serve(rm.lan, rm.request(method, path))
			},
			"Internet": func(method, path string) *httptest.ResponseRecorder {
				return serve(in.h, in.request(method, path, s))
			},
		}
		for level, do := range levels {
			w := do("POST", "/api/terminal/close")
			if allow && w.Code == http.StatusForbidden {
				t.Errorf("%s, allowTerminal on, closing a blank terminal: %d (%s)", level, w.Code, w.Body)
			}
			if !allow && (w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "remote.allowTerminal")) {
				t.Errorf("%s, allowTerminal off, closing a blank terminal: %d (%s), want 403", level, w.Code, w.Body)
			}
			if w := do("GET", "/api/remote-control?job=x"); w.Code == http.StatusForbidden {
				t.Errorf("%s, allowTerminal %v, the Remote Control link: %d (%s)", level, allow, w.Code, w.Body)
			}
		}
	}
}
