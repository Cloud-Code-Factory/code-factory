// Package capacity runs capacity tests: a repo's own build or test command, given by the operator, run on a worker as 1
// copy, then 2 and so on, each in a clone of its own, until the worker stops keeping up. The last number that passed is
// how many implementers can work there at once, which workers.Split makes sessions and implementers of.
//
// The worker takes no job from before the test is checked until nothing of it is left there. A guard on the worker
// (workers.CapacityGuardScript) removes its processes and its folder when it ends, however it does. The test's id is
// saved here before anything of it is made, and forgotten once the guard, or a later look, says it is all gone: so a
// restart of code-factory removes what an interrupted test left.
package capacity

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// When a test stops: starting points, to be tuned.
const (
	// MostCopies is the most copies it tries.
	MostCopies = 10
	// LeastAvailable is the part of the machine's memory that must stay available, once what is set aside for sessions
	// (workers.SessionsMemory) is taken off.
	LeastAvailable = 0.15
	// SlowTimes is how many times as long as a single copy a round may take.
	SlowTimes = 2
	// slowGrace is added to that, for a command so short that a connection's own delays count.
	slowGrace = time.Second
	// Longest is how long a test may take in all, and cleanUpTime what is kept of it for removing what it made.
	Longest     = 30 * time.Minute
	cleanUpTime = 30 * time.Second
)

const (
	readLimit = 10 * time.Second
	readsLost = 2                // this many reads of the memory that fail in a row stop it
	waitLimit = 40 * time.Second // the most a Cancel or a Close waits
	// removedWait is the most an EndOn waits, which holds up the worker's removal, or the CLI's for every worker.
	removedWait = 5 * time.Second
)

// ErrClosed is a Start after Close (code-factory shutting down).
var ErrClosed = errors.New("Code Factory is shutting down")

// Manager runs the capacity tests, one per worker.
type Manager struct {
	// Cmd runs a script on a worker over its connection (workers.SSH.Cmd).
	Cmd func(ctx context.Context, worker, script string, tty bool) *exec.Cmd
	// Read reads the worker's memory (resources.Remotes.Pressure).
	Read func(ctx context.Context, worker string) (resources.Reading, error)
	// Hold keeps jobs and terminals off the worker until release is called, or says why it can't: it has some
	// (jobs.Manager.HoldWorker).
	Hold func(worker string) (release func(), err error)
	// Check says why the worker, held and looked at now, can't have the repo tested on it; nil when it can.
	Check func(ctx context.Context, worker, repo string) error
	// OnReleased runs once the worker takes jobs again.
	OnReleased func(worker string)
	// Dir is code-factory's folder.
	Dir string

	// For the tests of this package; 0: the constants, and a look at the memory every second.
	Timeout, LookEvery, HeldFor, RetryEvery, GuardStart time.Duration

	mu      sync.Mutex
	tests   map[string]*test
	closed  chan struct{} // closed by Close; made by done
	closing bool
	clears  sync.WaitGroup
	fileMu  sync.Mutex
}

type test struct {
	id      string
	st      workers.CapacityTest
	ctx     context.Context // ends when it is told to stop
	cancel  context.CancelFunc
	began   time.Time     // when the round that runs began; zero while none does
	stopped chan struct{} // closed once the worker is released
}

func live(p workers.CapacityPhase) bool { return p != "" && p != workers.CapacityDone }

func or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// done is what Close closes. m.mu is held.
func (m *Manager) done() chan struct{} {
	if m.closed == nil {
		m.closed = make(chan struct{})
	}
	return m.closed
}

// Start tests the worker with repo's command, or returns the test under way there. It answers once the worker is held
// and was checked; an error means nothing was run.
func (m *Manager) Start(worker, repo, command string) (workers.CapacityTest, error) {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return workers.CapacityTest{}, ErrClosed
	}
	before := m.tests[worker]
	if before != nil && live(before.st.Phase) {
		defer m.mu.Unlock()
		return before.shown(), nil
	}
	t := &test{id: strings.ToLower(rand.Text()[:12]), stopped: make(chan struct{}),
		st: workers.CapacityTest{Phase: workers.CapacityStarting, Repo: repo, Command: command}}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	if m.tests == nil {
		m.tests = map[string]*test{}
	}
	m.tests[worker] = t
	m.mu.Unlock()

	release, err := m.Hold(worker)
	if err == nil {
		// Not cut short by a Cancel: a check given up would be kept as a worker that can't be reached.
		if err = m.Check(context.Background(), worker, repo); err == nil {
			err = m.remember(worker, t.id) // before anything of it is made there
		}
		if err != nil {
			release()
			m.released(worker)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		t.cancel()
		close(t.stopped)
		if m.tests[worker] == t {
			delete(m.tests, worker)
			if before != nil {
				m.tests[worker] = before
			}
		}
		return workers.CapacityTest{}, err
	}
	if t.st.Stopped == "" {
		t.st.Phase = workers.CapacityCloning
	}
	go m.run(worker, t, release)
	return t.shown(), nil
}

