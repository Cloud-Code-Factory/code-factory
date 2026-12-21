package server_test

import (
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// builtPage is a built page whose index.html links its hashed stylesheet, as Vite writes it, plus a script and a
// second stylesheet the guard keeps behind the session.
func builtPage() fs.FS {
	return fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><html><head><script type="module" crossorigin src="/assets/index-Ab12.js"></script>
<link rel="stylesheet" crossorigin href="/assets/index-Cd34_x.css"></head><body><div id="root"></div></body></html>`)},
		"assets/index-Ab12.js":    {Data: []byte("console.log(1)")},
		"assets/index-Cd34_x.css": {Data: []byte(":root{--bg:#fff}")},
		"assets/other.css":        {Data: []byte("body{}")},
	}
}

const consoleCSS = "/assets/index-Cd34_x.css"

// passkeyPageBody is GET path at the Internet level with no session, which answers 200.
func passkeyPageBody(t *testing.T, in *inet, path string) string {
	t.Helper()
	w := serve(in.h, in.request("GET", path, ""))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	return w.Body.String()
}

// The enroll and sign-in pages link the console's own stylesheet, the one the built index.html links, and take their
// look from its .passkey-page rules: no look-only inline styles. The ceremony's hooks stay.
func TestPasskeyPagesLinkTheConsoleStylesheet(t *testing.T) {
	testharness.Parallel(t)
	in := startInternetPage(t, 443, false, builtPage())
	check := func(path, mode string) {
		t.Helper()
		body := passkeyPageBody(t, in, path)
		m := stylesheetLink.FindStringSubmatch(body)
		if m == nil || m[1] != consoleCSS {
			t.Errorf("%s: no link to the console's stylesheet: %s", path, body)
		}
		if !strings.Contains(body, `class="passkey-page"`) || !strings.Contains(body, `data-mode="`+mode+`"`) {
			t.Errorf("%s: the body isn't marked for the stylesheet, or lost its mode: %s", path, body)
		}
		if strings.Contains(body, "style=") {
			t.Errorf("%s: inline styles left over the console's: %s", path, body)
		}
		for _, hook := range []string{`id="go"`, `id="status" role="status" aria-live="polite"`, `<script src="/passkey.js"></script>`} {
			if !strings.Contains(body, hook) {
				t.Errorf("%s: lost %s: %s", path, hook, body)
			}
		}
	}
	check("/enroll", "enroll")
	in.enroll(t, "cred-1")
	check("/login", "login")
}

// A checkout that hasn't built the page still gets both pages, unstyled, with no link to a stylesheet, and the guard
// admits no asset before sign-in.
func TestPasskeyPagesWithoutABuiltStylesheet(t *testing.T) {
	testharness.Parallel(t)
	in := startInternetPage(t, 443, false, os.DirFS(pwaPage(t)))
	if body := passkeyPageBody(t, in, "/enroll"); strings.Contains(body, "<link") || !strings.Contains(body, `id="go"`) {
		t.Errorf("/enroll: %s", body)
	}
	in.enroll(t, "cred-1")
	if body := passkeyPageBody(t, in, "/login"); strings.Contains(body, "<link") || !strings.Contains(body, `id="go"`) {
		t.Errorf("/login: %s", body)
	}
	if w := serve(in.h, in.request("GET", "/assets/index-Cd34_x.css", "")); w.Code != http.StatusUnauthorized {
		t.Errorf("an asset before sign-in, with nothing built: %d", w.Code)
	}
}

// Before sign-in the Internet level's guard admits exactly the console's stylesheet: while no passkey exists (every
// other asset 404s, as all else but enrollment does) and once one does with no session (every other asset 401s).
func TestInternetGuardAdmitsOnlyTheConsoleStylesheetBeforeSignIn(t *testing.T) {
	testharness.Parallel(t)
	in := startInternetPage(t, 443, false, builtPage())
	others := []string{"/assets/index-Ab12.js", "/assets/other.css", "/assets/index-Cd34_x.css.map",
		"/assets/../assets/index-Cd34_x.css", "/assets//index-Cd34_x.css", "/assets/index-Cd34_x.css/",
		"/assets/./index-Cd34_x.css", "/x/../assets/index-Cd34_x.css", "/ASSETS/index-Cd34_x.css"}
	stage := func(name string, refused int) {
		t.Helper()
		w := serve(in.h, in.request("GET", consoleCSS, ""))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
			t.Errorf("%s: the console's stylesheet: %d %s", name, w.Code, w.Header().Get("Content-Type"))
		}
		for _, p := range others {
			if w := serve(in.h, in.request("GET", p, "")); w.Code != refused {
				t.Errorf("%s: %s: %d, want %d", name, p, w.Code, refused)
			}
		}
		if w := serve(in.h, in.request("POST", consoleCSS, "")); w.Code == http.StatusOK {
			t.Errorf("%s: a POST to the stylesheet was admitted", name)
		}
	}
	stage("no passkey", http.StatusNotFound)
	in.enroll(t, "cred-1")
	stage("a passkey, no session", http.StatusUnauthorized)

	session := in.signIn(t, "cred-1")
	for _, p := range []string{consoleCSS, "/assets/index-Ab12.js", "/assets/other.css"} {
		if w := serve(in.h, in.request("GET", p, session)); w.Code != http.StatusOK {
			t.Errorf("signed in: %s: %d", p, w.Code)
		}
	}
}
