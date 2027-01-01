// Package accounts watches each account: its plan and login (from `claude auth status` run with the account's
// config folder), whether claude's first-run setup is finished there (its .claude.json, only read) and its usage (the
// usage file its jobs' status line saves). Auto pauses a repo on what it finds: the usage cap (the account's own
// percentage of either window, 70% by default), an ended login and an unfinished setup. There is no fallback to
// another account.
package accounts

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/statusline"
)

// DefaultCap is the usage cap of an account that doesn't set its own (config.DefaultUsageCap).
const DefaultCap = config.DefaultUsageCap

// Windows are the usage windows the status line reports, in the order the page shows them.
var Windows = []string{"five_hour", "seven_day"}

var windowNames = map[string]string{"five_hour": "5-hour", "seven_day": "weekly"}

// UsageFile is where the status line of jobs on the account named name ("" is the default account) saves its usage.
func UsageFile(dir, name string) string {
	if name == "" {
		name = "default"
	}
	return filepath.Join(dir, "usage", name+".json")
}

// Status is one account as last checked.
type Status struct {
	Name      string // "" is the default account
	ConfigDir string // "" for the default account: CLAUDE_CONFIG_DIR unset
	Checked   time.Time
	Error     string // claude auth status failed
	LoggedIn  bool
	// Method is how claude auth status says the account signs in ("claude.ai", "api_key", ...); "" when it didn't say.
	Method    string
	Plan      string    // subscriptionType, with planTier when it says more
	LoginEnds time.Time // zero: claude didn't say
	// Email, OrgID and OrgName are the login, each "" when claude didn't say: never in the page's Accounts,
	// they are compared with a worker's login for the account.
	Email, OrgID, OrgName string
	// SetupUnfinished is a signed-in account whose claude first-run setup isn't finished: its .claude.json is
	// missing, can't be read, or doesn't say hasCompletedOnboarding true. Every interactive session on it opens on the
	// welcome screen, so a job's prompt never runs. Read again on every Check and Last.
	SetupUnfinished bool
	// Usage is each window the status line reported (in Windows' order); a window past its reset counts as 0%.
	// None ever reported: no cap.
	Usage []Window
	NoCap bool
	// UsageCap is the used percentage of either window at which Auto pauses: the account's own, from the config on
	// each Check and Last. 0 is DefaultCap.
	UsageCap int
}

// Window is one usage window.
type Window struct {
	Name           string
	UsedPercentage float64
	ResetsAt       time.Time
	At             time.Time // when a status line report last had it; zero: unknown
}

// Label is how a reason names the account.
func (s Status) Label() string {
	if s.Name == "" {
		return "the default account"
	}
	return "the " + s.Name + " account"
}

// LoginEnded is why the account can't start jobs for want of a login, if it can't: signed out, or past the end of
// its login. A failed check isn't an ended login (the sign-in check before each job still guards it).
func (s Status) LoginEnded(now time.Time) (string, bool) {
	switch {
	case s.Checked.IsZero() || s.Error != "":
		return "", false
	case !s.LoggedIn:
		return fmt.Sprintf("%s isn't signed in: use Sign in beside it in the console, and Auto resumes by itself", s.Label()), true
	case !s.LoginEnds.IsZero() && !now.Before(s.LoginEnds):
		return fmt.Sprintf("%s's login ended %s: use Sign in beside it in the console, and Auto resumes by itself",
			s.Label(), s.LoginEnds.Format("2006-01-02 3:04 PM MST")), true
	}
	return "", false
}

// SignInNeeded is why the console offers Sign in for the account, if it does: an ended login (LoginEnded), or a
// login by something other than claude.ai, which the sign-in check before each job refuses. Only LoginEnded pauses
// Auto.
func (s Status) SignInNeeded(now time.Time) (string, bool) {
	if why, ended := s.LoginEnded(now); ended {
		return why, true
	}
	if s.Checked.IsZero() || s.Error != "" || !s.LoggedIn || s.Method == "" || s.Method == "claude.ai" {
		return "", false
	}
	return fmt.Sprintf("%s signs in with %q, not a claude.ai login, so no job runs on it: use Sign in beside it in "+
		"the console", s.Label(), s.Method), true
}

