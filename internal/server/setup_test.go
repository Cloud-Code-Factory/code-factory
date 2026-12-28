package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// setupState is GET /api/state as the page reads it to pick its screen.
type setupState struct {
	Config struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Path   string `json:"path"`
	} `json:"config"`
	Repos    []repoView `json:"repos"`
	Jobs     []job      `json:"jobs"`
	Accounts []any      `json:"accounts"`
}

func setupStateOf(s *testharness.Server) setupState {
	var st setupState
	s.GetJSON("/api/state", &st)
	return st
}

// With no config file, code-factory still starts and prints its console link. The state says the config is missing
// and holds nothing else, and nothing reads GitHub.
func TestStartsWithNoConfigFile(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Refresh: 50 * time.Millisecond})
	if !strings.Contains(s.Stdout.String(), "/#token=") {
		t.Errorf("no console link printed: %q", s.Stdout.String())
	}
	st := setupStateOf(s)
	if st.Config.Status != "missing" {
		t.Errorf("config status %q, want missing", st.Config.Status)
	}
	if len(st.Repos) != 0 || len(st.Jobs) != 0 || len(st.Accounts) != 0 {
		t.Errorf("state with no config: %+v", st)
	}
	time.Sleep(300 * time.Millisecond)
	if calls := s.Calls(); len(calls) != 0 {
		t.Errorf("gh calls with no config: %q", calls)
	}
	if checks := s.AccountChecks(); len(checks) != 0 {
		t.Errorf("account checks with no config: %+v", checks)
	}
	if _, err := os.Stat(s.ConfigPath); !os.IsNotExist(err) {
		t.Errorf("a config file appeared before setup: %v", err)
	}
}

// While no config is loaded, the routes that need repos answer that code-factory isn't configured.
func TestRoutesThatNeedAConfigRefuseWithoutOne(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	for path, body := range map[string]string{
		"/api/start":                       `{"repo":"acme/widgets","kind":"spec","number":3}`,
		"/api/auto":                        `{"repo":"acme/widgets","on":true}`,
		"/api/pause":                       `{"on":true}`,
		"/api/repo":                        `{"name":"acme/widgets","sessionsAtOnce":2}`,
		"/api/default-model":               `{"model":"sonnet"}`,
		"/api/repos":                       `{"folder":"/tmp"}`,
		"/api/skip-close-terminal-confirm": `{"skip":true}`,
		"/api/remove-repo":                 `{"name":"acme/widgets"}`,
		"/api/skip":                        `{"repo":"acme/widgets","kind":"spec","number":3}`,
		"/api/unskip":                      `{"repo":"acme/widgets","kind":"spec","number":3}`,
		"/api/labels":                      `{"repo":"acme/widgets","name":"spec"}`,
		"/api/merge":                       `{"id":"nope"}`,
		"/api/close-built":                 `{"id":"nope","numbers":[3]}`,
		"/api/end-job":                     `{"id":"nope"}`,
		"/api/accounts":                    `{"name":"work","configDir":"/tmp/work"}`,
		"/api/account":                     `{"name":"work","configDir":"/tmp/work"}`,
		"/api/account/remove":              `{"name":"work"}`,
	} {
		code, b := s.Post(path, body)
		if code != http.StatusConflict || !strings.Contains(string(b), "not configured") {
			t.Errorf("%s: %d %s, want 409 not configured", path, code, b)
		}
	}
}

