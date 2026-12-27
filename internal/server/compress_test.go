package server_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// bundledPage is a built page of several files, the terminal's own chunk among them.
var bundledPage = fstest.MapFS{
	"index.html":             {Data: []byte("<!doctype html><title>Code Factory</title>")},
	"assets/index-Ab12.js":   {Data: []byte(strings.Repeat("console.log('index');\n", 500))},
	"assets/chunk-Cd34.js":   {Data: []byte(strings.Repeat("console.log('terminal');\n", 500))},
	"assets/index-Ef56.css":  {Data: []byte(strings.Repeat(".job { color: red }\n", 500))},
	"assets/font-Gh78.woff2": {Data: []byte("compressed already")},
}

// listener is one of the server's two listeners, and a request to it that its guard admits.
type listener struct {
	h       http.Handler
	request func(path string) *http.Request
}

// bothListeners are the loopback listener and the Internet level's, of a server serving bundledPage.
func bothListeners(t *testing.T) map[string]listener {
	t.Helper()
	in := startInternetPage(t, 443, false, bundledPage)
	in.enroll(t, "phone")
	session := in.signIn(t, "phone")
	return map[string]listener{
		"loopback": {in.server, func(path string) *http.Request {
			r := httptestRequest("GET", path, "127.0.0.1:7390")
			r.RemoteAddr = "127.0.0.1:50000"
			r.Header.Set("Authorization", "Bearer "+in.local)
			return r
		}},
		"internet": {in.h, func(path string) *http.Request { return in.request("GET", path, session) }},
	}
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("not whole gzip: %v", err)
	}
	return out
}

var answeredAt = regexp.MustCompile(`"answeredAt":"[^"]+"`)

// untimed is an answer without the second the state says it was given at, which can change between two reads.
func untimed(b []byte) []byte { return answeredAt.ReplaceAll(b, []byte(`"answeredAt":""`)) }

// headersBut is w's headers without the two that say how it is encoded.
func headersBut(w *httptest.ResponseRecorder) string {
	h := w.Header().Clone()
	h.Del("Content-Encoding")
	h.Del("Vary")
	b, _ := json.Marshal(h)
	return string(b)
}

// The built JS and CSS, and the state, go out gzipped to a client that takes gzip and as they are to one that
// doesn't, on both listeners, with every other header the same.
func TestGzipWhereAccepted(t *testing.T) {
	testharness.Parallel(t)
	for name, l := range bothListeners(t) {
		for path, ct := range map[string]string{
			"/assets/index-Ab12.js":  "text/javascript; charset=utf-8",
			"/assets/chunk-Cd34.js":  "text/javascript; charset=utf-8",
			"/assets/index-Ef56.css": "text/css; charset=utf-8",
			"/api/state":             "application/json",
		} {
			plain := serve(l.h, l.request(path))
			if plain.Code != http.StatusOK || plain.Header().Get("Content-Encoding") != "" || plain.Header().Get("Vary") != "Accept-Encoding" {
				t.Errorf("%s %s, no Accept-Encoding: %d %v", name, path, plain.Code, plain.Header())
			}
			if f, ok := bundledPage[strings.TrimPrefix(path, "/")]; ok && !bytes.Equal(plain.Body.Bytes(), f.Data) {
				t.Errorf("%s %s: not the built file", name, path)
			}
			cache := "private, max-age=31536000, immutable"
			if path == "/api/state" {
				cache = "no-store"
				if !json.Valid(plain.Body.Bytes()) {
					t.Errorf("%s %s: not JSON: %s", name, path, plain.Body)
				}
			}
			for range 2 { // the second answer of an asset is the kept one
				r := l.request(path)
				r.Header.Set("Accept-Encoding", "gzip, deflate, br, zstd")
				w := serve(l.h, r)
				if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" ||
					w.Header().Get("Content-Type") != ct || w.Header().Get("Cache-Control") != cache {
					t.Fatalf("%s %s, gzip: %d %v", name, path, w.Code, w.Header())
				}
				if got := gunzip(t, w.Body.Bytes()); !bytes.Equal(untimed(got), untimed(plain.Body.Bytes())) {
					t.Errorf("%s %s: decompresses to %d bytes, not the %d of the plain answer", name, path, len(got), plain.Body.Len())
				}
				if a, b := headersBut(w), headersBut(plain); a != b {
					t.Errorf("%s %s: headers\n%s\nwant the plain answer's\n%s", name, path, a, b)
				}
			}
		}
	}
}

