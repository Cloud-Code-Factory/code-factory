// Package update is code-factory's update check and its upgrade (ADR 0002): the latest release on the tap repo,
// compared with the running version, and `brew upgrade --cask code-factory` for a cask install, then a restart.
// code-factory never replaces its own files: brew does.
//
// The console (GET /api/version, POST /api/update) and the menu bar's Check for updates… share one Checker and one
// Updater: Check checks now, Last is the latest result, and Updater.Start runs the upgrade and restarts.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// TapRepo is the public repo whose releases are code-factory's (ADR 0002).
const TapRepo = "Cloud-Code-Factory/homebrew-tap"

// ReleaseNotesPage is the public site's page with every version's release notes (ADR 0004). A version's are at the
// anchor of its tag's name: #v1.2.0.
const ReleaseNotesPage = "https://codefactory.cloud/docs/release-notes/"

// UpgradeCommand is what upgrades a cask install, shown to anyone who can't use the Update button. brew update comes
// first: brew upgrade doesn't always pull the tap, and on a stale tap it finds nothing to upgrade.
const UpgradeCommand = "brew update && brew upgrade --cask " + cask

// cask is code-factory's cask by its full name. Since Homebrew 6, brew refuses a cask of a tap that isn't trusted, and
// upgrading by the full name trusts that cask alone; by the short name, a copy installed before then can't upgrade.
const cask = "cloud-code-factory/tap/code-factory"

// Daily is how often a running code-factory checks.
const Daily = 24 * time.Hour

// Runner runs a command and returns its combined output: exec in code-factory, a fake in tests.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec is the Runner that runs the real command.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// Status is what the last check found: the running version, and, once a check worked, the latest release and the
// address of its release notes (notesURL). Newer is whether that release is newer than the running version.
type Status struct {
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"`
	URL     string `json:"url,omitempty"`
	Newer   bool   `json:"newer"`
}

// Checker checks the tap's latest release with gh, which uses the user's gh login.
type Checker struct {
	Current string // the running version; dev (or anything not a version) never checks
	GH      Runner // runs gh; nil is Exec

	mu         sync.Mutex
	last       Status
	failLogged bool   // a failure was logged since the last check that worked
	newLogged  string // the latest release whose availability was logged
}

// Checks is whether this version checks at all: a dev build (or a bare commit) doesn't.
func Checks(current string) bool {
	_, ok := parse(current)
	return ok
}

// Check reads the tap's latest release now. A gh failure (offline, not signed in) is logged once until a check works
// again, and leaves what the last good check found. A dev build doesn't check: its status has only Current.
func (c *Checker) Check(ctx context.Context) (Status, error) {
	if !Checks(c.Current) {
		return Status{Current: c.Current}, nil
	}
	run := c.GH
	if run == nil {
		run = Exec
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := run(ctx, "gh", "release", "view", "--repo", TapRepo, "--json", "tagName,url")
	var rel struct {
		TagName string `json:"tagName"`
		URL     string `json:"url"`
	}
	if err == nil {
		if jerr := json.Unmarshal(out, &rel); jerr != nil || rel.TagName == "" {
			err = fmt.Errorf("gh release view answered %q", strings.TrimSpace(string(out)))
		}
	} else {
		err = fmt.Errorf("gh release view: %w: %s", err, strings.TrimSpace(string(out)))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if !c.failLogged {
			c.failLogged = true
			slog.Warn("the update check failed", "error", err.Error())
		}
		if c.last.Current == "" {
			c.last = Status{Current: c.Current}
		}
		return c.last, err
	}
	c.failLogged = false
	c.last = Status{Current: c.Current, Latest: rel.TagName, URL: notesURL(rel.TagName, rel.URL), Newer: Newer(c.Current, rel.TagName)}
	if c.last.Newer && c.newLogged != rel.TagName {
		c.newLogged = rel.TagName
		slog.Info("a newer Code Factory is available", "current", c.Current, "latest", rel.TagName, "url", c.last.URL)
	}
	return c.last, nil
}

// plainRe is a plain version's tag: the releases the Release notes page has.
var plainRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// notesURL is where a release's notes are: on the site's page for a plain version, otherwise (a pre-release, which the
// page has no entry for) on its GitHub release.
func notesURL(tag, release string) string {
	if plainRe.MatchString(tag) {
		return ReleaseNotesPage + "#" + tag
	}
	return release
}

// Last is what the last check found (only Current before any worked).
func (c *Checker) Last() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last.Current == "" {
		return Status{Current: c.Current}
	}
	return c.last
}