// Finish setup with a GitHub checkout writes config.json (owner-only) with that repo, Merge set to Ask, and the
// default labels; the status becomes loaded and the repo's queue shows at once, and the file loads on the next start.
func TestFinishSetupWritesTheConfigAndLoadsIt(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Me: "me", Issues: map[string][]testharness.Issue{"acme/gears": withTickets(
		testharness.Issue{Number: 4, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}, Assignees: []string{"me"}},
	)}})
	folder := checkout(t, "git@github.com:acme/gears.git")
	mustPost(t, s, "/api/setup", map[string]any{"repo": map[string]any{"folder": folder, "sessionsAtOnce": 2, "onlyAssignedToMe": true}})

	st := setupStateOf(s)
	if st.Config.Status != "loaded" {
		t.Errorf("config status after Finish: %q", st.Config.Status)
	}
	if len(st.Repos) != 1 {
		t.Fatalf("repos after Finish: %+v", st.Repos)
	}
	r := st.Repos[0]
	if r.Name != "acme/gears" || r.Folder != folder || r.SessionsAtOnce != 2 || !r.OnlyAssignedToMe || r.Account != "" {
		t.Errorf("repo %+v", r)
	}
	if r.Auto || r.Merge != "ask" || r.Labels != (labelsView{"ready-for-agent", "in-progress"}) {
		t.Errorf("a new repo: Auto %v, Merge %q, labels %+v", r.Auto, r.Merge, r.Labels)
	}
	if got := specNumbers(r.Queue); !slices.Equal(got, []int{4}) {
		t.Errorf("queue %v (error %q), want spec 4", got, r.Error)
	}
	fi, err := os.Stat(s.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("config.json mode %v, want 0600", fi.Mode().Perm())
	}
	var file struct {
		Repos []struct {
			Name  string `json:"name"`
			Merge string `json:"merge"`
		} `json:"repos"`
	}
	b, _ := os.ReadFile(s.ConfigPath)
	if err := json.Unmarshal(b, &file); err != nil || len(file.Repos) != 1 || file.Repos[0].Name != "acme/gears" || file.Repos[0].Merge != "ask" {
		t.Errorf("config.json: %v %s", err, b)
	}

	// Auto now runs: the account checks start.
	s.WaitFor("an account check", func() bool { return len(s.AccountChecks()) > 0 })

	// Finish again, now a config is loaded, is refused and changes nothing.
	other := checkout(t, "git@github.com:acme/other.git")
	if code, out := s.Post("/api/setup", `{"repo":{"folder":"`+other+`"}}`); code != http.StatusConflict {
		t.Errorf("Finish with a config loaded: %d %s", code, out)
	}
	if after, _ := os.ReadFile(s.ConfigPath); string(after) != string(b) {
		t.Errorf("config.json changed by a refused Finish:\n%s", after)
	}

	s.Restart()
	st = setupStateOf(s)
	if st.Config.Status != "loaded" || len(st.Repos) != 1 || st.Repos[0].Name != "acme/gears" {
		t.Errorf("after a restart: %+v", st)
	}
}

// Finish setup with a folder that isn't a GitHub checkout, or with an account the config hasn't got, is refused
// with the reason; no file is written and the config is still missing.
func TestFinishSetupRefusesWhatItCannotServe(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	notACheckout := t.TempDir()
	for name, body := range map[string]map[string]any{
		"not a checkout":   {"folder": notACheckout},
		"no github remote": {"folder": checkout(t, "https://gitlab.com/acme/x.git")},
		"unknown account":  {"folder": checkout(t, "git@github.com:acme/x.git"), "account": "nope"},
	} {
		b, _ := json.Marshal(map[string]any{"repo": body})
		code, out := s.Post("/api/setup", string(b))
		if code != http.StatusBadRequest || !strings.Contains(string(out), "error") {
			t.Errorf("%s: %d %s, want 400", name, code, out)
		}
		if name == "not a checkout" {
			refusals.Check(t, "setupNotACheckout", code, out, renamed(notACheckout, "/tmp/not-a-repo")...)
		}
	}
	if _, err := os.Stat(s.ConfigPath); !os.IsNotExist(err) {
		t.Errorf("a refused Finish wrote a config file: %v", err)
	}
	if st := setupStateOf(s); st.Config.Status != "missing" {
		t.Errorf("status after refused Finish: %q", st.Config.Status)
	}
}

