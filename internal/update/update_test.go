package update_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/update"
)

// A release is newer only when its tag is a higher semver than the running version; pre-release tags sort below
// their release, and a git describe build counts as the tag it was built after.
func TestNewer(t *testing.T) {
	for _, c := range []struct {
		current, latest string
		newer           bool
	}{
		{"v0.1.0", "v0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.2.0", "v0.1.9", false},
		{"0.1.0", "v0.1.1", true},
		{"v0.9.0", "v0.10.0", true},
		{"v1.0.0", "v2.0.0", true},
		{"v1.0.0-rc.1", "v1.0.0", true},
		{"v1.0.0", "v1.0.0-rc.2", false},
		{"v1.0.0-rc.1", "v1.0.0-rc.2", true},
		{"v1.0.0-rc.2", "v1.0.0-rc.10", true},
		{"v1.0.0-alpha", "v1.0.0-alpha.1", true},
		{"v1.0.0-alpha.beta", "v1.0.0-beta", true},
		{"v1.0.0-beta.11", "v1.0.0-rc.1", true},
		{"v1.0.0-1", "v1.0.0-alpha", true},
		{"v0.1.0-4-gabc1234", "v0.1.0", false},
		{"v0.1.0-4-gabc1234-dirty", "v0.1.1", true},
		{"v0.1.0-dirty", "v0.1.0", false},
		{"v0.1.0", "not-a-version", false},
		{"dev", "v0.1.0", false},
		{"1a2b3c4", "v0.1.0", false},
	} {
		if got := update.Newer(c.current, c.latest); got != c.newer {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.current, c.latest, got, c.newer)
		}
	}
}

// fakeGH answers `gh release view` with the tag, or fails; it counts its runs.
type fakeGH struct {
	mu   sync.Mutex
	tag  string
	fail error
	runs [][]string
}

func (f *fakeGH) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, append([]string{name}, args...))
	if f.fail != nil {
		return []byte("error connecting to api.github.com"), f.fail
	}
	return []byte(`{"tagName":"` + f.tag + `","url":"https://github.com/Cloud-Code-Factory/homebrew-tap/releases/tag/` + f.tag + `"}`), nil
}

func (f *fakeGH) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.runs)
}

// A build at v0.1.0 with v0.2.0 on the tap has an update, read from the tap's latest release, and logs it once.
func TestCheckFindsANewerRelease(t *testing.T) {
	logs := logtest.Capture(t)
	gh := &fakeGH{tag: "v0.2.0"}
	c := &update.Checker{Current: "v0.1.0", GH: gh.run}
	st, err := c.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Newer || st.Latest != "v0.2.0" || st.Current != "v0.1.0" ||
		st.URL != "https://codefactory.cloud/docs/release-notes/#v0.2.0" {
		t.Fatalf("status %+v", st)
	}
	if got := strings.Join(gh.runs[0], " "); got != "gh release view --repo Cloud-Code-Factory/homebrew-tap --json tagName,url" {
		t.Fatalf("ran %q", got)
	}
	if c.Last() != st {
		t.Fatalf("Last %+v, want %+v", c.Last(), st)
	}
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(logs.Find("a newer Code Factory is available")); n != 1 {
		t.Fatalf("logged the update %d times, want once: %v", n, logs.All())
	}
}

// The link is the site's Release notes page at the version's anchor for a plain version, and the GitHub release for a
// pre-release, or any other tag, which the page has no entry for.
func TestReleaseNotesLink(t *testing.T) {
	const github = "https://github.com/Cloud-Code-Factory/homebrew-tap/releases/tag/"
	for tag, want := range map[string]string{
		"v0.6.0":            "https://codefactory.cloud/docs/release-notes/#v0.6.0",
		"v0.10.0":           "https://codefactory.cloud/docs/release-notes/#v0.10.0",
		"v1.2.0-rc.1":       github + "v1.2.0-rc.1",
		"v1.2.0-4-gabc1234": github + "v1.2.0-4-gabc1234",
		"0.6.0":             github + "0.6.0",
		"nightly":           github + "nightly",
	} {
		c := &update.Checker{Current: "v0.1.0", GH: (&fakeGH{tag: tag}).run}
		if st, err := c.Check(context.Background()); err != nil || st.URL != want {
			t.Errorf("%s links %q, want %q (%v)", tag, st.URL, want, err)
		}
	}
}

// A build at the latest release has no update.
func TestCheckAtTheLatestRelease(t *testing.T) {
	c := &update.Checker{Current: "v0.2.0", GH: (&fakeGH{tag: "v0.2.0"}).run}
	st, err := c.Check(context.Background())
	if err != nil || st.Newer {
		t.Fatalf("status %+v, %v", st, err)
	}
}

