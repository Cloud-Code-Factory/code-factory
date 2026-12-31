// Package login signs an account in from the console: it runs `claude auth login` for the account's config folder,
// with no window and no terminal, and keeps what the page shows of it: the sign-in link claude prints, and how it
// ended. A code claude.ai shows (a sign-in finished on another device) goes to the process's stdin. One login runs
// per config folder at a time; a second Sign in for the folder rejoins it. A login may also run on a worker,
// over its ssh connection, for the account's folder there: logins are kept apart by worker and folder. A Manager with
// GitHub set runs workers' GitHub sign-ins the same way (`gh auth login`), one per worker.
package login

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// Phase is where a login stands.
type Phase string

const (
	Starting Phase = "starting" // claude runs; no sign-in link yet
	Waiting  Phase = "waiting"  // the link is known: the sign-in is finished in a browser, or with a code
	Checking Phase = "checking" // claude exited signed in; OnSignedIn checks the account
	Done     Phase = "done"     // claude exited signed in, and the account was checked
	Failed   Phase = "failed"   // it exited otherwise, was canceled, or ran out of time; Error says which
)

// Default timeouts: the whole login, and the wait for its sign-in link.
const (
	DefaultTimeout     = 10 * time.Minute
	DefaultLinkTimeout = time.Minute
	// DefaultGitHubTimeout ends a GitHub sign-in just before GitHub's one-time code expires, at 15 minutes.
	DefaultGitHubTimeout = 14 * time.Minute
	// DefaultTokenTimeout is how long a GitHub sign-in with a token may run: nobody has to do anything meanwhile.
	DefaultTokenTimeout = time.Minute
)

// GitHubDeviceURL is where GitHub's one-time code is entered. It is fixed here, never read from what the worker says: a
// worker can't send the operator to a page of its own.
const GitHubDeviceURL = "https://github.com/login/device"

// Target is the config folder a login signs in: on this machine (Worker ""), or on the worker Worker, where
// ConfigDir is the folder as the worker has it: "" the default account, ~/… under the worker's home, or a full path.
type Target struct {
	Worker    string
	ConfigDir string
}

// Running is whether the login's claude still runs.
func (s State) Running() bool { return s.Phase == Starting || s.Phase == Waiting }

// ended is whether the login is over for good: done or failed. A checking login's claude has exited, but it isn't.
func (s State) ended() bool { return s.Phase == Done || s.Phase == Failed }

// ErrNotWaiting is a code sent with no login waiting for one in that folder.
var ErrNotWaiting = errors.New("no sign-in is waiting for a code in that config folder: start Sign in again")

// ErrPartialCode is a code that can't be the whole one claude.ai shows: two parts with a # between them.
var ErrPartialCode = errors.New("that isn't the full code: copy all of it, including the # in the middle")

// ErrClosed is a Start after Close (code-factory shutting down).
var ErrClosed = errors.New("Code Factory is shutting down")

// ErrNoWorkers is a Start on a worker by a Manager that has no Remote.
var ErrNoWorkers = errors.New("this server signs nothing in on workers")

// ErrUnderWay is a StartWithToken while another sign-in runs there.
var ErrUnderWay = errors.New("a sign-in is under way there: cancel it first")

// ErrBadToken is a token that can't be one.
var ErrBadToken = errors.New("that isn't a GitHub token")