// The restart check runs once a config is first loaded: a job whose window went while code-factory ran without a
// config fails after Finish, and its claim is released.
func TestRestartCheckRunsAfterFinish(t *testing.T) {
	testharness.Parallel(t)
	folder := checkout(t, "git@github.com:acme/widgets.git")
	s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: folder}}})
	j := startWorking(t, s)
	w, _ := jobWindow(t, s, j.Name)
	s.Kill()
	if err := s.Tmux.KillWindow(context.Background(), w.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.ConfigPath); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if st := setupStateOf(s); st.Config.Status != "missing" {
		t.Fatalf("status with the file removed: %q", st.Config.Status)
	}
	if released(s, "3") {
		t.Fatalf("the claim was released before a config loaded: %q", ghWrites(s))
	}

	mustPost(t, s, "/api/setup", map[string]any{"repo": map[string]any{"folder": folder}})
	got, _ := stateJob(t, s, j.ID)
	if got.Status != "failed" || got.Error == "" {
		t.Errorf("job after Finish: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off after Finish: %q", ghWrites(s))
	}
}

// Finish setup with the wizard's accounts writes them and the first repo in one save, and the repo can run on one of
// the new accounts; each account shows in the Accounts section with its login check, and ~/ is expanded.
func TestFinishSetupWritesTheAccountsWithTheRepo(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	folder := checkout(t, "git@github.com:acme/gears.git")
	work := t.TempDir()
	mustPost(t, s, "/api/setup", map[string]any{
		"accounts": []map[string]any{{"name": "work", "configDir": work}, {"name": "home", "configDir": "~/.claude-home"}},
		"repo":     map[string]any{"folder": folder, "account": "work"},
	})

	var file struct {
		Accounts []struct {
			Name      string `json:"name"`
			ConfigDir string `json:"configDir"`
		} `json:"accounts"`
		Repos []struct {
			Name    string `json:"name"`
			Account string `json:"account"`
		} `json:"repos"`
	}
	b, _ := os.ReadFile(s.ConfigPath)
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatalf("config.json: %v %s", err, b)
	}
	home := s.Home
	if len(file.Accounts) != 2 || file.Accounts[0].Name != "work" || file.Accounts[0].ConfigDir != work ||
		file.Accounts[1].Name != "home" || file.Accounts[1].ConfigDir != home+"/.claude-home" {
		t.Errorf("accounts in config.json: %s", b)
	}
	if len(file.Repos) != 1 || file.Repos[0].Name != "acme/gears" || file.Repos[0].Account != "work" {
		t.Errorf("repos in config.json: %s", b)
	}

	var st struct {
		Repos    []repoView `json:"repos"`
		Accounts []struct {
			Name    string `json:"name"`
			Checked bool   `json:"checked"`
		} `json:"accounts"`
	}
	s.WaitFor("the new accounts checked", func() bool {
		s.GetJSON("/api/state", &st)
		checked := map[string]bool{}
		for _, a := range st.Accounts {
			checked[a.Name] = a.Checked
		}
		return len(st.Accounts) == 3 && checked[""] && checked["work"] && checked["home"]
	})
	if len(st.Repos) != 1 || st.Repos[0].Account != "work" {
		t.Errorf("repos: %+v", st.Repos)
	}
}

// Finish setup with no accounts (the step skipped) gives a config with no named accounts.
func TestFinishSetupWithTheAccountsStepSkipped(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	mustPost(t, s, "/api/setup", map[string]any{"accounts": []any{}, "repo": map[string]any{"folder": checkout(t, "git@github.com:acme/gears.git")}})
	var file struct {
		Accounts []any `json:"accounts"`
	}
	b, _ := os.ReadFile(s.ConfigPath)
	if err := json.Unmarshal(b, &file); err != nil || len(file.Accounts) != 0 {
		t.Errorf("config.json: %v %s", err, b)
	}
}

