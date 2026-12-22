package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/push"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// pwaPage is a built page with the installable console's files, as web/public puts them in web/dist.
func pwaPage(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"index.html":                 "<!doctype html>",
		"manifest.webmanifest":       `{"name":"code-factory"}`,
		"sw.js":                      "self.addEventListener('push', () => {});",
		"icons/icon-192.png":         "\x89PNG",
		"icons/launch-1206x2622.png": "\x89PNG",
		"icons/icon-512.png":         "\x89PNG",
		"icons/apple-touch-icon.png": "\x89PNG",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// pushFlow is the Internet level with push notifications' keys.
func pushFlow(t *testing.T) *flow {
	t.Helper()
	f := startFlow(t)
	keys, err := push.LoadKeys(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	f.server.PushKeys = keys
	return f
}

// The installable console at the Internet level: the manifest, icons and launch images answer before sign-in (a browser
// fetches the manifest without cookies), with their content types; the service worker only with a passkey session.
func TestInstallableConsoleAtTheInternetLevel(t *testing.T) {
	testharness.Parallel(t)
	f := pushFlow(t)
	f.enroll(t, "phone")
	for path, ct := range map[string]string{"/manifest.webmanifest": "application/manifest+json",
		"/icons/icon-192.png": "image/png", "/icons/icon-512.png": "image/png", "/icons/apple-touch-icon.png": "image/png",
		"/icons/launch-1206x2622.png": "image/png"} {
		w := serve(f.h, f.request("GET", path, ""))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), ct) {
			t.Errorf("%s with no session: %d %q", path, w.Code, w.Header().Get("Content-Type"))
		}
	}
	if w := serve(f.h, f.request("GET", "/sw.js", "")); w.Code != http.StatusUnauthorized {
		t.Errorf("/sw.js with no session: %d", w.Code)
	}
	w := serve(f.h, f.request("GET", "/sw.js", f.signIn(t, "phone")))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Errorf("/sw.js signed in: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "worker-src 'self'") ||
		!strings.Contains(csp, "manifest-src 'self'") {
		t.Errorf("CSP %q lets in no service worker or manifest", csp)
	}
	if w := serve(f.h, f.request("GET", "/icons/../push-key.pem", "")); w.Code == http.StatusOK {
		t.Error("a path out of the icons was served")
	}
}

// The push API: a signed-in device gets the public key, turns its notifications on and off, and the Mac's console
// lists which passkeys' devices get them. The private key is never in an answer.
func TestPushOnAndOffAtTheInternetLevel(t *testing.T) {
	testharness.Parallel(t)
	f := pushFlow(t)
	id := f.enroll(t, "phone")
	session := f.signIn(t, "phone")
	type status struct {
		PublicKey string `json:"publicKey"`
		On        bool   `json:"on"`
	}
	get := func() status {
		return decode[status](t, serve(f.h, f.request("GET", "/api/push?endpoint="+url.QueryEscape("https://fcm.googleapis.com/fcm/send/abc"), session)).Result())
	}
	st := get()
	if st.PublicKey != f.server.PushKeys.Public() || st.On {
		t.Fatalf("GET /api/push = %+v", st)
	}
	body := `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","keys":{"p256dh":"BAAA","auth":"xyz"}}`
	sub := f.request("POST", "/api/push/subscribe", session)
	sub.Body = ioNopCloser(body)
	sub.Header.Set("Content-Type", "application/json")
	sub.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
	if w := serve(f.h, sub); w.Code != http.StatusOK {
		t.Fatalf("subscribe: %d", w.Code)
	}
	if !get().On {
		t.Error("on, but GET says off")
	}
	devices := f.passkeys.PushDevices("cf.example.net")
	if len(devices) != 1 || devices[0].Passkey != id || devices[0].Subscription.Endpoint != "https://fcm.googleapis.com/fcm/send/abc" {
		t.Errorf("devices %+v", devices)
	}
	// The Mac's console lists the device under its passkey, by a short name and when it turned them on: never
	// its endpoint or keys.
	listed := f.local("GET", "/api/passkeys", "")
	raw, _ := io.ReadAll(listed.Body)
	var rows struct {
		Passkeys []struct {
			ID   string `json:"id"`
			Push []struct {
				Device string    `json:"device"`
				Added  time.Time `json:"added"`
			} `json:"push"`
		} `json:"passkeys"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows.Passkeys) != 1 || len(rows.Passkeys[0].Push) != 1 || rows.Passkeys[0].Push[0].Device != "Safari on iPhone" ||
		time.Since(rows.Passkeys[0].Push[0].Added) > time.Minute {
		t.Errorf("the Mac's passkey list: %s", raw)
	}
	for _, secret := range []string{"fcm.googleapis.com", "BAAA", "xyz", "endpoint", "p256dh", "auth"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the passkey list carries %q: %s", secret, raw)
		}
	}
	if resp := f.post("/api/push/unsubscribe", `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc"}`, session); resp.StatusCode != http.StatusOK {
		t.Fatalf("unsubscribe: %d", resp.StatusCode)
	}
	if get().On || len(f.passkeys.PushDevices("cf.example.net")) != 0 {
		t.Error("still on after turning off")
	}
	key, _ := os.ReadFile(filepath.Join(f.dir, push.KeyFile))
	for _, path := range []string{"/api/push", "/api/state"} {
		if w := serve(f.h, f.request("GET", path, session)); strings.Contains(w.Body.String(), strings.TrimSpace(string(key[30:80]))) {
			t.Errorf("%s carries the private key", path)
		}
	}
}

// A synced passkey signs in on an iPhone and an iPad: each turns its own notifications on, each sees only its own as
// on, both get pushes, and turning the iPhone's off leaves the iPad's.
func TestTwoDevicesOnOnePasskey(t *testing.T) {
	testharness.Parallel(t)
	f := pushFlow(t)
	f.enroll(t, "phone")
	iphone, ipad := f.signIn(t, "phone"), f.signIn(t, "phone")
	on := func(session, endpoint string) bool {
		path := "/api/push?endpoint=" + url.QueryEscape(endpoint)
		return decode[struct {
			On bool `json:"on"`
		}](t, serve(f.h, f.request("GET", path, session)).Result()).On
	}
	for session, endpoint := range map[string]string{iphone: "https://fcm.googleapis.com/fcm/send/iphone", ipad: "https://fcm.googleapis.com/fcm/send/ipad"} {
		body := `{"endpoint":"` + endpoint + `","keys":{"p256dh":"BAAA","auth":"xyz"}}`
		if resp := f.post("/api/push/subscribe", body, session); resp.StatusCode != http.StatusOK {
			t.Fatalf("subscribe %s: %d", endpoint, resp.StatusCode)
		}
	}
	if n := len(f.passkeys.PushDevices("cf.example.net")); n != 2 {
		t.Fatalf("%d devices get pushes, want 2", n)
	}
	if !on(iphone, "https://fcm.googleapis.com/fcm/send/iphone") || !on(ipad, "https://fcm.googleapis.com/fcm/send/ipad") {
		t.Fatal("a device's own notifications show as off")
	}
	if on(iphone, "https://fcm.googleapis.com/fcm/send/elsewhere") || on(iphone, "") {
		t.Error("a browser with no subscription of its own shows as on")
	}
	if resp := f.post("/api/push/unsubscribe", `{"endpoint":"https://fcm.googleapis.com/fcm/send/iphone"}`, iphone); resp.StatusCode != http.StatusOK {
		t.Fatalf("unsubscribe: %d", resp.StatusCode)
	}
	devices := f.passkeys.PushDevices("cf.example.net")
	if len(devices) != 1 || devices[0].Subscription.Endpoint != "https://fcm.googleapis.com/fcm/send/ipad" {
		t.Fatalf("turning the iPhone's off left %+v, want the iPad's", devices)
	}
	if on(iphone, "https://fcm.googleapis.com/fcm/send/iphone") || !on(ipad, "https://fcm.googleapis.com/fcm/send/ipad") {
		t.Error("the iPhone shows on, or the iPad shows off")
	}
	if resp := f.post("/api/push/unsubscribe", `{}`, ipad); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unsubscribe with no endpoint: %d, want 400", resp.StatusCode)
	}
}

