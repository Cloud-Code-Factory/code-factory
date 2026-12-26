package passkey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const host = "console.example.net"

// clock is a settable time for a Store.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	return &Store{Dir: t.TempDir(), Now: c.now}, c
}

func cred(id string) webauthn.Credential {
	return webauthn.Credential{ID: []byte(id), PublicKey: []byte("pk-" + id)}
}

// enrolled adds an approved passkey through an enrollment link, as a device and then the operator would.
func enrolled(t *testing.T, s *Store, id string) Passkey {
	t.Helper()
	code, err := s.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.AddPending(code, host, cred(id), "Safari on iPhone", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEnrollmentLinkWorksOnce(t *testing.T) {
	s, _ := newStore(t)
	code, err := s.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 32 { // 128 bits, hex
		t.Fatalf("code %q: want 32 hex characters", code)
	}
	if err := s.CheckEnrollment(code); err != nil {
		t.Fatalf("a fresh link: %v", err)
	}
	if _, err := s.AddPending(code, host, cred("a"), "ua", "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckEnrollment(code); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("a used link: %v, want ErrEnrollment", err)
	}
	if _, err := s.AddPending(code, host, cred("b"), "ua", "203.0.113.9"); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("a used link again: %v, want ErrEnrollment", err)
	}
}

func TestEnrollmentLinkLapsesAfterFiveMinutes(t *testing.T) {
	s, c := newStore(t)
	code, _ := s.NewEnrollment()
	c.advance(5*time.Minute + time.Second)
	if err := s.CheckEnrollment(code); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("after 5 minutes: %v, want ErrEnrollment", err)
	}
	if _, err := s.AddPending(code, host, cred("a"), "ua", "x"); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("after 5 minutes: %v, want ErrEnrollment", err)
	}
}

func TestNewEnrollmentLinkCancelsTheOldOne(t *testing.T) {
	s, _ := newStore(t)
	old, _ := s.NewEnrollment()
	fresh, _ := s.NewEnrollment()
	if err := s.CheckEnrollment(old); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("the old link: %v, want ErrEnrollment", err)
	}
	if err := s.CheckEnrollment(fresh); err != nil {
		t.Fatalf("the new link: %v", err)
	}
	if err := s.CheckEnrollment("0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("a made-up code: %v", err)
	}
}

