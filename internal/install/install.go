// Package install runs a worker's install plan (workers.InstallPlan) over its SSH connection: the commands the operator
// was shown and clicked to run, one after the other, their output kept as it comes. One runs per worker at a time. It
// takes a plan's ID only, and the plan is made again from a fresh check before anything runs: one with another ID means
// the machine changed since. When it ends, however it does, the worker is checked again.
package install

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const (
	// DefaultTimeout is how long an install's commands may run in all.
	DefaultTimeout = 30 * time.Minute
	// endLimit is how long a command told to end has to say it did, before its connection is cut.
	endLimit = 8 * time.Second
	// waitLimit is the most a Cancel or a Close waits for one: a connection cut, and its folder's removal.
	waitLimit = 20 * time.Second
	// keepOutput is how much of the end of a command's output is kept.
	keepOutput = 16 << 10
)

var (
	// ErrChanged is a Start whose plan isn't the one the machine needs now.
	ErrChanged = errors.New("what this machine needs has changed since these commands were shown, so nothing was run: look at them again")
	// ErrClosed is a Start after Close (code-factory shutting down).
	ErrClosed = errors.New("Code Factory is shutting down")
)

// Manager runs the installs, one per worker.
type Manager struct {
	// Cmd runs a script on a worker over its connection (workers.SSH.Cmd).
	Cmd func(ctx context.Context, worker, script string, tty bool) *exec.Cmd
	// Stopped is what is said of a worker that is stopped at its spend limit (workers.SSH.Stopped); nil: what
	// sshrefusal.Error.Stopped says.
	Stopped func(worker string, refused sshrefusal.Error) string
	// Use asks for the worker for a run (uses.Uses.Begin), which has it until end is called: once the worker was checked
	// again. An error is why it can't have it. nil: every run gets it.
	Use func(worker string) (end func(), err error)
	// Worker is which worker an alias is now (uses.Uses.Now): one added again under it has none of the old one's runs.
	Worker uses.Now
	// Plan checks the worker now and makes the plan the operator's choice asks for: nil when there is nothing to run, or
	// it isn't Code Factory's to run there.
	Plan func(ctx context.Context, worker string, choice workers.InstallChoice) (*workers.InstallPlan, error)
	// Secret is what a command that reads the display token (InstallCommand.DisplayToken) gets on its standard input, asked
	// for as it starts; nil: no plan has one.
	Secret func(worker string) (string, error)
	// OnStart is told that a plan is about to run; an error runs nothing. nil: nobody is.
	OnStart func(worker string, choice workers.InstallChoice) error
	// OnEnded checks the worker again: its commands have ended.
	OnEnded func(worker string)
	// Missing are the tools that check found missing (workers.Readiness.ToolsMissing); nil: it isn't asked.
	Missing func(worker string) []string
	// Timeout is how long an install's commands may run in all; 0: DefaultTimeout.
	Timeout time.Duration
	// Folder is the folder under the worker's home that the commands run in, one per Manager; "": workers.InstallDir.
	Folder string
	// What is what a run is called in what it says of itself; "": the install.
	What string

	mu     sync.Mutex
	runs   map[uses.Worker]*run
	closed bool
}

type run struct {
	on      uses.Worker // where it runs
	st      workers.Install
	out     [][]byte // each command's output, as it came
	runs    []workers.InstallCommand
	why     string        // why it was told to end; "" while it wasn't
	stop    chan struct{} // closed to end it
	stopped chan struct{} // closed once none of its commands runs
	done    chan struct{} // closed once it has ended and the worker was checked again
	endUse  func()        // gives the worker back (Manager.Use)
	secret  string        // what a command of its got on its standard input: never shown
}

func (m *Manager) folder() string { return cmp.Or(m.Folder, workers.InstallDir) }

func (m *Manager) what() string { return cmp.Or(m.What, "the install") }

func live(p workers.InstallPhase) bool {
	return p == workers.InstallStarting || p == workers.InstallRunning || p == workers.InstallChecking
}

