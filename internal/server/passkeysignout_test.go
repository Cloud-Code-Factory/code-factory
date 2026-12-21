package server_test

import (
	"net/http"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Sign out on a device at the Internet level ends that device's own passkey session and clears its cookie; another
// device's session of the same passkey still admits, and a new sign-in works at once.
func TestSignOutEndsThisDevicesSession(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	phone := newAuthenticator(t, "https://cf.example.net")
	id, code := f.register(phone, f.enrollLink())
	if code != http.StatusOK {
		t.Fatalf("register: %d", code)
	}
	if err := f.passkeys.Approve(id); err != nil {
		t.Fatal(err)
	}
	mine, code := f.login(phone)
	if code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	other, _ := f.login(phone) // the same synced passkey on an iPad
	resp := f.post("/api/passkey/signout", "", mine.Value)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sign out: %d", resp.StatusCode)
	}
	cleared := false
	for _, c := range resp.Cookies() {
		if c.Name == "__Host-code-factory-session" && c.Value == "" && c.MaxAge < 0 && c.Secure && c.HttpOnly && c.Path == "/" {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("the cookie isn't cleared: %v", resp.Header.Values("Set-Cookie"))
	}
	if w := serve(f.h, f.request("GET", "/api/state", mine.Value)); w.Code != http.StatusUnauthorized {
		t.Errorf("the signed-out cookie: %d, want 401", w.Code)
	}
	if w := serve(f.h, f.request("GET", "/api/state", other.Value)); w.Code != http.StatusOK {
		t.Errorf("the other device's session: %d", w.Code)
	}
	again, code := f.login(phone)
	if code != http.StatusOK {
		t.Fatalf("signing in again: %d", code)
	}
	if w := serve(f.h, f.request("GET", "/api/state", again.Value)); w.Code != http.StatusOK {
		t.Errorf("the new session: %d", w.Code)
	}
	if !f.passkeys.HasPasskey("cf.example.net") {
		t.Error("signing out took the passkey")
	}
}

// The LAN level and this machine's console have no passkey session to end.
func TestSignOutIsTheInternetLevels(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	if resp := f.local("POST", "/api/passkey/signout", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("sign out on the console: %d, want 404", resp.StatusCode)
	}
	f.enroll(t, "phone")
	if resp := f.post("/api/passkey/signout", "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sign out with no session: %d, want 401", resp.StatusCode)
	}
}

// Sign out its devices on this machine's console ends every session of one passkey and drops its devices' push
// notifications; the passkey stays approved and signs in again, and another passkey's session is untouched.
func TestSignOutAPasskeysDevicesFromTheConsole(t *testing.T) {
	testharness.Parallel(t)
	f := pushFlow(t)
	id := f.enroll(t, "phone")
	f.enroll(t, "laptop")
	iphone, ipad, laptop := f.signIn(t, "phone"), f.signIn(t, "phone"), f.signIn(t, "laptop")
	body := `{"endpoint":"https://fcm.googleapis.com/fcm/send/iphone","keys":{"p256dh":"BAAA","auth":"xyz"}}`
	if resp := f.post("/api/push/subscribe", body, iphone); resp.StatusCode != http.StatusOK {
		t.Fatalf("subscribe: %d", resp.StatusCode)
	}
	if resp := f.local("POST", "/api/passkeys/signout", `{"id":"`+id+`"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("sign out its devices: %d", resp.StatusCode)
	}
	for name, s := range map[string]string{"iPhone": iphone, "iPad": ipad} {
		if w := serve(f.h, f.request("GET", "/api/state", s)); w.Code != http.StatusUnauthorized {
			t.Errorf("the %s's session: %d, want 401", name, w.Code)
		}
	}
	if w := serve(f.h, f.request("GET", "/api/state", laptop)); w.Code != http.StatusOK {
		t.Errorf("another passkey's session: %d", w.Code)
	}
	if n := len(f.passkeys.PushDevices("cf.example.net")); n != 0 {
		t.Errorf("%d devices still get pushes", n)
	}
	again := f.signIn(t, "phone")
	if w := serve(f.h, f.request("GET", "/api/state", again)); w.Code != http.StatusOK {
		t.Errorf("signing in again: %d", w.Code)
	}
	if resp := f.local("POST", "/api/passkeys/signout", `{"id":"nope"}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown passkey: %d, want 404", resp.StatusCode)
	}
	if resp := f.local("POST", "/api/passkeys/signout", `{}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no passkey named: %d, want 400", resp.StatusCode)
	}
}

// One device can't sign the others out: Sign out its devices is this machine's only.
func TestSignOutItsDevicesIsThisMachines(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	id := f.enroll(t, "phone")
	s := f.signIn(t, "phone")
	resp := f.post("/api/passkeys/signout", `{"id":"`+id+`"}`, s)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("from a passkey session: %d, want 403", resp.StatusCode)
	}
	if w := serve(f.h, f.request("GET", "/api/state", s)); w.Code != http.StatusOK {
		t.Errorf("the session after the refused call: %d", w.Code)
	}
}
