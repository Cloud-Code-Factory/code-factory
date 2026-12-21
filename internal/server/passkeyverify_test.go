package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Enrolling asks the device to verify its user and to keep a discoverable passkey; one that answers without
// verifying its user is refused, and nothing waits for approval.
func TestEnrollmentRequiresUserVerification(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	resp := f.post("/api/passkey/enroll/begin", `{"code":"`+f.enrollLink()+`"}`, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %d", resp.StatusCode)
	}
	c := decode[ceremony](t, resp)
	sel := c.Options.PublicKey.Selection
	if sel.UserVerification != "required" || sel.ResidentKey != "required" || !sel.RequireResident {
		t.Errorf("authenticatorSelection %+v: want user verification and a discoverable credential required", sel)
	}
	key := newAuthenticator(t, "https://cf.example.net")
	key.verified = false
	resp = f.post("/api/passkey/enroll/finish?ceremony="+c.Ceremony, string(key.create(t, c)), "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an unverified registration: %d, want 400", resp.StatusCode)
	}
	if rows := f.list(); len(rows) != 0 {
		t.Errorf("an unverified registration left a passkey: %+v", rows)
	}
	key.verified = true
	if _, code := f.register(key, f.enrollLink()); code != http.StatusOK {
		t.Errorf("the same key, verified: %d", code)
	}
}

// Signing in asks for user verification and names no passkey; an answer that didn't verify its user starts no
// session, and the same device verifying signs in.
func TestSignInRequiresUserVerificationAndNamesNoPasskey(t *testing.T) {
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
	resp := f.post("/api/passkey/login/begin", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %d", resp.StatusCode)
	}
	c := decode[ceremony](t, resp)
	if c.Options.PublicKey.UserVerification != "required" {
		t.Errorf("userVerification %q, want required", c.Options.PublicKey.UserVerification)
	}
	if c.Options.PublicKey.AllowCredentials != nil {
		t.Errorf("the sign-in options name passkeys: %v", c.Options.PublicKey.AllowCredentials)
	}
	phone.verified = false
	if ck, code := f.login(phone); code != http.StatusUnauthorized || ck != nil {
		t.Errorf("an unverified sign-in: %d, want 401", code)
	}
	phone.verified = true
	cookie, code := f.login(phone)
	if code != http.StatusOK {
		t.Fatalf("a verified sign-in: %d", code)
	}
	if w := serve(f.h, f.request("GET", "/api/state", cookie.Value)); w.Code != http.StatusOK {
		t.Errorf("signed in: %d", w.Code)
	}
	// It signs in again, its counter moving on: the clone check still passes it.
	if _, code := f.login(phone); code != http.StatusOK {
		t.Errorf("a second sign-in: %d", code)
	}
}

// The server finds the passkey by the answer's credential ID among the approved ones for this hostname, and the
// answer's user handle must be the owner's.
func TestSignInFindsOnlyAnApprovedPasskeyForThisHostname(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	phone := newAuthenticator(t, "https://cf.example.net")
	id, _ := f.register(phone, f.enrollLink())
	if err := f.passkeys.Approve(id); err != nil {
		t.Fatal(err)
	}
	t.Run("unknown credential", func(t *testing.T) {
		if _, code := f.login(newAuthenticator(t, "https://cf.example.net")); code != http.StatusUnauthorized {
			t.Errorf("%d, want 401", code)
		}
	})
	t.Run("pending passkey", func(t *testing.T) {
		pending := newAuthenticator(t, "https://cf.example.net")
		if _, code := f.register(pending, f.enrollLink()); code != http.StatusOK {
			t.Fatalf("register: %d", code)
		}
		if _, code := f.login(pending); code != http.StatusUnauthorized {
			t.Errorf("%d, want 401", code)
		}
	})
	t.Run("made for another hostname", func(t *testing.T) {
		old := newAuthenticator(t, "https://cf.example.net")
		code, err := f.passkeys.NewEnrollment()
		if err != nil {
			t.Fatal(err)
		}
		p, err := f.passkeys.AddPending(code, "old.example.net",
			webauthn.Credential{ID: old.id, PublicKey: old.coseKey(t), AttestationType: "none"}, "Safari", "203.0.113.9")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.passkeys.Approve(p.ID); err != nil {
			t.Fatal(err)
		}
		if _, code := f.login(old); code != http.StatusUnauthorized {
			t.Errorf("%d, want 401", code)
		}
	})
	t.Run("another user handle", func(t *testing.T) {
		if _, code := f.loginAs(phone, []byte("someone-else")); code != http.StatusUnauthorized {
			t.Errorf("%d, want 401", code)
		}
		if _, code := f.loginAs(phone, nil); code != http.StatusUnauthorized {
			t.Errorf("no user handle: %d, want 401", code)
		}
	})
}

// A refused sign-in, an unverified one included, counts toward the lockout.
func TestUnverifiedSignInsCountTowardTheLockout(t *testing.T) {
	testharness.Parallel(t)
	f := startFlow(t)
	phone := newAuthenticator(t, "https://cf.example.net")
	id, _ := f.register(phone, f.enrollLink())
	_ = f.passkeys.Approve(id)
	phone.verified = false
	for i := range 5 {
		if _, code := f.login(phone); code != http.StatusUnauthorized {
			t.Fatalf("unverified sign-in %d: %d", i+1, code)
		}
	}
	phone.verified = true
	if _, code := f.login(phone); code != http.StatusTooManyRequests {
		t.Errorf("a verified sign-in while blocked: %d, want 429", code)
	}
}

// When a sign-in fails, the page says what to do with a key that can't verify its user.
func TestSignInPageSaysWhatToDoWhenItFails(t *testing.T) {
	testharness.Parallel(t)
	in := startInternet(t, 443, false)
	in.enroll(t, "cred-1")
	body := passkeyPageBody(t, in, "/login")
	for _, want := range []string{"set a PIN on your security key", "add a passkey on another device"} {
		if !strings.Contains(body, want) {
			t.Errorf("the sign-in page doesn't say %q: %s", want, body)
		}
	}
}