// Start runs the worker's plan with this ID, or returns the install under way there. It answers once the worker was
// checked: ErrChanged when the plan it needs now is another. choice is what the operator chose, which the plan is made for.
func (m *Manager) Start(worker, planID string, choice workers.InstallChoice) (workers.Install, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return workers.Install{}, ErrClosed
	}
	on, err := m.Worker.Is(worker)
	if err != nil {
		m.mu.Unlock()
		return workers.Install{}, err
	}
	before := m.runs[on]
	if before != nil && live(before.st.Phase) {
		defer m.mu.Unlock()
		return before.shown(), nil
	}
	endUse := func() {}
	if m.Use != nil {
		if endUse, err = m.Use(worker); err != nil {
			m.mu.Unlock()
			return workers.Install{}, err
		}
	}
	r := &run{on: on, st: workers.Install{Plan: planID, Choice: choice, Phase: workers.InstallStarting}, endUse: endUse,
		stop: make(chan struct{}), stopped: make(chan struct{}), done: make(chan struct{})}
	if m.runs == nil {
		m.runs = map[uses.Worker]*run{}
	}
	m.runs[on] = r
	m.mu.Unlock()

	// Not cut short by a Cancel: a check given up reads as a worker that can't be reached.
	plan, err := m.Plan(context.Background(), worker, choice)
	m.mu.Lock()
	defer m.mu.Unlock()
	runs := plan.Runs()
	if err == nil && (planID == "" || len(runs) == 0 || plan.ID != planID) {
		err = ErrChanged
	}
	if err == nil && r.why != "" {
		err = errors.New(r.why)
	}
	if gone := m.Worker.Gone(on); gone != nil {
		err = gone
	}
	if err == nil && m.OnStart != nil {
		err = m.OnStart(worker, choice)
	}
	if err != nil {
		r.endUse()
		close(r.stopped)
		close(r.done)
		if m.runs[on] == r {
			delete(m.runs, on)
			if before != nil {
				m.runs[on] = before
			}
		}
		return workers.Install{}, err
	}
	for _, c := range runs {
		r.st.Runs = append(r.st.Runs, workers.InstallRun{Tools: c.Tools, Command: c.Command, State: workers.RunWaiting, DisplayToken: c.DisplayToken})
	}
	r.runs, r.out = runs, make([][]byte, len(runs))
	r.st.Phase = workers.InstallRunning
	go m.run(worker, r)
	return r.shown(), nil
}

// run runs r's commands until one fails or it is told to end, and then has the worker checked again.
func (m *Manager) run(worker string, r *run) {
	limit := m.Timeout
	if limit <= 0 {
		limit = DefaultTimeout
	}
	timeout := time.AfterFunc(limit, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		r.end(fmt.Sprintf("%s took longer than %s, so it was stopped", m.what(), limit))
	})
	failed := m.exec(worker, r, -1, workers.InstallStartScript(m.folder()), "")
	for i := 0; failed == "" && i < len(r.out); i++ {
		m.mu.Lock()
		r.st.Runs[i].State = workers.RunRunning
		m.mu.Unlock()
		secret, err := m.secretFor(worker, r, r.runs[i])
		if err != nil {
			failed = err.Error()
		} else {
			failed = m.exec(worker, r, i, workers.InstallScript(m.folder(), r.runs[i]), secret)
		}
		m.mu.Lock()
		r.st.Runs[i].State = workers.RunDone
		if failed != "" {
			r.st.Runs[i].State = workers.RunFailed
		}
		m.mu.Unlock()
	}
	timeout.Stop()
	if !m.Worker.Replaced(r.on) { // or it would remove the folder of another's install
		m.cleanUp(worker)
	}
	m.mu.Lock()
	r.st.Phase, r.st.Error = workers.InstallChecking, failed
	check := !m.closed && m.runs[r.on] == r && !m.Worker.Replaced(r.on) // not of a worker that was removed
	m.mu.Unlock()
	close(r.stopped)
	if check && m.OnEnded != nil {
		m.OnEnded(worker)
	}
	var missing []string
	if check && m.Missing != nil {
		missing = m.Missing(worker)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r.st.Missing = missing
	r.endUse()
	r.st.Phase = workers.InstallDone
	if failed != "" {
		r.st.Phase = workers.InstallFailed
	}
	close(r.done)
}