// Manager runs the logins, one per config folder.
type Manager struct {
	// GitHub says these are workers' GitHub sign-ins: Remote runs `gh auth login`, for a Target with no ConfigDir, and
	// the page shows gh's one-time code, to enter at GitHubDeviceURL, instead of a link claude prints.
	GitHub bool
	Claude func() string // the claude binary (the config's ClaudeBin)
	Env    []string      // the environment to clean (sessions.CleanEnv) and run claude in
	Dir    string        // the folder claude runs in
	// Timeout is how long a login may run in all, LinkTimeout how long claude has to print its link; 0: the defaults.
	Timeout, LinkTimeout time.Duration
	// OnSignedIn runs once a login for the folder ends signed in, before its state says done: the account's check.
	OnSignedIn func(configDir string)
	// Use asks for the machine a login runs on, "" this one (uses.Uses.Begin); the login has it until end is called: once
	// its account or worker was checked again. An error is why it can't have it. nil: every login gets it.
	Use func(worker string) (end func(), err error)
	// Worker is which worker an alias is now (uses.Uses.Now): one added again under it has none of the old one's logins.
	Worker uses.Now
	// Remote is the command that runs `claude auth login` for configDir on the worker: over the worker's ssh
	// connection (workers.SSH.Cmd), after sshrefusal.RanScript, the folder made there when missing, its stdin and output claude's. nil: no login
	// runs on a worker.
	Remote func(ctx context.Context, worker, configDir string) *exec.Cmd
	// RemoteToken is Remote for a GitHub sign-in with a token, which the command reads as its input's first line.
	RemoteToken func(ctx context.Context, worker string) *exec.Cmd
	// Stopped is what is said of a worker that is stopped at its spend limit (workers.SSH.Stopped); nil: what
	// sshrefusal.Error.Stopped says.
	Stopped func(worker string, refused sshrefusal.Error) string
	// OnWorkerSignedIn is OnSignedIn for a login on a worker: the worker's readiness check.
	OnWorkerSignedIn func(worker, configDir string)

	mu     sync.Mutex
	logins map[place]*run
	closed bool
}

// place is what a login signs in: this very worker's config folder, or this machine's.
type place struct {
	worker    uses.Worker
	configDir string
}

// at is t's place, or an error when its worker isn't there any more.
func (m *Manager) at(t Target) (place, error) {
	if t.Worker == "" {
		return place{configDir: t.ConfigDir}, nil
	}
	w, err := m.Worker.Is(t.Worker)
	return place{w, t.ConfigDir}, err
}

// login is the login at t, running or the last one. m.mu is held.
func (m *Manager) login(t Target) (place, *run, bool) {
	at, err := m.at(t)
	if err != nil {
		return at, nil, false
	}
	r, ok := m.logins[at]
	return at, r, ok
}

type run struct {
	st     State
	stdin  io.WriteCloser
	out    []byte
	token  string // the token it signs in with, until it ends: never in st or an error
	why    string // set before the kill: canceled, no link, shutting down
	cancel context.CancelFunc
	endUse func() // gives the machine back (Manager.Use)
	done   chan struct{}
}

// Start starts a login for configDir (created, 0700, when missing), or returns the one running there already.
func (m *Manager) Start(configDir string) (State, error) {
	return m.StartAt(Target{ConfigDir: configDir})
}

// StartAt is Start for a login on this machine or on a worker (t.Worker), through Remote.
func (m *Manager) StartAt(t Target) (State, error) { return m.start(t, "") }

// StartWithToken starts a worker's GitHub sign-in with a token in place of the one-time code. The token goes only to the
// command's input, and is forgotten once the sign-in ends.
func (m *Manager) StartWithToken(t Target, token string) (State, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 1000 || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return State{}, ErrBadToken
	}
	if !m.GitHub || m.RemoteToken == nil || t.Worker == "" {
		return State{}, ErrNoWorkers
	}
	return m.start(t, token)
}