func TestPendingPasskeyCantSignInUntilApproved(t *testing.T) {
	s, _ := newStore(t)
	code, _ := s.NewEnrollment()
	p, err := s.AddPending(code, host, cred("a"), "Safari on iPhone", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Credentials(host); len(got) != 0 {
		t.Fatalf("a pending passkey signs in: %v", got)
	}
	if _, _, err := s.SignIn(host, []byte("a"), 0); err == nil {
		t.Fatal("a pending passkey got a session")
	}
	list, _ := s.List()
	if len(list) != 1 || list[0].Approved || list[0].Name != "Safari on iPhone" || list[0].Address != "203.0.113.9" {
		t.Fatalf("list: %+v", list)
	}
	if err := s.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Credentials(host); len(got) != 1 {
		t.Fatalf("approved: credentials %v", got)
	}
	tok, _, err := s.SignIn(host, []byte("a"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Session(host, tok) {
		t.Fatal("a fresh session isn't valid")
	}
}

func TestDenyDiscardsThePendingPasskey(t *testing.T) {
	s, _ := newStore(t)
	code, _ := s.NewEnrollment()
	p, _ := s.AddPending(code, host, cred("a"), "ua", "x")
	if err := s.Deny(p.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Fatalf("after Deny: %+v", list)
	}
	if err := s.Approve(p.ID); !errors.Is(err, ErrNoPasskey) {
		t.Fatalf("approving a denied passkey: %v", err)
	}
}

func TestDenyRefusesAnApprovedPasskey(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "a")
	if err := s.Deny(p.ID); !errors.Is(err, ErrNoPasskey) {
		t.Fatalf("deny an approved one: %v, want ErrNoPasskey (revoke it instead)", err)
	}
}

func TestSessionLastsSevenDays(t *testing.T) {
	s, c := newStore(t)
	enrolled(t, s, "a")
	tok, _, _ := s.SignIn(host, []byte("a"), 1)
	c.advance(7*24*time.Hour - time.Minute)
	if !s.Session(host, tok) {
		t.Fatal("a session under 7 days old is refused")
	}
	c.advance(2 * time.Minute)
	if s.Session(host, tok) {
		t.Fatal("a session over 7 days old is admitted")
	}
	if s.Session(host, "") || s.Session(host, "nonsense") {
		t.Fatal("no session, or a made-up one, is admitted")
	}
}

func TestRevokeEndsItsSessions(t *testing.T) {
	s, _ := newStore(t)
	a := enrolled(t, s, "a")
	enrolled(t, s, "b")
	ta, _, _ := s.SignIn(host, []byte("a"), 1)
	tb, _, _ := s.SignIn(host, []byte("b"), 1)
	if err := s.Revoke(a.ID); err != nil {
		t.Fatal(err)
	}
	if s.Session(host, ta) {
		t.Fatal("the revoked passkey's session still works")
	}
	if !s.Session(host, tb) {
		t.Fatal("another passkey's session ended")
	}
	if _, _, err := s.SignIn(host, []byte("a"), 2); err == nil {
		t.Fatal("a revoked passkey signs in")
	}
}

func TestPasskeysBelongToTheirHostname(t *testing.T) {
	s, _ := newStore(t)
	enrolled(t, s, "a")
	tok, _, _ := s.SignIn(host, []byte("a"), 1)
	if s.Session("other.example.net", tok) {
		t.Fatal("a session made on another hostname is admitted")
	}
	if len(s.Credentials("other.example.net")) != 0 || s.HasPasskey("other.example.net") {
		t.Fatal("a passkey made on another hostname counts")
	}
	if !s.HasPasskey(host) {
		t.Fatal("HasPasskey: false")
	}
}

func TestSignInMarksLastUsed(t *testing.T) {
	s, c := newStore(t)
	p := enrolled(t, s, "a")
	c.advance(time.Hour)
	if _, _, err := s.SignIn(host, []byte("a"), 5); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List()
	if len(list) != 1 || !list[0].LastUsed.Equal(c.t) || list[0].ID != p.ID {
		t.Fatalf("list: %+v", list)
	}
	if got := s.Credentials(host)[0].Authenticator.SignCount; got != 5 {
		t.Fatalf("sign count %d, want 5", got)
	}
}

func TestStoreIsOwnerOnlyAndSharedAcrossStores(t *testing.T) {
	s, _ := newStore(t)
	enrolled(t, s, "a")
	fi, err := os.Stat(filepath.Join(s.Dir, "passkeys.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", fi.Mode().Perm())
	}
	// Another process (the CLI) sees the same passkeys.
	other := &Store{Dir: s.Dir, Now: s.Now}
	if !other.HasPasskey(host) {
		t.Fatal("another Store on the folder doesn't see the passkey")
	}
}

func TestUserIDIsStable(t *testing.T) {
	s, _ := newStore(t)
	a, err := s.UserID()
	if err != nil || len(a) != 32 {
		t.Fatalf("UserID: %x, %v", a, err)
	}
	b, _ := (&Store{Dir: s.Dir}).UserID()
	if string(a) != string(b) {
		t.Fatal("the user ID changed")
	}
}

// The file is parsed again only when it changes: a read finds the parse cached by the file's identity, mtime and
// size, so Internet requests don't re-read it each time, and any write (a rename: a new file) is seen at once.
func TestReadsAreCachedUntilTheFileChanges(t *testing.T) {
	s, _ := newStore(t)
	enrolled(t, s, "a")
	if !s.HasPasskey(host) {
		t.Fatal("no passkey")
	}
	// Garble the file in place, keeping its size and mtime: a cached read doesn't see it.
	path := filepath.Join(s.Dir, storeFile)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(make([]byte, len(b))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if !(&Store{Dir: s.Dir, Now: s.Now}).HasPasskey(host) {
		t.Error("the unchanged file was parsed again")
	}
	// A real write, by another Store (the CLI), is seen.
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	other := &Store{Dir: s.Dir, Now: s.Now}
	list, _ := other.List()
	if err := other.Revoke(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if s.HasPasskey(host) {
		t.Error("a revoked passkey still signs in: the cache missed the write")
	}
}
