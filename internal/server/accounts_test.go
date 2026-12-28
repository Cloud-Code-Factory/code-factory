package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type accountsState struct {
	Repos []struct {
		Name    string  `json:"name"`
		Account string  `json:"account"`
		Pauses  []pause `json:"pauses"`
	} `json:"repos"`
	Jobs     []job     `json:"jobs"`
	Accounts []account `json:"accounts"`
}

type account struct {
	ConfigDir   string `json:"configDir"`
	Name        string `json:"name"`
	Plan        string `json:"plan"`
	LoggedIn    bool   `json:"loggedIn"`
	LoginEndsAt string `json:"loginEndsAt"`
	LoginEnded  string `json:"loginEnded"`
	SignIn      string `json:"signIn"`
	Setup       string `json:"setup"`
	NoCap       bool   `json:"noCap"`
	UsageCap    int    `json:"usageCap"`
	Usage       []struct {
		Window         string  `json:"window"`
		UsedPercentage float64 `json:"usedPercentage"`
	} `json:"usage"`
}

func accountsNow(t *testing.T, s *testharness.Server) accountsState {
	t.Helper()
	var st accountsState
	s.GetJSON("/api/state", &st)
	return st
}

func accountNamed(st accountsState, name string) (account, bool) {
	i := slices.IndexFunc(st.Accounts, func(a account) bool { return a.Name == name })
	if i < 0 {
		return account{}, false
	}
	return st.Accounts[i], true
}

func pausesOf(st accountsState, kind string) []pause {
	var out []pause
	for _, p := range st.Repos[0].Pauses {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

// Switching a repo's account applies to jobs started after it: the running job stays on its account, the next one
// runs on the new one, and the switch is saved in the config (it survives a restart).
func TestSwitchingAReposAccountLeavesRunningJobsOnTheirs(t *testing.T) {
	testharness.Parallel(t)
	workDir := t.TempDir()
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: workDir}},
		Issues:   map[string][]testharness.Issue{"acme/widgets": specs(3, 5)},
	})
	if code, first, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK || first.Account != "" {
		t.Fatalf("first start: %d %q %+v", code, msg, first)
	}

	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","account":"work"}`); code != http.StatusOK {
		t.Fatalf("switch: %d %s", code, b)
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","account":"nobody"}`); code != http.StatusBadRequest {
		t.Errorf("an unknown account: %d %s", code, b)
	}
	if code, second, msg := start(t, s, `{"repo":"acme/widgets","number":5}`); code != http.StatusOK || second.Account != "work" {
		t.Fatalf("second start: %d %q %+v", code, msg, second)
	}
	s.WaitFor("two sessions", func() bool { return len(s.ClaudeRuns()) == 2 })
	runs := s.ClaudeRuns()
	if _, set := runs[0].Env["CLAUDE_CONFIG_DIR"]; set {
		t.Errorf("the first session got CLAUDE_CONFIG_DIR %q", runs[0].Env["CLAUDE_CONFIG_DIR"])
	}
	if got := runs[1].Env["CLAUDE_CONFIG_DIR"]; got != workDir {
		t.Errorf("the second session's CLAUDE_CONFIG_DIR %q, want %q", got, workDir)
	}

	s.Restart()
	var st accountsState
	s.GetJSON("/api/state", &st)
	if st.Repos[0].Account != "work" {
		t.Errorf("after a restart the repo's account is %q", st.Repos[0].Account)
	}
	for _, j := range st.Jobs {
		if want := map[int]string{3: "", 5: "work"}[j.Numbers[0]]; j.Account != want || j.Status != "working" {
			t.Errorf("job %+v: want account %q, working", j, want)
		}
	}
}