func (m *Manager) start(t Target, token string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return State{}, ErrClosed
	}
	at, err := m.at(t)
	if err != nil {
		return State{}, err
	}
	if r, ok := m.logins[at]; ok && !r.st.ended() {
		if token != "" {
			return State{}, ErrUnderWay
		}
		return r.st, nil
	}
	if t.Worker != "" && m.Remote == nil {
		return State{}, ErrNoWorkers
	}
	endUse := func() {}
	if m.Use != nil {
		if endUse, err = m.Use(t.Worker); err != nil {
			return State{}, err
		}
	}
	started := false
	defer func() {
		if !started {
			endUse()
		}
	}()
	if t.Worker == "" && t.ConfigDir != "" {
		if err := os.MkdirAll(t.ConfigDir, 0o700); err != nil {
			return State{}, fmt.Errorf("creating the config folder: %w", err)
		}
	}
	timeout := m.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
		if m.GitHub {
			timeout = DefaultGitHubTimeout
		}
		if token != "" {
			timeout = DefaultTokenTimeout
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	var cmd *exec.Cmd
	if t.Worker == "" {
		cmd = exec.CommandContext(ctx, m.Claude(), "auth", "login")
		cmd.Env, cmd.Dir = sessions.CleanEnv(m.Env, t.ConfigDir), m.Dir
	} else if token != "" {
		cmd = m.RemoteToken(ctx, t.Worker)
	} else {
		cmd = m.Remote(ctx, t.Worker, t.ConfigDir) // ssh, killed with its group as claude is
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd.Process.Pid) }
	cmd.WaitDelay = 2 * time.Second
	r := &run{st: State{Worker: t.Worker, ConfigDir: t.ConfigDir, Phase: Starting, Token: token != ""}, token: token, cancel: cancel, endUse: endUse, done: make(chan struct{})}
	w := &output{m: m, r: r}
	out := &sshrefusal.RanWriter{W: w}
	cmd.Stdout, cmd.Stderr = out, out
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return State{}, err
	}
	r.stdin = stdin
	if err := cmd.Start(); err != nil {
		cancel()
		return State{}, fmt.Errorf("starting %s: %w", m.command(), err)
	}
	started = true
	if m.logins == nil {
		m.logins = map[place]*run{}
	}
	m.logins[at] = r
	link := m.LinkTimeout
	if link <= 0 {
		link = DefaultLinkTimeout
	}
	noLink := time.AfterFunc(link, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if r.st.Phase == Starting && r.token == "" { // a token's sign-in has no link to wait for
			r.why = fmt.Sprintf("claude gave no sign-in link within %s", link)
			if m.GitHub {
				r.why = fmt.Sprintf("gh gave no one-time code within %s", link)
			}
			r.cancel()
		}
	})
	if token != "" {
		_, _ = io.WriteString(stdin, token+"\n") // a command that is gone already says why itself
	}
	go m.wait(cmd, ctx, r, out, noLink)
	return r.st, nil
}

// stopped is Stopped, or without one what it stands for.
func (m *Manager) stopped(worker string, refused sshrefusal.Error) string {
	if m.Stopped != nil {
		return m.Stopped(worker, refused)
	}
	return refused.Stopped(worker)
}

func (m *Manager) wait(cmd *exec.Cmd, ctx context.Context, r *run, w *sshrefusal.RanWriter, noLink *time.Timer) {
	err := cmd.Wait()
	w.Flush()
	noLink.Stop()
	m.mu.Lock()
	why := r.why
	if why == "" && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		why = "the sign-in timed out"
	}
	r.cancel()
	_ = r.stdin.Close()
	stopped := false // at its spend limit
	if why == "" && r.st.Worker != "" && cmd.ProcessState != nil && !cmd.ProcessState.Success() {
		refused, ok := sshrefusal.In("", Strip(string(r.out)))
		ok = ok && !w.Ran
		if stopped = ok && refused.SpendLimit; stopped {
			why = m.stopped(r.st.Worker, refused)
		} else if ok || cmd.ProcessState.ExitCode() == 255 {
			why = "ssh " + r.st.Worker + " didn't get through" // what ssh said follows
		}
	}
	why = failure(m.command(), err, cmd.ProcessState, why)
	r.st.Code = "" // of no more use
	token := r.token
	r.token = ""
	if why != "" {
		out := Strip(string(r.out))
		if m.GitHub {
			out = ghPrompt.ReplaceAllString(out, "")
		}
		if token != "" {
			out = strings.ReplaceAll(out, token, "[token]")
			if strings.Contains(out, "HTTP 401") {
				why = "GitHub refused the token"
			}
		}
		if last := lastLines(out); last != "" && !stopped {
			why += ": " + last
		}
		r.endUse()
		r.st.Phase, r.st.Error = Failed, why
		m.mu.Unlock()
		close(r.done)
		return
	}
	// claude has exited signed in: no code or Cancel reaches it from here; the account's check runs after.
	r.st.Phase = Checking
	m.mu.Unlock()
	if r.st.Worker == "" && m.OnSignedIn != nil {
		m.OnSignedIn(r.st.ConfigDir)
	}
	if r.st.Worker != "" && m.OnWorkerSignedIn != nil {
		m.OnWorkerSignedIn(r.st.Worker, r.st.ConfigDir)
	}
	m.mu.Lock()
	r.endUse()
	r.st.Phase = Done
	m.mu.Unlock()
	close(r.done)
}

