package server_test

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// remoteLinkWith is the remote link page at the LAN level, from a server whose built page is page.
func remoteLinkWith(t *testing.T, page fs.FS) (http.Handler, string) {
	t.Helper()
	token := strings.Repeat("a", 64)
	s := server.New(&config.Config{}, page, &server.Guard{Port: 7390, Token: []byte(token)})
	s.RemoteLevel = func() string { return "LAN" }
	s.RemoteLinks = func() ([]server.RemoteLink, error) {
		return []server.RemoteLink{{Level: "LAN", URL: "http://192.168.1.10:7391/#token=" + strings.Repeat("r", 64)}}, nil
	}
	r := httptestRequest("GET", "/remote-link?token="+token, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Sec-Fetch-Dest", "document")
	w := serve(s, r)
	if w.Code != http.StatusOK {
		t.Fatalf("the link page: %d %s", w.Code, w.Body)
	}
	return s, w.Body.String()
}

var stylesheetLink = regexp.MustCompile(`<link rel="stylesheet" href="([^"]*)">`)

// The remote link page takes the console's own stylesheet (the one the built index.html links, its name hashed), so
// it goes light or dark with the console; the stylesheet answers on the loopback listener with no token. Its QR code
// stays black on a white box, whatever the scheme.
func TestRemoteLinkPageLinksTheConsoleStylesheet(t *testing.T) {
	testharness.Parallel(t)
	page := fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><html><head><script type="module" crossorigin src="/assets/index-Ab12.js"></script>
<link rel="stylesheet" crossorigin href="/assets/index-Cd34_x.css"></head><body><div id="root"></div></body></html>`)},
		"assets/index-Ab12.js":    {Data: []byte("console.log(1)")},
		"assets/index-Cd34_x.css": {Data: []byte(":root{--bg:#fff}")},
	}
	h, body := remoteLinkWith(t, page)
	m := stylesheetLink.FindStringSubmatch(body)
	if m == nil || m[1] != "/assets/index-Cd34_x.css" {
		t.Fatalf("no link to the console's stylesheet: %s", body)
	}
	r := httptestRequest("GET", m[1], "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:5000"
	if w := serve(h, r); w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Errorf("the stylesheet without a token: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(body, `class="remote-link"`) {
		t.Errorf("the page's body isn't marked for the stylesheet: %s", body)
	}
	if strings.Contains(body, "font-family") || strings.Contains(body, "font-size") {
		t.Errorf("inline fonts left over the console's: %s", body)
	}
	if !strings.Contains(body, `<rect width=`) || !strings.Contains(body, `fill="#fff"/><path fill="#000"`) ||
		!strings.Contains(body, "background: #fff") {
		t.Errorf("the QR code isn't black on white: %s", body)
	}
}

// A checkout that hasn't built the page (dist/ holds only .gitkeep) still gets the remote link page, with no link to a
// stylesheet.
func TestRemoteLinkPageWithoutABuiltStylesheet(t *testing.T) {
	testharness.Parallel(t)
	for name, page := range map[string]fs.FS{
		"nothing built": fstest.MapFS{".gitkeep": {}},
		"no stylesheet": fstest.MapFS{"index.html": {Data: []byte(`<!doctype html><div id="root"></div>`)}},
		"a stylesheet it doesn't have": fstest.MapFS{
			"index.html": {Data: []byte(`<link rel="stylesheet" href="/assets/gone-1.css">`)}},
	} {
		_, body := remoteLinkWith(t, page)
		if strings.Contains(body, "<link") || !strings.Contains(body, "<svg") {
			t.Errorf("%s: %s", name, body)
		}
	}
}