// An account name the checks refuse (the pattern, default, a duplicate) is refused with 400 and the reason, and no
// file is written.
func TestFinishSetupRefusesABadAccount(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	folder := checkout(t, "git@github.com:acme/gears.git")
	for name, tc := range map[string]struct {
		accounts []map[string]any
		reason   string
	}{
		"bad name":  {[]map[string]any{{"name": "my work", "configDir": "/tmp/w"}}, "letters, digits"},
		"no folder": {[]map[string]any{{"name": "work", "configDir": ""}}, "configDir"},
		"default":   {[]map[string]any{{"name": "default", "configDir": "/tmp/w"}}, "default account"},
		"duplicate": {[]map[string]any{{"name": "work", "configDir": "/tmp/a"}, {"name": "work", "configDir": "/tmp/b"}}, "two accounts named"},
	} {
		b, _ := json.Marshal(map[string]any{"accounts": tc.accounts, "repo": map[string]any{"folder": folder}})
		code, out := s.Post("/api/setup", string(b))
		if code != http.StatusBadRequest || !strings.Contains(string(out), tc.reason) {
			t.Errorf("%s: %d %s, want 400 with %q", name, code, out, tc.reason)
		}
		if name == "duplicate" {
			refusals.Check(t, "setupAccountTwice", code, out)
		}
	}
	if _, err := os.Stat(s.ConfigPath); !os.IsNotExist(err) {
		t.Errorf("a refused Finish wrote a config file: %v", err)
	}
	if st := setupStateOf(s); st.Config.Status != "missing" {
		t.Errorf("status after refused Finish: %q", st.Config.Status)
	}
}

// A config file made by hand while code-factory ran with none is never replaced by Finish setup: it is refused with
// 409, the file is byte-for-byte as it was, and the status is still missing (Reload loads it).
func TestFinishSetupRefusesWhenAFileAppeared(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	hand := []byte(`{"repos":[{"name":"acme/hand","folder":"/tmp"}]}` + "\n")
	if err := os.WriteFile(s.ConfigPath, hand, 0o600); err != nil {
		t.Fatal(err)
	}
	folder := checkout(t, "git@github.com:acme/gears.git")
	if code, out := s.Post("/api/setup", `{"repo":{"folder":"`+folder+`"}}`); code != http.StatusConflict || !strings.Contains(string(out), "reload") {
		t.Errorf("Finish with a file there now: %d %s, want 409 saying reload", code, out)
	}
	if after, _ := os.ReadFile(s.ConfigPath); string(after) != string(hand) {
		t.Errorf("the hand-made file changed:\n%s", after)
	}
	if st := setupStateOf(s); st.Config.Status != "missing" {
		t.Errorf("status after the refused Finish: %q", st.Config.Status)
	}
}

// stateFileJob is the job as the state file has it: GET /api/state holds no jobs while no config is loaded.
func stateFileJob(t *testing.T, s *testharness.Server, id string) (status string, claimed bool) {
	t.Helper()
	var st struct {
		Jobs []struct {
			ID      string `json:"id"`
			Status  string `json:"status"`
			Claimed bool   `json:"claimed"`
		} `json:"jobs"`
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	for _, j := range st.Jobs {
		if j.ID == id {
			return j.Status, j.Claimed
		}
	}
	return "", false
}

// A job that outlived a restart into a missing config is served as before: its hooks move it on through the flow
// with the repo settings it started with, not stalled, and Stop releases its claim.
func TestARunningJobWorksOnWhileNoConfigIsLoaded(t *testing.T) {
	testharness.Parallel(t)
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t)) // a fixed port: the session's hooks post to it after the restart
	s, _ := widgets(t, testharness.Options{Listen: addr})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	s.Kill()
	if err := os.Remove(s.ConfigPath); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if st := setupStateOf(s); st.Config.Status != "missing" {
		t.Fatalf("status with the file removed: %q", st.Config.Status)
	}

	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { got, _ := stateFileJob(t, s, j.ID); return got == "awaiting-merge" })

	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if got, claimed := stateFileJob(t, s, j.ID); got != "stopped" || claimed || !released(s, "3") {
		t.Errorf("after Stop: %q claimed %v; writes %q", got, claimed, ghWrites(s))
	}
}