// Only a client that takes gzip gets it: Accept-Encoding's weights and wildcard count.
func TestAcceptEncoding(t *testing.T) {
	testharness.Parallel(t)
	l := bothListeners(t)["loopback"]
	for _, c := range []struct {
		accept []string
		gzip   bool
	}{
		{[]string{"gzip"}, true},
		{[]string{"GZIP"}, true},
		{[]string{"br;q=1.0, gzip;q=0.8, *;q=0.1"}, true},
		{[]string{"br", "gzip"}, true}, // two header lines
		{[]string{"*"}, true},
		{[]string{"gzip ; q=0.001"}, true},
		{[]string{""}, false},
		{[]string{"identity"}, false},
		{[]string{"br, deflate"}, false},
		{[]string{"gzip;q=0"}, false},
		{[]string{"gzip;foo=bar;q=0"}, false},
		{[]string{"gzip; Q=0.000"}, false},
		{[]string{"*, gzip;q=0"}, false},
		{[]string{"*;q=0"}, false},
		{[]string{"gzip;q=high"}, false},
		{[]string{"notgzip"}, false},
	} {
		for _, path := range []string{"/assets/index-Ab12.js", "/api/state"} {
			r := l.request(path)
			r.Header["Accept-Encoding"] = c.accept
			w := serve(l.h, r)
			want := ""
			if c.gzip {
				want = "gzip"
			}
			if got := w.Header().Get("Content-Encoding"); got != want || w.Header().Get("Vary") != "Accept-Encoding" {
				t.Errorf("%s, Accept-Encoding %q: Content-Encoding %q, want %q; Vary %q", path, c.accept, got, want, w.Header().Get("Vary"))
			}
		}
	}
}

// Everything else is as it was for a client that takes gzip: other assets, the page, and the guards' and the routes'
// refusals.
func TestTheRestIsNotCompressed(t *testing.T) {
	testharness.Parallel(t)
	for name, l := range bothListeners(t) {
		for what, c := range map[string]struct {
			path   string
			change func(*http.Request)
			code   int
		}{
			"a font":           {"/assets/font-Gh78.woff2", func(*http.Request) {}, http.StatusOK},
			"the page":         {"/", func(*http.Request) {}, http.StatusOK},
			"a missing asset":  {"/assets/gone-1.js", func(*http.Request) {}, http.StatusNotFound},
			"no credential":    {"/api/state", func(r *http.Request) { r.Header.Del("Authorization"); r.Header.Del("Cookie") }, http.StatusUnauthorized},
			"another hostname": {"/api/state", func(r *http.Request) { r.Host = "evil.example" }, http.StatusForbidden},
		} {
			plain, zipped := l.request(c.path), l.request(c.path)
			c.change(plain)
			c.change(zipped)
			zipped.Header.Set("Accept-Encoding", "gzip")
			a, b := serve(l.h, plain), serve(l.h, zipped)
			if a.Code != c.code || b.Code != c.code || a.Body.String() != b.Body.String() || b.Header().Get("Content-Encoding") != "" ||
				b.Header().Get("Vary") != "" || headersBut(a) != headersBut(b) {
				t.Errorf("%s, %s: %d %v, with gzip accepted %d %v; want %d, the same and not compressed", name, what, a.Code, a.Header(), b.Code, b.Header(), c.code)
			}
		}
	}
}

// Requests for an asset at once, the first ones among them, all get the whole file.
func TestAssetsAtOnce(t *testing.T) {
	testharness.Parallel(t)
	l := bothListeners(t)["loopback"]
	var wg sync.WaitGroup
	for range 8 {
		for _, name := range []string{"assets/index-Ab12.js", "assets/chunk-Cd34.js"} {
			wg.Go(func() {
				r := l.request("/" + name)
				r.Header.Set("Accept-Encoding", "gzip")
				zr, err := gzip.NewReader(serve(l.h, r).Body)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					return
				}
				if got, err := io.ReadAll(zr); err != nil || !bytes.Equal(got, bundledPage[name].Data) {
					t.Errorf("%s: %d bytes, %v", name, len(got), err)
				}
			})
		}
	}
	wg.Wait()
}

// The state is gzipped and polled, and holds text strangers write, so its size could give away a secret in it: it
// holds none of code-factory's, with a job running and remote access's files made.
func TestStateCarriesNoSecret(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	remote, err := server.ReadRemoteToken(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	hook := s.ClaudeRuns()[0].Env[sessions.HookTokenVar]
	if hook == "" || hook == testharness.Forbidden[sessions.HookTokenVar] {
		t.Fatalf("the job's hook token: %q", hook)
	}
	code, body := s.Do(s.Request("GET", "/api/state", nil))
	if code != http.StatusOK || !strings.Contains(string(body), j.ID) {
		t.Fatalf("GET /api/state: %d %s", code, body)
	}
	for what, secret := range map[string]string{"local token": s.Token, "remote token": string(remote), "hook token": hook} {
		if strings.Contains(string(body), secret) {
			t.Errorf("the state carries the %s", what)
		}
	}
}
