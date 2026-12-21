package menubar

import (
	"errors"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/loginitem"
)

// fakeLoginItem is macOS's login item, faked: a status, and what was done to it.
type fakeLoginItem struct {
	status  loginitem.Status
	failing error // what Register and Unregister return
	did     []string
}

func (f *fakeLoginItem) hooks() *LoginItem {
	return &LoginItem{
		Status: func() loginitem.Status { return f.status },
		Register: func() error {
			f.did = append(f.did, "register")
			if f.failing == nil {
				f.status = loginitem.Enabled
			}
			return f.failing
		},
		Unregister: func() error {
			f.did = append(f.did, "unregister")
			if f.failing == nil {
				f.status = loginitem.NotRegistered
			}
			return f.failing
		},
		OpenSettings: func() error { f.did = append(f.did, "settings"); return nil },
	}
}

// fakeAsk is the state file's one-time ask, faked.
type fakeAsk struct{ asked bool }

func (f *fakeAsk) hooks() *LoginAsk {
	return &LoginAsk{Due: func() bool { return !f.asked }, Asked: func() error { f.asked = true; return nil }}
}

// An install never asked gets the question once: Open at login registers the app, Not now registers nothing, and
// both are recorded, so the next launch doesn't ask, whatever the answer.
func TestOpenAtLoginIsAskedOnce(t *testing.T) {
	for _, yes := range []bool{true, false} {
		item, ask := &fakeLoginItem{status: loginitem.NotRegistered}, &fakeAsk{}
		questions := 0
		a := App{LoginItem: item.hooks(), Ask: func(title, message, yesButton, noButton string) (bool, error) {
			questions++
			if title != "Open Code Factory when you log in?" || yesButton != "Open at login" || noButton != "Not now" {
				t.Errorf("asked %q with %q / %q", title, yesButton, noButton)
			}
			return yes, nil
		}}
		a.askOpenAtLogin(ask.hooks())
		a.askOpenAtLogin(ask.hooks()) // the next launch
		if questions != 1 || !ask.asked {
			t.Errorf("answer %v: asked %d times, recorded %v; want once, recorded", yes, questions, ask.asked)
		}
		want := loginitem.NotRegistered
		if yes {
			want = loginitem.Enabled
		}
		if item.status != want {
			t.Errorf("answer %v: status %q, want %q", yes, item.status, want)
		}
	}
}

// Nothing is asked outside the app (no login item), with no ask due (asked already, or a wizard that asks), or when
// the app is already a login item; a dialog that fails isn't recorded as an answer.
func TestOpenAtLoginIsNotAsked(t *testing.T) {
	asks := 0
	ask := func(string, string, string, string) (bool, error) { asks++; return true, nil }
	(App{Ask: ask}).askOpenAtLogin((&fakeAsk{}).hooks())
	(App{LoginItem: (&fakeLoginItem{}).hooks(), Ask: ask}).askOpenAtLogin(nil)
	(App{LoginItem: (&fakeLoginItem{}).hooks(), Ask: ask}).askOpenAtLogin((&fakeAsk{asked: true}).hooks())
	on := &fakeAsk{}
	(App{LoginItem: (&fakeLoginItem{status: loginitem.Enabled}).hooks(), Ask: ask}).askOpenAtLogin(on.hooks())
	if asks != 0 {
		t.Errorf("asked %d times, want none", asks)
	}
	if !on.asked {
		t.Error("already a login item, yet not recorded as asked")
	}
	failed := &fakeAsk{}
	(App{LoginItem: (&fakeLoginItem{}).hooks(), Ask: func(string, string, string, string) (bool, error) {
		return false, errors.New("osascript failed")
	}}).askOpenAtLogin(failed.hooks())
	if failed.asked {
		t.Error("a dialog that failed was recorded as asked")
	}
}

// The Open at login item follows macOS's live status: checked while enabled, unchecked otherwise, saying so while it
// waits for approval, and hidden outside the app.
func TestOpenAtLoginMenu(t *testing.T) {
	if m := loginItemMenu(nil); m.Shown {
		t.Errorf("shown outside the app: %+v", m)
	}
	item := &fakeLoginItem{status: loginitem.NotRegistered}
	li := item.hooks()
	for _, c := range []struct {
		status  loginitem.Status
		title   string
		checked bool
	}{
		{loginitem.NotRegistered, "Open at login", false},
		{loginitem.Enabled, "Open at login", true},
		{loginitem.RequiresApproval, "Open at login: approve in System Settings…", false},
		{loginitem.NotFound, "Open at login", false},
	} {
		item.status = c.status // as if changed in System Settings
		if m := loginItemMenu(li); !m.Shown || m.Title != c.title || m.Checked != c.checked {
			t.Errorf("%s: %+v, want %q checked %v", c.status, m, c.title, c.checked)
		}
	}
}

// A click registers the app when it isn't a login item, unregisters it when it is, and opens Login Items settings
// while it waits for approval.
func TestOpenAtLoginToggle(t *testing.T) {
	item := &fakeLoginItem{status: loginitem.NotRegistered}
	a := App{LoginItem: item.hooks()}
	a.toggleLoginItem()
	a.toggleLoginItem()
	item.status = loginitem.RequiresApproval
	a.toggleLoginItem()
	want := []string{"register", "unregister", "settings"}
	if len(item.did) != len(want) || item.did[0] != want[0] || item.did[1] != want[1] || item.did[2] != want[2] {
		t.Errorf("did %q, want %q", item.did, want)
	}
	(App{}).toggleLoginItem() // outside the app: nothing to do, and no panic
}
