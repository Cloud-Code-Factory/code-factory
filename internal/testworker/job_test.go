package testworker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func TestMain(m *testing.M) { testharness.Main(m) }

// A job started on the worker: code-factory on the Mac runs the real readiness check over ssh, clones the
// repo there with the worker's gh, copies its Linux binary and its plugin over, and opens the session in the
// worker's own tmux. The session's Stop hook appends to its spool on the worker, and the Mac follows the spool
// over ssh, with no forwarding (the worker refuses any): the flow then types the next step into the worker's session.
func TestAJobStartsOnTheWorkerAndItsHooksReachThisMachine(t *testing.T) {
	w := Start(t)
	_, j := startJobOn(t, w)
	if out, err := w.Command("ls ~/.code-factory/bin/*/code-factory && ls ~/.code-factory/plugin/*/.complete").CombinedOutput(); err != nil {
		t.Errorf("code-factory wasn't copied to the worker: %v\n%s", err, out)
	}
	waitFor(t, w, "tmux -L code-factory list-windows -t code-factory -F '#{window_name}'", j.Name)
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+j.Name, "fake claude: session "+j.SessionID)
	if out, err := w.Command("tmux -L code-factory send-keys -t code-factory:" + j.Name + " '!stop Built it.' Enter").CombinedOutput(); err != nil {
		t.Fatalf("typing: %v\n%s", err, out)
	}
	typed := waitFor(t, w, "cat ~/.fake-claude/typed-"+j.SessionID+".txt 2>/dev/null", "/code-factory:pull-request")
	if !strings.Contains(typed, "!stop") {
		t.Errorf("typed into the session: %q", typed)
	}
}

// A worker whose alias forwards the agent, X11 and a port in its ssh config still runs a job: code-factory's
// own connections clear all of it on the command line. The worker refuses forwarding, and the config's
// ExitOnForwardFailure would make any connection that still asked for its port forwarding fail.
func TestAWorkerWhoseAliasForwardsStillRunsAJob(t *testing.T) {
	w := Start(t)
	f, err := os.OpenFile(w.Config, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("  ForwardAgent yes\n  ForwardX11 yes\n  RemoteForward 127.0.0.1:0 127.0.0.1:9\n  ExitOnForwardFailure yes\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	_, j := startJobOn(t, w)
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+j.Name, "fake claude: session "+j.SessionID)
}

type startedJob struct {
	ID, Name, Worktree, SessionID, Worker, Status string
	Unreachable                                   string
}

// startJobOn sets up a repo for the worker's fake gh to clone, and starts a job on the worker from a code-factory on
// the Mac.
func startJobOn(t *testing.T, w Worker) (*testharness.Server, startedJob) {
	t.Helper()
	s := serveOn(t, w)
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"`+w.Alias+`"}`)
	var out struct {
		Job startedJob `json:"job"`
	}
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		t.Fatalf("start on the worker: %d %s", code, b)
	}
	return s, out.Job
}

// A blank Claude terminal opened on the worker and ended there, over real SSH: it opens through code-factory's
// launcher, run from the binary copied to the worker, in a worktree of its own in the clone; closed untouched, its
// window and worktree go.
func TestABlankClaudeTerminalOpensAndEndsOnTheWorker(t *testing.T) {
	w := Start(t)
	s := serveOn(t, w)
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","worker":"`+w.Alias+`"}`)
	var out struct {
		Terminal struct{ ID, Name string } `json:"terminal"`
	}
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		t.Fatalf("open on the worker: %d %s", code, b)
	}
	bt := out.Terminal
	wt := "~/code-factory/acme/widgets/.claude/worktrees/term-" + bt.ID[:4]
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+bt.Name, "fake claude: session")
	cmd := waitFor(t, w, "tmux -L code-factory list-windows -t code-factory -F '#{window_name} #{pane_start_command}'", bt.Name)
	if !strings.Contains(cmd, "/.code-factory/bin/") || !strings.Contains(cmd, " launch ") {
		t.Errorf("the terminal's window doesn't run the copied launcher: %s", cmd)
	}
	waitFor(t, w, "git -C "+wt+" branch --show-current", "code-factory/term-"+bt.ID[:4])
	if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	waitFor(t, w, "tmux -L code-factory list-windows -t code-factory -F '#{window_name}'; [ -e "+wt+" ] || echo worktree-gone", "worktree-gone")
	if out, _ := w.Command("tmux -L code-factory list-windows -t code-factory -F '#{window_name}'").Output(); strings.Contains(string(out), bt.Name) {
		t.Errorf("its window is still there: %s", out)
	}
}

