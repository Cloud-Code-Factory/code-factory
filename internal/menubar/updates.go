package menubar

import (
	"log/slog"
	"net/url"
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/update"
)

// Updates is the update check and the upgrade (package update, ADR 0002) as the menu's Check for updates… and
// Update to vX.Y.Z use them: this process's Checker and Updater, or another code-factory's through its API
// (UpdatesThrough).
type Updates struct {
	Check   func() (UpdateInfo, error) // checks now; on a failure, what the last good check found and why it failed
	Last    func() UpdateInfo          // what the last check found (the daily one's too) and where an upgrade stands
	Upgrade func() error               // starts brew upgrade --cask code-factory, then the restart
}

// UpdateInfo is the update check as the menu reads it: GET /api/version's answer.
type UpdateInfo struct {
	Current   string         `json:"current"`
	Latest    string         `json:"latest"`
	URL       string         `json:"url"`
	Newer     bool           `json:"newer"`
	Updatable bool           `json:"updatable"` // a cask install: Update to … upgrades it
	Command   string         `json:"command"`
	Upgrade   update.Upgrade `json:"upgrade"`
}

// menuItem is one item as the menu shows it.
type menuItem struct {
	Title          string
	Shown, Enabled bool
}

// updateView is the menu's update part: Check for updates…, Update to vX.Y.Z (or, for an install brew's cask didn't
// make, the new version and the command), and a line with the result: up to date, why a check or the upgrade failed.
type updateView struct {
	Check, Update, Note menuItem
}

// updateMenu is the update part's state between clicks: whether a check runs, and what the last one the user asked
// for said.
type updateMenu struct {
	u *Updates

	mu         sync.Mutex
	checking   bool
	asked      bool   // a check the user asked for finished: its result is shown, until the next one
	checkErr   string // why that check failed ("" when it worked)
	upgradeErr string // why the last Update to … was refused
}

// check is Check for updates…: it checks now, and the menu shows the result.
func (m *updateMenu) check() {
	if m.begin() {
		m.finish()
	}
}

// begin marks a check as running, so the menu says so while it does: false when one runs already, or there is no
// update check.
func (m *updateMenu) begin() bool {
	if m.u == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.checking {
		return false
	}
	m.checking = true
	return true
}

// finish runs the check begin marked, and keeps its result for the menu.
func (m *updateMenu) finish() {
	_, err := m.u.Check()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checking, m.asked, m.checkErr, m.upgradeErr = false, true, "", ""
	if err != nil {
		m.checkErr = err.Error()
		slog.Debug("check for updates", "error", err.Error())
	}
}

// choose is a click on Update to …: a cask install upgrades (and restarts); any other opens the release notes.
func (m *updateMenu) choose(open func(url string) error) {
	if m.u == nil {
		return
	}
	info := m.u.Last()
	if !info.Newer || busy(info.Upgrade.State) {
		return
	}
	if !info.Updatable {
		if isReleasePage(info.URL) {
			if err := open(info.URL); err != nil {
				slog.Error("open the release notes", "error", err.Error())
			}
		}
		return
	}
	err := m.u.Upgrade()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.upgradeErr = ""
	if err != nil {
		m.upgradeErr = err.Error()
		slog.Error("update", "error", err.Error())
	}
}

// isReleasePage is whether address is one the menu may open as a release's notes: the site's Release notes page, or a
// page on GitHub, over https. It comes from an answer, another program's perhaps, so nothing else is handed to the
// browser.
func isReleasePage(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	page := *u
	page.Fragment, page.RawFragment = "", ""
	return page.String() == update.ReleaseNotesPage || u.Scheme == "https" && u.Host == "github.com" && u.User == nil
}

func busy(state string) bool { return state == update.Running || state == update.Restarting }

// view is what the update part shows now.
func (m *updateMenu) view() updateView {
	check := menuItem{Title: "Check for updates…", Shown: true}
	if m.u == nil {
		return updateView{Check: check}
	}
	info := m.u.Last()
	m.mu.Lock()
	defer m.mu.Unlock()
	var v updateView
	switch {
	case !update.Checks(info.Current):
		check.Title += " (dev build)"
	case m.checking:
		check.Title = "Checking for updates…"
	case busy(info.Upgrade.State):
	default:
		check.Enabled = true
	}
	v.Check = check
	if !update.Checks(info.Current) {
		return v
	}
	latest := withV(info.Latest)
	switch {
	case info.Upgrade.State == update.Running:
		v.Update = menuItem{Title: "Updating to " + latest + "…", Shown: true}
	case info.Upgrade.State == update.Restarting:
		v.Update = menuItem{Title: "Restarting on " + latest + "…", Shown: true}
	case info.Newer && info.Updatable:
		v.Update = menuItem{Title: "Update to " + latest, Shown: true, Enabled: true}
	case info.Newer:
		v.Update = menuItem{Title: latest + " is out: " + update.UpgradeCommand, Shown: true, Enabled: isReleasePage(info.URL)}
	}
	switch {
	case m.checking:
	case info.Upgrade.State == update.Failed:
		v.Note = menuItem{Title: "Update failed: " + brief(lastLine(info.Upgrade.Output)), Shown: true}
	case m.upgradeErr != "":
		v.Note = menuItem{Title: "Update failed: " + brief(m.upgradeErr), Shown: true}
	case m.asked && m.checkErr != "":
		v.Note = menuItem{Title: "Couldn't check: " + brief(m.checkErr), Shown: true}
	case m.asked && !info.Newer && info.Latest != "":
		v.Note = menuItem{Title: "Code Factory " + withV(info.Current) + " is up to date", Shown: true}
	}
	return v
}

// withV is a version as the menu shows it: v1.2.3.
func withV(s string) string {
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		return "v" + s
	}
	return s
}

// maxNote is how long a reason the menu shows: a menu item is one line.
const maxNote = 60

// brief is a reason cut to a menu line: its first line, at most maxNote characters.
func brief(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > maxNote {
		return strings.TrimSpace(string(r[:maxNote])) + "…"
	}
	return s
}

// lastLine is brew's last line of output: where it says what went wrong.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
