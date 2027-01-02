package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

type job struct {
	ID        string `json:"id"`
	Repo      string `json:"repo"`
	Kind      string `json:"kind"`
	Numbers   []int  `json:"numbers"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Error     string `json:"error"`
	Worktree  string `json:"worktree"`
	Branch    string `json:"branch"`
	SessionID string `json:"sessionId"`
	Account   string `json:"account"`
}

type jobsState struct {
	Repos []struct {
		Name  string      `json:"name"`
		Queue []queueItem `json:"queue"`
	} `json:"repos"`
	Jobs []job `json:"jobs"`
}

func widgets(t *testing.T, o testharness.Options) (*testharness.Server, string) {
	t.Helper()
	folder := testharness.GitRepo(t)
	if o.Repos == nil {
		o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: folder}}
	}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": withTickets(
		testharness.Issue{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}},
		// A spec with no ready ticket, and not labelled itself: not in the queue (withTickets leaves it as it is).
		testharness.Issue{Number: 4, Title: "A spec, not ready", SubIssues: []int{1004}},
		testharness.Issue{Number: 1004, Title: "Ticket of #4"},
	)}
	return testharness.Start(t, o), folder
}

func start(t *testing.T, s *testharness.Server, body string) (int, job, string) {
	t.Helper()
	code, b := s.Post("/api/start", body)
	var out struct {
		Job   job    `json:"job"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("POST /api/start: %d %s", code, b)
	}
	return code, out.Job, out.Error
}

func ghWrites(s *testharness.Server) [][]string {
	var w [][]string
	for _, c := range s.Calls() {
		if len(c) >= 2 && c[0] == "issue" && (c[1] == "edit" || c[1] == "comment") {
			w = append(w, c)
		}
	}
	return w
}

