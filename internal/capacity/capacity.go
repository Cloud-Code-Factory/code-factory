// Package capacity runs capacity tests: code-factory's own workload (workers.BuiltInWork), each copy of which stands for
// one busy implementer, run on a worker or on the Mac itself (mac.go) as 1 copy, then more and more at once (Copies), until
// the machine stops keeping up. What is said of a worker here holds for the Mac too, where its alias is Mac.
// The last number that passed is how many implementers can work there at once, which workers.Split makes sessions and
// implementers of.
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
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// When a test stops: starting points, to be tuned.
const (
	// CopiesPerCPU is the most copies it tries for each CPU, and LeastMost what that is at the least.
	CopiesPerCPU = 1.5
	LeastMost    = 10
	// OneByOne is up to how many copies each round has one more than the last. After that it has about a quarter more: one
	// more at a time would take a machine with many CPUs too long.
	OneByOne = 10
	// LeastAvailable is the part of the machine's memory that must stay available, once what is set aside for sessions
	// (workers.SessionsMemory) is taken off.
	LeastAvailable = 0.15
	// MacLeastAvailable is the same for the Mac, which needs more left: the operator's own apps are open there.
	MacLeastAvailable = 0.25
	// SlowTimes is how many times as long as a single copy a round may take.
	SlowTimes = 1.5
	// slowGrace is added to that, for the connection's own delays.
	slowGrace = time.Second
	// Longest is how long a test may take in all, and cleanUpTime what is kept of it for removing what it made.
	Longest     = 10 * time.Minute
	cleanUpTime = 45 * time.Second
)

const (
	readLimit = 10 * time.Second
	readsLost = 2                // this many reads of the memory that fail in a row stop it
	waitLimit = 40 * time.Second // the most a Cancel or a Close waits
	// removedWait is the most an EndOn waits, which holds up the worker's removal.
	removedWait = 5 * time.Second
)

// ErrClosed is a Start after Close (code-factory shutting down).
var ErrClosed = errors.New("Code Factory is shutting down")

// Machine is what a test needs to know of a worker; 0: not known.
type Machine struct {
	CPUs   int
	Memory int64 // in bytes
	Mac    bool  // it is the Mac, whose suggestion is its own (workers.SuggestMac)
}