// A subscription must be an https endpoint of a browser's push service, with its keys: a session can't point this
// machine at a host on its network.
func TestPushSubscribeChecksTheSubscription(t *testing.T) {
	testharness.Parallel(t)
	f := pushFlow(t)
	f.enroll(t, "phone")
	session := f.signIn(t, "phone")
	for _, body := range []string{`{}`, `{"endpoint":"http://push.example/a","keys":{"p256dh":"B","auth":"a"}}`,
		`{"endpoint":"https://fcm.googleapis.com/fcm/send/a","keys":{"auth":"a"}}`, `not json`,
		`{"endpoint":"https://192.168.1.1/a","keys":{"p256dh":"BAAA","auth":"xyz"}}`,
		`{"endpoint":"https://router.lan/a","keys":{"p256dh":"BAAA","auth":"xyz"}}`,
		`{"endpoint":"https://fcm.googleapis.com.example.net/a","keys":{"p256dh":"BAAA","auth":"xyz"}}`} {
		if resp := f.post("/api/push/subscribe", body, session); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, resp.StatusCode)
		}
	}
	if resp := f.post("/api/push/subscribe", `{"endpoint":"https://fcm.googleapis.com/fcm/send/a","keys":{"p256dh":"B","auth":"a"}}`, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no session: %d", resp.StatusCode)
	}
}