// Starting by hand can pick the account for that job alone: the default account (CLAUDE_CONFIG_DIR unset) on a
// repo whose account is work, or the other way round. An account that isn't configured is refused.
func TestStartByHandPicksTheAccount(t *testing.T) {
	testharness.Parallel(t)
	workDir := t.TempDir()
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: workDir}},
		Issues:   map[string][]testharness.Issue{"acme/widgets": specs(3, 5)},
	})
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3,"account":"nobody"}`); code != http.StatusConflict || !strings.Contains(msg, "nobody") {
		t.Errorf("an unknown account: %d %q", code, msg)
	}
	if code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3,"account":""}`); code != http.StatusOK || j.Account != "" {
		t.Fatalf("the default account: %d %q %+v", code, msg, j)
	}
	if code, j, msg := start(t, s, `{"repo":"acme/widgets","number":5}`); code != http.StatusOK || j.Account != "work" {
		t.Fatalf("the repo's account: %d %q %+v", code, msg, j)
	}
	s.WaitFor("two sessions", func() bool { return len(s.ClaudeRuns()) == 2 })
	runs := s.ClaudeRuns()
	if _, set := runs[0].Env["CLAUDE_CONFIG_DIR"]; set {
		t.Errorf("the default account's session got CLAUDE_CONFIG_DIR %q", runs[0].Env["CLAUDE_CONFIG_DIR"])
	}
	if checks := s.AuthChecks(); checks[0].Env["CLAUDE_CONFIG_DIR"] != "" {
		t.Errorf("the default account's sign-in check got CLAUDE_CONFIG_DIR %q", checks[0].Env["CLAUDE_CONFIG_DIR"])
	}
	if got := runs[1].Env["CLAUDE_CONFIG_DIR"]; got != workDir {
		t.Errorf("the work session's CLAUDE_CONFIG_DIR %q, want %q", got, workDir)
	}
	// Every start logs the account in effect: the one it names, the repo's when it names none, or the default.
	out := s.KillAndLog()
	for _, want := range []string{
		`msg="console: start refused" repo=acme/widgets kind=spec numbers=[3] account=nobody`,
		`msg="console: start" repo=acme/widgets kind=spec numbers=[3] account=default`,
		`msg="console: start" repo=acme/widgets kind=spec numbers=[5] account=work`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in the log:\n%s", want, out)
		}
	}
}

// The page lists every account, the default one first: its plan and when its login ends, from claude auth status
// run with the account's config folder, and "no cap" while no status line has reported rate_limits.
func TestAccountsShowPlanLoginAndNoCap(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Issues:   map[string][]testharness.Issue{"acme/widgets": specs(3)},
		Auth: `{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "subscriptionType": "max",
			"planTier": "max_20x", "loginExpiresAt": "2099-01-01T08:21:20.730Z", "email": "me@example.com"}`,
	})
	s.WaitFor("both accounts checked", func() bool {
		st := accountsNow(t, s)
		return len(st.Accounts) == 2 && st.Accounts[0].Plan != "" && st.Accounts[1].Plan != ""
	})
	st := accountsNow(t, s)
	if st.Accounts[0].Name != "" || st.Accounts[1].Name != "work" {
		t.Errorf("accounts: %+v", st.Accounts)
	}
	for _, a := range st.Accounts {
		if !a.LoggedIn || !strings.Contains(a.Plan, "max") || !strings.HasPrefix(a.LoginEndsAt, "2099-01-01T08:21:20") || !a.NoCap || len(a.Usage) != 0 {
			t.Errorf("account %+v", a)
		}
	}
	if code, b := s.Do(s.Request("GET", "/api/state", nil)); code != http.StatusOK || strings.Contains(string(b), "me@example.com") {
		t.Errorf("the state names the account's email: %s", b)
	}
}

// Usage at 70% of either window, as the status line reports it, pauses Auto in the repos on that account; a lower
// reading lifts the pause by itself, and Auto fills the free slot.
func TestUsageCapPausesAutoAndALowerReadingResumesIt(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 2, specs(3, 5), testharness.Options{})
	if code, first, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %q %+v", code, msg, first)
	}
	first := accountsNow(t, s).Jobs[0]
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(first.Name), "fake claude: session") })

	s.TypeInto(first.Name, "!usage 40 72")
	s.WaitFor("the usage", func() bool {
		a, _ := accountNamed(accountsNow(t, s), "")
		return !a.NoCap && len(a.Usage) == 2
	})
	a, _ := accountNamed(accountsNow(t, s), "")
	if a.Usage[0].Window != "five_hour" || a.Usage[0].UsedPercentage != 40 || a.Usage[1].Window != "seven_day" || a.Usage[1].UsedPercentage != 72 {
		t.Errorf("usage: %+v", a.Usage)
	}

	setAuto(t, s, true)
	s.WaitFor("the usage cap to pause Auto", func() bool { return len(pausesOf(accountsNow(t, s), "usage-cap")) == 1 })
	time.Sleep(5 * testharness.Refresh)
	st := accountsNow(t, s)
	if p := pausesOf(st, "usage-cap")[0]; !strings.Contains(p.Reason, "72%") || !strings.Contains(p.Reason, "70%") {
		t.Errorf("pause: %+v", p)
	}
	if len(st.Jobs) != 1 {
		t.Fatalf("Auto started a job over the cap: %+v", st.Jobs)
	}

	s.TypeInto(first.Name, "!usage 45 60")
	s.WaitFor("the next job", func() bool {
		return slices.ContainsFunc(accountsNow(t, s).Jobs, func(j job) bool { return j.Numbers[0] == 5 && j.Status == "working" })
	})
	if ps := accountsNow(t, s).Repos[0].Pauses; len(ps) != 0 {
		t.Errorf("pauses after the lower reading: %+v", ps)
	}
}

