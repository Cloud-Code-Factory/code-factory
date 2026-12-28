package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

const guardPort = 7390

var guardToken = strings.Repeat("ab", 32)

// guarded is a server behind the loopback guard on guardPort, serving page.
func guarded(t *testing.T, page fstest.MapFS) *Server {
	t.Helper()
	if page == nil {
		page = fstest.MapFS{}
	}
	return New(config.Empty(filepath.Join(t.TempDir(), "config.yaml")), page, &Guard{Port: guardPort, Token: []byte(guardToken)})
}

type call struct {
	method, path, host, origin, auth, peer string
}

func (c call) request() *http.Request {
	if c.method == "" {
		c.method = http.MethodGet
	}
	r := httptest.NewRequest(c.method, c.path, nil)
	r.Host = c.host
	if r.Host == "" {
		r.Host = "127.0.0.1:7390"
	}
	r.RemoteAddr = c.peer
	if r.RemoteAddr == "" {
		r.RemoteAddr = "127.0.0.1:50000"
	}
	if c.origin != "" {
		r.Header.Set("Origin", c.origin)
	}
	if c.auth != "" {
		r.Header.Set("Authorization", c.auth)
	}
	return r
}

func admit(c call) (int, string) {
	g := &Guard{Port: guardPort, Token: []byte(guardToken)}
	return g.Admit(c.request())
}

// The API takes only the page: on Code Factory's own loopback address and origin, with the local token.
func TestAPIAdmitsOnlyThePage(t *testing.T) {
	page := "http://127.0.0.1:7390"
	bearerToken := "Bearer " + guardToken
	cases := []struct {
		name string
		c    call
		want int
	}{
		{"the page with its origin", call{method: "POST", path: "/api/start", origin: page, auth: bearerToken}, 0},
		{"the page reading without an origin", call{path: "/api/state", auth: bearerToken}, 0},
		{"localhost as host and origin", call{method: "POST", path: "/api/start", host: "localhost:7390", origin: "http://localhost:7390", auth: bearerToken}, 0},
		{"IPv6 loopback as host and origin", call{method: "POST", path: "/api/start", host: "[::1]:7390", origin: "http://[::1]:7390", auth: bearerToken}, 0},
		{"another site's origin", call{method: "POST", path: "/api/start", origin: "http://evil.example", auth: bearerToken}, 403},
		{"another port's origin", call{method: "POST", path: "/api/start", origin: "http://127.0.0.1:7391", auth: bearerToken}, 403},
		{"an https origin", call{method: "POST", path: "/api/start", origin: "https://127.0.0.1:7390", auth: bearerToken}, 403},
		{"an origin with a path", call{method: "POST", path: "/api/start", origin: page + "/", auth: bearerToken}, 403},
		{"the null origin", call{method: "POST", path: "/api/start", origin: "null", auth: bearerToken}, 403},
		{"a rebinding host", call{path: "/api/state", host: "evil.example:7390", auth: bearerToken}, 403},
		{"another port's host", call{path: "/api/state", host: "127.0.0.1:7391", auth: bearerToken}, 403},
		{"a host without a port", call{path: "/api/state", host: "localhost", auth: bearerToken}, 403},
		{"an upper-case host", call{path: "/api/state", host: "LOCALHOST:7390", auth: bearerToken}, 403},
		{"a change without an origin", call{method: "POST", path: "/api/start", auth: bearerToken}, 403},
		{"the terminal without an origin", call{path: "/api/term", auth: bearerToken}, 403},
		{"no token", call{method: "POST", path: "/api/start", origin: page}, 401},
		{"a wrong token", call{method: "POST", path: "/api/start", origin: page, auth: "Bearer " + strings.Repeat("cd", 32)}, 401},
		{"a lower-case scheme", call{path: "/api/state", auth: "bearer " + guardToken}, 401},
		{"the token only in the query", call{path: "/api/state?token=" + guardToken}, 401},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, reason := admit(tc.c)
			if code != tc.want {
				t.Fatalf("Admit = %d %q, want %d", code, reason, tc.want)
			}
			if code == 0 && reason != "" {
				t.Errorf("admitted with a reason %q", reason)
			}
			if code != 0 && reason == "" {
				t.Errorf("refused %d without a reason", code)
			}
			if code == 401 && !strings.Contains(reason, "open the link Code Factory printed") {
				t.Errorf("the 401 says %q, which the page doesn't recognise", reason)
			}
		})
	}
}

// An empty configured token admits no API call, not even one with an empty bearer.
func TestAnEmptyTokenAdmitsNothing(t *testing.T) {
	g := &Guard{Port: guardPort}
	r := call{path: "/api/state", auth: "Bearer "}.request()
	if code, _ := g.Admit(r); code != 401 {
		t.Errorf("Admit = %d, want 401", code)
	}
}

func TestPeers(t *testing.T) {
	for peer, want := range map[string]int{
		"127.0.0.1:5000":        0,
		"[::1]:5000":            0,
		"[::ffff:127.0.0.1]:80": 0,
		"192.168.1.20:4444":     403,
		"[fe80::1%en0]:4444":    403,
		"not an address":        403,
	} {
		if code, _ := admit(call{path: "/", peer: peer}); code != want {
			t.Errorf("peer %s: Admit = %d, want %d", peer, code, want)
		}
	}
}