// Push is the Internet level's only: the LAN level and the Mac's console have no push API, and the page's
// state says so.
func TestNoPushAtTheLANLevelOrOnLoopback(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	body := `{"endpoint":"https://fcm.googleapis.com/fcm/send/a","keys":{"p256dh":"B","auth":"a"}}`
	for _, path := range []string{"/api/push", "/api/push/subscribe", "/api/push/unsubscribe"} {
		method := "POST"
		if path == "/api/push" {
			method = "GET"
		}
		r := rm.request(method, path)
		r.Body = ioNopCloser(body)
		if w := serve(rm.lan, r); w.Code != http.StatusForbidden {
			t.Errorf("LAN %s: %d, want 403", path, w.Code)
		}
		lr := httptestRequest(method, path, "127.0.0.1:7390")
		lr.RemoteAddr = "127.0.0.1:5000"
		lr.Header.Set("Origin", "http://127.0.0.1:7390")
		lr.Header.Set("Authorization", "Bearer "+rm.localToken)
		lr.Body = ioNopCloser(body)
		if w := serve(rm.local, lr); w.Code != http.StatusForbidden {
			t.Errorf("loopback %s: %d, want 403", path, w.Code)
		}
	}
	if w := serve(rm.lan, rm.request("GET", "/sw.js")); w.Code == http.StatusOK {
		t.Error("the LAN level served the service worker")
	}
	st := decode[struct {
		Remote struct {
			Push bool `json:"push"`
		} `json:"remote"`
	}](t, serve(rm.lan, rm.request("GET", "/api/state")).Result())
	if st.Remote.Push {
		t.Error("the LAN level's state offers push")
	}
}

// At the Internet level the page's state offers push notifications.
func TestInternetStateOffersPush(t *testing.T) {
	testharness.Parallel(t)
	f := pushFlow(t)
	f.enroll(t, "phone")
	st := decode[struct {
		Remote struct {
			Push bool `json:"push"`
		} `json:"remote"`
	}](t, serve(f.h, f.request("GET", "/api/state", f.signIn(t, "phone"))).Result())
	if !st.Remote.Push {
		t.Error("the Internet level's state doesn't offer push")
	}
}