// setCap sets an account's usage cap from the page (POST /api/account).
func setCap(t *testing.T, s *testharness.Server, name string, n int) {
	t.Helper()
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": name, "usageCap": n}); code != http.StatusOK {
		t.Fatalf("cap %d: %d %s", n, code, out)
	}
}

// The usage cap is the account's own: changing it applies to the next scheduler pass. Raising it over the usage
// lifts the usage-cap pause; lowering it under the usage pauses Auto again, and the reason names the new cap.
func TestChangingTheUsageCapPausesAndLiftsAuto(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3, 5), testharness.Options{})
	if code, first, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %q %+v", code, msg, first)
	}
	first := accountsNow(t, s).Jobs[0]
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(first.Name), "fake claude: session") })
	if a, _ := accountNamed(accountsNow(t, s), ""); a.UsageCap != 70 {
		t.Errorf("the default account's cap: %d", a.UsageCap)
	}

	s.TypeInto(first.Name, "!usage 75 10")
	setAuto(t, s, true)
	s.WaitFor("the usage cap to pause Auto", func() bool { return len(pausesOf(accountsNow(t, s), "usage-cap")) == 1 })
	if p := pausesOf(accountsNow(t, s), "usage-cap")[0]; !strings.Contains(p.Reason, "the cap is 70%") {
		t.Errorf("pause at 70: %+v", p)
	}

	setCap(t, s, "", 80)
	s.WaitFor("raising the cap to lift the pause", func() bool { return len(pausesOf(accountsNow(t, s), "usage-cap")) == 0 })
	if a, _ := accountNamed(accountsNow(t, s), ""); a.UsageCap != 80 {
		t.Errorf("the cap shown after raising it: %d", a.UsageCap)
	}

	s.TypeInto(first.Name, "!usage 65 10")
	s.WaitFor("the new usage", func() bool {
		a, _ := accountNamed(accountsNow(t, s), "")
		return len(a.Usage) == 2 && a.Usage[0].UsedPercentage == 65
	})
	setCap(t, s, "", 60)
	s.WaitFor("lowering the cap to pause Auto", func() bool {
		ps := pausesOf(accountsNow(t, s), "usage-cap")
		return len(ps) == 1 && strings.Contains(ps[0].Reason, "65%") && strings.Contains(ps[0].Reason, "the cap is 60%")
	})
}

// An account whose login ended pauses Auto in its repos before any job is tried; signing in again lifts it.
func TestAnEndedLoginPausesAuto(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3), testharness.Options{
		Auth: `{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "subscriptionType": "max",
			"loginExpiresAt": "2020-01-01T00:00:00Z"}`,
	})
	setAuto(t, s, true)
	s.WaitFor("the login to pause Auto", func() bool { return len(pausesOf(accountsNow(t, s), "login")) == 1 })
	time.Sleep(5 * testharness.Refresh)
	st := accountsNow(t, s)
	if p := pausesOf(st, "login")[0]; !strings.Contains(p.Reason, "login ended") {
		t.Errorf("pause: %+v", p)
	}
	if len(st.Jobs) != 0 || len(s.AuthChecks()) != 0 {
		t.Fatalf("a job was tried with the login ended: %+v, %d sign-in checks", st.Jobs, len(s.AuthChecks()))
	}

	s.SetAuth(`{"loggedIn": false}`)
	s.WaitFor("still paused when signed out", func() bool {
		ps := pausesOf(accountsNow(t, s), "login")
		return len(ps) == 1 && !strings.Contains(ps[0].Reason, "2020")
	})

	s.SetAuth("")
	s.WaitFor("a job once signed in again", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	if ps := accountsNow(t, s).Repos[0].Pauses; len(ps) != 0 {
		t.Errorf("pauses after signing in: %+v", ps)
	}
}

