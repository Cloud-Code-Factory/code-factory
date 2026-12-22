package menubar

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// fakeChange is a pending remote change as the server hooks give it, and what the menu bar did with it.
type fakeChange struct {
	pending             *PendingChange
	confirmed, declined []string
}

func (f *fakeChange) hooks() *Remote {
	r := (&fakeRemote{}).hooks()
	r.PendingChange = func() (PendingChange, bool) {
		if f.pending == nil {
			return PendingChange{}, false
		}
		return *f.pending, true
	}
	r.ConfirmChange = func(id string) error { f.confirmed = append(f.confirmed, id); f.pending = nil; return nil }
	r.DeclineChange = func(id string) error { f.declined = append(f.declined, id); f.pending = nil; return nil }
	return r
}

// A pending remote change from the console gets one native confirmation listing it: Confirm applies it, anything
// else declines it, and the same change is never asked about twice.
func TestPendingChangeIsConfirmedInADialog(t *testing.T) {
	f := &fakeChange{pending: &PendingChange{ID: "c1", Description: "Internet hostname: (none) → cf.example.net\nThis turns on LAN + Internet."}}
	var asked []string
	yes := true
	a := App{Confirm: func(title, msg string) bool { asked = append(asked, title+"\n"+msg); return yes }}
	var seen string
	a.askPending(f.hooks(), &seen)
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "Confirm") || !strings.Contains(asked[0], "cf.example.net") ||
		!strings.Contains(asked[0], "This turns on LAN + Internet") {
		t.Fatalf("asked %q", asked)
	}
	if len(f.confirmed) != 1 || f.confirmed[0] != "c1" {
		t.Errorf("confirmed %q", f.confirmed)
	}
	a.askPending(f.hooks(), &seen)
	if len(asked) != 1 {
		t.Error("asked again with nothing waiting")
	}

	f.pending, yes = &PendingChange{ID: "c2", Description: "Live terminal from other devices: not allowed → allowed"}, false
	a.askPending(f.hooks(), &seen)
	a.askPending(f.hooks(), &seen)
	if len(asked) != 2 || len(f.declined) != 1 || f.declined[0] != "c2" || len(f.confirmed) != 1 {
		t.Errorf("asked %d, declined %q, confirmed %q", len(asked), f.declined, f.confirmed)
	}
}

// Internet access settings… opens the console at the Settings modal's Remote access section.
func TestRemoteSettingsURL(t *testing.T) {
	for console, want := range map[string]string{
		"http://127.0.0.1:7390/#token=abc": "http://127.0.0.1:7390/#token=abc&/settings/remote",
		"http://127.0.0.1:7390/":           "http://127.0.0.1:7390/#/settings/remote",
	} {
		if got := routeURL(console, remoteSettingsRoute); got != want {
			t.Errorf("routeURL(%q) = %q, want %q", console, got, want)
		}
	}
}

// When a level didn't start after a change, the status line says why.
func TestRemoteStatusSaysWhyALevelDidntStart(t *testing.T) {
	f := &fakeRemote{level: config.LevelLAN, levels: []string{config.LevelOff, config.LevelLAN}}
	r := f.hooks()
	r.ApplyError = func() string { return "remote access, the Internet level: listen tcp :443: address already in use" }
	if got := remoteMenu(r); !strings.Contains(got.Status, "address already in use") {
		t.Errorf("status %q", got.Status)
	}
}
