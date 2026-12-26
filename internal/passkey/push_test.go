package passkey

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func sub(endpoint string) PushSubscription {
	return PushSubscription{Endpoint: endpoint, P256dh: "BP256dh", Auth: "auth"}
}

// A device turns push notifications on through its passkey session: the subscription is its passkey's, and the
// device's own session finds it again.
func TestPushBelongsToTheSessionsPasskey(t *testing.T) {
	s, _ := newStore(t)
	phone, tablet := enrolled(t, s, "phone"), enrolled(t, s, "tablet")
	tok, _, err := s.SignIn(host, []byte("phone"), 1)
	if err != nil {
		t.Fatal(err)
	}
	id, ok := s.SessionPasskey(host, tok)
	if !ok || id != phone.ID {
		t.Fatalf("SessionPasskey = %q, %v; want %q", id, ok, phone.ID)
	}
	if err := s.SetPush(id, sub("https://push.example/a")); err != nil {
		t.Fatal(err)
	}
	got := s.PushDevices(host)
	if len(got) != 1 || got[0].Passkey != phone.ID || got[0].Subscription.Endpoint != "https://push.example/a" {
		t.Fatalf("PushDevices = %+v, want the phone's only", got)
	}
	if p := s.passkeyByID(t, tablet.ID); len(p.Push) != 0 {
		t.Errorf("the tablet got a subscription: %+v", p.Push)
	}
	if _, ok := s.SessionPasskey(host, "nope"); ok {
		t.Error("a made-up session names a passkey")
	}
}

// Revoking a passkey deletes its push subscription with it: that device gets nothing more.
func TestRevokeDropsThePush(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "phone")
	if err := s.SetPush(p.ID, sub("https://push.example/a")); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(p.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.PushDevices(host); len(got) != 0 {
		t.Errorf("PushDevices after revoke = %+v", got)
	}
}

// Turning off, and the push service saying a subscription is gone, both drop it by its endpoint: an old endpoint
// leaves the one the device made since.
func TestClearAndDropPush(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "phone")
	_ = s.SetPush(p.ID, sub("https://push.example/new"))
	if err := s.DropPush(p.ID, "https://push.example/old"); err != nil {
		t.Fatal(err)
	}
	if len(s.PushDevices(host)) != 1 {
		t.Fatal("dropping an old endpoint dropped the new one")
	}
	if err := s.DropPush(p.ID, "https://push.example/new"); err != nil {
		t.Fatal(err)
	}
	if len(s.PushDevices(host)) != 0 {
		t.Fatal("the gone endpoint stayed")
	}
	if err := s.SetPush("nobody", sub("https://push.example/x")); !errors.Is(err, ErrNoPasskey) {
		t.Errorf("SetPush on no passkey: %v", err)
	}
}

// Only passkeys that sign in on the hostname get pushes: one made for an old hostname doesn't.
func TestPushDevicesAreTheHostnames(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "phone")
	_ = s.SetPush(p.ID, sub("https://push.example/a"))
	if got := s.PushDevices("other.example.net"); len(got) != 0 {
		t.Errorf("PushDevices on another hostname = %+v", got)
	}
	if got := s.PushDevices(""); len(got) != 0 {
		t.Errorf("PushDevices with the Internet level off = %+v", got)
	}
}

func (s *Store) passkeyByID(t *testing.T, id string) Passkey {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no passkey %s", id)
	return Passkey{}
}

// A synced passkey (iCloud Keychain, say) signs in on two devices: each keeps its own subscription, both get pushes,
// and turning one off, or the push service dropping one, leaves the other.
func TestSeveralDevicesOnOnePasskey(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "phone")
	if err := s.SetPush(p.ID, sub("https://push.example/iphone")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPush(p.ID, sub("https://push.example/ipad")); err != nil {
		t.Fatal(err)
	}
	if got := s.PushDevices(host); len(got) != 2 {
		t.Fatalf("PushDevices = %+v, want both devices", got)
	}
	if !s.HasPush(p.ID, "https://push.example/iphone") || !s.HasPush(p.ID, "https://push.example/ipad") {
		t.Fatal("a device's subscription isn't found by its endpoint")
	}
	// The same device subscribing again replaces its own, and doesn't add a third.
	again := sub("https://push.example/iphone")
	again.Auth = "new"
	_ = s.SetPush(p.ID, again)
	if got := s.PushDevices(host); len(got) != 2 {
		t.Fatalf("subscribing again added one: %+v", got)
	}
	if err := s.DropPush(p.ID, "https://push.example/iphone"); err != nil {
		t.Fatal(err)
	}
	got := s.PushDevices(host)
	if len(got) != 1 || got[0].Subscription.Endpoint != "https://push.example/ipad" {
		t.Fatalf("turning the iPhone off left %+v, want the iPad's", got)
	}
	if s.HasPush(p.ID, "https://push.example/iphone") {
		t.Error("the iPhone still has push on")
	}
	if n := s.passkeyByID(t, p.ID).Push; len(n) != 1 {
		t.Errorf("the passkey's subscriptions: %+v", n)
	}
}

// A device that subscribes through another passkey's session moves its subscription there: it isn't sent each
// push twice.
func TestAnEndpointBelongsToOnePasskey(t *testing.T) {
	s, _ := newStore(t)
	a, b := enrolled(t, s, "phone"), enrolled(t, s, "tablet")
	_ = s.SetPush(a.ID, sub("https://push.example/x"))
	_ = s.SetPush(b.ID, sub("https://push.example/x"))
	got := s.PushDevices(host)
	if len(got) != 1 || got[0].Passkey != b.ID {
		t.Fatalf("PushDevices = %+v, want the endpoint once, under the second passkey", got)
	}
}

// A passkeys file from before a passkey could have several subscriptions (one "push" object) still loads, as a list
// of that one.
func TestTheOldSingleSubscriptionLoads(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "phone")
	path := filepath.Join(s.Dir, "passkeys.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["passkeys"].([]any)[0].(map[string]any)["push"] = map[string]any{
		"endpoint": "https://push.example/old", "p256dh": "BP256dh", "auth": "auth"}
	b, _ = json.Marshal(raw)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	got := s.PushDevices(host)
	if len(got) != 1 || got[0].Passkey != p.ID || got[0].Subscription.Endpoint != "https://push.example/old" {
		t.Fatalf("PushDevices from the old shape = %+v", got)
	}
	if err := s.SetPush(p.ID, sub("https://push.example/new")); err != nil {
		t.Fatal(err)
	}
	if got := s.PushDevices(host); len(got) != 2 {
		t.Fatalf("after a second device: %+v", got)
	}
}

// A passkey keeps at most maxPush subscriptions: past that, the oldest goes.
func TestPushSubscriptionsAreCapped(t *testing.T) {
	s, _ := newStore(t)
	p := enrolled(t, s, "phone")
	for i := range maxPush + 3 {
		if err := s.SetPush(p.ID, sub(fmt.Sprintf("https://push.example/%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	got := s.passkeyByID(t, p.ID).Push
	if len(got) != maxPush || got[0].Endpoint != "https://push.example/3" || got[maxPush-1].Endpoint != fmt.Sprintf("https://push.example/%d", maxPush+2) {
		t.Fatalf("subscriptions after %d: %+v", maxPush+3, got)
	}
}
