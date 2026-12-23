package menubar

import (
	"errors"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/update"
)

// fakeUpdates is an update check and upgrade: Check answers latest (or fails with checkErr), Upgrade records that it
// ran.
type fakeUpdates struct {
	info     UpdateInfo
	latest   string
	checkErr error
	upgrades int
	upErr    error
}

func (f *fakeUpdates) updates() *Updates {
	return &Updates{
		Check: func() (UpdateInfo, error) {
			if f.checkErr != nil {
				return f.info, f.checkErr
			}
			f.info.Latest, f.info.URL = f.latest, "https://github.com/acme/code-factory/releases/tag/"+f.latest
			f.info.Newer = update.Newer(f.info.Current, f.latest)
			return f.info, nil
		},
		Last: func() UpdateInfo { return f.info },
		Upgrade: func() error {
			f.upgrades++
			if f.upErr == nil {
				f.info.Upgrade = update.Upgrade{State: update.Running}
			}
			return f.upErr
		},
	}
}

func cask(current string) *fakeUpdates {
	return &fakeUpdates{info: UpdateInfo{Current: current, Updatable: true, Command: update.UpgradeCommand,
		Upgrade: update.Upgrade{State: update.Idle}}}
}

func wantView(t *testing.T, what string, got, want updateView) {
	t.Helper()
	if got != want {
		t.Fatalf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

var (
	checkItem   = menuItem{Title: "Check for updates…", Shown: true, Enabled: true}
	hiddenItem  = menuItem{}
	checkingNow = menuItem{Title: "Checking for updates…", Shown: true}
)

// On v0.1.0 with v0.2.0 out, Check for updates… leads to Update to v0.2.0, which upgrades a cask install.
func TestCheckForUpdatesOffersTheUpdate(t *testing.T) {
	f := cask("v0.1.0")
	f.latest = "v0.2.0"
	m := &updateMenu{u: f.updates()}
	wantView(t, "before a check", m.view(), updateView{Check: checkItem})
	m.check()
	wantView(t, "a newer release", m.view(), updateView{Check: checkItem,
		Update: menuItem{Title: "Update to v0.2.0", Shown: true, Enabled: true}})
	m.choose(func(string) error { t.Fatal("a cask install opens nothing"); return nil })
	if f.upgrades != 1 {
		t.Fatalf("Update to v0.2.0 ran the upgrade %d times", f.upgrades)
	}
	wantView(t, "upgrading", m.view(), updateView{Check: menuItem{Title: "Check for updates…", Shown: true},
		Update: menuItem{Title: "Updating to v0.2.0…", Shown: true}})
	f.info.Upgrade = update.Upgrade{State: update.Restarting}
	wantView(t, "restarting", m.view(), updateView{Check: menuItem{Title: "Check for updates…", Shown: true},
		Update: menuItem{Title: "Restarting on v0.2.0…", Shown: true}})
}

// On the latest release it says it's up to date, until the next check.
func TestCheckForUpdatesUpToDate(t *testing.T) {
	f := cask("v0.2.0")
	f.latest = "v0.2.0"
	m := &updateMenu{u: f.updates()}
	m.check()
	wantView(t, "up to date", m.view(), updateView{Check: checkItem,
		Note: menuItem{Title: "Code Factory v0.2.0 is up to date", Shown: true}})
}

// While it checks, the item says so and is disabled.
func TestCheckForUpdatesWhileChecking(t *testing.T) {
	f := cask("v0.1.0")
	m := &updateMenu{u: f.updates()}
	if !m.begin() {
		t.Fatal("begin refused the first check")
	}
	wantView(t, "checking", m.view(), updateView{Check: checkingNow})
	if m.begin() {
		t.Fatal("a second check began while one runs")
	}
	m.finish()
	wantView(t, "after the check", m.view(), updateView{Check: checkItem})
}

// A failed check shows a short reason; what the last good check found stands.
func TestCheckForUpdatesFailed(t *testing.T) {
	f := cask("v0.1.0")
	f.latest = "v0.2.0"
	m := &updateMenu{u: f.updates()}
	m.check()
	f.checkErr = errors.New("gh release view: exit status 4: To get started with GitHub CLI, please run:  gh auth login\nmore")
	m.check()
	wantView(t, "a failed check", m.view(), updateView{Check: checkItem,
		Update: menuItem{Title: "Update to v0.2.0", Shown: true, Enabled: true},
		Note:   menuItem{Title: "Couldn't check: gh release view: exit status 4: To get started with GitHub C…", Shown: true}})
}

// A dev build never checks: the item is disabled and says why.
func TestCheckForUpdatesDevBuild(t *testing.T) {
	for _, v := range []string{"dev", "1a2b3c4"} {
		f := cask(v)
		m := &updateMenu{u: f.updates()}
		wantView(t, v, m.view(), updateView{Check: menuItem{Title: "Check for updates… (dev build)", Shown: true}})
	}
	// No update check at all (Start failed): the item is there, disabled.
	wantView(t, "none", (&updateMenu{}).view(), updateView{Check: menuItem{Title: "Check for updates…", Shown: true}})
}

// A copy not installed with brew's cask can't upgrade itself: the item shows the new version and the command, and
// opens the release notes, on the site or on GitHub.
func TestCheckForUpdatesNotACask(t *testing.T) {
	for _, address := range []string{update.ReleaseNotesPage + "#v0.2.0", "https://github.com/acme/code-factory/releases/tag/v0.2.0"} {
		f := cask("v0.1.0")
		f.info.Updatable, f.info.Latest, f.info.Newer, f.info.URL = false, "v0.2.0", true, address
		m := &updateMenu{u: f.updates()}
		wantView(t, address, m.view(), updateView{Check: checkItem,
			Update: menuItem{Title: "v0.2.0 is out: " + update.UpgradeCommand, Shown: true, Enabled: true}})
		var opened string
		m.choose(func(url string) error { opened = url; return nil })
		if opened != address || f.upgrades != 0 {
			t.Fatalf("opened %q, upgrades %d", opened, f.upgrades)
		}
	}
}

// The release page's address comes from an answer: anything but the site's Release notes page or an https
// address on GitHub is never opened, and the item says the version and the command only.
func TestOnlyAReleasePageOpens(t *testing.T) {
	for _, address := range []string{"", "http://github.com/acme/code-factory/releases", "https://github.com.evil.example/x",
		"https://evil.example/github.com", "https://github.com@evil.example/x", "https://evil@github.com/x", "file:///etc/hosts",
		"javascript:alert(1)", "https://notgithub.com/x", "//github.com/x",
		"http://codefactory.cloud/docs/release-notes/#v0.2.0", "https://codefactory.cloud.evil.example/docs/release-notes/#v0.2.0",
		"https://codefactory.cloud@evil.example/docs/release-notes/", "https://codefactory.cloud/elsewhere/"} {
		f := cask("v0.1.0")
		f.info.Updatable, f.info.Latest, f.info.Newer, f.info.URL = false, "v0.2.0", true, address
		m := &updateMenu{u: f.updates()}
		wantView(t, address, m.view(), updateView{Check: checkItem,
			Update: menuItem{Title: "v0.2.0 is out: " + update.UpgradeCommand, Shown: true}})
		m.choose(func(url string) error { t.Errorf("opened %q", url); return nil })
	}
}

// The scheduled check updates the menu too: Update to … shows without a click.
func TestTheScheduledCheckShowsTheUpdate(t *testing.T) {
	f := cask("v0.1.0")
	m := &updateMenu{u: f.updates()}
	f.info.Latest, f.info.Newer, f.info.URL = "v0.2.0", true, "https://github.com/acme/code-factory/releases/tag/v0.2.0"
	wantView(t, "after the daily check", m.view(), updateView{Check: checkItem,
		Update: menuItem{Title: "Update to v0.2.0", Shown: true, Enabled: true}})
}

// A failed upgrade shows brew's error and offers the update again; the menu keeps running.
func TestAFailedUpgrade(t *testing.T) {
	f := cask("v0.1.0")
	f.latest = "v0.2.0"
	m := &updateMenu{u: f.updates()}
	m.check()
	f.info.Upgrade = update.Upgrade{State: update.Failed, Output: "==> Upgrading code-factory\nError: Download failed\n"}
	wantView(t, "brew failed", m.view(), updateView{Check: checkItem,
		Update: menuItem{Title: "Update to v0.2.0", Shown: true, Enabled: true},
		Note:   menuItem{Title: "Update failed: Error: Download failed", Shown: true}})
	f.info.Upgrade = update.Upgrade{State: update.Idle}
	f.upErr = errors.New("an upgrade is running already")
	m.choose(func(string) error { return nil })
	wantView(t, "refused", m.view(), updateView{Check: checkItem,
		Update: menuItem{Title: "Update to v0.2.0", Shown: true, Enabled: true},
		Note:   menuItem{Title: "Update failed: an upgrade is running already", Shown: true}})
}
