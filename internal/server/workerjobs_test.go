package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A job on a worker (ADR 0007), against a fake ssh that runs each command here as the worker would, in a home
// of its own, with its own tmux server; it refuses forwarding of any kind.

type workerJob struct {
	job
	Worker string `json:"worker"`
	Note   string `json:"note"`
	PR     int    `json:"pr"`
}

// onWorker is the widgets repo with a worker, cf-test (unless o names its own), whose fake gh clones the repo from a folder of its own.
func onWorker(t *testing.T, o testharness.Options) (*testharness.Server, string) {
	t.Helper()
	src := testharness.GitRepo(t)
	o.FakeWorker = true
	if o.Workers == nil {
		o.Workers = []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 2}}
	}
	o.Clones = map[string]string{"acme/widgets": src}
	if o.Repos == nil {
		o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}}
	}
	if o.Me == "" {
		o.Me = "worker" // gh is signed in there
	}
	s, _ := widgets(t, o)
	return s, src
}

func startOnWorker(t *testing.T, s *testharness.Server) workerJob {
	t.Helper()
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	var out struct {
		Job   workerJob `json:"job"`
		Error string    `json:"error"`
	}
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		t.Fatalf("POST /api/start on the worker: %d %s", code, b)
	}
	return out.Job
}

func workerJobNow(t *testing.T, s *testharness.Server, id string) workerJob {
	t.Helper()
	var st struct {
		Jobs []workerJob `json:"jobs"`
	}
	s.StateNow(&st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("no job %s in the state", id)
	return workerJob{}
}

func windowNames(t *testing.T, s *testharness.Server, worker bool) []string {
	t.Helper()
	tm := s.Tmux
	if worker {
		tm = s.WorkerTmux
	}
	ws, err := tm.Windows(context.Background(), "code-factory")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, w := range ws {
		names = append(names, w.Name)
	}
	return names
}

// Start on a worker clones the repo into a fixed place under the worker's home, makes the job's worktree there,
// copies code-factory's binary and plugin over, and runs the session in a window of the worker's own tmux, with
// the account's environment less the forbidden variables. Its hooks are commands that append to a spool on the
// worker, and the Mac follows it: the Stop hook ends the turn, and the flow types the next step into the
// worker's session.
func TestAJobStartsOnAWorkerAndItsHooksComeBackThroughTheSpool(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	if j.Status != "working" || j.Worker != "cf-test" {
		t.Fatalf("job: %+v", j)
	}
	checkout := filepath.Join(s.WorkerHome, "code-factory", "acme", "widgets")
	if want := filepath.Join(checkout, ".claude", "worktrees", j.Name); j.Worktree != want {
		t.Errorf("worktree %q, want %q", j.Worktree, want)
	}
	if out, err := exec.Command("git", "-C", j.Worktree, "branch", "--show-current").Output(); err != nil || strings.TrimSpace(string(out)) != j.Branch {
		t.Errorf("the worktree's branch: %q %v, want %s", out, err, j.Branch)
	}
	if !slices.Contains(windowNames(t, s, true), j.Name) {
		t.Errorf("the worker's tmux has no window %s: %q", j.Name, windowNames(t, s, true))
	}
	if slices.Contains(windowNames(t, s, false), j.Name) {
		t.Errorf("the job's window is on the Mac's tmux: %q", windowNames(t, s, false))
	}
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	run := s.ClaudeRuns()[0]
	if run.Dir != j.Worktree {
		t.Errorf("claude ran in %s, want %s", run.Dir, j.Worktree)
	}
	for k := range testharness.Forbidden {
		if v, ok := run.Env[k]; ok {
			t.Errorf("the session saw %s=%s", k, v)
		}
	}
	if run.Env["HOME"] != s.WorkerHome {
		t.Errorf("the session's HOME is %q, want the worker's %q", run.Env["HOME"], s.WorkerHome)
	}
	if got := flagValue(run.Args, "--permission-mode"); got != "auto" || slices.Index(run.Args, "--permission-mode") > slices.Index(run.Args, "--") {
		t.Errorf("args %q: want --permission-mode auto before --", run.Args)
	}
	plugin := flagValue(run.Args, "--plugin-dir")
	if !strings.HasPrefix(plugin, filepath.Join(s.WorkerHome, ".code-factory")+"/") {
		t.Errorf("--plugin-dir %q isn't the copy on the worker", plugin)
	}
	if _, err := os.Stat(filepath.Join(plugin, ".claude-plugin", "plugin.json")); err != nil {
		t.Errorf("the plugin wasn't copied: %v", err)
	}
	settings := flagValue(run.Args, "--settings")
	if strings.Contains(settings, `"http"`) || strings.Contains(settings, "127.0.0.1") {
		t.Errorf("a worker's hooks call back to the Mac: %s", settings)
	}
	bins, _ := filepath.Glob(filepath.Join(s.WorkerHome, ".code-factory", "bin", "*", "code-factory"))
	if len(bins) != 1 {
		t.Errorf("code-factory's binary on the worker: %q", bins)
	}

	s.TypeIntoWorker(j.Name, "!stop Built it.")
	s.WaitFor("the flow to type the pull request step into the worker's session", func() bool {
		return slices.Contains(s.Typed(j.SessionID), "/code-factory:pull-request")
	})
	for _, h := range s.HookPosts() {
		if h.Status != 0 || h.Error != "" {
			t.Errorf("a hook failed on the worker: %+v", h)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log")); strings.Contains(string(b), " -R") {
		t.Errorf("ssh was asked to forward: %s", b)
	}
}

// The sign-in check a worker's readiness check runs has no forbidden variable set, whatever the worker's environment
// holds: it runs as the job's session will.
func TestAWorkersSignInCheckRunsWithoutTheForbiddenVariables(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	startOnWorker(t, s)
	checked := 0
	for _, c := range append(s.AuthChecks(), s.AccountChecks()...) {
		if c.Env["FAKE_ON_WORKER"] == "" {
			continue
		}
		checked++
		for k := range testharness.Forbidden {
			if v, ok := c.Env[k]; ok {
				t.Errorf("the worker's sign-in check saw %s=%s", k, v)
			}
		}
	}
	if checked == 0 {
		t.Error("no sign-in check ran on the worker")
	}
}

// A job on a worker names its Claude session "<job> @ <alias>", for both -n and --remote-control, so the
// Claude app's session list shows where it runs. Its tmux window keeps the plain job name.
func TestAWorkerJobsClaudeSessionIsNamedForItsWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	a := s.ClaudeRuns()[0].Args
	want := j.Name + " @ cf-test"
	for _, flag := range []string{"-n", "--remote-control"} {
		if got := flagValue(a, flag); got != want {
			t.Errorf("%s %q, want %q", flag, got, want)
		}
	}
	if !slices.Contains(windowNames(t, s, true), j.Name) {
		t.Errorf("the worker's tmux has no window named the plain job name %s: %q", j.Name, windowNames(t, s, true))
	}
}

// A second job on the same worker fetches the clone rather than cloning again, and binary and plugin already there
// at this version aren't copied again.
func TestASecondJobOnAWorkerReusesItsCloneAndCopies(t *testing.T) {
	testharness.Parallel(t)
	s, src := onWorker(t, testharness.Options{})
	for _, is := range withTickets(testharness.Issue{Number: 9, Title: "Spec: sprockets", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/widgets", is)
	}
	j := startOnWorker(t, s)
	commit := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "later")
	commit.Dir = src
	if b, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	before, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":9,"worker":"cf-test"}`)
	if code != http.StatusOK {
		t.Fatalf("second start: %d %s", code, b)
	}
	var out struct{ Job workerJob }
	_ = json.Unmarshal(b, &out)
	tip, _ := exec.Command("git", "-C", src, "rev-parse", "HEAD").Output()
	base, _ := exec.Command("git", "-C", out.Job.Worktree, "rev-parse", "HEAD").Output()
	if string(tip) != string(base) {
		t.Errorf("the second worktree starts at %s, not the fetched %s", base, tip)
	}
	if filepath.Dir(out.Job.Worktree) != filepath.Dir(j.Worktree) {
		t.Errorf("worktrees in two checkouts: %s and %s", j.Worktree, out.Job.Worktree)
	}
	after, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	if n := strings.Count(string(after[len(before):]), "tar -x"); n != 0 {
		t.Errorf("the plugin was copied again: %d times", n)
	}
}

// A job whose first clone on the worker fails is a failed job, its claim never put on, and its reason is the last
// lines of what gh and git said there, as a blank terminal's refusal for the same cause has.
func TestAJobWhoseFirstCloneOnAWorkerFailsSaysWhatGhSaid(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Repos: []testharness.Repo{
		{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
		{Name: "acme/gadgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
	}})
	for _, is := range withTickets(testharness.Issue{Number: 5, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/gadgets", is)
	}
	code, b := s.Post("/api/start", `{"repo":"acme/gadgets","number":5,"worker":"cf-test"}`)
	var out struct{ Job workerJob }
	_ = json.Unmarshal(b, &out)
	if out.Job.ID == "" {
		t.Fatalf("no failed job: %d %s", code, b)
	}
	j := workerJobNow(t, s, out.Job.ID)
	if j.Status != "failed" || !strings.Contains(j.Error, "the clone on cf-test failed") || !strings.Contains(j.Error, "Could not resolve") {
		t.Errorf("job: %s %q", j.Status, j.Error)
	}
	if w := ghWrites(s); len(w) != 0 {
		t.Errorf("gh writes: %q", w)
	}
}

// The console's terminal on a worker's job streams its screen and types into it, over ssh.
func TestTheTerminalOfAJobOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?job=" + j.ID + "&cols=100&rows=30"
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
		Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	var seen strings.Builder
	readUntil := func(want string) {
		t.Helper()
		for !strings.Contains(seen.String(), want) {
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("reading for %q: %v (got %q)", want, err, seen.String())
			}
			seen.Write(data)
		}
	}
	readUntil("fake claude: session " + j.SessionID)
	if err := c.Write(ctx, websocket.MessageBinary, []byte("hello-worker\r")); err != nil {
		t.Fatal(err)
	}
	readUntil("got: hello-worker")
	// Every connection to the worker, the terminal's attach (ssh -t) among them, forwards nothing.
	attach := false
	for _, c := range connections(sshLog(s)) {
		if !strings.Contains(c, " -- cf-test ") {
			continue // a line of a script, not a call
		}
		attach = attach || strings.HasPrefix(c, "-t ")
		for _, opt := range []string{"-o ForwardAgent=no ", "-o ForwardX11=no ", "-o ClearAllForwardings=yes "} {
			if !strings.Contains(c, opt) {
				t.Errorf("connection %q lacks %s", c, opt)
			}
		}
	}
	if !attach {
		t.Errorf("no terminal attach (ssh -t) in the log: %q", sshLog(s))
	}
}

