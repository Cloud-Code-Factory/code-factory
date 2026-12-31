package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Sign in on a worker: `claude auth login` over the worker's connection, for an account's folder there.

type workerLoginState struct {
	Worker    string `json:"worker"`
	ConfigDir string `json:"configDir"`
	Phase     string `json:"phase"`
	URL       string `json:"url"`
	Error     string `json:"error"`
}

func workerLoginNow(t *testing.T, s *testharness.Server, worker, configDir string) workerLoginState {
	t.Helper()
	var out struct {
		Login workerLoginState `json:"login"`
	}
	s.GetJSON("/api/login?worker="+url.QueryEscape(worker)+"&configDir="+url.QueryEscape(configDir), &out)
	return out.Login
}

func waitWorkerLogin(t *testing.T, s *testharness.Server, worker, configDir, phase string) workerLoginState {
	t.Helper()
	var st workerLoginState
	s.WaitFor("the login on "+worker+" to be "+phase, func() bool {
		st = workerLoginNow(t, s, worker, configDir)
		return st.Phase == phase || phase != "failed" && st.Phase == "failed"
	})
	if st.Phase != phase {
		t.Fatalf("the login on %s for %q is %+v, want %s", worker, configDir, st, phase)
	}
	return st
}

func postWorkerLogin(t *testing.T, s *testharness.Server, path string, body map[string]string) (int, workerLoginState, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	code, out := s.Post(path, string(b))
	var v struct {
		Login workerLoginState `json:"login"`
		Error string           `json:"error"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("POST %s: %d %s", path, code, out)
	}
	return code, v.Login, v.Error
}

type workerSignInView struct {
	Workers []struct {
		Readiness *struct {
			Status   string   `json:"status"`
			Missing  []string `json:"missing"`
			Accounts []struct {
				Name     string `json:"name"`
				Dir      string `json:"dir"`
				SignedIn bool   `json:"signedIn"`
				SignIn   string `json:"signIn"`
				Setup    string `json:"setup"`
			} `json:"accounts"`
		} `json:"readiness"`
	} `json:"workers"`
}

func workerReadiness(t *testing.T, s *testharness.Server) workerSignInView {
	t.Helper()
	var v workerSignInView
	s.GetJSON("/api/workers", &v)
	return v
}

// signedOutWorker is a server with the worker cf-test, where neither the default account nor work (its folder under
// home, so ~/.claude-work there) is signed in.
func signedOutWorker(t *testing.T) *testharness.Server {
	t.Helper()
	home := t.TempDir()
	return testharness.Start(t, testharness.Options{FakeWorker: true, Me: "worker", Home: home, WorkerAuth: signedOut,
		Accounts: []testharness.Account{{Name: "work", ConfigDir: filepath.Join(home, ".claude-work")}, {Name: "off", ConfigDir: filepath.Join(home, ".claude-off")}},
		Workers:  []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 1}},
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
			{Name: "acme/gadgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
			{Name: "acme/private", Folder: testharness.GitRepo(t), Account: "off"}}})
}

// Each account signs in on the worker, with its folder there as CLAUDE_CONFIG_DIR (unset for the default account);
// the folder is made there; a code typed in the page reaches claude there; and once signed in, the worker is checked
// again at once: it shows the account signed in, with its first-run setup still to do there, and once that is
// done too, Ready.
func TestSignInOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	s.WaitFor("the worker's accounts to show signed out", func() bool {
		v := workerReadiness(t, s)
		r := v.Workers[0].Readiness
		return r != nil && r.Status == "not-ready" && len(r.Accounts) == 2 && !r.Accounts[0].SignedIn && !r.Accounts[1].SignedIn &&
			r.Accounts[1].Dir == "~/.claude-work" && r.Accounts[1].SignIn != ""
	})

	code, st, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude-work"})
	if code != http.StatusOK || st.Worker != "cf-test" || st.ConfigDir != "~/.claude-work" {
		t.Fatalf("sign in on the worker: %d %+v %q", code, st, msg)
	}
	st = waitWorkerLogin(t, s, "cf-test", "~/.claude-work", "waiting")
	if st.URL != testharness.LoginURL {
		t.Fatalf("the link is %q", st.URL)
	}
	runs := s.LoginRuns()
	if len(runs) != 1 || runs[0].Env["FAKE_ON_WORKER"] == "" || runs[0].Env["CLAUDE_CONFIG_DIR"] != filepath.Join(s.WorkerHome, ".claude-work") ||
		!slices.Equal(runs[0].Args, []string{"auth", "login"}) {
		t.Fatalf("claude auth login ran as %+v, want on the worker with CLAUDE_CONFIG_DIR its ~/.claude-work", runs)
	}
	if fi, err := os.Stat(filepath.Join(s.WorkerHome, ".claude-work")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the folder on the worker: %v %v, want it made 0700", fi, err)
	}
	if code, _, msg := postWorkerLogin(t, s, "/api/login/code", map[string]string{"worker": "cf-test", "configDir": "~/.claude-work", "code": "good#code"}); code != http.StatusOK {
		t.Fatalf("the code: %d %q", code, msg)
	}
	waitWorkerLogin(t, s, "cf-test", "~/.claude-work", "done")
	if !slices.Contains(s.LoginCodes(), "good#code") {
		t.Fatalf("the codes claude read: %v", s.LoginCodes())
	}
	// done comes after the worker's check: it shows at once. claude auth login left the folder's setup to do.
	r := workerReadiness(t, s).Workers[0].Readiness
	if r.Status != "not-ready" || r.Accounts[0].SignedIn || !r.Accounts[1].SignedIn || len(r.Missing) != 2 ||
		!strings.HasPrefix(r.Missing[0], "claude sign-in for the default account") ||
		!strings.HasPrefix(r.Missing[1], "claude setup not finished for the work account (~/.claude-work on cf-test)") ||
		!strings.HasPrefix(r.Accounts[1].Setup, "ssh -t cf-test 'CLAUDE_CONFIG_DIR=~/.claude-work ") ||
		!strings.HasSuffix(r.Accounts[1].Setup, "claude'") || r.Accounts[1].SignIn != "" {
		t.Fatalf("after work signed in the worker is %+v", r)
	}
	b, err := os.ReadFile(filepath.Join(s.WorkerHome, ".claude-work", ".claude.json"))
	if err != nil || strings.Contains(string(b), "hasCompletedOnboarding") {
		t.Fatalf("the worker's .claude.json after the sign-in: %s %v, want one without hasCompletedOnboarding", b, err)
	}
	// The setup finished in a terminal there, the next check (the default account's sign-in) finds it.
	if err := os.WriteFile(filepath.Join(s.WorkerHome, ".claude-work", ".claude.json"), []byte(testharness.Onboarded), 0o600); err != nil {
		t.Fatal(err)
	}

	// The default account: ~/.claude as the check names it, CLAUDE_CONFIG_DIR unset.
	if code, st, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude"}); code != http.StatusOK || st.ConfigDir != "" {
		t.Fatalf("sign in the default account: %d %+v %q", code, st, msg)
	}
	waitWorkerLogin(t, s, "cf-test", "~/.claude", "waiting")
	runs = s.LoginRuns()
	if _, set := runs[len(runs)-1].Env["CLAUDE_CONFIG_DIR"]; len(runs) != 2 || set {
		t.Fatalf("the default account's claude auth login ran as %+v, want CLAUDE_CONFIG_DIR unset", runs[len(runs)-1])
	}
	s.FinishLoginInBrowser()
	waitWorkerLogin(t, s, "cf-test", "", "done")
	if r := workerReadiness(t, s).Workers[0].Readiness; r.Status != "ready" {
		t.Fatalf("after both signed in the worker is %+v, want ready", r)
	}
}

// A sign-in here and one on the worker, for the same folder path, are two logins: neither rejoins the other, and
// Cancel on the worker stops only its claude.
func TestASignInHereAndOnAWorkerRunSideBySide(t *testing.T) {
	testharness.Parallel(t)
	shared := filepath.Join(t.TempDir(), ".claude-shared") // not under home: the same full path on the worker
	s := testharness.Start(t, testharness.Options{FakeWorker: true, Me: "worker", WorkerAuth: signedOut, Auth: signedOut,
		Accounts: []testharness.Account{{Name: "shared", ConfigDir: shared}},
		Workers:  []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 1}},
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "shared", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}}})

	if code, st, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"configDir": shared}); code != http.StatusOK || st.Worker != "" {
		t.Fatalf("sign in here: %d %+v %q", code, st, msg)
	}
	if code, st, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": shared}); code != http.StatusOK || st.Worker != "cf-test" || st.Phase != "starting" {
		t.Fatalf("sign in on the worker: %d %+v %q, want a login of its own", code, st, msg)
	}
	waitLogin(t, s, shared, "waiting")
	waitWorkerLogin(t, s, "cf-test", shared, "waiting")
	if n := len(s.LoginRuns()); n != 2 {
		t.Fatalf("claude auth login ran %d times, want 2", n)
	}
	if code, st, _ := postWorkerLogin(t, s, "/api/login/cancel", map[string]string{"worker": "cf-test", "configDir": shared}); code != http.StatusOK || st.Phase != "failed" || !strings.Contains(st.Error, "canceled") {
		t.Fatalf("cancel on the worker: %d %+v", code, st)
	}
	s.WaitFor("only the login here to run", func() bool { return s.LiveLogins() == 1 })
	if st := loginNow(t, s, shared); st.Phase != "waiting" {
		t.Fatalf("the login here is %+v after the worker's was canceled, want still waiting", st)
	}
}

// A worker ssh can't reach fails the sign-in at once with what ssh said.
func TestSignInOnAnUnreachableWorkerFails(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	s.WorkerDown(true)
	if code, _, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude-work"}); code != http.StatusOK {
		t.Fatalf("sign in: %d %q", code, msg)
	}
	st := waitWorkerLogin(t, s, "cf-test", "~/.claude-work", "failed")
	if !strings.Contains(st.Error, "ssh cf-test didn't get through") || !strings.Contains(st.Error, "Connection refused") {
		t.Fatalf("the error is %q, want what ssh said", st.Error)
	}
}

// A worker whose SSH side refuses the session does too, though ssh then exits as claude itself might.
func TestSignInOnAWorkerThatRefusesTheSessionFails(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	s.WorkerRefuses(true)
	if code, _, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude-work"}); code != http.StatusOK {
		t.Fatalf("sign in: %d %q", code, msg)
	}
	st := waitWorkerLogin(t, s, "cf-test", "~/.claude-work", "failed")
	if !strings.Contains(st.Error, "ssh cf-test didn't get through") || !strings.Contains(st.Error, "rate_limited") {
		t.Fatalf("the error is %q, want what ssh said", st.Error)
	}
}

// Only a worker in the config, and the folder there of an account of a repo that may run on workers, signs in.
func TestSignInOnAWorkerTakesOnlyItsAccounts(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	for _, c := range []struct {
		body map[string]string
		want int
	}{
		{map[string]string{"worker": "elsewhere", "configDir": "~/.claude-work"}, http.StatusNotFound},
		{map[string]string{"worker": "cf-test", "configDir": "~/.claude-other"}, http.StatusForbidden},
		{map[string]string{"worker": "cf-test", "configDir": "~/.claude-off"}, http.StatusForbidden},
		{map[string]string{"worker": "cf-test", "configDir": "/etc"}, http.StatusForbidden},
	} {
		if code, _, msg := postWorkerLogin(t, s, "/api/login", c.body); code != c.want {
			t.Errorf("sign in %v: %d %q, want %d", c.body, code, msg, c.want)
		}
	}
	if n := len(s.LoginRuns()); n != 0 {
		t.Errorf("claude auth login ran %d times", n)
	}
}

// A worker removed while an account signs in there isn't checked once it has.
func TestAWorkerRemovedDuringItsSignInIsntChecked(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	s.WaitFor("the worker's first check", func() bool { return workerReadiness(t, s).Workers[0].Readiness != nil })
	if code, _, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude"}); code != http.StatusOK {
		t.Fatalf("sign in: %d %q", code, msg)
	}
	waitWorkerLogin(t, s, "cf-test", "~/.claude", "waiting")
	if code, b := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, b)
	}
	before := len(s.AuthChecks())
	s.FinishLoginInBrowser()
	// The login of a worker that's gone can't be asked about, so a check gets the time it would take to show.
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if n := len(s.AuthChecks()); n != before {
			t.Fatalf("%d claude auth checks after the sign-in, want none", n-before)
		}
	}
}

// A worker removed while an account's sign-in waits there ends it, and one added again under the alias, which may be
// another machine, doesn't take it up.
func TestRemovingAWorkerEndsItsAccountSignIns(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	if code, _, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude-work"}); code != http.StatusOK {
		t.Fatalf("sign in: %d %s", code, msg)
	}
	waitWorkerLogin(t, s, "cf-test", "~/.claude-work", "waiting")
	if code, out := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, out)
	}
	s.WaitFor("claude auth login to be gone", func() bool { return s.LiveLogins() == 0 })
	if code, out := s.Post("/api/workers", `{"alias":"cf-test","sessionsAtOnce":1}`); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, out)
	}
	if st := workerLoginNow(t, s, "cf-test", "~/.claude-work"); st.Phase != "" {
		t.Errorf("the worker added again has the login %+v, want none", st)
	}
}

// A worker the CLI removes while the app runs has its sign-ins and first-run terminals ended too.
func TestTheCLIRemovingAWorkerEndsWhatThePageRunsThere(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	dir := workDir(t, s)
	if code, _, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": dir}); code != http.StatusOK {
		t.Fatalf("sign in: %d %s", code, msg)
	}
	waitWorkerLogin(t, s, "cf-test", dir, "waiting")
	f := openFirstRun(t, s, dir)
	f.shows("Choose the text style")
	if code, out := s.Workers("remove", "cf-test"); code != 0 {
		t.Fatalf("remove: %d %s", code, out)
	}
	s.WaitFor("claude auth login to be gone", func() bool { return s.LiveLogins() == 0 })
	s.WaitFor("the first-run claude to be gone", func() bool { return s.LiveFirstRuns() == 0 })
}

// On a Sprite stopped at its spend limit a sign-in fails saying so, with Fly's advice.
func TestSignInOnAWorkerAtItsSpendLimitFails(t *testing.T) {
	testharness.Parallel(t)
	s := signedOutWorker(t)
	s.WorkerAtSpendLimit(true)
	if code, _, msg := postWorkerLogin(t, s, "/api/login", map[string]string{"worker": "cf-test", "configDir": "~/.claude-work"}); code != http.StatusOK {
		t.Fatalf("sign in: %d %q", code, msg)
	}
	if st := waitWorkerLogin(t, s, "cf-test", "~/.claude-work", "failed"); st.Error != "cf-test is stopped at its spend limit. Fly says: "+testharness.FlySpendLimit {
		t.Fatalf("the error is %q", st.Error)
	}
}
