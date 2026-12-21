package accounts_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// claude's first-run setup is finished when the account's .claude.json says hasCompletedOnboarding true: a named
// account's <its folder>/.claude.json, the default account's ~/.claude.json, never a file under ~/.claude.
func TestOnboarded(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, ".claude-work")
	if accounts.Onboarded(work, home) || accounts.Onboarded("", home) {
		t.Error("onboarded with no .claude.json")
	}
	write(t, filepath.Join(home, ".claude", ".claude.json"), `{"hasCompletedOnboarding": true}`)
	write(t, filepath.Join(work, ".claude.json"), `{"numStartups": 0}`)
	if accounts.Onboarded(work, home) || accounts.Onboarded("", home) {
		t.Error("onboarded without hasCompletedOnboarding in the account's own file")
	}
	write(t, filepath.Join(home, ".claude.json"), `{"hasCompletedOnboarding": true}`)
	write(t, filepath.Join(work, ".claude.json"), `{"hasCompletedOnboarding": true, "theme": "dark"}`)
	if !accounts.Onboarded(work, home) || !accounts.Onboarded("", home) {
		t.Error("not onboarded with hasCompletedOnboarding true")
	}
	write(t, filepath.Join(work, ".claude.json"), `{"hasCompletedOnboarding": false}`)
	if accounts.Onboarded(work, home) {
		t.Error("onboarded with hasCompletedOnboarding false")
	}
	write(t, filepath.Join(work, ".claude.json"), `not json`)
	if accounts.Onboarded(work, home) {
		t.Error("onboarded with a file that isn't JSON")
	}
}

// The reason names the account and the command, run in a terminal here, that finishes the setup.
func TestSetupNeededNamesTheCommand(t *testing.T) {
	if why, need := (accounts.Status{Name: "work", ConfigDir: "/Users/me/.claude-work", LoggedIn: true}).SetupNeeded(); need {
		t.Errorf("finished setup: %q", why)
	}
	for _, c := range []struct {
		st   accounts.Status
		want string
	}{
		{accounts.Status{Name: "work", ConfigDir: "/Users/me/.claude-work", SetupUnfinished: true}, "claude setup not finished for the work account, " +
			"so its jobs would stop on claude's welcome screen: run CLAUDE_CONFIG_DIR=/Users/me/.claude-work claude once in a terminal, " +
			"finish the setup, then /exit, and Auto resumes by itself"},
		{accounts.Status{SetupUnfinished: true}, "claude setup not finished for the default account, so its jobs would stop on claude's welcome " +
			"screen: run claude once in a terminal, finish the setup, then /exit, and Auto resumes by itself"},
		{accounts.Status{Name: "x", ConfigDir: "/Users/me/my claude", SetupUnfinished: true}, ""},
	} {
		st, want := c.st, c.want
		why, need := st.SetupNeeded()
		if !need || (want != "" && why != want) {
			t.Errorf("%+v: %q %v, want %q", st, why, need, want)
		}
	}
	if got := accounts.SetupCommand("/Users/me/my claude"); got != "CLAUDE_CONFIG_DIR='/Users/me/my claude' claude" {
		t.Errorf("SetupCommand quotes the folder as %s", got)
	}
}

// The watcher finds a signed-in account whose setup isn't finished, never one signed out; finishing the setup clears it
// on the next Check, before claude auth status runs again; and nothing writes to .claude.json.
func TestWatcherFindsAnUnfinishedSetup(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	work, other := filepath.Join(home, ".claude-work"), filepath.Join(home, ".claude-other")
	claude := filepath.Join(dir, "claude")
	write(t, claude, "#!/bin/sh\nif [ \"$CLAUDE_CONFIG_DIR\" = '"+other+"' ]; then echo '{\"loggedIn\": false}'; "+
		"else echo '{\"loggedIn\": true, \"authMethod\": \"claude.ai\"}'; fi\n")
	if err := os.Chmod(claude, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".claude.json"), `{"hasCompletedOnboarding": true}`)
	write(t, filepath.Join(work, ".claude.json"), `{"numStartups": 0}`)
	cfgPath := filepath.Join(dir, "config.json")
	write(t, cfgPath, `{"claude": "`+claude+`", "repos": [], "accounts": [{"name": "work", "configDir": "`+work+
		`"}, {"name": "other", "configDir": "`+other+`"}]}`)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	w := &accounts.Watcher{Cfg: cfg, Dir: dir, Env: []string{"HOME=" + home, "PATH=/usr/bin:/bin"}, Every: 1 << 62}
	got := map[string]accounts.Status{}
	for _, st := range w.Check(context.Background()) {
		got[st.Name] = st
	}
	if got[""].SetupUnfinished || !got["work"].SetupUnfinished || got["other"].SetupUnfinished || got["other"].LoggedIn {
		t.Fatalf("statuses %+v", got)
	}
	if why, _ := got["work"].SetupNeeded(); !strings.Contains(why, "CLAUDE_CONFIG_DIR="+work+" claude") {
		t.Errorf("work: %q", why)
	}
	before, _ := os.ReadFile(filepath.Join(work, ".claude.json"))
	if string(before) != `{"numStartups": 0}` {
		t.Errorf(".claude.json was changed: %s", before)
	}
	write(t, filepath.Join(work, ".claude.json"), `{"hasCompletedOnboarding": true}`)
	for _, st := range w.Check(context.Background()) {
		if st.SetupUnfinished {
			t.Errorf("%s still unfinished after the setup", st.Label())
		}
	}
	if _, err := os.Stat(filepath.Join(other, ".claude.json")); !os.IsNotExist(err) {
		t.Errorf("a .claude.json appeared for the signed-out account: %v", err)
	}
}