// A dev build never runs gh.
func TestADevBuildNeverChecks(t *testing.T) {
	gh := &fakeGH{tag: "v0.2.0"}
	c := &update.Checker{Current: "dev", GH: gh.run}
	st, err := c.Check(context.Background())
	if err != nil || st.Newer || st.Latest != "" || st.Current != "dev" {
		t.Fatalf("status %+v, %v", st, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	c.Run(ctx, time.Millisecond)
	if gh.count() != 0 {
		t.Fatalf("a dev build ran gh: %v", gh.runs)
	}
}

// gh failing (offline, not signed in) shows nothing, and is logged once however often it fails; a check that works
// again keeps what it found.
func TestAGHFailureIsLoggedOnceAndShowsNothing(t *testing.T) {
	logs := logtest.Capture(t)
	gh := &fakeGH{fail: errors.New("exit status 1")}
	c := &update.Checker{Current: "v0.1.0", GH: gh.run}
	for range 3 {
		st, err := c.Check(context.Background())
		if err == nil || st.Newer || st.Latest != "" {
			t.Fatalf("status %+v, %v", st, err)
		}
	}
	if n := len(logs.Find("the update check failed")); n != 1 {
		t.Fatalf("logged the failure %d times, want once: %v", n, logs.All())
	}
	if !logs.Contains("error connecting") {
		t.Errorf("the log hasn't gh's output: %v", logs.All())
	}
	gh.fail, gh.tag = nil, "v0.3.0"
	if st, err := c.Check(context.Background()); err != nil || !st.Newer {
		t.Fatalf("status %+v, %v", st, err)
	}
	// A failure after a good check keeps showing what that check found.
	gh.fail = errors.New("exit status 1")
	if st, _ := c.Check(context.Background()); !st.Newer || st.Latest != "v0.3.0" {
		t.Fatalf("after a failure: %+v", st)
	}
}

// Run checks at once, and then every period, until ctx ends.
func TestRunChecksOnStartAndEveryPeriod(t *testing.T) {
	gh := &fakeGH{tag: "v0.1.0"}
	c := &update.Checker{Current: "v0.1.0", GH: gh.run}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx, 5*time.Millisecond); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for gh.count() < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if gh.count() < 3 {
		t.Fatalf("checked %d times", gh.count())
	}
}

// app lays out an /Applications folder, a Caskroom and a PATH link, under a temporary root.
type app struct {
	binary, caskroom, brewPrefix, link string
}

func layout(t *testing.T, cask bool) app {
	t.Helper()
	root := t.TempDir()
	a := app{
		binary:     filepath.Join(root, "Applications", "Code Factory.app", "Contents", "MacOS", "code-factory"),
		brewPrefix: filepath.Join(root, "homebrew"),
	}
	a.caskroom = filepath.Join(a.brewPrefix, "Caskroom", "code-factory")
	if err := os.MkdirAll(filepath.Dir(a.binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.binary, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if cask {
		if err := os.MkdirAll(filepath.Join(a.caskroom, "0.1.0"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a.link = filepath.Join(a.brewPrefix, "bin", "code-factory")
	if err := os.MkdirAll(filepath.Dir(a.link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a.binary, a.link); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a app) install(self string) update.Install {
	return update.Install{Self: self, AppBinary: a.binary, BrewPrefix: func() (string, error) { return a.brewPrefix, nil }}
}

// A cask install is the app's binary with a Caskroom entry: run from the app (menu bar mode) or through the cask's
// PATH link (terminal mode). A make install-app copy has no Caskroom entry; a binary elsewhere isn't the app's.
func TestCaskInstall(t *testing.T) {
	cask := layout(t, true)
	if !cask.install(cask.binary).Cask() {
		t.Error("the app inside a cask install isn't updatable")
	}
	if !cask.install(cask.link).Cask() {
		t.Error("the cask's PATH link isn't updatable")
	}
	copied := layout(t, false)
	if copied.install(copied.binary).Cask() {
		t.Error("a make install-app copy is updatable")
	}
	other := filepath.Join(t.TempDir(), "code-factory")
	if err := os.WriteFile(other, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if cask.install(other).Cask() {
		t.Error("a binary built elsewhere is updatable")
	}
	noBrew := cask.install(cask.binary)
	noBrew.BrewPrefix = func() (string, error) { return "", errors.New("brew: not found") }
	if noBrew.Cask() {
		t.Error("updatable without brew")
	}
}

// fakeBrew answers brew upgrade with its output, failing when told to, and brew update with its own.
type fakeBrew struct {
	mu         sync.Mutex
	out        string
	fail       error
	updateOut  string
	updateFail error
	runs       [][]string
	wait       chan struct{} // when set, brew waits for it
}

func (f *fakeBrew) run(_ context.Context, name string, args ...string) ([]byte, error) {
	if f.wait != nil {
		<-f.wait
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, append([]string{name}, args...))
	if len(args) > 0 && args[0] == "update" {
		return []byte(f.updateOut), f.updateFail
	}
	return []byte(f.out), f.fail
}

func waitState(t *testing.T, u *update.Updater, want string) update.Upgrade {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := u.State(); st.State == want {
			return st
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("state %+v, want %s", u.State(), want)
	return update.Upgrade{}
}

// A brew failure shows brew's output, and code-factory keeps running: no restart. Upgrade can be tried again.
func TestABrewFailureKeepsRunning(t *testing.T) {
	brew := &fakeBrew{out: "Error: Download failed", fail: errors.New("exit status 1")}
	restarts := 0
	u := &update.Updater{Brew: brew.run, Restart: func() { restarts++ }}
	if st := u.State(); st.State != update.Idle {
		t.Fatalf("state %+v", st)
	}
	if err := u.Start(); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, u, update.Failed)
	if !strings.Contains(st.Output, "Download failed") {
		t.Errorf("output %q", st.Output)
	}
	if restarts != 0 {
		t.Fatal("restarted after a failed upgrade")
	}
	if len(brew.runs) != 2 {
		t.Fatalf("brew ran %v", brew.runs)
	}
	if got := strings.Join(brew.runs[0], " "); got != "brew update" {
		t.Errorf("ran %q first", got)
	}
	if got := strings.Join(brew.runs[1], " "); got != "brew upgrade --cask cloud-code-factory/tap/code-factory" {
		t.Errorf("ran %q", got)
	}
	if err := u.Start(); err != nil {
		t.Fatalf("trying again: %v", err)
	}
}

// A brew upgrade with nothing to upgrade (exit 0) doesn't restart onto the same version: it fails, with brew's word.
func TestABrewNoOpDoesntRestart(t *testing.T) {
	brew := &fakeBrew{out: "Warning: Not upgrading code-factory, the latest version is already installed"}
	restarts := 0
	u := &update.Updater{Brew: brew.run, Restart: func() { restarts++ }}
	if err := u.Start(); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, u, update.Failed)
	if !strings.Contains(st.Output, "nothing to upgrade") {
		t.Errorf("output %q", st.Output)
	}
	if restarts != 0 {
		t.Fatal("restarted after brew upgraded nothing")
	}
}

// A real upgrade whose output says a dependency is already installed still restarts: only brew's no-op line for
// code-factory itself counts as nothing upgraded.
func TestABrewUpgradeMentioningADependencyRestarts(t *testing.T) {
	brew := &fakeBrew{out: "Warning: Not upgrading gh, the latest version is already installed\n" +
		"Warning: git 2.47.0 is already installed and up-to-date.\n==> Upgrading code-factory\n==> Purging files for version 0.1.0 of Cask code-factory"}
	restarted := make(chan struct{}, 1)
	u := &update.Updater{Brew: brew.run, Restart: func() { restarted <- struct{}{} }}
	if err := u.Start(); err != nil {
		t.Fatal(err)
	}
	waitState(t, u, update.Restarting)
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("didn't restart after a real upgrade")
	}
}

// brew's no-op line names the cask by its tap too: still nothing upgraded.
func TestABrewNoOpByTapNameDoesntRestart(t *testing.T) {
	brew := &fakeBrew{out: "Warning: Not upgrading cloud-code-factory/tap/code-factory, the latest version is already installed"}
	u := &update.Updater{Brew: brew.run, Restart: func() { t.Error("restarted after brew upgraded nothing") }}
	if err := u.Start(); err != nil {
		t.Fatal(err)
	}
	waitState(t, u, update.Failed)
}

// A brew upgrade that works restarts code-factory, once, and says so; a second Start while one runs is refused.
func TestAnUpgradeRestarts(t *testing.T) {
	brew := &fakeBrew{out: "==> Upgrading code-factory", wait: make(chan struct{})}
	restarted := make(chan struct{}, 2)
	u := &update.Updater{Brew: brew.run, Restart: func() { restarted <- struct{}{} }}
	if err := u.Start(); err != nil {
		t.Fatal(err)
	}
	if st := u.State(); st.State != update.Running {
		t.Fatalf("state %+v", st)
	}
	if err := u.Start(); !errors.Is(err, update.ErrRunning) {
		t.Fatalf("a second Start: %v", err)
	}
	close(brew.wait)
	st := waitState(t, u, update.Restarting)
	if !strings.Contains(st.Output, "Upgrading code-factory") {
		t.Errorf("output %q", st.Output)
	}
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("didn't restart")
	}
	if len(brew.runs) != 2 {
		t.Fatalf("brew ran %d times", len(brew.runs))
	}
}

// A failed brew update (offline, or another tap broken) doesn't stop the upgrade, and the output says it failed.
func TestABrewUpdateFailureStillUpgrades(t *testing.T) {
	brew := &fakeBrew{updateOut: "Error: Fetching /opt/homebrew/Library/Taps/other/tap failed!", updateFail: errors.New("exit status 1"),
		out: "==> Upgrading code-factory"}
	restarted := make(chan struct{}, 1)
	u := &update.Updater{Brew: brew.run, Restart: func() { restarted <- struct{}{} }}
	if err := u.Start(); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, u, update.Restarting)
	if !strings.Contains(st.Output, "brew update failed") || !strings.Contains(st.Output, "Upgrading code-factory") {
		t.Errorf("output %q", st.Output)
	}
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("didn't restart")
	}
}