// secretFor is what c gets on its standard input, "" when it reads nothing, and keeps it out of what r shows from then on.
func (m *Manager) secretFor(worker string, r *run, c workers.InstallCommand) (string, error) {
	if !c.DisplayToken {
		return "", nil
	}
	if m.Secret == nil {
		return "", errors.New("there is no display token to write")
	}
	secret, err := m.Secret(worker)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r.secret = secret
	return secret, nil
}

// exec runs script on the worker for r's command i (-1: none of them), its output going to r, and returns why it failed,
// "" when it didn't. A secret goes first on the script's input (workers.InstallScript). Told to end, it closes the
// script's input, on which the script ends the command there, and cuts the connection only when that isn't answered.
func (m *Manager) exec(worker string, r *run, i int, script, secret string) string {
	m.mu.Lock()
	why := r.why
	m.mu.Unlock()
	if why != "" {
		return why
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := m.Cmd(ctx, worker, sshrefusal.RanScript+script, false)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		} else if err != nil {
			return err
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	w := &output{m: m, r: r, i: i}
	out := &sshrefusal.RanWriter{W: w}
	cmd.Stdout, cmd.Stderr = out, out
	stdin, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return "ssh couldn't be started: " + err.Error()
	}
	if secret != "" {
		_, _ = io.WriteString(stdin, secret+"\n") // a script that didn't get it fails by itself
	}
	ended := make(chan struct{})
	go func() {
		select {
		case <-ended:
			return
		case <-r.stop:
			_ = stdin.Close()
		}
		select {
		case <-ended:
		case <-time.After(endLimit):
			cancel()
		}
	}()
	err = cmd.Wait()
	close(ended)
	out.Flush()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		err = nil // a shared connection's master still holds the output open: the command itself ended well
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		return ""
	}
	if r.why != "" {
		return r.why
	}
	refused, never := sshrefusal.In("", Text(w.said))
	never = never && !out.Ran
	var exit *exec.ExitError
	switch {
	case never && refused.SpendLimit:
		return m.stopped(worker, refused)
	case workers.IsUnreachable(err), never:
		return "the connection to " + worker + " was lost" + after(w.said)
	case i < 0:
		return "its folder on " + worker + " couldn't be made" + after(w.said)
	case errors.As(err, &exit):
		return fmt.Sprintf("%s failed (exit %d)", nameOf(r.runs[i]), exit.ExitCode())
	}
	return nameOf(r.runs[i]) + " failed: " + err.Error()
}

// stopped is Stopped, or without one what it stands for.
func (m *Manager) stopped(worker string, refused sshrefusal.Error) string {
	if m.Stopped != nil {
		return m.Stopped(worker, refused)
	}
	return refused.Stopped(worker)
}

// nameOf is what a failure calls a command: its first line, which says enough of one that writes a whole file. Of the
// operator's own with more lines, whose first may be no more than set -e, it is what it was to install.
func nameOf(c workers.InstallCommand) string {
	l, _, more := strings.Cut(c.Command, "\n")
	if more && len(c.Own) > 0 {
		return "your install command for " + strings.Join(c.Tools, ", ")
	}
	return l
}

// cleanUp removes the install's folder on the worker, if it can be reached: the next install empties it anyway.
func (m *Manager) cleanUp(worker string) {
	ctx, cancel := context.WithTimeout(context.Background(), endLimit)
	defer cancel()
	cmd := m.Cmd(ctx, worker, workers.InstallEndScript(m.folder()), false)
	cmd.WaitDelay = time.Second
	_ = cmd.Run()
}

func after(said []byte) string {
	if s := strings.TrimSpace(Text(said)); s != "" {
		return ": " + s
	}
	return ""
}

