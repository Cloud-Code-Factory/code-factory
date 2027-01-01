package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type loginState struct {
	ConfigDir string `json:"configDir"`
	Phase     string `json:"phase"`
	URL       string `json:"url"`
	Error     string `json:"error"`
}

// postLogin sends body to path (a /api/login call) and returns the status and the login it answers with.
func postLogin(t *testing.T, s *testharness.Server, path, body string) (int, loginState, string) {
	t.Helper()
	code, b := s.Post(path, body)
	var out struct {
		Login loginState `json:"login"`
		Error string     `json:"error"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("POST %s: %d %s", path, code, b)
	}
	return code, out.Login, out.Error
}

func loginNow(t *testing.T, s *testharness.Server, configDir string) loginState {
	t.Helper()
	var out struct {
		Login loginState `json:"login"`
	}
	s.GetJSON("/api/login?configDir="+configDir, &out)
	return out.Login
}

func waitLogin(t *testing.T, s *testharness.Server, configDir, phase string) loginState {
	t.Helper()
	var st loginState
	s.WaitFor("the login to be "+phase, func() bool {
		st = loginNow(t, s, configDir)
		return st.Phase == phase
	})
	return st
}

const signedOut = `{"loggedIn": false}`

// Sign in for a named account whose folder doesn't exist yet: the folder is created (0700), claude auth login runs
// with it as CLAUDE_CONFIG_DIR and the jobs' clean environment, the page gets the link, a second Sign in rejoins it,
// and a code typed in the page finishes it. The account then shows signed in, with its plan, at once.
func TestSignInWithACode(t *testing.T) {
	testharness.Parallel(t)
	work := filepath.Join(t.TempDir(), ".claude-work")
	s := testharness.Start(t, testharness.Options{Accounts: []testharness.Account{{Name: "work", ConfigDir: work}}, Auth: signedOut})
	s.WaitFor("the work account to show signed out", func() bool {
		a, ok := accountNamed(accountsNow(t, s), "work")
		return ok && !a.LoggedIn && a.LoginEnded != ""
	})

	if code, st, msg := postLogin(t, s, "/api/login", `{"configDir":"`+work+`"}`); code != http.StatusOK || st.ConfigDir != work {
		t.Fatalf("sign in: %d %+v %q", code, st, msg)
	}
	if fi, err := os.Stat(work); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the config folder: %v %v, want it made 0700", fi, err)
	}
	st := waitLogin(t, s, work, "waiting")
	if st.URL != testharness.LoginURL {
		t.Fatalf("the link is %q, want %q", st.URL, testharness.LoginURL)
	}
	if code, again, _ := postLogin(t, s, "/api/login", `{"configDir":"`+work+`"}`); code != http.StatusOK || again.Phase != "waiting" {
		t.Fatalf("a second Sign in: %d %+v", code, again)
	}
	runs := s.LoginRuns()
	if len(runs) != 1 {
		t.Fatalf("claude auth login ran %d times, want once", len(runs))
	}
	if runs[0].Env["CLAUDE_CONFIG_DIR"] != work {
		t.Errorf("CLAUDE_CONFIG_DIR %q, want %q", runs[0].Env["CLAUDE_CONFIG_DIR"], work)
	}
	for k := range testharness.Forbidden {
		if _, ok := runs[0].Env[k]; ok && k != "CLAUDE_CONFIG_DIR" {
			t.Errorf("claude auth login got %s", k)
		}
	}

	for _, bad := range []string{"abc", "#abc", "abc#", "a#b#c", "a b#c"} {
		if code, _, msg := postLogin(t, s, "/api/login/code", `{"configDir":"`+work+`","code":"`+bad+`"}`); code != http.StatusBadRequest || !strings.Contains(msg, "including the # in the middle") {
			t.Errorf("the code %q: %d %q, want 400 and to copy all of it", bad, code, msg)
		}
	}
	if code, _, msg := postLogin(t, s, "/api/login/code", `{"configDir":"`+work+`","code":"abc#123"}`); code != http.StatusOK {
		t.Fatalf("code: %d %q", code, msg)
	}
	waitLogin(t, s, work, "done")
	if got := s.LoginCodes(); len(got) != 1 || got[0] != "abc#123" {
		t.Errorf("claude read the codes %q, want [abc#123]", got)
	}
	a, _ := accountNamed(accountsNow(t, s), "work")
	if !a.LoggedIn || a.Plan != "pro" || a.LoginEnded != "" {
		t.Errorf("the work account once signed in: %+v, want signed in on pro at once", a)
	}
	if code, _, _ := postLogin(t, s, "/api/login/code", `{"configDir":"`+work+`","code":"again#code"}`); code != http.StatusConflict {
		t.Errorf("a code with no login waiting: %d, want 409", code)
	}
}

// A default account signed out pauses Auto; Sign in with no config folder runs claude auth login with
// CLAUDE_CONFIG_DIR unset, and once it's finished in the browser the pause lifts and a job starts.
func TestSigningInResumesAuto(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, specs(3), testharness.Options{Auth: signedOut})
	setAuto(t, s, true)
	s.WaitFor("the login to pause Auto", func() bool { return len(pausesOf(accountsNow(t, s), "login")) == 1 })

	if code, _, msg := postLogin(t, s, "/api/login", `{"configDir":""}`); code != http.StatusOK {
		t.Fatalf("sign in: %d %q", code, msg)
	}
	waitLogin(t, s, "", "waiting")
	if _, set := s.LoginRuns()[0].Env["CLAUDE_CONFIG_DIR"]; set {
		t.Errorf("the default account's sign-in had CLAUDE_CONFIG_DIR set")
	}
	s.FinishLoginInBrowser()
	waitLogin(t, s, "", "done")
	s.WaitFor("a job once signed in", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
}

// A login that fails says why, with claude's own output; a bad code fails it too. Nothing is left running.
func TestASignInThatFailsSaysWhy(t *testing.T) {
	testharness.Parallel(t)
	dir := t.TempDir()
	s := testharness.Start(t, testharness.Options{Accounts: []testharness.Account{{Name: "work", ConfigDir: dir}}})
	s.SetLoginMode("fail")
	postLogin(t, s, "/api/login", `{"configDir":"`+dir+`"}`)
	if st := waitLogin(t, s, dir, "failed"); !strings.Contains(st.Error, "told to fail") {
		t.Errorf("the error %q, want claude's output", st.Error)
	}

	s.SetLoginMode("")
	postLogin(t, s, "/api/login", `{"configDir":"`+dir+`"}`)
	waitLogin(t, s, dir, "waiting")
	postLogin(t, s, "/api/login/code", `{"configDir":"`+dir+`","code":"bad#code"}`)
	if st := waitLogin(t, s, dir, "failed"); !strings.Contains(st.Error, "Invalid code") {
		t.Errorf("the error %q, want claude's output", st.Error)
	}
	s.WaitFor("no claude auth login left running", func() bool { return s.LiveLogins() == 0 })
}

// Cancel kills the login.
func TestCancelEndsTheSignIn(t *testing.T) {
	testharness.Parallel(t)
	dir := t.TempDir()
	s := testharness.Start(t, testharness.Options{Accounts: []testharness.Account{{Name: "work", ConfigDir: dir}}})
	postLogin(t, s, "/api/login", `{"configDir":"`+dir+`"}`)
	waitLogin(t, s, dir, "waiting")
	code, st, _ := postLogin(t, s, "/api/login/cancel", `{"configDir":"`+dir+`"}`)
	if code != http.StatusOK || st.Phase != "failed" || !strings.Contains(st.Error, "canceled") {
		t.Fatalf("cancel: %d %+v", code, st)
	}
	s.WaitFor("no claude auth login left running", func() bool { return s.LiveLogins() == 0 })
}

// Shutting code-factory down kills a login still running.
func TestShutdownEndsTheSignIn(t *testing.T) {
	testharness.Parallel(t)
	dir := t.TempDir()
	s := testharness.Start(t, testharness.Options{Accounts: []testharness.Account{{Name: "work", ConfigDir: dir}}})
	postLogin(t, s, "/api/login", `{"configDir":"`+dir+`"}`)
	waitLogin(t, s, dir, "waiting")
	s.Stop()
	s.WaitFor("no claude auth login left running", func() bool { return s.LiveLogins() == 0 })
}

// The setup wizard signs in before there is any config: the default login (~/.claude is the default account, so
// CLAUDE_CONFIG_DIR stays unset) and a named account's folder, given with ~.
func TestSignInWorksBeforeSetup(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	s := testharness.Start(t, testharness.Options{NoConfig: true, Home: home})
	if code, _, msg := postLogin(t, s, "/api/login", `{"configDir":"~/.claude"}`); code != http.StatusOK {
		t.Fatalf("default sign in: %d %q", code, msg)
	}
	waitLogin(t, s, "", "waiting")
	if code, _, msg := postLogin(t, s, "/api/login", `{"configDir":"~/.claude-work"}`); code != http.StatusOK {
		t.Fatalf("named sign in: %d %q", code, msg)
	}
	work := filepath.Join(home, ".claude-work")
	waitLogin(t, s, work, "waiting")
	runs := s.LoginRuns()
	if len(runs) != 2 {
		t.Fatalf("%d logins, want 2", len(runs))
	}
	if _, set := runs[0].Env["CLAUDE_CONFIG_DIR"]; set {
		t.Errorf("~/.claude's sign-in had CLAUDE_CONFIG_DIR set")
	}
	if runs[1].Env["CLAUDE_CONFIG_DIR"] != work {
		t.Errorf("the named sign-in's CLAUDE_CONFIG_DIR %q, want %q", runs[1].Env["CLAUDE_CONFIG_DIR"], work)
	}
	if code, _, _ := postLogin(t, s, "/api/login", `{"configDir":"relative"}`); code != http.StatusBadRequest {
		t.Errorf("a relative folder: %d, want 400", code)
	}
}

// An account signed in some other way than claude.ai is offered Sign in (signIn says why), but its login hasn't
// ended: loginEnded, which pauses Auto, stays empty. A signed-out one has both.
func TestSignInIsOfferedApartFromAnEndedLogin(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Auth: apiKeyLogin})
	var a account
	s.WaitFor("the account to be offered Sign in", func() bool {
		a, _ = accountNamed(accountsNow(t, s), "")
		return a.SignIn != ""
	})
	if !strings.Contains(a.SignIn, "not a claude.ai login") || a.LoginEnded != "" {
		t.Errorf("an api_key account: signIn %q, loginEnded %q; want Sign in offered and no ended login", a.SignIn, a.LoginEnded)
	}

	out := testharness.Start(t, testharness.Options{Auth: signedOut})
	out.WaitFor("the account to show signed out", func() bool {
		a, _ = accountNamed(accountsNow(t, out), "")
		return a.LoginEnded != ""
	})
	if a.SignIn != a.LoginEnded {
		t.Errorf("a signed-out account: signIn %q, want the ended login %q", a.SignIn, a.LoginEnded)
	}
}
