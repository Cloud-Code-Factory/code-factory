package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A named account signed in from the console in a new folder hasn't finished claude's first-run setup: claude
// auth login leaves its .claude.json without hasCompletedOnboarding. The account says so as soon as the sign-in is
// done, with the command that finishes the setup, and Auto starts nothing on it; once the setup is finished in a
// terminal, the next check lifts the pause and a job starts. Code Factory writes nothing to .claude.json.
func TestAnAccountWithItsSetupUnfinishedPausesAuto(t *testing.T) {
	testharness.Parallel(t)
	work := filepath.Join(t.TempDir(), ".claude-work") // not there yet: the sign-in makes it
	s := testharness.Start(t, testharness.Options{
		Auth:     signedOut,
		Accounts: []testharness.Account{{Name: "work", ConfigDir: work}},
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"}},
		Issues:   map[string][]testharness.Issue{"acme/widgets": specs(3)},
	})
	setAuto(t, s, true)
	s.WaitFor("the login to pause Auto", func() bool { return len(pausesOf(accountsNow(t, s), "login")) == 1 })

	if code, _, msg := postLogin(t, s, "/api/login", `{"configDir":"`+work+`"}`); code != 200 {
		t.Fatalf("sign in: %d %q", code, msg)
	}
	waitLogin(t, s, work, "waiting")
	s.FinishLoginInBrowser()
	waitLogin(t, s, work, "done")
	// done comes after the account's check: the finding shows at once.
	a, _ := accountNamed(accountsNow(t, s), "work")
	want := "claude setup not finished for the work account, so its jobs would stop on claude's welcome screen: run " +
		"CLAUDE_CONFIG_DIR=" + work + " claude once in a terminal, finish the setup, then /exit, and Auto resumes by itself"
	if !a.LoggedIn || a.Setup != want || a.SignIn != "" || a.LoginEnded != "" {
		t.Fatalf("the account after its sign-in: %+v, want setup %q", a, want)
	}
	s.WaitFor("the setup to pause Auto", func() bool {
		ps := pausesOf(accountsNow(t, s), "setup")
		return len(ps) == 1 && ps[0].Reason == want && len(pausesOf(accountsNow(t, s), "login")) == 0
	})
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 0 {
		t.Fatalf("a job started with the setup unfinished: %+v", st.Jobs)
	}
	file := filepath.Join(work, ".claude.json")
	if b, err := os.ReadFile(file); err != nil || strings.Contains(string(b), "hasCompletedOnboarding") {
		t.Fatalf(".claude.json: %s %v, want it as claude auth login left it", b, err)
	}

	// Finished in a terminal (as running claude there does).
	if err := os.WriteFile(file, []byte(testharness.Onboarded), 0o600); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("a job once the setup is finished", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	st := accountsNow(t, s)
	if a, _ := accountNamed(st, "work"); a.Setup != "" || len(pausesOf(st, "setup")) != 0 {
		t.Errorf("after the setup: %+v, pauses %+v", a, st.Repos[0].Pauses)
	}
}

// The default account's setup is read from ~/.claude.json, not from a file under ~/.claude.
func TestTheDefaultAccountsSetupIsInHomesClaudeJSON(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{".claude.json": testharness.NotOnboarded, ".claude/.claude.json": testharness.Onboarded} {
		if err := os.WriteFile(filepath.Join(home, path), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := autoRepo(t, 1, specs(3), testharness.Options{Home: home})
	s.WaitFor("the default account's setup to show unfinished", func() bool {
		a, _ := accountNamed(accountsNow(t, s), "")
		return strings.HasPrefix(a.Setup, "claude setup not finished for the default account") &&
			strings.Contains(a.Setup, "run claude once in a terminal")
	})
}