// writeStatusLine writes a Claude config folder's settings.json with a command status line.
func writeStatusLine(t *testing.T, configDir, command string) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"statusLine": map[string]any{"type": "command", "command": command}})
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "settings.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// statusLineJob starts a job on acme/widgets, reports usage through its status line, and returns its screen once the
// usage is saved.
func statusLineJob(t *testing.T, s *testharness.Server, account, want string) string {
	t.Helper()
	if code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %q %+v", code, msg, j)
	}
	j := accountsNow(t, s).Jobs[0]
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	s.TypeInto(j.Name, "!usage 40 72")
	s.WaitFor("the usage", func() bool {
		a, _ := accountNamed(accountsNow(t, s), account)
		return len(a.Usage) == 2 && a.Usage[0].UsedPercentage == 40
	})
	s.WaitFor("the status line "+want, func() bool { return strings.Contains(s.Screen(j.Name), want) })
	return s.Screen(j.Name)
}

// A job on a named account shows the status line command in that account's own settings.json, run by a shell (a
// leading ~, spaces and single quotes as Claude Code runs them), in the job's worktree, with Claude Code's JSON on
// stdin; code-factory still saves the account's usage. The default account's command is not the named one's.
func TestJobShowsTheAccountsOwnStatusLine(t *testing.T) {
	testharness.Parallel(t)
	home, work := t.TempDir(), t.TempDir()
	script := filepath.Join(home, "it's my line.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'MINE %s in %s · ' \"$1\" \"$(basename \"$PWD\")\"\ngrep -o '\"display_name\":\"[A-Za-z]*\"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeStatusLine(t, work, `~/"it's my line.sh" 'the arg'`)
	writeStatusLine(t, filepath.Join(home, ".claude"), "echo DEFAULT-ACCOUNT-LINE")
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: work}},
		Issues:   map[string][]testharness.Issue{"acme/widgets": specs(3)},
		Home:     home,
	})
	screen := statusLineJob(t, s, "work", `MINE the arg in `)
	j := accountsNow(t, s).Jobs[0]
	if !strings.Contains(screen, "MINE the arg in "+filepath.Base(j.Worktree)+` · "display_name":"Fake"`) {
		t.Errorf("screen:\n%s", screen)
	}
	if strings.Contains(screen, "DEFAULT-ACCOUNT-LINE") || strings.Contains(screen, "5h 40%") {
		t.Errorf("not the account's own line alone:\n%s", screen)
	}
}

// The default account's status line is the one in ~/.claude/settings.json.
func TestJobOnTheDefaultAccountShowsItsStatusLine(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	writeStatusLine(t, filepath.Join(home, ".claude"), "echo DEFAULT-ACCOUNT-LINE")
	s := autoRepo(t, 1, specs(3), testharness.Options{Home: home})
	statusLineJob(t, s, "", "DEFAULT-ACCOUNT-LINE")
}

// Without a status line in the account's settings (or without settings at all), the job shows code-factory's own
// line; so does one whose command fails, and the usage is saved either way.
func TestJobWithoutAStatusLineShowsCodeFactorysOwn(t *testing.T) {
	testharness.Parallel(t)
	for name, settings := range map[string]string{
		"no settings":          "",
		"no status line":       `{"model":"opus"}`,
		"not a command":        `{"statusLine":{"type":"static","command":"echo NOPE"}}`,
		"a command that fails": `{"statusLine":{"type":"command","command":"echo NOPE; exit 1"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			if settings != "" {
				if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := autoRepo(t, 1, specs(3), testharness.Options{Home: home})
			if screen := statusLineJob(t, s, "", "Fake · 5h 40% · 7d 72%"); strings.Contains(screen, "NOPE") {
				t.Errorf("screen:\n%s", screen)
			}
		})
	}
}