// command is what the logins run, as an error names it.
func (m *Manager) command() string {
	if m.GitHub {
		return "gh auth login"
	}
	return "claude auth login"
}

// failure is why a login whose command exited with Wait's err and state failed, or "" when it signed in: it
// exited 0. That stands even when the timeout or a Cancel fired as it exited, and Wait answers with that. why is the
// reason set for a kill (canceled, no link, timed out), if there was one.
func failure(command string, err error, state *os.ProcessState, why string) string {
	if state != nil && state.Exited() && state.Success() {
		return ""
	}
	if why != "" {
		return why
	}
	if err == nil {
		return command + " failed"
	}
	return command + " failed (" + err.Error() + ")"
}

// killGroup kills the login's process group (claude and whatever it started). A group already gone is
// os.ErrProcessDone, so Wait keeps the exit claude had.
func killGroup(pid int) error {
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return nil
}

// State is the login for configDir, if there has been one since code-factory started.
func (m *Manager) State(configDir string) (State, bool) {
	return m.StateAt(Target{ConfigDir: configDir})
}

// StateAt is State for a login on this machine or on a worker.
func (m *Manager) StateAt(t Target) (State, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, r, ok := m.login(t)
	if !ok {
		return State{Worker: t.Worker, ConfigDir: t.ConfigDir}, false
	}
	return r.st, true
}

// Code types code and Enter into the login waiting in configDir.
func (m *Manager) Code(configDir, code string) error {
	return m.CodeAt(Target{ConfigDir: configDir}, code)
}

// wholeCode is whether code has the shape of the code claude.ai shows: one #, with text on both sides, and no whitespace.
// What the text may be is claude's to say. The console checks the same before it sends one (web/src/SignIn.tsx).
func wholeCode(code string) bool {
	before, after, _ := strings.Cut(code, "#")
	return before != "" && after != "" && !strings.Contains(after, "#") && !strings.ContainsFunc(code, unicode.IsSpace)
}

// CodeAt is Code for a login on this machine or on a worker. One of the wrong shape is refused (ErrPartialCode), with
// nothing typed: claude would ask for it again, where the page can't show it.
func (m *Manager) CodeAt(t Target, code string) error {
	code = strings.TrimSpace(code)
	if !wholeCode(code) {
		return ErrPartialCode
	}
	if len(code) > 2000 || strings.ContainsFunc(code, unicode.IsControl) {
		return errors.New("that isn't a sign-in code")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, r, ok := m.login(t)
	if !ok || !r.st.Running() {
		return ErrNotWaiting
	}
	_, err := io.WriteString(r.stdin, code+"\n")
	return err
}

// Cancel kills the login running in configDir and returns how it ended, once its process is gone. A login whose claude
// exited signed in stays signed in (Cancel answers it as it stands); one that has ended is forgotten.
func (m *Manager) Cancel(configDir string) State { return m.CancelAt(Target{ConfigDir: configDir}) }

// CancelAt is Cancel for a login on this machine or on a worker: on a worker, ssh is killed, and the script on the
// worker kills claude once its input closes (workers.LoginScript).
func (m *Manager) CancelAt(t Target) State {
	m.mu.Lock()
	at, r, ok := m.login(t)
	if !ok {
		m.mu.Unlock()
		return State{Worker: t.Worker, ConfigDir: t.ConfigDir}
	}
	if r.st.Phase == Checking { // claude exited signed in: there is nothing left to cancel
		m.mu.Unlock()
		return r.st
	}
	if !r.st.Running() {
		delete(m.logins, at)
		m.mu.Unlock()
		return r.st
	}
	r.why = "the sign-in was canceled"
	r.cancel()
	m.mu.Unlock()
	waitDone(r)
	m.mu.Lock()
	defer m.mu.Unlock()
	return r.st
}

// CancelOn kills the logins running on the worker, for whichever account, waits for them to end, and forgets every login
// there: it was removed, and one added again under its name may be another machine.
func (m *Manager) CancelOn(worker string) {
	m.mu.Lock()
	var runs []*run
	for at, r := range m.logins {
		if !m.Worker.Ends(at.worker, worker) {
			continue
		}
		if r.st.Running() {
			r.why = "the worker was removed"
			r.cancel()
			runs = append(runs, r)
		}
		delete(m.logins, at)
	}
	m.mu.Unlock()
	for _, r := range runs {
		waitDone(r)
	}
}

// Close kills every login and waits for them to end; nothing starts after it.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	var runs []*run
	for _, r := range m.logins {
		if r.st.Running() {
			r.why = "Code Factory shut down"
			r.cancel()
			runs = append(runs, r)
		}
	}
	m.mu.Unlock()
	for _, r := range runs {
		waitDone(r)
	}
}