// end tells r to end, for why. m.mu is held.
func (r *run) end(why string) {
	if r.why == "" && (r.st.Phase == workers.InstallStarting || r.st.Phase == workers.InstallRunning) {
		r.why = why
		close(r.stop)
	}
}

// shown is r's state for the page, sharing nothing with it. m.mu is held.
func (r *run) shown() workers.Install {
	st := r.st
	st.Runs = make([]workers.InstallRun, len(r.st.Runs))
	for i, c := range r.st.Runs {
		c.Output = Text(r.out[i])
		if r.secret != "" {
			c.Output = strings.ReplaceAll(c.Output, r.secret, "(hidden)")
		}
		st.Runs[i] = c
	}
	return st
}

// at is the worker's run, running or the last one; nil when it had none. m.mu is held.
func (m *Manager) at(worker string) *run {
	on, err := m.Worker.Is(worker)
	if err != nil {
		return nil
	}
	return m.runs[on]
}

// State is the worker's install, running or the last one that ran since code-factory started; its phase is "" when there
// was none.
func (m *Manager) State(worker string) workers.Install {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.at(worker); r != nil {
		return r.shown()
	}
	return workers.Install{Runs: []workers.InstallRun{}}
}

// Cancel ends the worker's install, on the worker too, and returns how it stands once none of its commands runs. One
// whose commands have ended already stands as it is.
func (m *Manager) Cancel(worker string) workers.Install {
	m.mu.Lock()
	r := m.at(worker)
	if r != nil {
		r.end(m.what() + " was canceled")
	}
	m.mu.Unlock()
	if r != nil {
		r.wait()
	}
	return m.State(worker)
}

// Wait waits for the worker's install, if one is under way, and is how it ended.
func (m *Manager) Wait(ctx context.Context, worker string) workers.Install {
	m.mu.Lock()
	r := m.at(worker)
	m.mu.Unlock()
	if r == nil {
		return m.State(worker)
	}
	select {
	case <-r.done:
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return r.shown()
}

// EndOn ends the worker's install and forgets it: it was removed, and one added again under its name may be another
// machine.
func (m *Manager) EndOn(worker string) {
	m.mu.Lock()
	var all []*run
	for on, r := range m.runs {
		if m.Worker.Ends(on, worker) {
			r.end("the worker was removed")
			delete(m.runs, on)
			all = append(all, r)
		}
	}
	m.mu.Unlock()
	for _, r := range all {
		r.wait()
	}
}

// Close ends every install and waits for them; nothing starts after it.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	var all []*run
	for _, r := range m.runs {
		r.end("Code Factory shut down")
		all = append(all, r)
	}
	m.mu.Unlock()
	for _, r := range all {
		r.wait()
	}
}

func (r *run) wait() {
	select {
	case <-r.stopped:
	case <-time.After(waitLimit):
	}
}

// output takes a script's output: the end of it is kept, with the command it is of.
type output struct {
	m    *Manager
	r    *run
	i    int
	said []byte
}

func (o *output) Write(p []byte) (int, error) {
	o.m.mu.Lock()
	defer o.m.mu.Unlock()
	o.said = append(o.said, p...)
	if len(o.said) > keepOutput {
		o.said = append([]byte(nil), o.said[len(o.said)-keepOutput:]...)
	}
	if o.i >= 0 {
		o.r.out[o.i] = o.said
	}
	return len(p), nil
}

// Text is a command's output as plain text: no terminal escapes or control characters, and of a line drawn over itself,
// as a progress bar is, only what it shows last.
func Text(out []byte) string {
	lines := strings.Split(strings.ReplaceAll(login.Strip(strings.ToValidUTF8(string(out), "")), "\r\n", "\n"), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		l = l[strings.LastIndexByte(l, '\r')+1:]
		lines[i] = strings.Map(func(c rune) rune {
			if unicode.IsControl(c) && c != '\t' {
				return -1
			}
			return c
		}, l)
	}
	return strings.Join(lines, "\n")
}
