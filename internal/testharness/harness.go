// Package testharness runs the real code-factory binary for tests, against fake executables on PATH.
//
// A test calls Start with the issues the fake gh should serve and the repos the config names, then drives the
// server through its HTTP API and checks what the outside world saw (Calls: every gh invocation).
//
// The binaries are built once per test process; call Main from the package's TestMain to remove them afterwards.
package testharness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness/fakegithub"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	cfplugin "github.com/Cloud-Code-Factory/code-factory/plugin"
)

// Issue is one GitHub issue the fake gh serves.
type Issue struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	State     string   `json:"state"` // OPEN (the default) or CLOSED
	Labels    []string `json:"labels"`
	Author    string   `json:"author,omitempty"` // its login; none for a deleted account
	Assignees []string `json:"assignees,omitempty"`
	Body      string   `json:"body,omitempty"`
	BlockedBy []int    `json:"blockedBy,omitempty"` // GitHub's native dependencies: the issues blocking this one
	SubIssues []int    `json:"subIssues,omitempty"`
	// Created is when it was created; zero is long ago.
	Created time.Time `json:"created,omitzero"`
	// RefuseComments makes every gh issue comment on it fail.
	RefuseComments bool `json:"refuseComments,omitempty"`
	// RefuseClose makes every gh issue close of it fail, and RefuseEdits every gh issue edit (Server.Refuse sets them).
	RefuseClose bool `json:"refuseClose,omitempty"`
	RefuseEdits bool `json:"refuseEdits,omitempty"`
	// Status is its status's name on GitHub (Server.SetIssueStatus); empty is Backlog, or Done once closed.
	Status string `json:"status,omitempty"`
	// IgnoreAssignees leaves its assignees as they are when one is added, with no error, as GitHub does for a login that
	// can't be assigned in the repo.
	IgnoreAssignees bool `json:"ignoreAssignees,omitempty"`
}