func flagValue(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// Start on a spec claims it in GitHub (in-progress and a comment naming the job), makes the job's worktree and
// tmux window, and runs claude there with the skill line, its flags, and an environment without the forbidden
// variables, after a sign-in check run the same way.
func TestStartClaimsASpecAndRunsClaude(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	if j.Status != "working" || j.Repo != "acme/widgets" || j.Kind != "spec" || !slices.Equal(j.Numbers, []int{3}) || j.Name == "" {
		t.Fatalf("job: %+v", j)
	}
	if !strings.HasPrefix(j.Worktree, filepath.Join(folder, ".claude", "worktrees")+"/") {
		t.Errorf("worktree %q isn't under the repo's .claude/worktrees", j.Worktree)
	}

	// The claim: in-progress on the spec, and a marked comment naming the job and no folder (the repo is public).
	writes := ghWrites(s)
	if len(writes) != 2 {
		t.Fatalf("gh writes: %q", writes)
	}
	if w := writes[0]; !slices.Equal(w, []string{"issue", "edit", "3", "--repo", "acme/widgets", "--add-label", "in-progress"}) {
		t.Errorf("claim label: %q", w)
	}
	if w := writes[1]; w[2] != "3" || flagValue(w, "--body") != "<!-- code-factory:claim -->\nCode Factory claimed this for job `"+j.Name+"`." {
		t.Errorf("claim comment: %q", w)
	}
	var st jobsState
	s.GetJSON("/api/state", &st)
	if len(st.Repos[0].Queue) != 0 {
		t.Errorf("the claimed spec is still queued: %+v", st.Repos[0].Queue)
	}
	if len(st.Jobs) != 1 || st.Jobs[0].ID != j.ID || st.Jobs[0].Status != "working" {
		t.Errorf("state's jobs: %+v", st.Jobs)
	}

	// The worktree, on a branch of its own.
	out, err := exec.Command("git", "-C", j.Worktree, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(out)) != j.Branch || j.Branch == "" || j.Branch == "main" {
		t.Errorf("worktree branch %q (job says %q): %v", out, j.Branch, err)
	}

	// claude, in the worktree, with its flags.
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	run := s.ClaudeRuns()[0]
	if run.Dir != j.Worktree {
		t.Errorf("claude ran in %q, want %q", run.Dir, j.Worktree)
	}
	a := run.Args
	if got := a[len(a)-1]; got != "/code-factory:implement-spec 3 --ready ready-for-agent --human ready-for-human --waiting waiting --implementers 5" {
		t.Errorf("first prompt %q", got)
	}
	if id := flagValue(a, "--session-id"); !uuidPattern.MatchString(id) || id != j.SessionID {
		t.Errorf("--session-id %q (job's %q)", id, j.SessionID)
	}
	for _, flag := range []string{"-n", "--remote-control"} {
		if got := flagValue(a, flag); got != j.Name {
			t.Errorf("%s %q, want the job's plain name %q", flag, got, j.Name)
		}
	}
	if i := slices.Index(a, "--permission-mode"); i < 0 || i > slices.Index(a, "--") || a[i+1] != "auto" {
		t.Errorf("args %q: want --permission-mode auto before --", a)
	}
	if got := flagValue(a, "--plugin-dir"); got != s.PluginDir {
		t.Errorf("--plugin-dir %q, want %q", got, s.PluginDir)
	}
	var settings struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type string `json:"type"`
				URL  string `json:"url"`
			} `json:"hooks"`
		} `json:"hooks"`
		StatusLine struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte(flagValue(a, "--settings")), &settings); err != nil {
		t.Fatalf("--settings: %v in %q", err, flagValue(a, "--settings"))
	}
	for _, ev := range []string{"Stop", "Notification"} {
		hs := settings.Hooks[ev]
		if len(hs) != 1 || len(hs[0].Hooks) != 1 || !strings.HasPrefix(hs[0].Hooks[0].URL, s.URL+"/hook/"+j.ID) {
			t.Errorf("%s hook: %+v", ev, hs)
		}
	}
	if settings.StatusLine.Type != "command" || settings.StatusLine.Command == "" {
		t.Errorf("status line: %+v", settings.StatusLine)
	}

	// No forbidden variable, in the session or the sign-in check before it; the default account leaves
	// CLAUDE_CONFIG_DIR unset.
	checks := s.AuthChecks()
	if len(checks) != 1 {
		t.Fatalf("sign-in checks: %d", len(checks))
	}
	for what, env := range map[string]map[string]string{"session": run.Env, "sign-in check": checks[0].Env} {
		for k, v := range env {
			if k == sessions.HookTokenVar && what == "session" {
				if v == testharness.Forbidden[k] {
					t.Errorf("session has the parent job's %s", k)
				}
				continue
			}
			if _, bad := testharness.Forbidden[k]; bad || strings.HasPrefix(k, "CLAUDE_CODE_") || strings.HasPrefix(k, "ANTHROPIC_") {
				t.Errorf("%s has %s", what, k)
			}
		}
		if env["PATH"] == "" || env["HOME"] == "" {
			t.Errorf("%s lost PATH or HOME", what)
		}
	}

	// Its tmux window, named for the job.
	ws, err := s.Tmux.Windows(context.Background(), "code-factory")
	if err != nil || !slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.Name == j.Name && !w.Dead }) {
		t.Errorf("windows %+v (%v), want a live one named %s", ws, err, j.Name)
	}
}

// A sign-in check that doesn't report a claude.ai login refuses the job: nothing is claimed, no session starts, and
// the job is recorded as failed, with why.
func TestStartRefusedBySignInCheck(t *testing.T) {
	testharness.Parallel(t)
	for name, c := range map[string]struct{ auth, says, notSays, recording string }{
		"signed out": {`{"loggedIn": false}`, "Sign in", "/login", "startSignedOut"},
		"API key":    {`{"loggedIn": true, "authMethod": "api_key", "apiProvider": "firstParty"}`, "API key", "", ""},
		"OAuth token": {`{"loggedIn": true, "authMethod": "oauth_token", "apiProvider": "firstParty"}`,
			"Sign in", "/login", ""},
		"Bedrock": {`{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "bedrock"}`, "bedrock", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := widgets(t, testharness.Options{Auth: c.auth})
			code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
			if code != http.StatusConflict || !strings.Contains(msg, "sign-in check") {
				t.Fatalf("start: %d %q", code, msg)
			}
			if c.recording != "" {
				refusals.Check(t, c.recording, code, errorBody(t, msg))
			}
			if !strings.Contains(msg, c.says) || (c.notSays != "" && strings.Contains(msg, c.notSays)) {
				t.Errorf("message %q: want %q in it, and not %q", msg, c.says, c.notSays)
			}
			if j.Status != "failed" || !strings.Contains(j.Error, "sign-in check") {
				t.Errorf("job %+v", j)
			}
			if w := ghWrites(s); len(w) != 0 {
				t.Errorf("claimed anyway: %q", w)
			}
			var st jobsState
			s.GetJSON("/api/state", &st)
			if len(st.Jobs) != 1 || st.Jobs[0].Status != "failed" {
				t.Errorf("state's jobs: %+v", st.Jobs)
			}
			if len(st.Repos[0].Queue) != 1 {
				t.Errorf("the spec left the queue: %+v", st.Repos[0].Queue)
			}
			if r := s.ClaudeRuns(); len(r) != 0 {
				t.Errorf("claude started: %+v", r)
			}
			if ws, _ := s.Tmux.Windows(context.Background(), "code-factory"); len(ws) != 0 {
				t.Errorf("windows: %+v", ws)
			}
		})
	}
}