// Run checks now and then every period until ctx ends. A dev build never checks.
func (c *Checker) Run(ctx context.Context, every time.Duration) {
	if !Checks(c.Current) {
		return
	}
	for {
		_, _ = c.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// version is a parsed semver: its numbers and its pre-release identifiers.
type version struct {
	nums []int
	pre  []string
}

var (
	semverRe = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	// describeRe is what git describe adds after the tag: commits since it and their hash, and -dirty.
	describeRe = regexp.MustCompile(`(-[0-9]+-g[0-9a-f]+)?(-dirty)?$`)
)

func parse(s string) (version, bool) {
	// A git describe build (v0.1.0-4-gabc, v0.1.0-dirty) counts as the tag it was built after.
	s = describeRe.ReplaceAllString(s, "")
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	v := version{nums: make([]int, 3)}
	for i := range 3 {
		fmt.Sscan(m[i+1], &v.nums[i])
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, true
}

// Newer is whether latest is a higher semver than current. Either not a version: false.
func Newer(current, latest string) bool {
	c, ok1 := parse(current)
	l, ok2 := parse(latest)
	return ok1 && ok2 && compare(l, c) > 0
}

func compare(a, b version) int {
	for i := range 3 {
		if a.nums[i] != b.nums[i] {
			return cmpInt(a.nums[i], b.nums[i])
		}
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0: // a release sorts above its pre-releases
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		if c := comparePre(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
	return cmpInt(len(a.pre), len(b.pre))
}

// comparePre compares two pre-release identifiers: numbers numerically and below words, words as text.
func comparePre(a, b string) int {
	var x, y int
	_, aerr := fmt.Sscanf(a, "%d", &x)
	_, berr := fmt.Sscanf(b, "%d", &y)
	an, bn := aerr == nil && fmt.Sprint(x) == a, berr == nil && fmt.Sprint(y) == b
	switch {
	case an && bn:
		return cmpInt(x, y)
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// AppBinary is where the cask installs the app's binary.
const AppBinary = "/Applications/Code Factory.app/Contents/MacOS/code-factory"

// Install is how this code-factory was installed: the cask's is the only one the Update button upgrades.
type Install struct {
	Self       string                 // the path the binary was started from
	AppBinary  string                 // "" is AppBinary
	BrewPrefix func() (string, error) // nil runs brew --prefix
}

// Cask is whether this is a cask install: Self, its links followed, is the app's binary, and brew has a Caskroom
// entry for code-factory. A make install-app copy has none.
func (i Install) Cask() bool {
	app := i.AppBinary
	if app == "" {
		app = AppBinary
	}
	self, err := filepath.EvalSymlinks(i.Self)
	if err != nil {
		return false
	}
	if want, err := filepath.EvalSymlinks(app); err != nil || self != want {
		return false
	}
	prefix := i.BrewPrefix
	if prefix == nil {
		prefix = brewPrefix
	}
	p, err := prefix()
	if err != nil || p == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(p, "Caskroom", "code-factory"))
	return err == nil && fi.IsDir()
}

func brewPrefix() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "brew", "--prefix").Output()
	return strings.TrimSpace(string(out)), err
}

// The upgrade's states.
const (
	Idle       = "idle"
	Running    = "running"    // brew upgrade is running
	Failed     = "failed"     // brew upgrade failed; code-factory keeps running
	Restarting = "restarting" // brew upgraded it; code-factory is restarting on the new version
)

// ErrRunning refuses an upgrade while one runs (or after one that worked, while code-factory restarts).
var ErrRunning = errors.New("an upgrade is running already")

// Updater runs brew update, then brew upgrade --cask code-factory and, once it worked, restarts code-factory.
type Updater struct {
	Brew    Runner // runs brew; nil is Exec
	Restart func() // restarts code-factory on the new version: menu bar mode reopens the app, terminal mode execs

	mu sync.Mutex
	st Upgrade
}

// State is where the upgrade stands.
func (u *Updater) State() Upgrade {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.State == "" {
		return Upgrade{State: Idle}
	}
	return u.st
}

// Start starts the upgrade in the background: State follows it. Refused while one runs or code-factory restarts; a
// failed one can be tried again.
func (u *Updater) Start() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.State == Running || u.st.State == Restarting {
		return ErrRunning
	}
	u.st = Upgrade{State: Running}
	go u.upgrade()
	return nil
}

func (u *Updater) upgrade() {
	run := u.Brew
	if run == nil {
		run = Exec
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	slog.Info("upgrading Code Factory", "command", UpgradeCommand)
	// brew upgrade skips pulling a tap it pulled recently, so a release that follows another closely would find the
	// tap's cask still at the old version. brew update pulls it. Its failure (offline, or another tap broken) doesn't
	// stop the upgrade: brew upgrade says whether there was anything to upgrade.
	pulled, uerr := run(ctx, "brew", "update")
	if uerr != nil {
		slog.Warn("brew update failed: upgrading anyway", "error", uerr.Error(), "output", strings.TrimSpace(string(pulled)))
	}
	out, err := run(ctx, "brew", "upgrade", "--cask", cask)
	if uerr != nil {
		out = append([]byte("brew update failed:\n"+strings.TrimSpace(string(pulled))+"\n\n"), out...)
	}
	u.mu.Lock()
	if err != nil {
		u.st = Upgrade{State: Failed, Output: string(out)}
		u.mu.Unlock()
		slog.Error("the upgrade failed: Code Factory keeps running", "error", err.Error(), "output", strings.TrimSpace(string(out)))
		return
	}
	// brew exits 0 when it had nothing to upgrade (the tap's cask not at the release yet, even after brew update):
	// restarting would come back on the same version, so it counts as a failure, with brew's word for it. Only brew's
	// line for code-factory itself counts: a dependency already installed says nothing about code-factory.
	if brewNoOp.Match(out) {
		u.st = Upgrade{State: Failed, Output: string(out) + "\nbrew had nothing to upgrade: the tap's cask isn't at the new release yet. Try again in a few minutes."}
		u.mu.Unlock()
		slog.Warn("the upgrade did nothing: Code Factory keeps running", "output", strings.TrimSpace(string(out)))
		return
	}
	u.st = Upgrade{State: Restarting, Output: string(out)}
	u.mu.Unlock()
	slog.Info("upgraded Code Factory: restarting")
	if u.Restart != nil {
		// A moment for the page to read that it's restarting.
		time.Sleep(restartDelay)
		u.Restart()
	}
}

// brewNoOp is brew's warning that it upgraded nothing, for the code-factory cask (by its name or its tap's).
var brewNoOp = regexp.MustCompile(`(?:^|\s)Not upgrading ([\w.-]+/[\w.-]+/)?code-factory, the latest version is already installed`)

// restartDelay is how long the restart waits after a good upgrade, so the page can see it.
var restartDelay = 500 * time.Millisecond