func (m *Manager) released(worker string) {
	if m.OnReleased != nil {
		m.OnReleased(worker)
	}
}

// run runs t, removes what it made on the worker and gives the worker back.
func (m *Manager) run(worker string, t *test, release func()) {
	limit := time.AfterFunc(or(m.Timeout, Longest-cleanUpTime), func() { m.stop(t, workers.StopTime, "") })
	defer limit.Stop()
	defer t.cancel()
	g := m.guard(worker, t)
	if g.wait(t.ctx) {
		m.measure(worker, t)
	}
	m.mu.Lock()
	t.st.Phase = workers.CapacityEnding
	hard := t.st.Stopped == workers.StopMemory || t.st.Stopped == workers.StopPressure
	m.mu.Unlock()
	gone := g.end(hard)
	if gone {
		m.forget(worker, t.id)
		release()
	} else {
		slog.Warn("a capacity test's end wasn't heard from its worker: looking again", "worker", worker)
		freed := make(chan struct{})
		m.clear(worker, t.id, func() { release(); close(freed) })
		<-freed
	}
	left := !gone && slices.Contains(m.remembered()[worker], t.id)
	m.mu.Lock()
	t.finish()
	if left {
		t.st.Left = "~/" + workers.CapacityDir + "/" + t.id
	}
	slog.Info("a capacity test ended", "worker", worker, "repo", t.st.Repo, "why", t.st.Stopped, "rounds", len(t.st.Rounds), "error", t.st.Error)
	m.mu.Unlock()
	close(t.stopped)
	m.released(worker)
}

// finish works out what t suggests. m.mu is held.
func (t *test) finish() {
	t.st.Phase = workers.CapacityDone
	passed := 0
	for _, r := range t.st.Rounds {
		if r.Passed {
			passed = r.Copies
		}
	}
	if passed > 0 && t.st.Stopped != workers.StopCanceled && t.st.Stopped != workers.StopError {
		n := workers.Split(passed)
		t.st.Suggested = &n
	}
}

// stop ends t's running, for why: the first reason stands.
func (m *Manager) stop(t *test, why workers.CapacityStop, said string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t.stop(why, said)
}

func (t *test) stop(why workers.CapacityStop, said string) {
	if t.st.Stopped != "" || !live(t.st.Phase) || t.st.Phase == workers.CapacityEnding {
		return
	}
	t.st.Stopped, t.st.Error = why, said
	t.settle()
	t.cancel()
}

// settle keeps how long the round that ran took. m.mu is held.
func (t *test) settle() {
	if !t.began.IsZero() && len(t.st.Rounds) > 0 {
		t.st.Rounds[len(t.st.Rounds)-1].Seconds = time.Since(t.began).Seconds()
	}
	t.began = time.Time{}
}

// measure clones the repo, runs the command once to warm the worker's caches, and then runs more and more copies of it
// until t is told to stop.
func (m *Manager) measure(worker string, t *test) {
	if said, err := m.sh(t.ctx, worker, workers.CapacityCloneScript(t.id, t.st.Repo), "", nil); err != nil {
		m.stop(t, workers.StopError, t.st.Repo+" couldn't be cloned there"+why(said, err))
		return
	}
	if _, ok := m.round(worker, t, 1, 0, true); !ok {
		return
	}
	var limit time.Duration
	for n := 1; n <= MostCopies; n++ {
		took, ok := m.round(worker, t, n, limit, false)
		if !ok {
			return
		}
		if n == 1 {
			limit = SlowTimes*took + slowGrace
		}
	}
	m.stop(t, workers.StopMost, "")
}