func TestPeerAddr(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:5000":         "127.0.0.1",
		"[::1]:5000":             "::1",
		"[::ffff:10.0.0.1]:5000": "10.0.0.1",
		"10.0.0.2":               "10.0.0.2",
		"[fe80::1%en0]:5000":     "fe80::1%en0",
		"::ffff:192.168.1.1":     "192.168.1.1",
	}
	for in, want := range cases {
		got, ok := peerAddr(in)
		if !ok || got.String() != want {
			t.Errorf("peerAddr(%q) = %v %v, want %s", in, got, ok, want)
		}
	}
	if got, ok := peerAddr("example.com:80"); ok || got.IsValid() {
		t.Errorf("peerAddr of a name = %v %v", got, ok)
	}
}

func TestBearer(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	if got := bearer(r); got != "" {
		t.Errorf("no token: %q", got)
	}
	r.Header.Set("Authorization", "Bearer  t1 ")
	if got := bearer(r); got != "t1" {
		t.Errorf("header: %q", got)
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Add("Sec-WebSocket-Protocol", "code-factory.v1")
	r.Header.Add("Sec-WebSocket-Protocol", "other, token.t2 , token.t3")
	if got := bearer(r); got != "t2" {
		t.Errorf("subprotocol: %q", got)
	}
	r.Header.Set("Authorization", "Basic xyz")
	if got := bearer(r); got != "t2" {
		t.Errorf("a non-bearer header should fall through to the subprotocol: %q", got)
	}
}

// The terminal's token comes as a subprotocol, since a browser's WebSocket can't send headers.
func TestTerminalTokenAsASubprotocol(t *testing.T) {
	r := call{path: "/api/term", origin: "http://127.0.0.1:7390"}.request()
	r.Header.Set("Sec-WebSocket-Protocol", "code-factory.v1, token."+guardToken)
	g := &Guard{Port: guardPort, Token: []byte(guardToken)}
	if code, reason := g.Admit(r); code != 0 {
		t.Errorf("Admit = %d %q", code, reason)
	}
}

func TestRemoteLinkPageTakesTheTokenOnlyInTheQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    call
		want int
	}{
		{"query token", call{path: "/remote-link?token=" + guardToken}, 0},
		{"no token", call{path: "/remote-link"}, 401},
		{"wrong token", call{path: "/remote-link?token=nope"}, 401},
		{"header token", call{path: "/remote-link", auth: "Bearer " + guardToken}, 401},
		{"foreign host", call{path: "/remote-link?token=" + guardToken, host: "evil.example:7390"}, 403},
	} {
		if code, reason := admit(tc.c); code != tc.want {
			t.Errorf("%s: Admit = %d %q, want %d", tc.name, code, reason, tc.want)
		}
	}
}

// Everything outside /api/ loads without the page token: the page, its assets, and a job's hook (which checks the
// job's own token).
func TestOutsideTheAPINeedsNoToken(t *testing.T) {
	for _, p := range []string{"/", "/assets/index-abc.js", "/hook/job-1", "/sw.js", "/manifest.webmanifest", "/login"} {
		if code, reason := admit(call{method: "POST", path: p}); code != 0 {
			t.Errorf("%s: Admit = %d %q", p, code, reason)
		}
	}
	if code, _ := admit(call{path: "/", host: "evil.example:7390"}); code != 403 {
		t.Errorf("a foreign host reached the page: %d", code)
	}
}

// The Mac's own console has the service worker, for the message it shows when Code Factory isn't running (ADR 0008).
func TestTheMacsConsoleHasTheServiceWorker(t *testing.T) {
	s := guarded(t, fstest.MapFS{"sw.js": {Data: []byte("// the worker")}})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, call{path: "/sw.js"}.request())
	if w.Code != 200 || w.Body.String() != "// the worker" || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("GET /sw.js = %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
}

func TestThePageItself(t *testing.T) {
	s := guarded(t, nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, call{path: "/"}.request())
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>Code Factory</title>") {
		t.Errorf("GET / = %d %q", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, call{path: "/", host: "evil.example:7390"}.request())
	if w.Code != 403 {
		t.Errorf("GET / with a foreign host = %d", w.Code)
	}

	built := guarded(t, fstest.MapFS{"index.html": {Data: []byte("<!doctype html><p>built")}})
	w = httptest.NewRecorder()
	built.ServeHTTP(w, call{path: "/"}.request())
	if w.Code != 200 || w.Body.String() != "<!doctype html><p>built" {
		t.Errorf("built page: %d %q", w.Code, w.Body.String())
	}
}

var wantHeaders = map[string]string{
	"Content-Security-Policy":    "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; manifest-src 'self'; worker-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
	"X-Content-Type-Options":     "nosniff",
	"Referrer-Policy":            "no-referrer",
	"Cross-Origin-Opener-Policy": "same-origin",
	"X-Frame-Options":            "DENY",
	"Cache-Control":              "no-store",
}