// A repo's account sets CLAUDE_CONFIG_DIR to its config folder, for the sign-in check and the session alike.
func TestStartUsesTheReposAccount(t *testing.T) {
	testharness.Parallel(t)
	cfgDir := t.TempDir()
	folder := testharness.GitRepo(t)
	s, _ := widgets(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: folder, Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: cfgDir}},
	})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK || j.Account != "work" {
		t.Fatalf("start: %d %q %+v", code, msg, j)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	if got := s.AuthChecks()[0].Env["CLAUDE_CONFIG_DIR"]; got != cfgDir {
		t.Errorf("sign-in check's CLAUDE_CONFIG_DIR %q, want %q", got, cfgDir)
	}
	if got := s.ClaudeRuns()[0].Env["CLAUDE_CONFIG_DIR"]; got != cfgDir {
		t.Errorf("session's CLAUDE_CONFIG_DIR %q, want %q", got, cfgDir)
	}
}

// A spec is started once: a second Start while the first is still on its way (reading the queue, claiming) is refused.
func TestStartWhileItIsBeingStartedIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{GhDelay: 300 * time.Millisecond, Refresh: time.Hour})
	// The server's first pass done, so that the gh calls counted below are the first start's: a pass still reading the
	// queue would count instead, and the second start could then reach the server before the first.
	s.WaitFor("the first pass", func() bool {
		var st struct {
			QueuesReadAt string `json:"queuesReadAt"`
		}
		s.GetJSON("/api/state", &st)
		return st.QueuesReadAt != ""
	})
	before := len(s.Calls())
	first := make(chan int, 1)
	go func() {
		code, _ := s.Post("/api/start", `{"repo":"acme/widgets","number":3}`)
		first <- code
	}()
	s.WaitFor("the first start to read the queue", func() bool { return len(s.Calls()) > before })
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3}`)
	refusals.Check(t, "startBeingStarted", code, b)
	if code := <-first; code != http.StatusOK {
		t.Errorf("first start: %d", code)
	}
}

// Only a ready, unclaimed spec in the queue starts: anything else is refused before GitHub is touched. Starting the
// same spec twice gets one job.
func TestStartOnlyWhatIsQueued(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	for _, body := range []string{`{"repo":"acme/widgets","number":4}`, `{"repo":"acme/widgets","number":99}`, `{"repo":"acme/other","number":3}`} {
		if code, _, msg := start(t, s, body); code != http.StatusConflict {
			t.Errorf("%s: %d %q", body, code, msg)
		}
	}
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusConflict {
		t.Errorf("second start: %d %q", code, msg)
	}
	if w := ghWrites(s); len(w) != 2 {
		t.Errorf("gh writes: %q", w)
	}
	// The page's request only: JSON, from the page's own origin.
	r := s.Request("POST", "/api/start", strings.NewReader(`{"repo":"acme/widgets","number":3}`))
	if code, _ := s.Do(r); code != http.StatusForbidden {
		t.Errorf("no Origin: %d", code)
	}
	r = s.Request("POST", "/api/start", strings.NewReader(`repo=acme/widgets`))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", s.URL)
	if code, _ := s.Do(r); code != http.StatusUnsupportedMediaType {
		t.Errorf("a form: %d", code)
	}
}