// round runs n copies at once and returns how long the slowest took; false once the test is told to stop, which a copy
// that fails, too little memory, and a round longer than limit (0: none) do. warm is the first run, which isn't kept.
func (m *Manager) round(worker string, t *test, n int, limit time.Duration, warm bool) (time.Duration, bool) {
	m.mu.Lock()
	t.st.Phase = workers.CapacityRunning
	if warm {
		t.st.Phase = workers.CapacityWarming
	} else if t.st.Stopped == "" {
		t.st.Rounds = append(t.st.Rounds, workers.CapacityRound{Copies: n})
	}
	command := t.st.Command
	m.mu.Unlock()
	// Before anything starts: a machine with too little memory for another copy isn't given one.
	lost := 0
	for t.ctx.Err() == nil && !m.look(worker, t, n, warm, &lost) {
	}
	if t.ctx.Err() != nil {
		return 0, false
	}

	ctx, cancel := context.WithCancel(t.ctx)
	defer cancel()
	var watched chan struct{} // closed once the memory was read as the copies ran and nothing reads it any more
	var slow *time.Timer
	var began time.Time
	var took time.Duration
	left, failed, code := n, 0, 0
	said, err := m.sh(ctx, worker, workers.CapacityRunScript(t.id, n), command, func(line string) {
		if line == workers.CapacityStarted && watched == nil {
			began = time.Now()
			m.mu.Lock()
			if !warm && t.st.Stopped == "" {
				t.began = began
			}
			m.mu.Unlock()
			if limit > 0 {
				slow = time.AfterFunc(limit, func() { m.stop(t, workers.StopSlow, "") })
			}
			watched = make(chan struct{})
			go func() {
				defer close(watched)
				m.watch(ctx, worker, t, n, warm)
			}()
			return
		}
		var copy, rc int
		if _, err := fmt.Sscanf(line, "%d %d", &copy, &rc); err != nil || watched == nil {
			return
		}
		if left--; rc != 0 && failed == 0 {
			failed, code = copy, rc
			cancel()
		}
		if left == 0 {
			took = time.Since(began)
			if slow != nil {
				slow.Stop()
			}
		}
	})
	if slow != nil {
		slow.Stop()
	}
	switch {
	case failed > 0:
		m.failed(worker, t, failed, code)
	case t.ctx.Err() != nil:
	case watched == nil:
		m.stop(t, workers.StopError, "a clone for each copy couldn't be made there"+why(said, err))
	case left > 0:
		m.stop(t, workers.StopError, "its copies couldn't be run there"+why(said, err))
	}
	cancel()
	if watched != nil {
		<-watched
	}
	if t.ctx.Err() == nil {
		// What the command left running, such as a server, isn't the next round's.
		if said, err := m.sh(t.ctx, worker, workers.CapacitySweepScript(t.id), "", nil); err != nil {
			m.stop(t, workers.StopError, "what a copy left running couldn't be ended there"+why(said, err))
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.st.Stopped != "" {
		return 0, false
	}
	if !warm {
		r := &t.st.Rounds[len(t.st.Rounds)-1]
		r.Seconds, r.Passed = took.Seconds(), true
		t.began = time.Time{}
	}
	return took, true
}

// failed stops t for a copy that failed, with what it printed.
func (m *Manager) failed(worker string, t *test, copy, code int) {
	m.mu.Lock()
	if t.st.Stopped != "" { // it failed for being ended
		m.mu.Unlock()
		return
	}
	t.st.Stopped, t.st.ExitCode = workers.StopFailed, code
	t.settle()
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.ctx, readLimit)
	defer cancel()
	cmd := m.command(ctx, worker, workers.CapacityOutputScript(t.id, copy))
	var out tail
	cmd.Stdout = &out
	_ = cmd.Run()
	m.mu.Lock()
	t.st.Output = install.Text(out)
	m.mu.Unlock()
	t.cancel()
}

// watch looks at the worker's memory, at least once, until ctx ends.
func (m *Manager) watch(ctx context.Context, worker string, t *test, n int, warm bool) {
	for lost := 0; ; {
		m.look(worker, t, n, warm, &lost)
		select {
		case <-ctx.Done():
			return
		case <-time.After(or(m.LookEvery, time.Second)):
		}
	}
}

// look reads the worker's memory once, and stops t when n copies leave too little; false when it couldn't be read. lost
// counts the reads that failed in a row: readsLost stop t too, as a machine out of memory may be too slow to answer.
func (m *Manager) look(worker string, t *test, n int, warm bool, lost *int) bool {
	ctx, cancel := context.WithTimeout(t.ctx, readLimit)
	defer cancel()
	r, err := m.Read(ctx, worker)
	if t.ctx.Err() != nil {
		return false
	}
	if err != nil {
		if *lost++; *lost >= readsLost {
			m.stop(t, workers.StopError, "its memory couldn't be read there: "+err.Error())
		}
		return false
	}
	*lost = 0
	m.mu.Lock()
	defer m.mu.Unlock()
	if !warm && t.st.Stopped == "" {
		round := &t.st.Rounds[len(t.st.Rounds)-1]
		round.MemoryUsed, round.MemoryTotal = max(round.MemoryUsed, r.MemoryUsed), r.MemoryTotal
	}
	available := r.MemoryTotal - r.MemoryUsed - workers.SessionsMemory(n)
	switch {
	case float64(available) < LeastAvailable*float64(r.MemoryTotal):
		t.stop(workers.StopMemory, "")
	case r.Pressure == resources.PressureWarn, r.Pressure == resources.PressureCritical:
		t.stop(workers.StopPressure, "")
	}
	return true
}

// why is what a script said on its errors, or else how it failed, to put after what couldn't be done.
func why(said string, err error) string {
	switch {
	case said != "":
		return ": " + said
	case err != nil:
		return ": " + err.Error()
	}
	return ""
}

// command is script on the worker, over a process group of its own here, which ends when ctx does.
func (m *Manager) command(ctx context.Context, worker, script string) *exec.Cmd {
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
	return cmd
}

// sh runs script on the worker with input, gives each line it prints to line, and returns what it said on its errors.
func (m *Manager) sh(ctx context.Context, worker, script, input string, line func(string)) (string, error) {
	cmd := m.command(ctx, worker, script)
	var said tail
	cmd.Stdin, cmd.Stderr = strings.NewReader(input), &said
	if line != nil {
		cmd.Stdout = &lines{each: line}
	}
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		err = nil // a shared connection's master still holds the output open: the script itself ended well
	}
	return strings.TrimSpace(install.Text(said)), err
}