// Comments is the bodies of the comments issue number in repo has now: those posted, less those deleted.
func (s *Server) Comments(repo string, number int) []string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.ghDir, "issues.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var w struct {
		Issues map[string][]struct {
			Number   int `json:"number"`
			Comments []struct {
				Body string `json:"body"`
			} `json:"comments"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, is := range w.Issues[repo] {
		if is.Number == number {
			for _, c := range is.Comments {
				out = append(out, c.Body)
			}
		}
	}
	return out
}

// MyRepo is a repo gh's sign-in has access to (Options.MyRepos): by which affiliation (owner, the default, collaborator
// or organization_member), and when it was last pushed to. Options.Permissions says what the sign-in may do there, and
// Options.Archived whether it is archived.
type MyRepo struct {
	Name        string    `json:"name"`
	Affiliation string    `json:"affiliation,omitempty"`
	Pushed      time.Time `json:"pushed,omitzero"`
}

// Repo is a repo the config names.
type Repo struct {
	Name    string `json:"name"` // owner/name on GitHub
	Folder  string `json:"folder"`
	Account string `json:"account,omitempty"`
	// OnlyAssignedToMe picks only issues and specs assigned to Options.Me.
	OnlyAssignedToMe bool     `json:"onlyAssignedToMe,omitempty"`
	SkipLabels       []string `json:"skipLabels,omitempty"`
	SessionsAtOnce   int      `json:"sessionsAtOnce,omitempty"` // 0: the default
	IssuesPerGroup   int      `json:"issuesPerGroup,omitempty"` // 0: the default
	Merge            string   `json:"merge,omitempty"`          // ask (the default) or auto
	// AutoRunsOn is Where jobs run: the kinds of machine Auto uses, in order; nil: the Mac alone.
	AutoRunsOn      []config.MachineKind `json:"autoRunsOn,omitempty"`
	NeverUseWorkers *bool                `json:"neverUseWorkers,omitempty"` // nil: as a config without it, on unless AutoRunsOn has workers
	WorkerTools     []string             `json:"workerTools,omitempty"`     // the commands its jobs need on a worker
	Model           string               `json:"model,omitempty"`           // opus or sonnet; empty: the default model
}

// Account is an account the config names.
type Account struct {
	Name      string `json:"name"`
	ConfigDir string `json:"configDir"`
}

// Options is the world a test starts the server in.
type Options struct {
	Repos    []Repo
	Accounts []Account
	Issues   map[string][]Issue // by repo name
	// GhFailures makes every gh call about a repo fail, with this message on stderr.
	GhFailures map[string]string
	// Me is the login `gh api user` answers.
	Me string
	// MyTeams are the teams Me is in, and TeamsError, when set, why the sign-in can't read teams: a review requested from
	// one is then unreadable, and so is which pull requests wait on Me's teams.
	MyTeams    []string
	TeamsError string
	// GraphQLErrors makes the sub-issue query about a repo (not the one for its open pull requests) answer with this error in its errors
	// field.
	GraphQLErrors map[string]string
	// Labels are the labels a repo has on GitHub, by repo name; a repo left out has every label.
	Labels map[string][]string
	// Pulls are the pull requests a repo has from the start, by repo name.
	Pulls map[string][]PR
	// Auth is what the fake `claude auth status` prints; empty is a claude.ai login.
	Auth string
	// WorkerAuth is what it prints on the fake worker (FakeWorker); empty is Auth.
	WorkerAuth string
	// GhDelay makes every gh call take this long before it answers, as a slow GitHub does.
	GhDelay time.Duration
	// Refresh is how often the server reads the queues from GitHub; 0 is the harness's Refresh.
	Refresh time.Duration
	// ScreenCheck is how often the server reads its sessions' screens, and its workers; 0 is the harness's ScreenCheck.
	ScreenCheck time.Duration
	// Listen is the address it is told to listen on; empty is a free loopback port.
	Listen string
	// BreakableTmux puts a tmux in front of the real one on the server's PATH, whose calls FailTmux, HangTmux and
	// DelayTmux break until MendTmux (tmuxbreak.go), as when tmux can't be read or the machine is slow.
	BreakableTmux bool
	// TmuxLimit is how long the server gives one call to the Mac's tmux (-tmux-limit); 0: the usual.
	TmuxLimit time.Duration
	// TmuxLate is how long a call to the Mac's tmux takes before it is late (-tmux-late), and SlowRecovery how long every
	// call must be in time before a slow Mac no longer is (-slow-recovery); 0: the usual.
	TmuxLate, SlowRecovery time.Duration
	// ChooseFolder tells the server it can show the folder picker (the fake osascript's; SetFolderPicker says what
	// it answers), as on macOS.
	ChooseFolder bool
	// EmbeddedPlugin starts it without -plugin, so it writes out the plugin built into it: PluginDir is then
	// <Dir>/plugin/dev-<hash of its contents> (the test binary's version is dev).
	EmbeddedPlugin bool
	// NoConfig starts it with no config file at all; ConfigBytes, when set, is the config file's whole content,
	// written as is (Repos and Accounts are then ignored).
	NoConfig    bool
	ConfigBytes []byte
	// Home is the server's HOME, so the default account's config folder is <Home>/.claude; empty: a fresh folder of
	// the test's own (Server.Home), never the user's.
	Home string
	// Workers are the workers the config names (ADR 0007).
	Workers []Worker
	// MachineImplementers is this machine's implementers at once in the config; 0: not set (the default).
	MachineImplementers int
	// DefaultModel is the default model in the config; empty: not set (opus).
	DefaultModel string
	// FakeWorker reaches every worker with a fake ssh that runs each command here, as the worker would, with HOME
	// <Server.WorkerHome> and the worker's tmux on a server of its own (Server.WorkerTmux). It refuses any forwarding
	// (-R, -L, -D), as hosts such as Fly Sprites refuse ssh -R, but takes the options that turn it off. Its calls go
	// to <WorkerHome>/../ssh.log.
	FakeWorker bool
	// OldSSH makes that fake ssh one that lacks the key exchange cloud workers need.
	OldSSH bool
	// WorkerHostname is the host ssh -G reports for the fake worker, such as a Fly Sprite's (*.sprites.dev); empty:
	// localhost.
	WorkerHostname string
	// WorkerUser is the user ssh -G reports for the fake worker, such as a Fly Sprite's NAME--default--ORG; empty: none.
	WorkerUser string
	// WorkerGhSignedOut leaves gh signed out on the fake worker (FakeWorker), as on a cloud worker: gh there
	// works only with a token in GH_TOKEN that the fake Code Factory Cloud minted (Cloud.ServeGitHub).
	WorkerGhSignedOut bool
	// WorkerGhExpired leaves gh on the fake worker (FakeWorker) with a sign-in GitHub no longer takes.
	WorkerGhExpired bool
	// WorkerTokens are the tokens gh auth login --with-token takes on the fake worker, each with its login.
	WorkerTokens map[string]string
	// Permissions is what a GitHub login may do in a repo, by login then repo: WRITE unless given, "" for a repo it can't
	// see.
	Permissions map[string]map[string]string
	// RepoNames is the name GitHub gives a repo asked for by another one, as for another letter case or a repo renamed
	// since; one left out has the name it is asked for by. Archived are the repos archived there.
	RepoNames map[string]string
	Archived  []string
	// MyRepos are the repos gh's sign-in has access to, as GitHub lists them for it, and MyReposError makes that list fail
	// with this message on stderr.
	MyRepos      []MyRepo
	MyReposError string
	// FlySignedOut makes the fake fly (FakeWorker) signed out here: fly auth whoami and fly tokens fail, as on a Mac
	// with no fly login; fly sprites keep-awake on the worker still works.
	FlySignedOut bool
	// SSHConfig is the ssh config file the server reaches workers with (ssh -F), such as a testworker container's.
	SSHConfig string
	// WorkerTmuxSocket is the tmux socket (tmux -L) jobs on a worker run on; empty: a socket of the test's own with
	// FakeWorker, code-factory's default otherwise.
	WorkerTmuxSocket string
	// LinuxBuild builds code-factory for Linux on this CPU (amd64 or arm64) beside the binary under test, as a terminal
	// build has it (make build), so a Linux worker gets it.
	LinuxBuild string
	// Remote is the config's remote block, as JSON; empty: none (remote access off).
	Remote json.RawMessage
	// RemoteIdle is how long remote access keeps a connection idle between requests (-remote-idle); 0: the default.
	RemoteIdle time.Duration
	// Clones are the repositories the fake gh's repo clone clones from, by repo name: a folder. A repo's files on GitHub
	// are those of the commit checked out there.
	Clones map[string]string
}

// Worker is a worker the config names.
type Worker struct {
	Alias          string `json:"alias"`
	SessionsAtOnce int    `json:"sessionsAtOnce"`
	// ImplementersAtOnce is its implementers at once; 0: the default.
	ImplementersAtOnce int `json:"implementersAtOnce,omitempty"`
}

// Forbidden is what the server's own environment holds in every test, none of which a job's `claude` may see:
// API keys and base URLs, the Bedrock and Vertex switches, and the variables of a session started inside Claude
// Code. CLAUDE_CONFIG_DIR is set too: the default account means it unset. CODE_FACTORY_HOOK_TOKEN is a parent job's
// hook token, as when code-factory runs inside a job: a job gets only its own.
var Forbidden = map[string]string{
	"CODE_FACTORY_HOOK_TOKEN":  "parent-job-token",
	"ANTHROPIC_API_KEY":        "sk-ant-test",
	"ANTHROPIC_AUTH_TOKEN":     "test-token",
	"ANTHROPIC_BASE_URL":       "https://proxy.example",
	"AWS_BEARER_TOKEN_BEDROCK": "bedrock-token",
	"CLAUDECODE":               "1",
	"CLAUDE_CODE_USE_BEDROCK":  "1",
	"CLAUDE_CODE_USE_VERTEX":   "1",
	"CLAUDE_CODE_ENTRYPOINT":   "cli",
	"CLAUDE_CODE_SESSION_ID":   "parent-session",
	"CLAUDE_CONFIG_DIR":        "/not/the/default",
}

// Server is a running code-factory and the fakes around it.
type Server struct {
	t         *testing.T
	URL       string // http://127.0.0.1:<port>
	Host      string // 127.0.0.1:<port>
	Token     string
	ghDir     string
	claudeDir string
	Stdout    *strings.Builder
	Tmux      *tmux.Tmux // the server's private tmux (tmux -L)
	PluginDir string     // the plugin it passes to claude
	Dir       string     // its -dir: token and state file
	// ConfigPath is its -config file, which may not exist (Options.NoConfig).
	ConfigPath string
	// Home is its HOME (Options.Home). Claude's first-run setup is finished (Onboard) in it, in each account's config
	// folder that is there at the start, and in the fake worker's home, unless a .claude.json is there already.
	Home string
	// WorkerHome is the fake worker's home (Options.FakeWorker), and WorkerTmux its tmux server.
	WorkerHome string
	WorkerTmux *tmux.Tmux
	workerCLI  []string // the workers CLI's flags that reach the fake worker as the server does

	argv   []string // the code-factory command line, and its environment, for Restart
	env    []string
	cmd    *exec.Cmd // the running process, nil once killed
	cancel context.CancelFunc
	stderr *strings.Builder

	tmuxBreaks string // the folder that says how the breakable tmux's calls break (Options.BreakableTmux)
}

// MacName is what the Mac a server or a CLI under test runs on is called (scutil --get ComputerName), with the
// harness's folder of fakes (Binary's) first on PATH, as Start has it.
const MacName = "Büro Mac mini"

var (
	buildOnce sync.Once
	binDir    string
	buildErr  error
)

// Main runs a package's tests and removes the built binaries afterwards.
func Main(m interface{ Run() int }) {
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

func build(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		root, err := moduleRoot()
		if err != nil {
			buildErr = err
			return
		}
		binDir, err = os.MkdirTemp("", "code-factory-test-bin-")
		if err != nil {
			buildErr = err
			return
		}
		for out, pkg := range map[string]string{"code-factory": "./cmd/code-factory", "gh": "./internal/testharness/fakegh",
			"claude": "./internal/testharness/fakeclaude", "osascript": "./internal/testharness/fakeosascript"} {
			cmd := exec.Command("go", "build", "-o", filepath.Join(binDir, out), pkg)
			cmd.Dir = root
			if b, err := cmd.CombinedOutput(); err != nil {
				buildErr = fmt.Errorf("go build %s: %v\n%s", pkg, err, b)
				return
			}
		}
		// The fake worker's login Keychain is open: on a macOS host the readiness check runs security there, and the
		// host's own would look for a Keychain under the fake worker's home, find none, and read it as locked.
		if err := os.WriteFile(filepath.Join(binDir, "security"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			buildErr = err
			return
		}
		// The Mac is called MacName, never what this machine is. scutil's other answers are the host's own.
		scutil := "#!/bin/sh\nif [ \"$*\" = '--get ComputerName' ]; then echo '" + MacName + "'; exit 0; fi\nexec /usr/sbin/scutil \"$@\"\n"
		if err := os.WriteFile(filepath.Join(binDir, "scutil"), []byte(scutil), 0o755); err != nil {
			buildErr = err
			return
		}
		// These two are written here, once, as every test shares binDir: written again by a later test, they could be
		// mid-write as another test's server runs them (on Linux, "text file busy").
		// fly, here and on the worker, is a fake, never this machine's own: it is signed in, mints
		// fm2_harness, and logs its token and arguments to <WorkerHome>/../fly.log (Server.FlyLog).
		if err := os.WriteFile(filepath.Join(binDir, "fly"), []byte(fakeFly), 0o700); err != nil {
			buildErr = err
			return
		}
		// So is sudo, which always needs a password there: nothing on the fake worker runs as this machine's root.
		if err := os.WriteFile(filepath.Join(binDir, "sudo"), []byte("#!/bin/sh\necho 'sudo: a password is required' >&2\nexit 1\n"), 0o700); err != nil {
			buildErr = err
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binDir
}

// Binary is the built code-factory binary, for a test that runs one of its subcommands itself.
func Binary(t *testing.T) string {
	t.Helper()
	return filepath.Join(build(t), "code-factory")
}

// UseFakesHere has this process find the harness's fakes first on PATH too, its gh answering as s's Options say: for a
// test that asks a server in process, where one of its own can't be reached, as from a remote device. The environment is
// the whole process's, so the test is Serial.
func (s *Server) UseFakesHere() {
	s.t.Helper()
	s.t.Setenv("PATH", filepath.Dir(Binary(s.t))+string(os.PathListSeparator)+os.Getenv("PATH"))
	s.t.Setenv("FAKE_GH_DIR", s.ghDir)
	github.Refresh() // this process may remember another server's gh
}

func moduleRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return "", err
	}
	return filepath.Dir(strings.TrimSpace(string(out))), nil
}

var linkLine = regexp.MustCompile(`(http://127\.0\.0\.1:(\d+))/#token=([0-9a-f]+)`)

var sockets atomic.Int64

// tempDir is t.TempDir for a server's folders and its repos' checkouts. A process the test started can still be
// writing there as the test ends (a fake claude a pane ran, which outlives the pane), and t.TempDir's removal then
// fails the test with "directory not empty". So a cleanup registered after it, which runs before that removal and
// after the cleanups that stop the server and its tmux, removes the folder itself, trying again for up to 5 s.
func tempDir(t *testing.T) string {
	dir := t.TempDir()
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		for os.RemoveAll(dir) != nil && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
	})
	return dir
}

