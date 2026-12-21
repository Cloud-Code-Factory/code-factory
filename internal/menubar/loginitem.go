package menubar

import (
	"log/slog"

	"github.com/Cloud-Code-Factory/code-factory/internal/loginitem"
)

// LoginItem is Open at login's hooks: Code Factory.app as a macOS login item (internal/loginitem). nil outside the
// app, where nothing is offered or registered.
type LoginItem struct {
	Status       func() loginitem.Status // macOS's status now, read live
	Register     func() error
	Unregister   func() error
	OpenSettings func() error // System Settings › General › Login Items
}

// LoginAsk is the one-time question's record, in the state file: Due says it is still to be asked (a config is
// loaded and you were never asked; with no config the setup wizard asks), Asked records that you were.
type LoginAsk struct {
	Due   func() bool
	Asked func() error
}

// loginItemState is the Open at login item: shown inside the app only, checked while macOS says it is enabled.
type loginItemState struct {
	Shown, Checked bool
	Title          string
}

// loginItemMenu is the Open at login item for macOS's status now, so it matches System Settings.
func loginItemMenu(li *LoginItem) loginItemState {
	if li == nil {
		return loginItemState{}
	}
	switch li.Status() {
	case loginitem.Enabled:
		return loginItemState{Shown: true, Checked: true, Title: "Open at login"}
	case loginitem.RequiresApproval:
		return loginItemState{Shown: true, Title: "Open at login: approve in System Settings…"}
	}
	return loginItemState{Shown: true, Title: "Open at login"}
}

// toggleLoginItem is a click on Open at login: unregister when enabled, open Login Items settings while it waits for
// approval, else register. A failure is logged, and the menu carries on.
func (a App) toggleLoginItem() {
	li := a.LoginItem
	if li == nil {
		return
	}
	var err error
	switch li.Status() {
	case loginitem.Enabled:
		err = li.Unregister()
	case loginitem.RequiresApproval:
		err = li.OpenSettings()
	default:
		err = li.Register()
	}
	if err != nil {
		slog.Error("open at login", "error", err.Error())
	}
}

// askOpenAtLogin asks once whether to open Code Factory at login: only inside the app, only while the ask is due,
// and not when the app is a login item already. Either answer is recorded, so it is never asked again; a dialog
// that failed to show is not an answer.
func (a App) askOpenAtLogin(ask *LoginAsk) {
	if a.LoginItem == nil || ask == nil || !ask.Due() {
		return
	}
	if a.LoginItem.Status() != loginitem.Enabled {
		if a.Ask == nil {
			return
		}
		yes, err := a.Ask("Open Code Factory when you log in?",
			"Code Factory then starts by itself after a restart, and the repos with Auto on pick up where they left off. "+
				"You can change this later from the menu bar or in System Settings › General › Login Items.",
			"Open at login", "Not now")
		if err != nil {
			slog.Error("open at login: asking", "error", err.Error())
			return
		}
		if yes {
			if err := a.LoginItem.Register(); err != nil {
				slog.Error("open at login", "error", err.Error())
			}
		}
	}
	if err := ask.Asked(); err != nil {
		slog.Error("open at login: recording the ask", "error", err.Error())
	}
}
