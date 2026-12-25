package menubar

import (
	"fmt"
	"log/slog"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Remote is remote access as the menu turns it: the server side provides these, and the page's API never reaches
// them.
type Remote struct {
	Level    func() string   // the level on now (config.LevelLAN, ...); config.LevelOff when off
	Levels   func() []string // the levels offered (config.RemoteLevels)
	SetLevel func(level string) error
	Rotate   func() error                 // a new remote token: every remote device is signed out
	Links    func() ([]RemoteLink, error) // the remote links of the levels listening, the LAN one (token included) first

	// The Internet level's passkeys (ADR 0005): listing them, and approving, denying and revoking them, which the
	// page's API can't approve. nil Passkeys: no Passkeys submenu.
	Passkeys func() []Passkey
	Approve  func(id string) error
	Deny     func(id string) error
	Revoke   func(id string) error

	// A pending remote change from the console (ADR 0006): the one waiting, if any, and confirming or declining it,
	// which the page's API can't do. nil PendingChange: nothing is asked.
	PendingChange func() (PendingChange, bool)
	ConfirmChange func(id string) error
	DeclineChange func(id string) error
	// ApplyError is why a level didn't start when remote access was last applied ("" when all did); nil: never.
	ApplyError func() string
	// RelayStatus is the Relay level's status as a line, the one `code-factory remote status` prints ("" while the
	// Relay level is off); nil: no line.
	RelayStatus func() string
}

// RemoteLink is one listening level's remote link: Level is config.LevelLAN, config.LevelInternet or config.LevelRelay.
type RemoteLink struct {
	Level string
	URL   string
}

// The Remote access submenu's items, in order; LAN + Internet only when the config offers it, and the Relay levels
// only when the Mac is signed in to Code Factory Cloud (RemoteSwitch.Levels), or one is on.
var remoteLevels = []string{config.LevelOff, config.LevelLAN, config.LevelLANInternet, config.LevelRelay, config.LevelLANRelay}

// levelLabel is a level as the submenu shows it.
var levelLabel = map[string]string{config.LevelOff: "Off", config.LevelLAN: "LAN", config.LevelLANInternet: "LAN + Internet",
	config.LevelRelay: "Relay", config.LevelLANRelay: "LAN + Relay"}

// choice is a Remote access submenu item: its title, whether it is checked, and whether it is shown.
type choice struct {
	Title   string
	Checked bool
	Shown   bool
}

// remoteState is the menu's remote access part: the submenu's choices, whether remote access is on (the icon's
// indicator, the copy items), the status line that says so ("" when off), whether the items work at all, and the
// copy items' titles, one per link: Copy remote link, or with two levels on Copy LAN link and Copy Internet link (or
// Copy Relay link). Relay is the Relay level's status line, as `code-factory remote status` says it ("" while it is off).
type remoteState struct {
	Choices []choice
	On      bool
	Status  string
	Enabled bool
	Copy    []string
	Relay   string
}

// copyTitles are the copy items for links, in their order: Copy remote link for one (or none: the item, disabled,
// while remote access is off), else Copy LAN link, Copy Internet link, one per link. They come from the links that
// are there, not the level that is on, so none points at a link that isn't (the Internet level with no hostname yet).
func copyTitles(links []RemoteLink) []string {
	if len(links) <= 1 {
		return []string{"Copy remote link"}
	}
	titles := make([]string, len(links))
	for i, l := range links {
		titles[i] = "Copy " + l.Level + " link"
	}
	return titles
}

// remoteMenu is the remote access part of the menu for r (nil: another code-factory's, nothing to turn here).
func remoteMenu(r *Remote) remoteState {
	if r == nil {
		out := remoteState{}
		for _, l := range remoteLevels {
			out.Choices = append(out.Choices, choice{Title: levelLabel[l], Shown: l == config.LevelOff || l == config.LevelLAN})
		}
		out.Copy = copyTitles(nil)
		return out
	}
	level := r.Level()
	offered := map[string]bool{}
	for _, l := range r.Levels() {
		offered[l] = true
	}
	out := remoteState{On: level != config.LevelOff, Enabled: true}
	var links []RemoteLink
	if out.On {
		out.Status = "Remote access on: " + level
		var err error
		if links, err = r.Links(); err != nil {
			slog.Debug("remote access: the remote links", "error", err.Error())
		}
	}
	out.Copy = copyTitles(links)
	if r.RelayStatus != nil {
		out.Relay = r.RelayStatus()
	}
	if r.ApplyError != nil {
		if e := r.ApplyError(); e != "" {
			if out.Status == "" {
				out.Status = "Remote access is off"
			}
			out.Status += " (didn't start: " + e + ")"
		}
	}
	for _, l := range remoteLevels {
		checked := l == level
		out.Choices = append(out.Choices, choice{Title: levelLabel[l], Checked: checked, Shown: offered[l] || checked})
	}
	return out
}

// chooseLevel is a click on a Remote access choice: a failure (the port taken) is logged, and the menu carries on. A
// Relay level refused also says why in a dialog, which offers the console's Settings; it returns the route to open
// there, "" for none: the Cloud tab when the Code Factory Cloud account is why (signed out, no relay on it), Remote
// access otherwise.
func (a App) chooseLevel(r *Remote, level string) (route string) {
	if r == nil {
		return ""
	}
	err := r.SetLevel(level)
	if err == nil {
		return ""
	}
	slog.Error("remote access: setting the level", "level", level, "error", cloud.LogText(err))
	if !config.ReachesRelay(level) || a.Ask == nil {
		return ""
	}
	open, aerr := a.Ask("The Relay level didn't turn on", err.Error(), "Open Settings…", "OK")
	if aerr != nil {
		slog.Error("remote access: the Relay level's dialog", "error", aerr.Error())
	}
	if !open {
		return ""
	}
	for _, code := range []string{cloud.CodeSignedOut, cloud.CodeNoRelay, cloud.CodeLapsed, cloud.CodeHostnameOff} {
		if cloud.Is(err, code) {
			return cloudSettingsRoute
		}
	}
	return remoteSettingsRoute
}

// rotate is Rotate remote token… (and the new-device notification's advice): it asks first, since it signs out
// every remote device.
func (a App) rotate(r *Remote) {
	if r == nil || a.Confirm == nil {
		return
	}
	if !a.Confirm("Rotate the remote token?",
		"Every remote device is signed out and needs the new remote link to sign in again. Wall displays stay "+
			"connected.") {
		return
	}
	if err := r.Rotate(); err != nil {
		slog.Error("remote access: rotating the remote token", "error", err.Error())
	}
}

// copyLink is the i-th copy item (remoteState.Copy): that link, the LAN one with its token, on the clipboard.
func (a App) copyLink(r *Remote, i int) {
	if r == nil || a.Copy == nil {
		return
	}
	links, err := r.Links()
	if err == nil && i >= len(links) {
		err = fmt.Errorf("no remote link %d of %d", i+1, len(links))
	}
	if err == nil {
		err = a.Copy(links[i].URL)
	}
	if err != nil {
		slog.Error("remote access: copying the remote link", "error", err.Error())
	}
}
