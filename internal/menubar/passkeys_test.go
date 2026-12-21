package menubar

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakePasskeys is the server's passkey hooks, as the menu sees them.
type fakePasskeys struct {
	list                      []Passkey
	approved, denied, revoked []string
}

func (f *fakePasskeys) hooks() *Remote {
	r := (&fakeRemote{}).hooks()
	r.Passkeys = func() []Passkey { return f.list }
	r.Approve = func(id string) error { f.approved = append(f.approved, id); return nil }
	r.Deny = func(id string) error { f.denied = append(f.denied, id); return nil }
	r.Revoke = func(id string) error { f.revoked = append(f.revoked, id); return nil }
	return r
}

var (
	added = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	used  = time.Date(2026, 12, 18, 21, 30, 0, 0, time.UTC)
)

// The Passkeys submenu: pending passkeys first, each with Approve and Deny; approved ones with Revoke. The
// submenu's title says how many wait.
func TestPasskeyMenu(t *testing.T) {
	f := &fakePasskeys{list: []Passkey{
		{ID: "a1", Name: "Firefox on Mac", Address: "198.51.100.4", Approved: true, Added: added},
		{ID: "b2", Name: "Safari on iPhone", Address: "203.0.113.9", Added: added},
		{ID: "c3", Name: "Chrome on Pixel", Address: "192.0.2.7", Approved: true, Added: added, LastUsed: used},
	}}
	m := passkeyMenu(f.hooks(), 4)
	if m.Title != "Passkeys (1 waiting)" || !m.Shown {
		t.Errorf("title %q shown %v", m.Title, m.Shown)
	}
	want := []passkeyLine{
		{ID: "b2", Title: "Waiting: b2, Safari on iPhone (203.0.113.9)", Pending: true},
		{ID: "a1", Title: "Firefox on Mac (added 2026-12-18, last used never)"},
		{ID: "c3", Title: "Chrome on Pixel (added 2026-12-18, last used " + used.Local().Format("2006-01-02 15:04") + ")"},
		{},
	}
	if fmt.Sprint(m.Lines) != fmt.Sprint(want) {
		t.Errorf("lines\n%v\nwant\n%v", m.Lines, want)
	}
	f.list = f.list[:1]
	if m := passkeyMenu(f.hooks(), 4); m.Title != "Passkeys" {
		t.Errorf("none waiting: %q", m.Title)
	}
	f.list = nil
	if m := passkeyMenu(f.hooks(), 4); m.Shown {
		t.Errorf("no passkeys: shown")
	}
	if m := passkeyMenu(nil, 4); m.Shown {
		t.Errorf("no hooks: shown")
	}
}

// More passkeys than lines: the last line says how many more, and `code-factory remote passkeys` lists them all.
func TestPasskeyMenuOverflow(t *testing.T) {
	f := &fakePasskeys{}
	for i := range 5 {
		f.list = append(f.list, Passkey{ID: fmt.Sprint(i), Name: "d", Approved: true, Added: added})
	}
	m := passkeyMenu(f.hooks(), 3)
	if len(m.Lines) != 3 || m.Lines[2].ID != "" || m.Lines[2].Title != "3 more: code-factory remote passkeys" {
		t.Errorf("lines %v", m.Lines)
	}
}

// Approve, Deny and Revoke each ask first, naming the device; declined, nothing happens. Approve's question shows the
// passkey's ID and its device, and says to approve only when the ID matches the one the device shows.
func TestPasskeyActionsAskFirst(t *testing.T) {
	f := &fakePasskeys{list: []Passkey{{ID: "b2", Name: "Safari on iPhone", Address: "203.0.113.9"}}}
	var asked []string
	answer := false
	a := App{Confirm: func(title, msg string) bool { asked = append(asked, title+" "+msg); return answer }}
	line := passkeyMenu(f.hooks(), 2).Lines[0]
	a.approvePasskey(f.hooks(), line)
	a.denyPasskey(f.hooks(), line)
	a.revokePasskey(f.hooks(), line)
	if len(asked) != 3 || len(f.approved)+len(f.denied)+len(f.revoked) != 0 {
		t.Fatalf("declined: asked %q, did %v %v %v", asked, f.approved, f.denied, f.revoked)
	}
	approve := asked[0]
	for _, want := range []string{"Approve passkey b2?", "Safari on iPhone", "Approve only when the device shows the ID b2"} {
		if !strings.Contains(approve, want) {
			t.Errorf("Approve's question lacks %q: %q", want, approve)
		}
	}
	for _, q := range asked[1:] {
		if !strings.Contains(q, "b2") || !strings.Contains(q, "Safari on iPhone") {
			t.Errorf("a question that doesn't name the passkey: %q", q)
		}
	}
	answer = true
	a.approvePasskey(f.hooks(), line)
	a.denyPasskey(f.hooks(), line)
	a.revokePasskey(f.hooks(), line)
	if fmt.Sprint(f.approved, f.denied, f.revoked) != "[b2] [b2] [b2]" {
		t.Errorf("confirmed: %v %v %v", f.approved, f.denied, f.revoked)
	}
	(App{}).approvePasskey(f.hooks(), line) // no way to ask: never approves
	if len(f.approved) != 1 {
		t.Error("approved without asking")
	}
}