// The setup wizard asks for the default account before any config exists: claude auth status runs once, with
// CLAUDE_CONFIG_DIR unset, and the answer says whether claude's own login is signed in, and on which plan.
func TestSetupChecksTheDefaultAccountWhenAsked(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true,
		Auth: `{"loggedIn": true, "subscriptionType": "max", "email": "me@example.com"}`})
	if checks := s.AccountChecks(); len(checks) != 0 {
		t.Fatalf("account checks before the wizard asked: %+v", checks)
	}
	var a struct {
		Name     string `json:"name"`
		Checked  bool   `json:"checked"`
		LoggedIn bool   `json:"loggedIn"`
		Plan     string `json:"plan"`
	}
	s.GetJSON("/api/setup/default-account", &a)
	if a.Name != "" || !a.Checked || !a.LoggedIn || a.Plan != "max" {
		t.Errorf("default account: %+v", a)
	}
	checks := s.AccountChecks()
	if len(checks) != 1 || checks[0].Env["CLAUDE_CONFIG_DIR"] != "" {
		t.Errorf("account checks: %+v", checks)
	}
	if code, b := s.Do(s.Request("GET", "/api/setup/default-account", nil)); code != http.StatusOK || strings.Contains(string(b), "me@example.com") {
		t.Errorf("the answer names the account's email: %d %s", code, b)
	}
}

// The setup wizard asks which Claude config folders are on the machine before any config exists: folders directly in
// the home folder whose name starts with .claude and that hold a .claude.json, each with a name made from the folder
// name. ~/.claude (the default account) and a .claude folder with no .claude.json are left out; a name the account
// checks would refuse (the pattern, default) is left empty for the user to fill in.
func TestSetupFindsClaudeConfigFolders(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	writeFile(t, home, ".claude/.claude.json", `{}`)
	writeFile(t, home, ".claude-work/.claude.json", `{}`)
	writeFile(t, home, ".claude.personal/.claude.json", `{}`)
	writeFile(t, home, ".claude-default/.claude.json", `{}`)
	writeFile(t, home, ".claude-my work/.claude.json", `{}`)
	writeFile(t, home, ".claude-empty/settings.json", `{}`)
	writeFile(t, home, ".claudette.json", `{}`)
	writeFile(t, home, "other/.claude.json", `{}`)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Home: home})
	var found []struct {
		ConfigDir     string `json:"configDir"`
		SuggestedName string `json:"suggestedName"`
	}
	s.GetJSON("/api/setup/claude-folders", &found)
	got := map[string]string{}
	for _, f := range found {
		got[f.ConfigDir] = f.SuggestedName
	}
	want := map[string]string{"~/.claude-work": "work", "~/.claude.personal": "personal", "~/.claude-default": "", "~/.claude-my work": ""}
	if len(found) != len(want) {
		t.Fatalf("found %+v, want %v", found, want)
	}
	for dir, name := range want {
		if n, ok := got[dir]; !ok || n != name {
			t.Errorf("found %+v, want %s named %q", found, dir, name)
		}
	}
}

// With no Claude config folders but ~/.claude, the wizard is told of none: an empty list, not null.
func TestSetupFindsNoClaudeConfigFolders(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	writeFile(t, home, ".claude/.claude.json", `{}`)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Home: home})
	if code, b := s.Do(s.Request("GET", "/api/setup/claude-folders", nil)); code != http.StatusOK || strings.TrimSpace(string(b)) != "[]" {
		t.Errorf("claude folders: %d %s", code, b)
	}
}