func TestEveryResponseCarriesTheSecurityHeaders(t *testing.T) {
	s := guarded(t, nil)
	for _, c := range []call{{path: "/"}, {path: "/api/state"}, {path: "/", peer: "10.0.0.1:1"}} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c.request())
		for k, v := range wantHeaders {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s (%d): %s = %q, want %q", c.path, w.Code, k, got, v)
			}
		}
	}
}

// A refusal is {"error": reason} as JSON.
func TestRefusalsAreJSON(t *testing.T) {
	s := guarded(t, nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, call{path: "/api/state"}.request())
	if w.Code != 401 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body) != 1 || !strings.Contains(body["error"], "open the link Code Factory printed") {
		t.Errorf("body %q (%v)", w.Body.String(), err)
	}

	w = httptest.NewRecorder()
	httpError(w, 418, "a <teapot>")
	if w.Code != 418 || w.Body.String() != `{"error":"a \u003cteapot\u003e"}`+"\n" {
		t.Errorf("httpError: %d %q", w.Code, w.Body.String())
	}
}

func TestAssets(t *testing.T) {
	s := guarded(t, fstest.MapFS{
		"assets/index-abc.js":  {Data: []byte("js")},
		"assets/style-1.css":   {Data: []byte("css")},
		"assets/font-3.woff2":  {Data: []byte("font")},
		"assets/blob-2.unknwn": {Data: []byte("blob")},
	})
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, call{path: p}.request())
		return w
	}
	for name, ct := range map[string]string{"index-abc.js": "text/javascript; charset=utf-8", "style-1.css": "text/css; charset=utf-8", "font-3.woff2": "font/woff2", "blob-2.unknwn": "application/octet-stream"} {
		w := get("/assets/" + name)
		if w.Code != 200 || w.Header().Get("Content-Type") != ct || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
			t.Errorf("%s: %d %q %q", name, w.Code, w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"))
		}
	}
	for _, p := range []string{"/assets/missing.js", "/assets/.hidden", "/assets/-x.js", "/assets/" + strings.Repeat("a", 129)} {
		if w := get(p); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if !assetName.MatchString(strings.Repeat("a", 128)) || assetName.MatchString("a/b") || assetName.MatchString("") {
		t.Error("assetName doesn't match its pattern")
	}
}

func TestCheckListen(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:0", "[::1]:7390", "127.0.0.1:7390"} {
		if err := CheckListen(ok); err != nil {
			t.Errorf("CheckListen(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:7390", ":7390", "192.168.1.20:7390", "localhost:7390"} {
		err := CheckListen(bad)
		if err == nil || !strings.Contains(err.Error(), "loopback address only") || !strings.Contains(err.Error(), bad) {
			t.Errorf("CheckListen(%q) = %v", bad, err)
		}
	}
	if err := CheckListen("no port"); err == nil {
		t.Error("an address without a port passed")
	}
}

var hexToken = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestTokenFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	tok, err := ReadToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !hexToken.Match(tok) {
		t.Errorf("token %q", tok)
	}
	info, err := os.Stat(filepath.Join(dir, "token"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v", info.Mode().Perm())
	}
	if d, _ := os.Stat(dir); d.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", d.Mode().Perm())
	}
	data, _ := os.ReadFile(filepath.Join(dir, "token"))
	if string(data) != string(tok)+"\n" {
		t.Errorf("file holds %q", data)
	}
	again, err := ReadToken(dir)
	if err != nil || string(again) != string(tok) {
		t.Errorf("after a restart: %q %v", again, err)
	}
}

func TestTokenFileAcceptsAnyValidHexLength(t *testing.T) {
	dir := t.TempDir()
	want := strings.Repeat("0f", 16)
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("  "+want+"\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadToken(dir); err != nil || string(got) != want {
		t.Errorf("ReadToken = %q %v", got, err)
	}
}

func TestMalformedTokenFileStopsTheStart(t *testing.T) {
	for _, contents := range []string{"not hex", strings.Repeat("A", 64), strings.Repeat("a", 31), strings.Repeat("a", 129), ""} {
		dir := t.TempDir()
		path := filepath.Join(dir, "token")
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ReadToken(dir)
		if err == nil || !strings.Contains(err.Error(), "isn't a token") || !strings.Contains(err.Error(), path) {
			t.Errorf("%q: %v", contents, err)
		}
		if data, _ := os.ReadFile(path); string(data) != contents {
			t.Errorf("%q: the file was replaced with %q", contents, data)
		}
	}
}

func TestRotatingLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	first, err := writeTokenFile(dir, "remote-token")
	if err != nil {
		t.Fatal(err)
	}
	second, err := writeTokenFile(dir, "remote-token")
	if err != nil {
		t.Fatal(err)
	}
	if string(first) == string(second) || !hexToken.Match(second) {
		t.Errorf("rotation: %q then %q", first, second)
	}
	if got, err := readTokenFile(dir, "remote-token"); err != nil || string(got) != string(second) {
		t.Errorf("read after rotate: %q %v", got, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "remote-token" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("folder holds %v", names)
	}
}