// killTmux ends the tmux server on socket sock and waits (up to 5 s) for its panes' processes to exit. kill-server
// returns before they have: a shell still exiting writes its history into the test's home, and the test's TempDir,
// removed next, then isn't empty ("directory not empty"), which happened with the tests running in parallel.
func killTmux(sock string) {
	out, _ := exec.Command("tmux", "-L", sock, "list-panes", "-a", "-F", "#{pane_pid}").Output()
	_ = exec.Command("tmux", "-L", sock, "kill-server").Run()
	deadline := time.Now().Add(5 * time.Second)
	for _, f := range strings.Fields(string(out)) {
		pid, err := strconv.Atoi(f)
		if err != nil {
			continue
		}
		for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// parallel holds the tests Parallel has made parallel, as a test may start more than one server and t.Parallel
// panics when called twice, and those Serial keeps serial.
var parallel sync.Map

// Parallel is t.Parallel for a test that may also start a server (Start makes its test parallel itself): it can be
// called any number of times for the same test. A test calls it first, so that what it does before it starts a
// server (a repo to clone, a config) runs beside the other tests too.
func Parallel(t *testing.T) {
	t.Helper()
	if _, again := parallel.LoadOrStore(t, true); !again {
		t.Parallel()
	}
}

// Serial keeps a test that starts a server serial: Start then doesn't make it parallel, and it runs before its package's
// parallel tests, with none of them beside it. It is for a test that times the server, which their load would slow. It
// keeps out no other load: go test ./... runs other packages' tests at the same time. A test that only has to show that
// the server doesn't wait for GitHub needs no clock, and so no Serial: it holds gh's answers (HoldGh).
func Serial(t *testing.T) {
	parallel.Store(t, true)
}

// Start runs code-factory on a free loopback port with a fake gh and a fake claude first on PATH and a tmux server of
// its own, and stops them when the test ends. It makes the test parallel (TryStart says why). The tmux server and its windows outlive the code-factory process (as
// real sessions outlive a crash) until the test ends.
func Start(t *testing.T, o Options) *Server {
	t.Helper()
	s, err := TryStart(t, o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TryStart is Start for a server that may refuse to start: it returns why (what it printed on stderr as it exited)
// instead of failing the test.
func TryStart(t *testing.T, o Options) (*Server, error) {
	t.Helper()
	// Every server is a process of its own, with its own port, tmux socket and folders, so the tests that start one run
	// in parallel: one at a time they were most of the Go suite's time. What a test does before this runs alone, first,
	// unless it called Parallel itself; a test can't call t.Setenv after it (t.Setenv panics in a parallel test), and
	// one that called Serial stays serial.
	Parallel(t)
	testenv.RequireTmux(t)
	bin := build(t)
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := tempDir(t)
	ghDir := filepath.Join(dir, "gh")
	claudeDir := filepath.Join(dir, "claude")
	stateDir := filepath.Join(dir, "state")
	for _, d := range []string{ghDir, claudeDir, stateDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	api := serveGitHub(ghDir)
	t.Cleanup(api.Close)
	if err := fakegithub.ServeAt(ghDir, api.URL); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(ghDir, "issues.json"), map[string]any{"issues": o.Issues, "failures": o.GhFailures, "me": o.Me, "myTeams": o.MyTeams, "teamsError": o.TeamsError, "labels": o.Labels,
		"graphqlErrors": o.GraphQLErrors, "pulls": o.Pulls, "delayMs": o.GhDelay.Milliseconds(), "clones": o.Clones,
		"workerSignedOut": o.WorkerGhSignedOut, "workerExpired": o.WorkerGhExpired,
		"workerTokens": o.WorkerTokens, "permissions": o.Permissions, "repoNames": o.RepoNames, "archived": o.Archived,
		"myRepos": o.MyRepos, "myReposError": o.MyReposError})
	for name, body := range map[string]string{"auth.json": o.Auth, "worker-auth.json": o.WorkerAuth} {
		if body != "" {
			if err := os.WriteFile(filepath.Join(claudeDir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	cfg := filepath.Join(dir, "config.json")
	switch {
	case o.NoConfig:
	case o.ConfigBytes != nil:
		if err := os.WriteFile(cfg, o.ConfigBytes, 0o600); err != nil {
			t.Fatal(err)
		}
	default:
		c := map[string]any{"repos": o.Repos, "accounts": o.Accounts, "workers": o.Workers}
		if o.Remote != nil {
			c["remote"] = o.Remote
		}
		if o.MachineImplementers != 0 {
			c["machineImplementersAtOnce"] = o.MachineImplementers
		}
		if o.DefaultModel != "" {
			c["defaultModel"] = o.DefaultModel
		}
		writeJSON(t, cfg, c)
	}
	sock := fmt.Sprintf("cf-harness-%d-%d", os.Getpid(), sockets.Add(1))
	refresh := o.Refresh
	if refresh == 0 {
		refresh = Refresh
	}
	screenCheck := o.ScreenCheck
	if screenCheck == 0 {
		screenCheck = ScreenCheck
	}
	t.Cleanup(func() { killTmux(sock) })
	plugin := filepath.Join(root, "plugin")

	s := &Server{t: t, ghDir: ghDir, claudeDir: claudeDir, Stdout: &strings.Builder{}, Dir: stateDir, PluginDir: plugin,
		ConfigPath: cfg, Tmux: &tmux.Tmux{Bin: "tmux", Socket: sock}}
	listen := o.Listen
	if listen == "" {
		listen = "127.0.0.1:0"
	}
	s.argv = []string{filepath.Join(bin, "code-factory"), "-config", cfg, "-dir", stateDir, "-listen", listen,
		"-remote-bind", "127.0.0.1", // remote access, when a test's config turns it on, on loopback only
		"-tmux-socket", sock, "-screen-check", screenCheck.String(), "-refresh", refresh.String(),
		fmt.Sprintf("-choose-folder=%t", o.ChooseFolder)}
	if o.TmuxLimit > 0 {
		s.argv = append(s.argv, "-tmux-limit", o.TmuxLimit.String())
	}
	if o.TmuxLate > 0 {
		s.argv = append(s.argv, "-tmux-late", o.TmuxLate.String())
	}
	if o.SlowRecovery > 0 {
		s.argv = append(s.argv, "-slow-recovery", o.SlowRecovery.String())
	}
	if o.RemoteIdle != 0 {
		s.argv = append(s.argv, "-remote-idle", o.RemoteIdle.String())
	}
	if o.EmbeddedPlugin {
		p, err := cfplugin.Folder(stateDir, cfplugin.Dev)
		if err != nil {
			t.Fatal(err)
		}
		s.PluginDir = p
	} else {
		s.argv = append(s.argv, "-plugin", plugin)
	}
	s.env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_GH_DIR="+ghDir,
		"FAKE_CLAUDE_DIR="+claudeDir, "FAKE_OSASCRIPT_DIR="+claudeDir)
	if o.BreakableTmux {
		s.tmuxBreaks = filepath.Join(dir, "tmux-breaks")
		wrap := filepath.Join(dir, "tmux-bin")
		breakableTmux(t, wrap, s.tmuxBreaks)
		s.env = append(s.env, "PATH="+wrap+string(os.PathListSeparator)+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	if o.LinuxBuild != "" {
		linuxBuild(t, bin, o.LinuxBuild)
	}
	workerSock := o.WorkerTmuxSocket
	if o.FakeWorker {
		if workerSock == "" {
			workerSock = sock + "-worker"
		}
		s.WorkerHome = filepath.Join(dir, "worker", "home")
		if err := os.MkdirAll(s.WorkerHome, 0o700); err != nil {
			t.Fatal(err)
		}
		if real, err := filepath.EvalSymlinks(s.WorkerHome); err == nil {
			s.WorkerHome = real
		}
		fake := filepath.Join(dir, "worker", "ssh")
		if err := os.WriteFile(fake, []byte(fakeSSH), 0o700); err != nil {
			t.Fatal(err)
		}
		// The worker's node is a fake at the plugin's engines.node, so the worker is ready whatever node this
		// machine has (a CI runner's is older): the readiness check reads only its version.
		nodeDir := filepath.Join(dir, "worker", "node")
		if err := os.MkdirAll(nodeDir, 0o700); err != nil {
			t.Fatal(err)
		}
		nodeScript := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v" + cfplugin.NodeMinimum() + "; exit 0; fi\necho \"fake node: only --version\" >&2\nexit 1\n"
		if err := os.WriteFile(filepath.Join(nodeDir, "node"), []byte(nodeScript), 0o700); err != nil {
			t.Fatal(err)
		}
		// The worker's tools are the fakes: none of this machine's own (Homebrew's gh, ~/.local/bin's claude).
		s.workerCLI = []string{"-ssh", fake, "-worker-path", bin + string(os.PathListSeparator) + nodeDir}
		s.argv = append(s.argv, s.workerCLI...)
		s.env = append(s.env, "FAKE_WORKER_HOME="+s.WorkerHome)
		if o.OldSSH {
			s.env = append(s.env, "FAKE_SSH_KEX=curve25519-sha256")
		}
		if o.WorkerHostname != "" {
			s.env = append(s.env, "FAKE_WORKER_HOSTNAME="+o.WorkerHostname)
		}
		if o.WorkerUser != "" {
			s.env = append(s.env, "FAKE_WORKER_USER="+o.WorkerUser)
		}
		s.env = append(s.env, "SPRITE_TOKEN=") // a Sprites token of the user's own is never used
		if o.FlySignedOut {
			s.env = append(s.env, "FAKE_FLY_SIGNED_OUT=1")
		}
	}
	if workerSock != "" {
		s.argv = append(s.argv, "-worker-tmux-socket", workerSock)
		s.WorkerTmux = &tmux.Tmux{Bin: "tmux", Socket: workerSock}
		t.Cleanup(func() { killTmux(workerSock) })
	}
	if o.SSHConfig != "" {
		s.argv = append(s.argv, "-ssh-config", o.SSHConfig)
		s.workerCLI = append(s.workerCLI, "-ssh-config", o.SSHConfig) // the CLI writes code-factory's ssh config as the app does
	}
	for k, v := range Forbidden {
		s.env = append(s.env, k+"="+v)
	}
	s.Home = o.Home
	if s.Home == "" {
		s.Home = filepath.Join(dir, "home")
		if err := os.MkdirAll(s.Home, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.env = append(s.env, "HOME="+s.Home)
	onboard(t, s.Home)
	leadToClones(t, s.Home, o.Clones)
	for _, a := range o.Accounts {
		if fi, err := os.Stat(a.ConfigDir); err == nil && fi.IsDir() {
			onboard(t, a.ConfigDir)
		}
	}
	if s.WorkerHome != "" {
		onboard(t, s.WorkerHome)
	}
	t.Cleanup(s.Kill)
	return s, s.launch()
}

// serveGitHub serves the fake GitHub for the world in ghDir. It is on the IPv6 loopback address where there is one: the
// ports its connections take are then none that Docker could give a test worker, on 127.0.0.1, as other tests run.
func serveGitHub(ghDir string) *httptest.Server {
	api := httptest.NewUnstartedServer(fakegithub.Handler(ghDir))
	if l, err := net.Listen("tcp", "[::1]:0"); err == nil {
		_ = api.Listener.Close()
		api.Listener = l
	}
	api.Start()
	return api
}

// leadToClones has git on the Mac, whose home folder is home, find each repo in clones at its folder when it is asked for
// its address on GitHub, by the global git config; one that is there already is left alone. The .git makes the match
// longer than the one in the clone's own config, which would win otherwise (machine's cloneOverHTTPS).
func leadToClones(t *testing.T, home string, clones map[string]string) {
	file := filepath.Join(home, ".gitconfig")
	if _, err := os.Lstat(file); err == nil || len(clones) == 0 {
		return
	}
	var b strings.Builder
	for repo, folder := range clones {
		fmt.Fprintf(&b, "[url %q]\n\tinsteadOf = https://github.com/%s.git\n", folder, repo)
	}
	if err := os.WriteFile(file, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Onboarded is a .claude.json whose first-run setup is finished (hasCompletedOnboarding), as claude leaves it once
// it has run in a terminal; NotOnboarded is one straight after claude auth login, before that.
const (
	Onboarded    = `{"hasCompletedOnboarding": true, "theme": "dark"}`
	NotOnboarded = `{"numStartups": 0}`
)

// onboard writes an Onboarded .claude.json in dir (a HOME, or a named account's config folder) unless one is there.
func onboard(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, ".claude.json")
	if _, err := os.Stat(path); err == nil {
		return
	}
	if err := os.WriteFile(path, []byte(Onboarded), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Workers runs `code-factory workers args…` (the CLI) with the server's environment, config and folder, reaching the
// fake worker as the server does (Options.FakeWorker), and returns its exit code and what it printed.
func (s *Server) Workers(args ...string) (int, string) {
	s.t.Helper()
	cmd := exec.Command(s.argv[0], append(append([]string{"workers"}, args...), append([]string{"-dir", s.Dir, "-config", s.ConfigPath}, s.workerCLI...)...)...)
	cmd.Env = s.env
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return exit.ExitCode(), string(out)
	case err != nil:
		s.t.Fatalf("code-factory workers %s: %v", strings.Join(args, " "), err)
	}
	return 0, string(out)
}

// Confirm confirms the remote access change that waits, as you would with `code-factory remote confirm`.
func (s *Server) Confirm() {
	s.t.Helper()
	cmd := exec.Command(s.argv[0], "remote", "confirm", "-dir", s.Dir, "-config", s.ConfigPath)
	cmd.Env, cmd.Stdin = s.env, strings.NewReader("y\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("code-factory remote confirm: %v\n%s", err, out)
	}
}

// fakeSSH is the fake worker's ssh (Options.FakeWorker): it takes ssh's options, refuses forwarding of any kind (an
// option that turns it off, as code-factory's own connections carry, is taken), and
// runs the command here with /bin/sh, as a worker's login shell would, in $FAKE_WORKER_HOME as HOME. While
// <WorkerHome>/../down exists (Server.WorkerDown) it doesn't get through, as with a worker that dropped off, and while
// <WorkerHome>/../refuse does (Server.WorkerRefuses) the worker refuses its session with the words in it, a line in ../refused.log for each.
// While the Mac's certificate is the one in <WorkerHome>/../revoked (Server.RevokeWorkerCertificate), or
// <WorkerHome>/../closes exists (Server.WorkerCloses), the worker closes each connection once signed in. A cloud worker's
// connection signs in as it is tried (LogLevel=VERBOSE, workers' tryConnection): one tried before its certificate was revoked still takes the
// commands sent on it, though each try here makes another. With -v it
// names the algorithms it negotiated as ssh does: current ones, but for the key exchange in <WorkerHome>/../kex
// (Server.WorkerKex). While <WorkerHome>/../full exists (Server.WorkerReadsFail), a command that makes a temporary file fails.
//
// It refuses a command as a Fly Sprite's SSH side does, which checks its quotes before running it: a backslash escapes what
// comes after it, in single quotes too, where a shell takes it as it is, and quotes left open are an invalid_command. Tried
// on a real Sprite (#368): echo 'a\' is refused, and echo 'a\' 'b\' runs.
const fakeSSH = `#!/bin/sh
echo "$*" >> "$FAKE_WORKER_HOME/../ssh.log"
tries=
while [ $# -gt 0 ]; do
	case "$1" in
	-G) echo "hostname ${FAKE_WORKER_HOSTNAME:-localhost}"; [ -n "$FAKE_WORKER_USER" ] && echo "user $FAKE_WORKER_USER"; exit 0 ;;
	-Q) echo "${FAKE_SSH_KEX:-mlkem768x25519-sha256}"; exit 0 ;;
	-R*|-L*|-D*|-W*) echo "fake ssh: forwarding refused" >&2; exit 255 ;;
	-o) case "$2" in
		ForwardAgent=no|ForwardX11=no|ClearAllForwardings=yes) ;;
		LogLevel=VERBOSE) tries=1 ;;
		*[Ff]orward*) echo "fake ssh: forwarding refused" >&2; exit 255 ;;
		esac; shift 2 ;;
	-F) cert="${2%/*}/cloud_worker_key-cert.pub"; shift 2 ;;
	-p|-i|-l|-S|-O|-E|-c|-b|-J) shift 2 ;;
	--) shift; break ;;
	-v) verbose=1; shift ;;
	-*) shift ;;
	*) break ;;
	esac
done
shift
if [ -e "$FAKE_WORKER_HOME/../down" ]; then echo "ssh: connect to host localhost port 22: Connection refused" >&2; exit 255; fi
if [ -e "$FAKE_WORKER_HOME/../closes" ] || { cmp -s "$FAKE_WORKER_HOME/../revoked" "$cert" &&
	{ [ -n "$tries" ] || ! cmp -s "$FAKE_WORKER_HOME/../signed-in" "$cert"; }; }; then
	echo "mux_client_request_session: read from master failed: Broken pipe" >&2
	echo "Failed to connect to new control master" >&2
	exit 255
fi
if [ -n "$tries" ] && [ -n "$cert" ]; then
	cp "$cert" "$FAKE_WORKER_HOME/../signed-in.$$" && mv "$FAKE_WORKER_HOME/../signed-in.$$" "$FAKE_WORKER_HOME/../signed-in"
fi 2>/dev/null
if [ -e "$FAKE_WORKER_HOME/../refuse" ]; then
	echo refused >> "$FAKE_WORKER_HOME/../refused.log"
	cat "$FAKE_WORKER_HOME/../refuse" >&2
	exit 1
fi
if [ -n "$verbose" ]; then
	echo "debug1: kex: algorithm: $(cat "$FAKE_WORKER_HOME/../kex" 2>/dev/null || echo curve25519-sha256)" >&2
	echo "debug1: kex: host key algorithm: ssh-ed25519" >&2
	echo "debug1: kex: server->client cipher: aes128-gcm@openssh.com MAC: <implicit> compression: none" >&2
	echo "debug1: kex: client->server cipher: aes128-gcm@openssh.com MAC: <implicit> compression: none" >&2
fi
if ! printf '%s\n' "$*" | LC_ALL=C awk '{
	n = length($0)
	for (i = 1; i <= n; i++) {
		c = substr($0, i, 1)
		if (c == "\\") i++
		else if (open == "" && (c == "\"" || c == "\047")) open = c
		else if (c == open) open = ""
	}
} END { exit open != "" }'; then
	echo "SSH exec failed: invalid_command" >&2
	exit 1
fi
if [ -e "$FAKE_WORKER_HOME/../full" ]; then
	case "$*" in *mktemp*) echo "mktemp: No space left on device" >&2; exit 1 ;; esac
fi
HOME="$FAKE_WORKER_HOME"; FAKE_ON_WORKER=1; export HOME FAKE_ON_WORKER
cd "$HOME" || exit 255
exec /bin/sh -c "$*"
`

// fakeFly is fly with a fake worker (Options.FakeWorker), on this machine's PATH and the worker's.
const fakeFly = `#!/bin/sh
echo "$SPRITE_TOKEN $*" >> "$FAKE_WORKER_HOME/../fly.log"
case "$1" in auth|tokens) [ -n "$FAKE_FLY_SIGNED_OUT" ] && exit 1 ;; esac
case "$1" in tokens) [ -e "$FAKE_WORKER_HOME/../fly-no-tokens" ] && { echo "Error: no token" >&2; exit 1; }; echo fm2_harness ;; esac
exit 0
`

// FlyLog is every call of the fake fly so far (Options.FakeWorker), each as its SPRITE_TOKEN and its arguments.
// The last newline alone is trimmed: a call with no token starts with a space, on the first line too.
func (s *Server) FlyLog() []string {
	b, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "fly.log"))
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// FlyMintsNoTokens makes the fake fly, though signed in, fail to mint a token, or mint them again (Options.FakeWorker).
func (s *Server) FlyMintsNoTokens(fails bool) {
	s.t.Helper()
	file := filepath.Join(s.WorkerHome, "..", "fly-no-tokens")
	err := os.Remove(file)
	if fails {
		err = os.WriteFile(file, nil, 0o600)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

var (
	linuxMu    sync.Mutex
	linuxBuilt = map[string]bool{}
)

// linuxBuild builds code-factory for linux/arch into bin/workers/linux-<arch>/code-factory, once per test process.
func linuxBuild(t *testing.T, bin, arch string) {
	t.Helper()
	linuxMu.Lock()
	defer linuxMu.Unlock()
	if linuxBuilt[arch] {
		return
	}
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(bin, "workers", "linux-"+arch, "code-factory"), "./cmd/code-factory")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build for linux/%s: %v\n%s", arch, err, b)
	}
	linuxBuilt[arch] = true
}

// Kill ends the code-factory process at once (SIGKILL, as a crash would), leaving its tmux server, state file and
// the fakes' worlds as they are. Restart starts it again.
func (s *Server) Kill() {
	if s.cancel == nil {
		return
	}
	s.cancel()
	_ = s.cmd.Wait()
	if s.t.Failed() {
		s.t.Logf("code-factory stderr:\n%s", s.stderr.String())
	}
	s.cancel, s.cmd = nil, nil
}

// KillAndLog kills the code-factory process (Kill) and returns what it wrote on stderr: its log.
func (s *Server) KillAndLog() string {
	s.Kill()
	return s.stderr.String()
}

// WorkerKex sets the key exchange connections to the fake worker negotiate from now on (Options.FakeWorker).
func (s *Server) WorkerKex(name string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.WorkerHome, "..", "kex"), []byte(name+"\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// WorkerDown makes the fake worker unreachable (down) or reachable again: ssh to it fails as when the network drops,
// while its sessions and their hooks carry on there (Options.FakeWorker).
func (s *Server) WorkerDown(down bool) {
	s.t.Helper()
	f := filepath.Join(s.WorkerHome, "..", "down")
	if !down {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			s.t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// WorkerReadsFail makes the reads of what the fake worker's jobs do fail there, as on a full disk, or work again: the
// worker still answers (Options.FakeWorker).
func (s *Server) WorkerReadsFail(fail bool) {
	s.t.Helper()
	f := filepath.Join(s.WorkerHome, "..", "full")
	var err error
	if fail {
		err = os.WriteFile(f, nil, 0o600)
	} else {
		err = os.Remove(f)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// WorkerRefuses makes the fake worker refuse every SSH session, as a cloud worker's rate limit does, or take them again:
// ssh says so on stderr and exits with 1, and the command never runs (Options.FakeWorker).
func (s *Server) WorkerRefuses(refuse bool) {
	s.t.Helper()
	s.refuse(refuse, "SSH session rejected: rate_limited")
}

// RevokeWorkerCertificate makes the fake worker, a cloud worker, take the certificate the Mac has now as its host takes one
// whose token was revoked: it closes each connection made with it once signed in, and ssh says only that. The next
// certificate is good (Options.FakeWorker).
func (s *Server) RevokeWorkerCertificate() {
	s.t.Helper()
	cert, err := os.ReadFile(filepath.Join(s.Dir, "cloud_worker_key-cert.pub"))
	if err == nil {
		err = os.WriteFile(filepath.Join(s.WorkerHome, "..", "revoked"), cert, 0o600)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// WorkerCloses makes the fake worker close every connection once signed in, whatever the Mac's certificate
// (Options.FakeWorker).
func (s *Server) WorkerCloses() {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.WorkerHome, "..", "closes"), nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// FlySpendLimit is what Fly says of a Sprite stopped at its spend limit.
const FlySpendLimit = "This Sprite reached its spend limit of $2.00 for December 2026, so it is stopped. To start it now, " +
	"an org admin can raise the limit above this month's spend, or remove the limit. Otherwise, it can start again on January 1."

// WorkerAtSpendLimit is WorkerRefuses for a Sprite that Fly stopped at its spend limit, or started again.
func (s *Server) WorkerAtSpendLimit(stopped bool) {
	s.t.Helper()
	s.refuse(stopped, "SSH exec failed: "+FlySpendLimit)
}

// refuse has the fake worker's ssh say says in place of running anything, or run its commands again.
func (s *Server) refuse(refuse bool, says string) {
	s.t.Helper()
	f := filepath.Join(s.WorkerHome, "..", "refuse")
	if !refuse {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			s.t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(f, []byte(says+"\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// Restart kills the code-factory process if it is running and starts it again on the same folder, config, tmux
// server and fakes. It listens on a new port: URL, Host and Token are the new process's.
func (s *Server) Restart() {
	s.t.Helper()
	if err := s.TryRestart(); err != nil {
		s.t.Fatal(err)
	}
}

// TryRestart is Restart for a server that may refuse to start again: it returns why.
func (s *Server) TryRestart() error {
	s.t.Helper()
	s.Kill()
	return s.launch()
}

// launch starts the code-factory process and waits for the link it prints; an error is its exit, with its stderr.
func (s *Server) launch() error {
	t := s.t
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, s.argv[0], s.argv[1:]...)
	cmd.Env = s.env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := &strings.Builder{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	s.cmd, s.cancel, s.stderr = cmd, cancel, stderr
	found, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		sc := bufio.NewScanner(stdout)
		once := sync.Once{}
		for sc.Scan() {
			line := sc.Text()
			s.Stdout.WriteString(line + "\n")
			if m := linkLine.FindStringSubmatch(line); m != nil {
				once.Do(func() {
					s.URL, s.Host, s.Token = m[1], "127.0.0.1:"+m[2], m[3]
					close(found)
				})
			}
		}
	}()
	select {
	case <-found:
		return nil
	case <-exited:
		select {
		case <-found:
			return nil
		default:
		}
		err := cmd.Wait()
		cancel()
		s.cancel, s.cmd = nil, nil
		return fmt.Errorf("code-factory exited (%v) with no link; stderr:\n%s", err, stderr.String())
	case <-time.After(30 * time.Second):
		t.Fatalf("code-factory printed no link; stderr:\n%s", stderr.String())
		return nil
	}
}

// Request is a request to the server as the page sends it: the token, and the server's own Host. Change it
// before Do to send something else.
func (s *Server) Request(method, path string, body io.Reader) *http.Request {
	r, err := http.NewRequest(method, s.URL+path, body)
	if err != nil {
		s.t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+s.Token)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}

// Do sends r and returns the status and body.
func (s *Server) Do(r *http.Request) (int, []byte) {
	s.t.Helper()
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// GetJSON fetches path as the page does and decodes its answer into v, failing the test unless it is 200. The state
// (/api/state) is fetched again until no repo's queue is being read for the first time, as the page's next polls
// would: a test sees each repo's queue (StateNow is the state as it is at once).
func (s *Server) GetJSON(path string, v any) {
	s.t.Helper()
	b := s.getOK(path)
	if path == "/api/state" {
		for deadline := time.Now().Add(waitLimit); firstReads(b); {
			if time.Now().After(deadline) {
				s.t.Fatalf("GET %s: a repo's queue was still being read after %v: %s", path, waitLimit, b)
			}
			time.Sleep(20 * time.Millisecond)
			b = s.getOK(path)
		}
	}
	if err := json.Unmarshal(b, v); err != nil {
		s.t.Fatalf("GET %s: %v in %s", path, err, b)
	}
}

// StateNow fetches /api/state once and decodes it into v, a repo's queue still being read included.
func (s *Server) StateNow(v any) {
	s.t.Helper()
	if err := json.Unmarshal(s.getOK("/api/state"), v); err != nil {
		s.t.Fatalf("GET /api/state: %v", err)
	}
}

func (s *Server) getOK(path string) []byte {
	s.t.Helper()
	code, b := s.Do(s.Request("GET", path, nil))
	if code != http.StatusOK {
		s.t.Fatalf("GET %s: %d %s", path, code, b)
	}
	return b
}

// firstReads says whether a state has a repo whose queue is being read for the first time.
func firstReads(state []byte) bool {
	var st struct {
		Repos []struct {
			QueueReading bool `json:"queueReading"`
		} `json:"repos"`
	}
	_ = json.Unmarshal(state, &st)
	for _, r := range st.Repos {
		if r.QueueReading {
			return true
		}
	}
	return false
}

// Calls is every call GitHub got so far, each as gh's arguments: a read made over HTTP is the gh api call that makes the
// same one, once however many pages it has. gh's own calls that reach no repo (its token, say) are among them.
func (s *Server) Calls() [][]string { return s.ghCalls("calls.jsonl") }

// GhRuns is every gh process started so far, on the Mac or a worker, by its arguments: Calls without the reads made over HTTP.
func (s *Server) GhRuns() [][]string { return s.ghCalls("runs.jsonl") }

func (s *Server) ghCalls(file string) [][]string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.ghDir, file))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	var calls [][]string
	for line := range strings.Lines(string(b)) {
		if !strings.HasSuffix(line, "\n") {
			break // gh is still writing it
		}
		var c []string
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			s.t.Fatal(err)
		}
		calls = append(calls, c)
	}
	return calls
}

// Post sends body as JSON to path, as the page does, and returns the status and body.
func (s *Server) Post(path, body string) (int, []byte) {
	s.t.Helper()
	r := s.Request("POST", path, strings.NewReader(body))
	r.Header.Set("Origin", s.URL)
	return s.Do(r)
}

// ClaudeCall is one call the fake claude got: its arguments, environment and folder.
type ClaudeCall struct {
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
	Dir  string            `json:"dir"`
}

// ClaudeRuns is every session the fake claude was started as, so far.
func (s *Server) ClaudeRuns() []ClaudeCall { return s.claudeCalls("runs.jsonl") }

// AuthChecks is every sign-in check before a job so far: the `claude auth status` calls run in a repo's folder.
// The server's own account checks (for the page and Auto's login pause) run in its -dir and are AccountChecks.
func (s *Server) AuthChecks() []ClaudeCall { return s.authCalls(false) }

// AccountChecks is every `claude auth status` the server ran to show an account and check its login.
func (s *Server) AccountChecks() []ClaudeCall { return s.authCalls(true) }

func (s *Server) authCalls(account bool) []ClaudeCall {
	own, _ := filepath.EvalSymlinks(s.Dir)
	var out []ClaudeCall
	for _, c := range s.claudeCalls("auth.jsonl") {
		d, _ := filepath.EvalSymlinks(c.Dir)
		if (d == own) == account {
			out = append(out, c)
		}
	}
	return out
}

// Typed is what was typed into the fake claude session with this id, line by line.
func (s *Server) Typed(sessionID string) []string {
	b, _ := os.ReadFile(filepath.Join(s.claudeDir, "typed-"+sessionID+".txt"))
	return strings.Fields(strings.TrimSpace(string(b)))
}

func (s *Server) claudeCalls(file string) []ClaudeCall {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.claudeDir, file))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	// The fake claude may be writing a line as it is read: only complete lines (ending in a newline) count.
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		b = b[:i+1]
	} else {
		b = nil
	}
	var calls []ClaudeCall
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var c ClaudeCall
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			s.t.Fatal(err)
		}
		calls = append(calls, c)
	}
	return calls
}

// waitLimit is how long the harness waits for something to happen before it fails the test. It is long, so that a busy
// machine doesn't fail one: a wait ends as soon as the thing has happened.
const waitLimit = 60 * time.Second

// WaitFor polls until ok, or fails the test after about 60 seconds (waitLimit). A context that ok uses must outlast that.
func (s *Server) WaitFor(what string, ok func() bool) {
	s.t.Helper()
	for deadline := time.Now().Add(waitLimit); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			s.t.Fatalf("timed out after %v waiting for %s", waitLimit, what)
		}
	}
}

// GitRepo is a new git repository with one commit on main, as a repo's checkout. Its folder is a tempDir: a job
// Auto starts as the test ends can still be writing there.
func GitRepo(t *testing.T) string {
	t.Helper()
	dir := tempDir(t)
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "start"},
	} {
		cmd := exec.Command("git", a...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, b)
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// AddIssue puts a new issue in the fake gh's repo, as someone labelling work in GitHub would.
func (s *Server) AddIssue(repo string, is Issue) {
	s.t.Helper()
	defer s.lockWorld()()
	p := filepath.Join(s.ghDir, "issues.json")
	b, err := os.ReadFile(p)
	if err != nil {
		s.t.Fatal(err)
	}
	var w map[string]json.RawMessage
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	var issues map[string][]Issue
	if err := json.Unmarshal(w["issues"], &issues); err != nil {
		s.t.Fatal(err)
	}
	issues[repo] = append(issues[repo], is)
	if w["issues"], err = json.Marshal(issues); err != nil {
		s.t.Fatal(err)
	}
	// The fake gh may be reading it right now: replace it whole.
	tmp := p + ".new"
	writeJSON(s.t, tmp, w)
	if err := os.Rename(tmp, p); err != nil {
		s.t.Fatal(err)
	}
}

// FakeSSH writes the fake worker's ssh (Options.FakeWorker's) to a folder of the test's own and points it at a home
// of its own, for a test that reaches the fake worker without a server, such as the jobs' spool reader's. It returns
// the ssh binary and the worker's home; the test can't run in parallel, as the fake reads its home from the
// environment.
func FakeSSH(t *testing.T) (bin, home string) {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	home = filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	bin = filepath.Join(dir, "ssh")
	if err := os.WriteFile(bin, []byte(fakeSSH), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_WORKER_HOME", home)
	return bin, home
}