// An account that isn't signed in on the worker holds back only its own repo there: the other repo's job starts.
func TestASignedOutAccountOnTheWorkerHoldsBackOnlyItsRepo(t *testing.T) {
	w := Start(t)
	s := serveOnWith(t, w, testharness.Options{SSHConfig: w.Config,
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Repos:    []testharness.Repo{{Name: "acme/gadgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}}})
	code, b := s.Post("/api/terminal", `{"repo":"acme/gadgets","kind":"claude","worker":"`+w.Alias+`"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "isn't ready for acme/gadgets") || !strings.Contains(string(b), "the work account") {
		t.Errorf("a Claude terminal on the signed-out account: %d %s", code, b)
	}
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"`+w.Alias+`"}`); code != http.StatusOK {
		t.Errorf("the other repo's job: %d %s", code, b)
	}
}

// serveOn sets up a repo for the worker's fake gh to clone, and starts a code-factory on the Mac with the worker,
// reached through w.Config (-ssh-config).
func serveOn(t *testing.T, w Worker) *testharness.Server {
	t.Helper()
	return serveOnWith(t, w, testharness.Options{SSHConfig: w.Config})
}

// serveOnWith is serveOn with o's HOME, ssh config and workers in place of w.Config and w, and o's repos beside acme/widgets.
func serveOnWith(t *testing.T, w Worker, o testharness.Options) *testharness.Server {
	t.Helper()
	setup := `set -e
mkdir -p ~/src/widgets ~/.fake-gh
git init -q -b main ~/src/widgets
git -C ~/src/widgets -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m start
printf '{"me":"worker","clones":{"acme/widgets":"/home/cf/src/widgets"}}' > ~/.fake-gh/issues.json`
	if out, err := w.Command(setup).CombinedOutput(); err != nil {
		t.Fatalf("setting up the worker's repo: %v\n%s", err, out)
	}
	o.Repos = append(o.Repos, testharness.Repo{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}})
	o.Issues = map[string][]testharness.Issue{"acme/widgets": {
		{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}, SubIssues: []int{4}},
		{Number: 4, Title: "Ticket of #3", Labels: []string{"ready-for-agent"}},
	}}
	if o.Workers == nil { // a non-nil empty list: the worker isn't in the config (a cloud worker is added later)
		o.Workers = []testharness.Worker{{Alias: w.Alias, SessionsAtOnce: 1}}
	}
	o.LinuxBuild = w.Arch
	return testharness.Start(t, o)
}

// A worker that stops answering (docker pause: the worker asleep) keeps its job: the job shows its worker
// unreachable and isn't failed. Once it answers again (docker unpause), the turn that ended as it came back is acted
// on from the spool.
func TestAPausedWorkerKeepsItsJobAndCatchesUp(t *testing.T) {
	w := Start(t)
	s, j := startJobOn(t, w)
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+j.Name, "fake claude: session "+j.SessionID)
	// The turn ends on the worker a few seconds after the pause, by the worker's clock: as soon as it is unpaused.
	if out, err := w.Command("nohup sh -c 'sleep 3; tmux -L code-factory send-keys -t code-factory:" + j.Name +
		" \"!stop Built it.\" Enter' >/dev/null 2>&1 &").CombinedOutput(); err != nil {
		t.Fatalf("typing later: %v\n%s", err, out)
	}
	if out, err := exec.Command("docker", "pause", w.Container).CombinedOutput(); err != nil {
		t.Fatalf("docker pause: %v\n%s", err, out)
	}
	paused := true
	defer func() {
		if paused {
			_ = exec.Command("docker", "unpause", w.Container).Run()
		}
	}()
	now := func() startedJob {
		var st struct{ Jobs []startedJob }
		s.StateNow(&st)
		for _, x := range st.Jobs {
			if x.ID == j.ID {
				return x
			}
		}
		t.Fatalf("no job %s", j.ID)
		return startedJob{}
	}
	until := func(what string, ok func(startedJob) bool) {
		t.Helper()
		for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
			x := now()
			if x.Status != "working" {
				t.Fatalf("waiting for %s, the job moved: %+v", what, x)
			}
			if ok(x) {
				return
			}
		}
		t.Fatalf("timed out waiting for %s: %+v", what, now())
	}
	until("the job to show its worker unreachable", func(x startedJob) bool { return x.Unreachable != "" })
	if out, err := exec.Command("docker", "unpause", w.Container).CombinedOutput(); err != nil {
		t.Fatalf("docker unpause: %v\n%s", err, out)
	}
	paused = false
	typed := ""
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline) && !strings.Contains(typed, "/code-factory:pull-request"); time.Sleep(500 * time.Millisecond) {
		out, _ := w.Command("cat ~/.fake-claude/typed-" + j.SessionID + ".txt 2>/dev/null").Output()
		typed = string(out)
	}
	if !strings.Contains(typed, "/code-factory:pull-request") {
		t.Fatalf("the flow never went on after the worker came back: typed %q; job %+v", typed, now())
	}
	if x := now(); x.Unreachable != "" {
		t.Errorf("still unreachable after reconnect: %+v", x)
	}
}

// The app reaches a worker named in the operator's ~/.ssh/config through code-factory's own ssh config file,
// which it writes in its folder, owner-only, including ~/.ssh/config: the job starts there over real ssh, and
// ~/.ssh is left exactly as it was.
func TestTheAppReachesAWorkerThroughItsOwnSSHConfig(t *testing.T) {
	w := Start(t)
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	userConfig, err := os.ReadFile(w.Config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config"), userConfig, 0o600); err != nil {
		t.Fatal(err)
	}
	before := listing(t, sshDir)
	s := serveOnWith(t, w, testharness.Options{Home: home})
	own := filepath.Join(s.Dir, workers.SSHConfigName)
	fi, err := os.Stat(own)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("code-factory's ssh config: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(own); !strings.Contains(string(b), `Include "`+filepath.Join(sshDir, "config")+`"`) {
		t.Errorf("code-factory's ssh config doesn't include ~/.ssh/config:\n%s", b)
	}
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"`+w.Alias+`"}`)
	var out struct {
		Job startedJob `json:"job"`
	}
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK || out.Job.Status != "working" {
		t.Fatalf("start on the worker: %d %s", code, b)
	}
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+out.Job.Name, "fake claude: session "+out.Job.SessionID)
	if after := listing(t, sshDir); after != before {
		t.Errorf("~/.ssh changed:\nbefore %s\nafter  %s", before, after)
	}
}

// listing is each file in dir with its size, mode, modification time and content: what changes if one is written.
func listing(t *testing.T, dir string) string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range es {
		fi, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		content, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		fmt.Fprintf(&b, "%s %d %v %s %q; ", e.Name(), fi.Size(), fi.Mode(), fi.ModTime().Format(time.RFC3339Nano), content)
	}
	return b.String()
}
