// Package install runs a worker's install plan (workers.InstallPlan) over its SSH connection: the commands the operator
// was shown and clicked to run, one after the other, their output kept as it comes. One runs per worker at a time. It
// takes a plan's ID only, and the plan is made again from a fresh check before anything runs: one with another ID means
// the machine changed since. When it ends, however it does, the worker is checked again.
package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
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
	// Plan checks the worker now and makes its install plan, with Docker in it when docker is set: nil when nothing is
	// missing, or Docker isn't Code Factory's to install there.
	Plan func(ctx context.Context, worker string, docker bool) (*workers.InstallPlan, error)
	// OnEnded checks the worker again: its commands have ended.
	OnEnded func(worker string)
	// Timeout is how long an install's commands may run in all; 0: DefaultTimeout.
	Timeout time.Duration

	mu     sync.Mutex
	runs   map[string]*run
	closed bool
}

type run struct {
	st      workers.Install
	out     [][]byte // each command's output, as it came
	runs    []workers.InstallCommand
	why     string        // why it was told to end; "" while it wasn't
	stop    chan struct{} // closed to end it
	stopped chan struct{} // closed once none of its commands runs
}

func live(p workers.InstallPhase) bool {
	return p == workers.InstallStarting || p == workers.InstallRunning || p == workers.InstallChecking
}

// Start runs the worker's plan with this ID, or returns the install under way there. It answers once the worker was
// checked: ErrChanged when the plan it needs now is another. docker says the operator chose to have Docker installed: the
// plan is then the one with Docker in it.
func (m *Manager) Start(worker, planID string, docker bool) (workers.Install, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return workers.Install{}, ErrClosed
	}
	before := m.runs[worker]
	if before != nil && live(before.st.Phase) {
		defer m.mu.Unlock()
		return before.shown(), nil
	}
	r := &run{st: workers.Install{Plan: planID, Phase: workers.InstallStarting}, stop: make(chan struct{}), stopped: make(chan struct{})}
	if m.runs == nil {
		m.runs = map[string]*run{}
	}
	m.runs[worker] = r
	m.mu.Unlock()

	// Not cut short by a Cancel: a check given up would be kept as a worker that can't be reached.
	plan, err := m.Plan(context.Background(), worker, docker)
	m.mu.Lock()
	defer m.mu.Unlock()
	runs := plan.Runs()
	if err == nil && (planID == "" || len(runs) == 0 || plan.ID != planID) {
		err = ErrChanged
	}
	if err == nil && r.why != "" {
		err = errors.New(r.why)
	}
	if err != nil {
		close(r.stopped)
		if m.runs[worker] == r {
			delete(m.runs, worker)
			if before != nil {
				m.runs[worker] = before
			}
		}
		return workers.Install{}, err
	}
	for _, c := range runs {
		r.st.Runs = append(r.st.Runs, workers.InstallRun{Tools: c.Tools, Command: c.Command, State: workers.RunWaiting})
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
		r.end(fmt.Sprintf("the install took longer than %s, so it was stopped", limit))
	})
	failed := m.exec(worker, r, -1, workers.InstallStartScript())
	for i := 0; failed == "" && i < len(r.out); i++ {
		m.mu.Lock()
		r.st.Runs[i].State = workers.RunRunning
		m.mu.Unlock()
		failed = m.exec(worker, r, i, workers.InstallScript(r.runs[i]))
		m.mu.Lock()
		r.st.Runs[i].State = workers.RunDone
		if failed != "" {
			r.st.Runs[i].State = workers.RunFailed
		}
		m.mu.Unlock()
	}
	timeout.Stop()
	m.cleanUp(worker)
	m.mu.Lock()
	r.st.Phase, r.st.Error = workers.InstallChecking, failed
	check := !m.closed && m.runs[worker] == r // not of a worker that was removed
	m.mu.Unlock()
	close(r.stopped)
	if check && m.OnEnded != nil {
		m.OnEnded(worker)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r.st.Phase = workers.InstallDone
	if failed != "" {
		r.st.Phase = workers.InstallFailed
	}
}

// exec runs script on the worker for r's command i (-1: none of them), its output going to r, and returns why it failed,
// "" when it didn't. Told to end, it closes the script's input, on which the script ends the command there, and cuts the
// connection only when that isn't answered.
func (m *Manager) exec(worker string, r *run, i int, script string) string {
	m.mu.Lock()
	why := r.why
	m.mu.Unlock()
	if why != "" {
		return why
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := m.Cmd(ctx, worker, script, false)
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
	cmd.Stdout, cmd.Stderr = w, w
	stdin, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return "ssh couldn't be started: " + err.Error()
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
	var exit *exec.ExitError
	switch {
	case workers.IsUnreachable(err):
		return "the connection to " + worker + " was lost" + after(w.said)
	case i < 0:
		return "its folder on " + worker + " couldn't be made" + after(w.said)
	case errors.As(err, &exit):
		return fmt.Sprintf("%s failed (exit %d)", r.st.Runs[i].Command, exit.ExitCode())
	}
	return r.st.Runs[i].Command + " failed: " + err.Error()
}

// cleanUp removes the install's folder on the worker, if it can be reached: the next install empties it anyway.
func (m *Manager) cleanUp(worker string) {
	ctx, cancel := context.WithTimeout(context.Background(), endLimit)
	defer cancel()
	cmd := m.Cmd(ctx, worker, workers.InstallEndScript(), false)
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
		st.Runs[i] = c
	}
	return st
}

// State is the worker's install, running or the last one that ran since code-factory started; its phase is "" when there
// was none.
func (m *Manager) State(worker string) workers.Install {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.runs[worker]; r != nil {
		return r.shown()
	}
	return workers.Install{Runs: []workers.InstallRun{}}
}

// On is whether an install is under way on the worker.
func (m *Manager) On(worker string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.runs[worker]
	return r != nil && live(r.st.Phase)
}

// Cancel ends the worker's install, on the worker too, and returns how it stands once none of its commands runs. One
// whose commands have ended already stands as it is.
func (m *Manager) Cancel(worker string) workers.Install {
	m.mu.Lock()
	r := m.runs[worker]
	if r != nil {
		r.end("the install was canceled")
	}
	m.mu.Unlock()
	if r != nil {
		r.wait()
	}
	return m.State(worker)
}

// EndOn ends the worker's install and forgets it: it was removed, and one added again under its name may be another
// machine.
func (m *Manager) EndOn(worker string) {
	m.mu.Lock()
	r := m.runs[worker]
	if r != nil {
		r.end("the worker was removed")
		delete(m.runs, worker)
	}
	m.mu.Unlock()
	if r != nil {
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
