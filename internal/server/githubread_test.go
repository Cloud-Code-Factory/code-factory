package server_test

import (
	"bytes"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// tokenReads are how many times gh was asked for its token.
func tokenReads(s *testharness.Server) int {
	n := 0
	for _, c := range s.Calls() {
		if slices.Equal(c, []string{"auth", "token"}) {
			n++
		}
	}
	return n
}

// queueErrors is each repo's error in the state.
func queueErrors(s *testharness.Server) []string {
	var st struct {
		Repos []struct {
			Error string `json:"error"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	var errs []string
	for _, r := range st.Repos {
		errs = append(errs, r.Error)
	}
	return errs
}

// Every repo's reads, pass after pass, go by one token, asked of gh once.
func TestTheTokenIsReadOnceForAllReposAndReads(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex"})
	goesBy(t, s, 1, 3)
	passes(s)
	passes(s)
	if n := tokenReads(s); n != 1 {
		t.Errorf("gh was asked for its token %d times, want 1", n)
	}
}

// Reading the queues, the open pull requests with their review requests, and the pull requests of jobs and review terminals
// again starts gh only for its sign-in.
func TestARepeatedReadStartsGhOnlyForItsToken(t *testing.T) {
	testharness.Parallel(t)
	s, _, _ := reviewServer(t, testharness.Options{Me: "alex", MyTeams: []string{"gears"}}, gears)
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	asked := gears
	asked.ReviewerTeams = []string{"gears"}
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branchOf(s, j.ID), State: "OPEN"}, asked)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	review(t, s, 20)

	reads := []string{queueReads, "states: OPEN", "review-requested:@me", "headRefName: $branch", "pullRequest(number: $number)"}
	calls, runs := len(s.Calls()), len(s.GhRuns())
	refreshNow(t, s)
	refreshNow(t, s)
	after := s.Calls()[calls:]
	for _, read := range reads {
		if !slices.ContainsFunc(after, func(c []string) bool { return strings.Contains(strings.Join(c, " "), read) }) {
			t.Errorf("GitHub wasn't asked for %q", read)
		}
	}
	signIn := []string{"api /", "auth token", "config get http_unix_socket"}
	for _, r := range s.GhRuns()[runs:] {
		if !slices.Contains(signIn, strings.Join(r, " ")) {
			t.Errorf("gh was run: %q", r)
		}
	}
}

// Once gh is signed in as someone else, and GitHub takes the old token no more, the next pass reads the queue with the new
// one and goes by its login: it shows no error, and needs no Refresh.
func TestAnotherTokenIsPickedUpWhenGitHubRefusesTheOld(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex"})
	goesBy(t, s, 1, 3)
	before := tokenReads(s)
	s.SetMe("robin")
	s.SetMacToken("gho_robins")
	passes(s)
	passes(s)
	goesBy(t, s, 2, 4)
	if errs := queueErrors(s); !slices.Equal(errs, []string{"", ""}) {
		t.Errorf("errors %q", errs)
	}
	if n := tokenReads(s) - before; n != 1 {
		t.Errorf("gh was asked for its token %d times, want 1", n)
	}
}

// With gh signed out, each repo says so as it always has, and how to sign in; once it is signed in again, Refresh is all
// it takes.
func TestASignedOutGhIsSaid(t *testing.T) {
	testharness.Parallel(t)
	s := loginServer(t, testharness.Options{Me: "alex", Refresh: time.Hour})
	goesBy(t, s, 1, 3)
	s.SignOutGh(true)
	refreshNow(t, s)
	const want = "gh isn't signed in to GitHub on the Mac.\nTo get started with GitHub CLI, please run:  gh auth login\n" +
		"Alternatively, populate the GH_TOKEN environment variable with a GitHub API authentication token."
	for _, got := range queueErrors(s) {
		if got != want {
			t.Errorf("error %q, want %q", got, want)
		}
	}
	s.SignOutGh(false)
	refreshNow(t, s)
	goesBy(t, s, 1, 3)
}

// gh's token is nowhere but in memory: not in the state, the log or any file, whether reads work, fail or are refused, and
// no session gets it, on the Mac or on a worker.
func TestTheTokenIsInNoLogStateOrFile(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 1, testharness.Repo{AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, SessionsAtOnce: 2})
	workerChecked(t, s)
	const second = "gho_TheMacsSecondToken"
	var seen [][]byte
	look := func() {
		t.Helper()
		refreshNow(t, s)
		code, b := s.Do(s.Request("GET", "/api/state", nil))
		if code != 200 {
			t.Fatalf("state: %d %s", code, b)
		}
		seen = append(seen, b)
	}
	look()
	for _, body := range []string{`{"repo":"acme/widgets","number":3}`, `{"repo":"acme/widgets","number":5,"worker":"cf-test"}`} {
		if code, _, msg := start(t, s, body); code >= 300 {
			t.Fatalf("start %s: %d %s", body, code, msg)
		}
	}
	s.WaitFor("both jobs' sessions", func() bool { return len(s.ClaudeRuns()) > 1 })
	s.FailGh("acme/widgets", "HTTP 502: Bad Gateway")
	look()
	s.FailGh("acme/widgets", "")
	s.SetMacToken(second)
	look()
	s.RefuseSignIn(true)
	look()
	seen = append(seen, []byte(s.KillAndLog()), []byte(s.Stdout.String()))

	if tokenReads(s) < 2 {
		t.Fatal("gh was never asked for its second token")
	}
	for _, r := range s.ClaudeRuns() {
		for k, v := range r.Env {
			seen = append(seen, []byte(k+"="+v))
		}
	}
	has := func(b []byte) bool {
		return bytes.Contains(b, []byte(testharness.MacToken)) || bytes.Contains(b, []byte(second))
	}
	for _, b := range seen {
		if has(b) {
			t.Errorf("the token is in %s", b)
		}
	}
	files := 0
	for _, dir := range []string{s.Dir, s.Home, s.WorkerHome, filepath.Dir(s.ConfigPath)} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || filepath.Base(path) == "issues.json" { // GitHub's own side
				return nil // gone since, as a session's own files can be
			}
			files++
			if b, _ := os.ReadFile(path); has(b) {
				t.Errorf("the token is in %s", strings.TrimPrefix(path, filepath.Dir(s.ConfigPath)))
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}
	if files == 0 {
		t.Error("no file looked at")
	}
}