// SetupNeeded is why the account can't start jobs for want of claude's first-run setup, if it can't: signed in,
// with the setup not finished. Auto pauses on it, and lifts the pause by itself once a check finds it finished.
func (s Status) SetupNeeded() (string, bool) {
	if !s.SetupUnfinished {
		return "", false
	}
	return fmt.Sprintf("claude setup not finished for %s, so its jobs would stop on claude's welcome screen: run %s "+
		"once in a terminal, finish the setup, then /exit, and Auto resumes by itself", s.Label(), SetupCommand(s.ConfigDir)), true
}

// SetupCommand is the command, run in a terminal here, that opens claude with the account's config folder configDir
// ("" the default account, CLAUDE_CONFIG_DIR unset) so its first-run setup can be finished.
func SetupCommand(configDir string) string {
	if configDir == "" {
		return "claude"
	}
	return "CLAUDE_CONFIG_DIR=" + shellWord(configDir) + " claude"
}

// shellWord is s as one word for the shell: as it is when it needs no quoting, single-quoted otherwise.
func shellWord(s string) string {
	if s != "" && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-/~", c))
	}) < 0 && !strings.Contains(s[1:], "~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Onboarded says whether claude's first-run setup is finished for the account whose config folder is configDir:
// <configDir>/.claude.json, or <home>/.claude.json for the default account (configDir ""), says hasCompletedOnboarding
// true. Claude Code reads its older .config.json in the config folder (<home>/.claude for the default account) in
// place of .claude.json when it is there, so that one is read then. A file that is missing or can't be read isn't
// finished. The file is Claude Code's own: it is only ever read.
func Onboarded(configDir, home string) bool {
	path := filepath.Join(configDir, ".claude.json")
	legacy := filepath.Join(configDir, ".config.json")
	if configDir == "" {
		if home == "" {
			return false
		}
		path, legacy = filepath.Join(home, ".claude.json"), filepath.Join(home, ".claude", ".config.json")
	}
	if _, err := os.Stat(legacy); err == nil {
		path = legacy
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var f struct {
		HasCompletedOnboarding bool `json:"hasCompletedOnboarding"`
	}
	return json.Unmarshal(b, &f) == nil && f.HasCompletedOnboarding
}

// Cap is the account's usage cap: its own, or DefaultCap.
func (s Status) Cap() int {
	if s.UsageCap == 0 {
		return DefaultCap
	}
	return s.UsageCap
}

// Capped is why the account is over its usage cap, if it is: a window at Cap or more.
func (s Status) Capped() (string, bool) {
	usageCap := s.Cap()
	for _, w := range s.Usage {
		if w.UsedPercentage >= float64(usageCap) {
			asOf := ""
			if !w.At.IsZero() {
				asOf = " as of " + w.At.Local().Format("Jan 2 3:04 PM") // so an old reading can be spotted
			}
			return fmt.Sprintf("%s's %s window is at %.0f%%%s (the cap is %d%%; it resets %s): Auto resumes by itself when it drops back",
				s.Label(), windowNames[w.Name], w.UsedPercentage, asOf, usageCap, w.ResetsAt.Local().Format("Jan 2 3:04 PM")), true
		}
	}
	return "", false
}

// Watcher checks the accounts and keeps what it last found.
type Watcher struct {
	Cfg *config.Config
	Dir string   // code-factory's folder: the usage files are under it, and claude auth status runs in it
	Env []string // the environment to run claude auth status from (the account's config folder is set on it)
	// Every is how often claude auth status runs per account; the usage files are read on every Check.
	Every time.Duration

	mu   sync.Mutex
	last map[string]Status
}

// Check reads every account (the default one first, then the named ones in the config's order) and returns them.
func (w *Watcher) Check(ctx context.Context) []Status {
	return w.check(ctx, nil)
}

// check is Check, running claude auth status now, whatever the last check found, for the accounts force names.
func (w *Watcher) check(ctx context.Context, force func(config.Account) bool) []Status {
	all := append([]config.Account{{}}, w.Cfg.AccountList()...)
	now := time.Now()
	out := make([]Status, len(all))
	var wg sync.WaitGroup
	for i, a := range all {
		wg.Go(func() {
			st := Status{Name: a.Name, ConfigDir: a.ConfigDir}
			w.mu.Lock()
			prev, ok := w.last[a.Name]
			w.mu.Unlock()
			if ok && prev.ConfigDir == a.ConfigDir && now.Sub(prev.Checked) < w.Every && (force == nil || !force(a)) {
				st = prev
			} else {
				w.auth(ctx, &st, now)
			}
			st.Usage, st.NoCap = readUsage(UsageFile(w.Dir, a.Name), now)
			st.UsageCap = w.usageCap(a.Name)
			w.readSetup(&st)
			out[i] = st
		})
	}
	wg.Wait()
	w.mu.Lock()
	last := map[string]Status{}
	for i, st := range out {
		// A Check that ran beside this one (a Recheck after a sign-in) may have stored a newer finding: keep it, and
		// return it too, so the caller doesn't act on the older one.
		if prev, ok := w.last[st.Name]; ok && prev.ConfigDir == st.ConfigDir && prev.Checked.After(st.Checked) {
			prev.Usage, prev.NoCap, prev.UsageCap = st.Usage, st.NoCap, st.UsageCap
			w.readSetup(&prev) // with prev's own login: st's may be the older, signed-out one
			st = prev
			out[i] = st
		}
		last[st.Name] = st
	}
	w.last = last
	w.mu.Unlock()
	return out
}

func (w *Watcher) auth(ctx context.Context, st *Status, now time.Time) {
	st.Checked = now
	a, err := sessions.AuthStatus(ctx, w.Cfg.ClaudeBin(), sessions.CleanEnv(w.Env, st.ConfigDir), w.Dir)
	if err != nil {
		st.Error = err.Error()
		return
	}
	st.LoggedIn, st.LoginEnds, st.Plan, st.Method = a.LoggedIn, a.LoginEnds(), a.SubscriptionType, a.AuthMethod
	st.Email, st.OrgID, st.OrgName = a.Email, a.OrgID, a.OrgName
	if a.PlanTier != "" && a.PlanTier != "other" && a.PlanTier != a.SubscriptionType {
		if st.Plan == "" {
			st.Plan = a.PlanTier
		} else {
			st.Plan += " (" + a.PlanTier + ")"
		}
	}
}

// Recheck runs claude auth status again now for the accounts whose config folder is configDir ("" the default
// account), as after a sign-in, then checks every account as Check does.
// It forces the run rather than forgetting the last finding, which a Check running beside it could store again.
func (w *Watcher) Recheck(ctx context.Context, configDir string) []Status {
	return w.check(ctx, func(a config.Account) bool { return sameFolder(a.ConfigDir, configDir) })
}

// SignedIn says whether claude is signed in to configDir with claude.ai, as the sign-in check before each job has it:
// claude auth status run once now, its answer not kept. A folder that isn't there isn't signed in, and claude isn't
// asked. Add account runs it before Sign in, so a folder already signed in needs no claude auth login.
func (w *Watcher) SignedIn(ctx context.Context, configDir string) bool {
	if configDir != "" {
		if fi, err := os.Stat(configDir); err != nil || !fi.IsDir() {
			return false
		}
	}
	return sessions.SignInCheck(ctx, w.Cfg.ClaudeBin(), sessions.CleanEnv(w.Env, configDir), w.Dir) == nil
}

// sameFolder says whether two config folders are the same once cleaned ("" the default account).
func sameFolder(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Last is every account as the last Check found it, with its usage and its cap read again now: the default account first,
// then the named ones in the config's order. An account not checked yet has a zero Checked.
func (w *Watcher) Last() []Status {
	all := append([]config.Account{{}}, w.Cfg.AccountList()...)
	now := time.Now()
	out := make([]Status, len(all))
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, a := range all {
		st, ok := w.last[a.Name]
		if !ok || st.ConfigDir != a.ConfigDir {
			st = Status{Name: a.Name, ConfigDir: a.ConfigDir}
		}
		st.Usage, st.NoCap = readUsage(UsageFile(w.Dir, a.Name), now)
		st.UsageCap = w.usageCap(a.Name)
		w.readSetup(&st)
		out[i] = st
	}
	return out
}

// readSetup reads again whether a signed-in account's first-run setup is finished, so finishing it shows on the next
// Check or Last without waiting for claude auth status to run again. Only a signed-in account is asked: a signed-out
// one needs its sign-in first.
func (w *Watcher) readSetup(st *Status) {
	st.SetupUnfinished = !st.Checked.IsZero() && st.Error == "" && st.LoggedIn && !Onboarded(st.ConfigDir, w.home())
}

// home is the HOME of the environment claude runs with, where the default account's .claude.json is; this process's
// own when that doesn't set one.
func (w *Watcher) home() string {
	home := ""
	for _, kv := range w.Env {
		if v, ok := strings.CutPrefix(kv, "HOME="); ok {
			home = v
		}
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return home
}

// usageCap is the account's usage cap as the config has it now, so a changed cap applies on the next pass.
func (w *Watcher) usageCap(name string) int {
	n, _ := w.Cfg.UsageCap(name)
	return n
}

// readUsage reads a usage file: its windows in Windows' order, those past their reset at 0%, leaving out one reported
// more than statusline.CarryOver before the file was saved. No file, or one with no windows, is no cap.
func readUsage(path string, now time.Time) ([]Window, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, true
	}
	var saved statusline.Saved
	if json.Unmarshal(b, &saved) != nil || len(saved.Windows) == 0 {
		return nil, true
	}
	var out []Window
	for _, name := range Windows {
		sw, ok := saved.Windows[name]
		if !ok || !sw.Current(saved.At) {
			continue
		}
		w := Window{Name: name, UsedPercentage: sw.UsedPercentage, ResetsAt: time.Unix(int64(sw.ResetsAt), 0),
			At: time.Unix(int64(sw.Reported(saved.At)), 0)}
		if !now.Before(w.ResetsAt) {
			w.UsedPercentage = 0
		}
		out = append(out, w)
	}
	return out, len(out) == 0
}

// OwnStatusLine is the status line command in an account's Claude user settings: <configDir>/settings.json, or
// <home>/.claude/settings.json for the default account (configDir ""). Only a statusLine of type command with a
// command counts; "" when there is none, or the file is missing or can't be read. The command is as written: a shell
// runs it, so a leading ~ is the shell's to expand.
func OwnStatusLine(configDir, home string) string {
	if configDir == "" {
		if home == "" {
			return ""
		}
		configDir = filepath.Join(home, ".claude")
	}
	b, err := os.ReadFile(filepath.Join(configDir, "settings.json"))
	if err != nil {
		return ""
	}
	return StatusLineIn(b)
}

// StatusLineIn is the status line command in the bytes of a Claude settings.json: its statusLine's command when the
// type is command and the command isn't blank, as written; "" otherwise, or when they aren't JSON. OwnStatusLine reads
// it here, and a job on a worker reads it from the worker's settings.json too.
func StatusLineIn(b []byte) string {
	var s struct {
		StatusLine struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if json.Unmarshal(b, &s) != nil || s.StatusLine.Type != "command" || strings.TrimSpace(s.StatusLine.Command) == "" {
		return ""
	}
	return s.StatusLine.Command
}