// A job on a worker survives code-factory's restart: the restart check doesn't take the worker's window for a gone
// one, and its hooks still reach the Mac.
func TestAJobOnAWorkerCarriesOnAcrossARestart(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.Restart()
	if now := workerJobNow(t, s, j.ID); now.Status != "working" {
		t.Fatalf("after the restart: %+v", now)
	}
	s.TypeIntoWorker(j.Name, "!stop Built it.")
	s.WaitFor("the flow to type the next step after the restart", func() bool {
		return slices.Contains(s.Typed(j.SessionID), "/code-factory:pull-request")
	})
}

// A worker that isn't in the config is refused before anything happens.
func TestStartOnAnUnknownWorkerIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"nope"}`)
	if code != http.StatusConflict {
		t.Fatalf("start: %d %s", code, b)
	}
	if len(ghWrites(s)) != 0 {
		t.Errorf("gh writes: %q", ghWrites(s))
	}
}

// A start on a worker that can't be reached is refused, not a failed job: a job never fails for its worker
// being unreachable, nothing is claimed, and the item stays in the queue.
func TestStartOnAnUnreachableWorkerIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	s.WorkerDown(true)
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "unreachable") {
		t.Fatalf("start: %d %s", code, b)
	}
	var st struct {
		Jobs []workerJob `json:"jobs"`
	}
	s.StateNow(&st)
	if len(st.Jobs) != 0 {
		t.Errorf("jobs: %+v, want none", st.Jobs)
	}
	if len(ghWrites(s)) != 0 {
		t.Errorf("gh writes: %q", ghWrites(s))
	}
}

// A job's start opens no connection but the worker's shared one: the one that reads its algorithms (ssh -v) is made by
// the monitor's checks and by Test, never by the start's own check.
func TestAStartOnAWorkerReadsNoAlgorithms(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	reads := func() int {
		n := 0
		for _, c := range sshLog(s) {
			if strings.HasPrefix(c, "-v ") {
				n++
			}
		}
		return n
	}
	s.WaitFor("the first check to read them", func() bool { return reads() == 1 && workerStatus(t, s, "cf-test") == "ready" })
	startOnWorker(t, s)
	if n := reads(); n != 1 {
		t.Errorf("%d reads after a start, want 1", n)
	}
	if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("Test: %d %s", code, b)
	}
	if n := reads(); n != 2 {
		t.Errorf("%d reads after Test, want 2", n)
	}
}