// tail keeps the end of what is written to it.
type tail []byte

func (t *tail) Write(p []byte) (int, error) {
	*t = append(*t, p...)
	if over := len(*t) - workers.CapacityOutput; over > 0 {
		*t = append(tail(nil), (*t)[over:]...)
	}
	return len(p), nil
}

// lines gives each whole line written to it to each. A line too long to be a script's own isn't kept.
type lines struct {
	each func(string)
	part []byte
}

func (l *lines) Write(p []byte) (int, error) {
	l.part = append(l.part, p...)
	for {
		line, rest, ok := bytes.Cut(l.part, []byte("\n"))
		if !ok {
			break
		}
		l.part = rest
		l.each(string(line))
	}
	if len(l.part) > workers.CapacityOutput {
		l.part = nil
	}
	return len(p), nil
}

// shown is t's state for the page, sharing nothing with it. m.mu is held.
func (t *test) shown() workers.CapacityTest {
	st := t.st
	st.Rounds = append([]workers.CapacityRound{}, t.st.Rounds...)
	if !t.began.IsZero() && len(st.Rounds) > 0 {
		st.Rounds[len(st.Rounds)-1].Seconds = time.Since(t.began).Seconds()
	}
	return st
}

// State is the worker's test, running or the last one that ran since code-factory started and wasn't dismissed; its phase
// is "" when there is none.
func (m *Manager) State(worker string) workers.CapacityTest {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.tests[worker]; t != nil {
		return t.shown()
	}
	return workers.CapacityTest{Rounds: []workers.CapacityRound{}}
}

// On is whether a test is under way on the worker.
func (m *Manager) On(worker string) bool { return live(m.State(worker).Phase) }

// Dismiss forgets the worker's last test, with what it suggests. One under way stays.
func (m *Manager) Dismiss(worker string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.tests[worker]; t != nil && !live(t.st.Phase) {
		delete(m.tests, worker)
	}
}

// Cancel ends the worker's test, on the worker too, and returns how it stands once nothing of it is left there.
func (m *Manager) Cancel(worker string) workers.CapacityTest {
	m.cancel(worker, waitLimit)
	return m.State(worker)
}

// cancel ends the worker's test and waits, at most limit, until nothing of it is left there.
func (m *Manager) cancel(worker string, limit time.Duration) {
	m.mu.Lock()
	t := m.tests[worker]
	if t != nil {
		t.stop(workers.StopCanceled, "")
	}
	m.mu.Unlock()
	if t != nil {
		t.wait(limit)
	}
}

// EndOn ends the worker's test and forgets it: it was removed, and one added again under its name may be another machine.
// It waits only a little for a worker that doesn't answer: the guard there removes the test by itself once it hears nothing.
func (m *Manager) EndOn(worker string) {
	m.cancel(worker, removedWait)
	m.mu.Lock()
	delete(m.tests, worker)
	m.mu.Unlock()
	if ids := m.remembered()[worker]; len(ids) > 0 {
		m.forget(worker, ids...)
	}
}

// Close ends every test and waits for them; nothing starts after it. What couldn't be removed waits for Recover.
func (m *Manager) Close() {
	m.mu.Lock()
	var all []*test
	for _, t := range m.tests {
		t.stop(workers.StopCanceled, "")
		all = append(all, t)
	}
	if !m.closing {
		m.closing = true
		close(m.done())
	}
	m.mu.Unlock()
	for _, t := range all {
		t.wait(waitLimit)
	}
	m.clears.Wait()
}

func (t *test) wait(limit time.Duration) {
	select {
	case <-t.stopped:
	case <-time.After(limit):
	}
}
