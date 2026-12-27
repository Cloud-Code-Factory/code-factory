package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// hstsHeader has a browser that has opened the console once use only HTTPS for its hostname.
const hstsHeader = "Strict-Transport-Security"

// Every response at the Relay level carries HSTS, for the relay hostname alone: the pages, the API's answers, and
// each kind of refusal.
func TestEveryRelayLevelResponseCarriesHSTS(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, "")
	d := rig.phone(t)
	check := func(what, method, path, body string, want int) {
		t.Helper()
		st, b, resp := d.call(method, path, body)
		if st != want {
			t.Errorf("%s: %d, want %d (%s)", what, st, want, b)
		}
		if got := resp.Header.Values(hstsHeader); len(got) != 1 || got[0] != "max-age=31536000" {
			t.Errorf("%s (%d): %s = %q, want only max-age=31536000", what, st, hstsHeader, got)
		}
	}
	check("the console, locked", "GET", "/", "", http.StatusNotFound)
	check("the enrollment page", "GET", "/enroll", "", http.StatusOK)

	phone := newAuthenticator(t, relayOrigin)
	enrollDirect(t, rig, phone, relayName)
	check("the sign-in page", "GET", "/login", "", http.StatusOK)
	check("the console, signed out", "GET", "/", "", http.StatusSeeOther)
	check("the API, signed out", "GET", "/api/state", "", http.StatusUnauthorized)

	if st := d.login(phone); st != http.StatusOK {
		t.Fatalf("sign in: %d", st)
	}
	check("the console", "GET", "/", "", http.StatusOK)
	check("the API", "GET", "/api/state", "", http.StatusOK)
	check("a missing asset", "GET", "/assets/missing.js", "", http.StatusNotFound)

	d.header.Set("Origin", "https://evil.example")
	check("another site", "GET", "/api/state", "", http.StatusForbidden)
	d.header.Del("Origin")

	// net/http answers OPTIONS * itself unless told not to.
	req, err := http.NewRequest(http.MethodOptions, relayOrigin, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.URL.Opaque = "*"
	resp, err := rig.fake.DeviceClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get(hstsHeader); got != "max-age=31536000" {
		t.Errorf("OPTIONS * (%d): %s = %q", resp.StatusCode, hstsHeader, got)
	}

	rig.fake.DeviceFrom(netip.MustParseAddrPort("198.51.100.7:40000"))
	d.session = ""
	for range 5 {
		check("a wrong enrollment code", "POST", "/api/passkey/enroll/begin", `{"code":"wrong"}`, http.StatusForbidden)
	}
	check("a blocked device", "GET", "/login", "", http.StatusTooManyRequests)
}

// The local console and the LAN level are plain HTTP, and the Internet level's hostname is the operator's own, with
// other services on it perhaps: none sends HSTS, whatever the request claims, even on a Mac whose Relay level is on.
func TestOnlyTheRelayLevelSendsHSTS(t *testing.T) {
	testharness.Parallel(t)
	// claim makes r say it came over HTTPS, through a proxy, for the relay hostname.
	claim := func(r *http.Request) {
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-Host", relayName)
		r.Header.Set("X-Forwarded-For", "198.51.100.7")
		r.Header.Set("Forwarded", "for=198.51.100.7;proto=https;host="+relayName)
		r.Header.Set(hstsHeader, "max-age=31536000")
	}
	none := func(what string, code, want int, h http.Header) {
		t.Helper()
		if code != want {
			t.Errorf("%s: %d, want %d", what, code, want)
		}
		if got := h.Values(hstsHeader); len(got) != 0 {
			t.Errorf("%s (%d): %s = %q, want none", what, code, hstsHeader, got)
		}
	}
	check := func(what string, h http.Handler, r *http.Request, want int) {
		t.Helper()
		for _, claims := range []bool{false, true} {
			if claims {
				claim(r)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r.Clone(r.Context()))
			none(what, w.Code, want, w.Header())
		}
	}

	rm := startRemote(t, false)
	check("the LAN level's page", rm.lan, rm.request("GET", "/"), http.StatusOK)
	check("the LAN level's API", rm.lan, rm.request("GET", "/api/state"), http.StatusOK)
	r := rm.request("GET", "/")
	r.Host = relayName
	check("the LAN level, by the relay hostname", rm.lan, r, http.StatusForbidden)

	in := startInternet(t, 443, false)
	in.enroll(t, "phone")
	session := in.signIn(t, "phone")
	check("the Internet level's page", in.h, in.request("GET", "/", session), http.StatusOK)
	check("the Internet level's API", in.h, in.request("GET", "/api/state", session), http.StatusOK)
	check("the Internet level's sign-in page", in.h, in.request("GET", "/login", ""), http.StatusOK)
	check("the Internet level, signed out", in.h, in.request("GET", "/api/state", ""), http.StatusUnauthorized)
	r = in.request("GET", "/", "")
	r.Host = relayName
	check("the Internet level, by the relay hostname", in.h, r, http.StatusForbidden)

	rig := relayOn(t, "")
	for _, c := range []struct {
		what, path, host string
		want             int
	}{
		{"the local console's page", "/", "127.0.0.1:7390", http.StatusOK},
		{"the local console's API", "/api/state", "127.0.0.1:7390", http.StatusOK},
		{"the local console, by the relay hostname", "/", relayName, http.StatusForbidden},
	} {
		req, err := http.NewRequest("GET", rig.local.URL+c.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		claim(req)
		req.Host = c.host
		req.Header.Set("Authorization", "Bearer "+rm.localToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		none(c.what, resp.StatusCode, c.want, resp.Header)
	}
}