func waitDone(r *run) {
	select {
	case <-r.done:
	case <-time.After(10 * time.Second):
	}
}

// output takes the command's output: kept for an error, and read for claude's sign-in link or gh's one-time code.
type output struct {
	m *Manager
	r *run
}

const keepOutput = 16 << 10

func (o *output) Write(p []byte) (int, error) {
	o.m.mu.Lock()
	defer o.m.mu.Unlock()
	o.r.out = append(o.r.out, p...)
	if len(o.r.out) > keepOutput {
		o.r.out = o.r.out[len(o.r.out)-keepOutput:]
	}
	if o.r.st.URL == "" {
		var u, code string
		if !o.m.GitHub {
			u = Link(string(o.r.out))
		} else if code = OneTimeCode(string(o.r.out)); code != "" {
			u = GitHubDeviceURL
		}
		if u != "" {
			o.r.st.URL, o.r.st.Code = u, code
			if o.r.st.Phase == Starting {
				o.r.st.Phase = Waiting
			}
		}
	}
	return len(p), nil
}

var (
	osc8     = regexp.MustCompile(`\x1b\]8;[^;\x07\x1b]*;(https://[^\x07\x1b\s]+)(?:\x07|\x1b\\)`)
	escapes  = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b[@-Z\\-_]`)
	bareLink = regexp.MustCompile(`https://[^\s\x1b]+\s`)
)

var (
	oneTimeCode = regexp.MustCompile(`(?i:one-time code)[^A-Za-z0-9\n]+([A-Z0-9]{4}-[A-Z0-9]{4})\b`)
	// ghPrompt are the lines gh asks with: of no use in an error, once the sign-in is over.
	ghPrompt = regexp.MustCompile(`(?im)^.*(?:one-time code|in your (?:web )?browser).*$`)
)

// OneTimeCode is the code in gh auth login's output so far, which prints "First copy your one-time code: ABCD-1234", or
// "One-time code (ABCD-1234) copied to clipboard" where gh is set to copy it. "" when there is none yet.
func OneTimeCode(out string) string {
	if m := oneTimeCode.FindStringSubmatch(Strip(out)); m != nil {
		return m[1]
	}
	return ""
}

// Link is the sign-in link in claude's output so far: the target of its OSC 8 hyperlink, or else an https link
// standing on its own once the terminal escapes are stripped. "" when there is none yet.
func Link(out string) string {
	if m := osc8.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	if m := bareLink.FindString(Strip(out)); m != "" {
		return strings.TrimSpace(m)
	}
	return ""
}

// Strip is out without its terminal escapes.
func Strip(out string) string {
	return escapes.ReplaceAllString(out, "")
}

// lastLines is the last few lines of the command's output, its escapes stripped (Strip), for an error.
func lastLines(out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimFunc(l, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
		if l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	s := strings.Join(lines, " · ")
	if len(s) > 1000 {
		s = "…" + s[len(s)-1000:]
	}
	return s
}