// Copies are the numbers of copies a test of m tries, in order: 1 to OneByOne, then about a quarter more each time, up to
// the most. The implementers suggested for the machine in all (workers.Suggest, SuggestMac) are always one of them, so that a test can
// confirm the suggestion.
func Copies(m Machine) []int {
	n := workers.Suggest(m.CPUs, m.Memory)
	if mac := workers.SuggestMac(m.CPUs, m.Memory); m.Mac && mac != nil {
		n = *mac
	}
	suggested := n.Sessions * n.Implementers
	most := max(LeastMost, int(math.Ceil(CopiesPerCPU*float64(m.CPUs))), suggested)
	all := []int{suggested, most}
	for n := 1; n < most; {
		all = append(all, n)
		if n < OneByOne {
			n++
		} else {
			n = (5*n + 1) / 4 // to the nearest
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// Manager runs the capacity tests, one per worker.
type Manager struct {
	// Cmd runs a script on a worker over its connection (workers.SSH.Cmd).
	Cmd func(ctx context.Context, worker, script string, tty bool) *exec.Cmd
	// Stopped is what is said of a worker that is stopped at its spend limit (workers.SSH.Stopped); nil: what
	// sshrefusal.Error.Stopped says.
	Stopped func(worker string, refused sshrefusal.Error) string
	// Read reads the worker's memory (resources.Remotes.Pressure).
	Read func(ctx context.Context, worker string) (resources.Reading, error)
	// Hold asks for the worker for a test (uses.Uses.Begin), which has it until release is called, or says why it can't
	// have it.
	Hold func(worker string) (release func(), err error)
	// Worker is which worker an alias is now (uses.Uses.Now): one added again under it has none of the old one's tests.
	Worker uses.Now
	// Check looks at the worker, held, and says what it has, or why it can't be tested now.
	Check func(ctx context.Context, worker string) (Machine, error)
	// Local is the Mac, which the three above but Hold aren't asked about; nil: it isn't tested.
	Local *Local
	// OnReleased runs once the worker takes jobs again.
	OnReleased func(worker string)
	// Dir is code-factory's folder.
	Dir string

	// For the tests of this package; 0: the constants, and a look at the memory every second.
	Timeout, LookEvery, HeldFor, RetryEvery, GuardStart time.Duration
	// Work is what a copy runs, for tests; its zero value: workers.BuiltInWork.
	Work workers.CapacityWork

	mu      sync.Mutex
	tests   map[uses.Worker]*test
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
	work    workers.CapacityWork // what each copy runs
	copies  []int                // the numbers of copies to try
	began   time.Time            // when the round that runs began; zero while none does
	stopped chan struct{}        // closed once the worker is released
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

// Start tests the worker, or returns the test under way there. It answers once the worker is held and was checked; an error
// means nothing was run.
func (m *Manager) Start(worker string) (workers.CapacityTest, error) {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return workers.CapacityTest{}, ErrClosed
	}
	on, err := m.Worker.Is(worker)
	if err != nil {
		m.mu.Unlock()
		return workers.CapacityTest{}, err
	}
	before := m.tests[on]
	if before != nil && live(before.st.Phase) {
		defer m.mu.Unlock()
		return before.shown(), nil
	}
	t := &test{id: strings.ToLower(rand.Text()[:12]), stopped: make(chan struct{}),
		st: workers.CapacityTest{Phase: workers.CapacityStarting}}
	if t.work = m.Work; t.work.Script == "" {
		t.work = workers.BuiltInWork()
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	if m.tests == nil {
		m.tests = map[uses.Worker]*test{}
	}
	m.tests[on] = t
	m.mu.Unlock()

	release, err := m.Hold(worker)
	if err == nil {
		// Not cut short by a Cancel: a check given up reads as a worker that can't be reached.
		var machine Machine
		if machine, err = m.check(context.Background(), worker); err == nil {
			t.copies = Copies(machine)
			err = m.remember(worker, t.id) // before anything of it is made there
		}
		if gone := m.Worker.Gone(on); gone != nil {
			m.forget(worker, t.id)
			err = gone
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
		if m.tests[on] == t {
			delete(m.tests, on)
			if before != nil {
				m.tests[on] = before
			}
		}
		return workers.CapacityTest{}, err
	}
	if t.st.Stopped == "" {
		t.st.Phase = workers.CapacityRunning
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
		slog.Warn("a capacity test's end wasn't heard from its worker: looking again", "worker", name(worker))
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
	slog.Info("a capacity test ended", "worker", name(worker), "why", t.st.Stopped, "rounds", len(t.st.Rounds), "error", t.st.Error)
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

// measure copies the workload to the worker, and then runs more and more copies of it until t is told to stop.
func (m *Manager) measure(worker string, t *test) {
	if said, err := m.sh(t.ctx, worker, workers.CapacityPutScript(t.id), strings.NewReader(t.work.Script), nil); err != nil {
		m.stop(t, workers.StopError, "its workload couldn't be copied there"+why(said, err))
		return
	}
	var limit time.Duration
	for _, n := range t.copies {
		took, ok := m.round(worker, t, n, limit)
		if !ok {
			return
		}
		if n == 1 {
			limit = time.Duration(SlowTimes*float64(took)) + slowGrace
		}
	}
	m.stop(t, workers.StopMost, "")
}

// round runs n copies at once and returns how long the slowest took to do its work; false once the test is told to stop,
// which a copy that fails, too little memory, and a round longer than limit (0: none) do. A round whose copies the memory
// has no room for isn't started.
func (m *Manager) round(worker string, t *test, n int, limit time.Duration) (time.Duration, bool) {
	// Decided here once, for all of them: copies that each looked would all see the same free memory.
	lost := 0
	for t.ctx.Err() == nil && !m.look(worker, t, n, false, &lost) {
	}
	m.mu.Lock()
	if t.st.Stopped != "" {
		m.mu.Unlock()
		return 0, false
	}
	t.st.Rounds = append(t.st.Rounds, workers.CapacityRound{Copies: n})
	m.mu.Unlock()

	// The copies hold their memory until this input ends.
	input, release, err := os.Pipe()
	if err != nil {
		m.stop(t, workers.StopError, "its copies couldn't be started: "+err.Error())
		return 0, false
	}
	defer input.Close()
	defer release.Close()
	ctx, cancel := context.WithCancel(t.ctx)
	defer cancel()
	var looks sync.WaitGroup // at the memory as the copies run
	var slow *time.Timer
	var began time.Time
	var took time.Duration
	left, failed, code := n, 0, 0
	said, err := m.sh(ctx, worker, workers.CapacityRunScript(t.id, t.work, n), input, func(line string) {
		if line == workers.CapacityStarted && began.IsZero() {
			began = time.Now()
			m.mu.Lock()
			if t.st.Stopped == "" {
				t.began = began
			}
			m.mu.Unlock()
			if limit > 0 {
				slow = time.AfterFunc(limit, func() { m.stop(t, workers.StopSlow, "") })
			}
			looks.Go(func() { m.watch(ctx, worker, t, n) })
			return
		}
		var copy, rc int
		if _, err := fmt.Sscanf(line, "%d %d", &copy, &rc); err != nil || began.IsZero() {
			return
		}
		if rc != 0 {
			if failed == 0 {
				failed, code = copy, rc
				cancel()
			}
			return
		}
		if left--; left == 0 {
			took = time.Since(began)
			if slow != nil {
				slow.Stop()
			}
			m.mu.Lock()
			t.settle()
			m.mu.Unlock()
			looks.Go(func() {
				// Once more, as all of them hold their memory: no round passes without that reading.
				for lost := 0; t.ctx.Err() == nil && !m.look(worker, t, n, true, &lost); {
				}
				_ = release.Close()
			})
		}
	})
	if slow != nil {
		slow.Stop()
	}
	switch {
	case failed > 0:
		m.failed(worker, t, failed, code)
	case t.ctx.Err() != nil:
	case left > 0:
		m.stop(t, workers.StopError, "its copies couldn't be run there"+why(said, err))
	}
	cancel()
	looks.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.st.Stopped != "" {
		return 0, false
	}
	t.st.Rounds[len(t.st.Rounds)-1].Passed = true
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

// watch looks at the worker's memory as n copies run, at least once, until ctx ends.
func (m *Manager) watch(ctx context.Context, worker string, t *test, n int) {
	for lost := 0; ; {
		m.look(worker, t, n, true, &lost)
		select {
		case <-ctx.Done():
			return
		case <-time.After(or(m.LookEvery, time.Second)):
		}
	}
}

// look reads the worker's memory once, and stops t when n copies leave too little; false when it couldn't be read. What
// copies that aren't started will take counts too; once they are, it is part of what is in use. lost counts the reads that
// failed in a row: readsLost stop t too, as a machine out of memory may be too slow to answer.
func (m *Manager) look(worker string, t *test, n int, started bool, lost *int) bool {
	ctx, cancel := context.WithTimeout(t.ctx, readLimit)
	defer cancel()
	r, err := m.read(ctx, worker)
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
	if t.st.Stopped != "" {
		return true
	}
	available := r.MemoryTotal - r.MemoryUsed - workers.SessionsMemory(n)
	if started {
		round := &t.st.Rounds[len(t.st.Rounds)-1]
		round.MemoryUsed, round.MemoryTotal = max(round.MemoryUsed, r.MemoryUsed), r.MemoryTotal
	} else {
		available -= int64(n) * t.work.Memory
	}
	switch {
	case float64(available) < leastAvailable(worker)*float64(r.MemoryTotal):
		t.stop(workers.StopMemory, "")
	case r.Pressure == resources.PressureWarn, r.Pressure == resources.PressureCritical:
		t.stop(workers.StopPressure, "")
	}
	if !started && t.st.Stopped != "" {
		t.st.NotStarted = n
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
	cmd := m.cmd(ctx, worker, script)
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
func (m *Manager) sh(ctx context.Context, worker, script string, input io.Reader, line func(string)) (string, error) {
	cmd := m.command(ctx, worker, script)
	var said tail
	cmd.Stdin, cmd.Stderr = input, &said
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

// at is the worker's test, running or the last one, and where it is kept; nil when it had none. m.mu is held.
func (m *Manager) at(worker string) (uses.Worker, *test) {
	on, err := m.Worker.Is(worker)
	if err != nil {
		return on, nil
	}
	return on, m.tests[on]
}

// State is the worker's test, running or the last one that ran since code-factory started and wasn't dismissed; its phase
// is "" when there is none.
func (m *Manager) State(worker string) workers.CapacityTest {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, t := m.at(worker); t != nil {
		return t.shown()
	}
	return workers.CapacityTest{Rounds: []workers.CapacityRound{}}
}

// Dismiss forgets the worker's last test, with what it suggests. One under way stays.
func (m *Manager) Dismiss(worker string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if on, t := m.at(worker); t != nil && !live(t.st.Phase) {
		delete(m.tests, on)
	}
}

// Cancel ends the worker's test, on the worker too, and returns how it stands once nothing of it is left there.
func (m *Manager) Cancel(worker string) workers.CapacityTest {
	m.mu.Lock()
	_, t := m.at(worker)
	if t != nil {
		t.stop(workers.StopCanceled, "")
	}
	m.mu.Unlock()
	if t != nil {
		t.wait(waitLimit)
	}
	return m.State(worker)
}

// EndOn ends the worker's test and forgets it: it was removed, and one added again under its name may be another machine.
// It waits only a little for a worker that doesn't answer: the guard there removes the test by itself once it hears nothing.
func (m *Manager) EndOn(worker string) {
	m.mu.Lock()
	old := map[uses.Worker]*test{}
	for on, t := range m.tests {
		if m.Worker.Ends(on, worker) {
			t.stop(workers.StopCanceled, "")
			old[on] = t
		}
	}
	m.mu.Unlock()
	for _, t := range old {
		t.wait(removedWait)
	}
	// Read before the tests are: one added again under the alias may start its own meanwhile, which is left alone.
	ids := m.remembered()[worker]
	m.mu.Lock()
	for on := range old {
		delete(m.tests, on)
	}
	for on, t := range m.tests {
		if on.Alias == worker {
			ids = slices.DeleteFunc(ids, func(id string) bool { return id == t.id })
		}
	}
	m.mu.Unlock()
	if len(ids) > 0 {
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