// With a config loaded, Settings' Add account asks the same: a folder an account uses isn't among those found, whichever
// way the config writes it (the state has it absolute), and comes back once no account uses it.
func TestClaudeConfigFoldersLeaveOutThoseAccountsUse(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	for _, dir := range []string{".claude-work", ".claude-home", ".claude-play", ".claude-new"} {
		writeFile(t, home, dir+"/.claude.json", `{}`)
	}
	s := testharness.Start(t, testharness.Options{
		Home:  home,
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Accounts: []testharness.Account{
			{Name: "work", ConfigDir: filepath.Join(home, ".claude-work")},
			{Name: "house", ConfigDir: "~/.Claude-Home/"},
		},
	})
	if a, ok := accountNamed(accountsNow(t, s), "house"); !ok || !filepath.IsAbs(a.ConfigDir) {
		t.Fatalf("the state's house account: %+v, want an absolute folder", a)
	}
	offered := func() []string {
		var found []struct {
			ConfigDir string `json:"configDir"`
		}
		s.GetJSON("/api/setup/claude-folders", &found)
		dirs := []string{}
		for _, f := range found {
			dirs = append(dirs, f.ConfigDir)
		}
		return dirs
	}
	if got := offered(); !slices.Equal(got, []string{"~/.claude-new", "~/.claude-play"}) {
		t.Errorf("offered %v, want the two no account uses", got)
	}
	if code, out := postJSON(t, s, "/api/accounts", map[string]string{"name": "play", "configDir": "~/.claude-play"}); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, out)
	}
	if code, out := postJSON(t, s, "/api/account/remove", map[string]string{"name": "work"}); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, out)
	}
	if got := offered(); !slices.Equal(got, []string{"~/.claude-new", "~/.claude-work"}) {
		t.Errorf("after adding play and removing work, offered %v", got)
	}
}

// Finish setup saves the Mac's numbers as they were left in the wizard, no cap included; without them they are the
// defaults, and one out of range writes nothing.
func TestFinishSetupSavesTheMacsNumbers(t *testing.T) {
	testharness.Parallel(t)
	for name, c := range map[string]struct {
		numbers                map[string]any
		sessions, implementers int
	}{
		"as suggested": {map[string]any{"sessionsAtOnce": 2, "implementersAtOnce": 3}, 2, 3},
		"no cap":       {map[string]any{"sessionsAtOnce": 0, "implementersAtOnce": 4}, 0, 4},
		"without":      {nil, 0, 5},
	} {
		t.Run(name, func(t *testing.T) {
			s := testharness.Start(t, testharness.Options{NoConfig: true})
			body := map[string]any{"repo": map[string]any{"folder": checkout(t, "git@github.com:acme/gears.git")}}
			for k, v := range c.numbers {
				body[k] = v
			}
			if name == "as suggested" {
				bad := map[string]any{"repo": body["repo"], "implementersAtOnce": 11}
				b, _ := json.Marshal(bad)
				if code, out := s.Post("/api/setup", string(b)); code != http.StatusBadRequest || !strings.Contains(string(out), "1 to 10") {
					t.Errorf("11 implementers: %d %s", code, out)
				}
				if _, err := os.Stat(s.ConfigPath); !os.IsNotExist(err) {
					t.Errorf("a refused Finish wrote a config file: %v", err)
				}
			}
			mustPost(t, s, "/api/setup", body)
			var v struct{ MachineSessionsAtOnce, MachineImplementersAtOnce int }
			s.GetJSON("/api/workers", &v)
			if v.MachineSessionsAtOnce != c.sessions || v.MachineImplementersAtOnce != c.implementers {
				t.Errorf("now %+v, want %d and %d", v, c.sessions, c.implementers)
			}
			if cfg, err := config.Load(s.ConfigPath); err != nil || cfg.MachineSessionsAtOnce() != c.sessions || cfg.MachineImplementersAtOnce() != c.implementers {
				t.Errorf("the file: %+v %v", cfg, err)
			}
		})
	}
}
