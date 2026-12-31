package jobs

// A job on a worker (ADR 0007): another machine, reached by its ssh alias over one shared connection, runs the job's
// session; the Mac keeps the job. Its machine (internal/machine) gates its start, makes its worktree and opens
// its window there. Its hooks are commands that append to a spool file there, which the Mac follows
// (ReadSpools): no tunnel, no forwarding.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// TmuxOf is code-factory's tmux server on the machine alias: a worker's, or the Mac's for "".
func (m *Manager) TmuxOf(alias string) *tmux.Tmux {
	if alias == "" || m.Workers == nil {
		return m.Tmux
	}
	return m.workerTmux(alias)
}

// workerTmux is the jobs' tmux server on the worker alias, reached over its shared connection.
func (m *Manager) workerTmux(alias string) *tmux.Tmux {
	ssh := m.Workers
	return &tmux.Tmux{Bin: "tmux", Socket: m.WorkerSocket, Host: alias, Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
		return ssh.Cmd(ctx, alias, script, tty)
	}, Refused: func(err error) { m.noteRefused(alias, err) }}
}

// noteRefused notes that worker alias refused an SSH session: it counts as unreachable, so the background reads leave it
// alone until its backoff is over (Reach). One being removed isn't noted: nothing would try it again.
func (m *Manager) noteRefused(alias string, err error) {
	if _, ok := m.Cfg.Worker(alias); !ok {
		return
	}
	if m.Reach.Note(alias, m.Workers.Unreachable(alias, err)) {
		slog.Warn("a worker refused an SSH session: it is tried again with backoff", "worker", alias, "error", err)
	}
}

// WatchWorkers reads each worker with jobs or terminals on it every interval until ctx ends: what ReadSpools does, and the
// screen checks of its jobs and Claude terminals (checkScreens, checkTerminals), all from one SSH session's answer. A
// worker's SSH side may refuse sessions that come too often, so nothing here opens one for each job. No worker waits on
// another: one still being read is left out of the next round.
func (m *Manager) WatchWorkers(ctx context.Context, every time.Duration) {
	defer m.renewing.Wait() // after the reads, which start them
	var reads sync.WaitGroup
	defer reads.Wait()
	var reading sync.Map
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		order, byWorker := m.askedWorkers()
		for _, alias := range order {
			if _, still := reading.LoadOrStore(alias, true); still {
				continue
			}
			reads.Go(func() {
				defer reading.Delete(alias)
				m.readWorker(ctx, alias, byWorker[alias], 3*every)
			})
		}
	}
}

// screensFresh is how long after a worker's answer came its screens are still gone by: later, as when its hooks took long
// to handle, each is read again. How long the answer took doesn't count, or a slow worker would be asked for each screen
// apart, every round.
const screensFresh = 2 * time.Second

// screens are a worker's panes as one read of it, begun at at and answered at came, found them. The zero value has none.
type screens struct {
	at    time.Time
	came  time.Time
	panes map[string]tmux.PaneRead
}

// pane is the read of pane id; false when there is none, or it is no longer to be gone by: since is when what is known of
// its session last changed.
func (s screens) pane(id string, since time.Time) (tmux.PaneRead, bool) {
	r, ok := s.panes[id]
	return r, ok && since.Before(s.at) && time.Since(s.came) < screensFresh
}

// readWorker is one round of WatchWorkers on worker alias, whose live jobs with a spool are jobs. When the worker answers
// but what it was asked can't be read, as with a full disk there, each screen is read on its own.
func (m *Manager) readWorker(ctx context.Context, alias string, jobs []state.Job, grace time.Duration) {
	jobs = m.asNow(jobs)
	var panes []string
	for _, j := range m.Store.Jobs() {
		if j.Worker == alias && j.Status.Live() && j.Pane != "" {
			panes = append(panes, j.Pane)
		}
	}
	// Those listed before the read alone: one opened since has no window in it, and would seem to have ended.
	terms := slices.DeleteFunc(m.openTerminals(), func(t state.Terminal) bool { return t.Worker != alias })
	for _, t := range terms {
		if t.Kind == state.TermClaude {
			panes = append(panes, t.Pane)
		}
	}
	seen := screens{at: time.Now()}
	c, ok := m.collect(ctx, alias, jobs, panes...)
	if !ok {
		return // its sessions stay as they were until it answers
	}
	seen.panes, seen.came = c.Panes, c.At
	m.checkScreens(ctx, func(a string) bool { return a == alias }, grace, 0, seen)
	if len(terms) == 0 {
		return
	}
	var ws []tmux.Window
	if c.Tmux != nil {
		ws, ok = c.Tmux.Windows, c.Tmux.Server >= 0
	} else {
		ws, ok = m.terminalWindows(ctx, alias)
	}
	if !ok {
		for _, t := range terms {
			if t.Kind == state.TermClaude {
				m.noteRead(window.OfTerminal(t), false)
			}
		}
		return
	}
	for _, t := range m.stillRunning(ctx, terms, ws) {
		if t.Kind == state.TermClaude {
			m.checkTerminal(ctx, t, seen)
		}
	}
}

// asNow is those of jobs that are still live, as they are now: the round before may have handled hooks since they were
// listed, and reading their spools from where they were then would handle those again.
func (m *Manager) asNow(jobs []state.Job) []state.Job {
	var out []state.Job
	for _, j := range jobs {
		if now, ok := m.Store.Job(j.ID); ok && now.Worker == j.Worker && now.Spool != "" && now.Status.Live() {
			out = append(out, now)
		}
	}
	return out
}

// ReadSpools reads what each live job on a worker has added to its spool since the last read, and the worker's usage
// files, and its tmux server (its pid and code-factory's windows there: noteWorkerServer, Unknown), in one round trip
// per worker through its machine (machine.Collect), and handles each hook event as the hook
// listener would (Hook); how far each spool was read is kept on its job, so nothing is handled twice, and nothing
// written while the worker couldn't be reached is lost. A worker that can't be reached is tried again with backoff
// (Reach), and one not yet due another try costs no round trip; once it answers, its hooks fired meanwhile are acted
// on in order, its usage is taken in (takeUsage), and what waited for it is done (catchUp: the windows of jobs
// stopped and blank terminals closed meanwhile).
func (m *Manager) ReadSpools(ctx context.Context) {
	order, byWorker := m.askedWorkers()
	for _, alias := range order {
		m.collect(ctx, alias, byWorker[alias])
	}
}

// askedWorkers is the workers to read, in order, each with its live jobs: those with jobs, or windows of ended ones, or
// blank terminals on them. What is kept of the others is dropped.
func (m *Manager) askedWorkers() (order []string, byWorker map[string][]state.Job) {
	if m.Workers == nil {
		return nil, nil
	}
	m.ForgetLeft()
	byWorker = map[string][]state.Job{}
	for _, j := range m.Store.Jobs() {
		live := j.Worker != "" && j.Spool != "" && j.Status.Live()
		if !live {
			if !window.OfJob(j).Left() {
				continue
			}
			if _, ok := m.Cfg.Worker(j.Worker); !ok {
				continue // being removed (KeepLeft)
			}
		}
		if _, ok := byWorker[j.Worker]; !ok {
			order = append(order, j.Worker)
			byWorker[j.Worker] = nil
		}
		if live {
			byWorker[j.Worker] = append(byWorker[j.Worker], j)
		}
	}
	// A worker with blank terminals on it is caught up with too: its closed ones' windows, and whether it answers.
	for _, t := range m.Store.Terminals() {
		if t.Worker == "" {
			continue
		}
		if _, ok := m.Cfg.Worker(t.Worker); !ok {
			continue
		}
		if _, ok := byWorker[t.Worker]; !ok {
			order = append(order, t.Worker)
			byWorker[t.Worker] = nil
		}
	}
	m.forgetWorkerWindows(order)
	m.Reach.KeepReads(order)
	m.pruneOnReach(byWorker)
	return order, byWorker
}

// pruneOnReach drops what the spool pass keeps by job or worker once nothing needs it: the restart check's wait for
// jobs that no longer run (recoverOnReach; a worker with none left isn't waited on), the full part asked for a job no
// longer live on a worker (wholeParts), and the windows noted ended on a worker no longer asked (endedWindows). asked
// is this pass's workers, each with its live jobs.
func (m *Manager) pruneOnReach(asked map[string][]state.Job) {
	running, live := map[string]bool{}, map[string]bool{}
	for _, j := range m.Store.Jobs() {
		running[j.ID] = Running(j)
	}
	for _, js := range asked {
		for _, j := range js {
			live[j.ID] = true
		}
	}
	m.serversMu.Lock()
	for alias, left := range m.recoverOnReach {
		maps.DeleteFunc(left, func(id string, _ bool) bool { return !running[id] })
		if len(left) == 0 {
			delete(m.recoverOnReach, alias)
		}
	}
	maps.DeleteFunc(m.endedWindows, func(alias string, _ map[string]bool) bool { _, ok := asked[alias]; return !ok })
	m.serversMu.Unlock()
	m.wholeMu.Lock()
	maps.DeleteFunc(m.wholeParts, func(id string, _ bool) bool { return !live[id] })
	m.wholeMu.Unlock()
}

// collect reads the spools of jobs, all live on worker alias, its usage files, its tmux server and panes there (ids), in
// one round trip, and handles what came but the panes, which are the caller's; it is false when the worker couldn't be reached. Then it does what waited for the worker to answer (the restart check's pass over its jobs,
// recoverWorker, and catchUp).
func (m *Manager) collect(ctx context.Context, alias string, jobs []state.Job, panes ...string) (machine.Collected, bool) {
	spools := make([]machine.Spool, len(jobs))
	m.wholeMu.Lock()
	for i, j := range jobs {
		spools[i] = machine.Spool{Path: j.Spool, Read: j.SpoolRead, Whole: m.wholeParts[j.ID]}
	}
	m.wholeMu.Unlock()
	_, _, wasDown := m.Reach.Down(alias)
	c, err := m.machineFor(alias).Collect(ctx, spools, panes...)
	if _, _, down := m.Reach.Down(alias); down != wasDown {
		if down {
			slog.Warn("worker unreachable: its jobs are kept, and caught up with once it is back", "worker", alias, "error", err)
		} else {
			slog.Info("worker reachable again", "worker", alias)
		}
	}
	if errors.Is(err, machine.ErrUnreachable) {
		return c, false
	}
	m.Reach.NoteRead(alias, err)
	if err != nil {
		slog.Warn("reading a worker's spools and usage", "worker", alias, "error", err)
	} else {
		// A server that couldn't be read (-1) says nothing of its windows: an empty list then isn't a session gone. The
		// restart check's wait on the worker ends all the same: an unreadable server isn't a lost one, and the screen
		// check takes its jobs from here.
		if c.Tmux != nil && c.Tmux.Server >= 0 {
			m.noteWorkerServer(alias, c.Tmux.Server)
			m.noteWorkerWindows(alias, c.Tmux.Windows)
			m.noteWorkerPIDs(alias, c.Tmux.PIDs)
			m.recoverWorker(ctx, alias, c.Tmux.Windows)
		} else {
			m.endRecoverOnReach(alias, "its tmux server couldn't be read")
		}
		for i, j := range jobs {
			m.handleGained(ctx, j, c.Spools[i])
		}
		m.takeUsage(alias, c.Usage)
		if len(jobs) > 0 {
			m.renewHold(ctx, alias, c.HoldRefused)
		}
	}
	m.catchUp(ctx, alias)
	return c, true
}

// renewHold gives the Fly Sprite alias, which has live jobs, a new keep-awake token when its last one was refused, as one
// revoked while no job ran there is, once a job started with it (workers.HoldRenewals says when to try). refused is whether the
// read of its jobs just now found it marked so. It goes on beside the reads, as a token source may be slow.
func (m *Manager) renewHold(ctx context.Context, alias string, refused bool) {
	tried := m.Holds.Read(alias, refused)
	if tried == nil {
		return
	}
	m.renewing.Go(func() {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		err := m.Workers.HoldAwake(ctx, alias, m.WorkerSocket)
		tried(err)
		if err != nil {
			slog.Warn("a Fly Sprite's keep-awake token was refused, and it couldn't be given a new one: its jobs pause while the Mac sleeps", "worker", alias, "error", err)
			return
		}
		slog.Info("a Fly Sprite's keep-awake token was refused: it was given a new one", "worker", alias)
	})
}

// handleGained handles what j's spool has gained (machine.Gained), up to a part.
//
// How far the spool was read (SpoolRead) moves only past whole lines handled, so it sits just after a newline, except
// past the start of a line longer than a full part (machine.SpoolPart), which is skipped a part at a time: when the
// spool was read from inside a line (Gained.Mid), what is read up to its end is dropped. A line cut short by a part
// shrunk to share the collect isn't skipped: the job's next collect asks for a full part (wholeParts).
func (m *Manager) handleGained(ctx context.Context, j state.Job, g machine.Gained) {
	out := g.Data
	skipped := 0
	if g.Mid {
		// the rest of a line longer than a part: dropped up to its end
		if i := bytes.IndexByte(out, '\n'); i >= 0 {
			skipped = i + 1
		} else {
			skipped = len(out)
		}
		out = out[skipped:]
	}
	gone := false
	n := handleSpool(out, func(ev HookEvent) error {
		now, ok := m.Store.Job(j.ID)
		if !ok || !now.Started.Equal(j.Started) {
			gone = true // or resumed since the read, which starts past what was read
			return errors.New("the job is gone")
		}
		if err := m.hook(ctx, now, ev); err != nil {
			slog.Error("hook from the spool: read again next time", "job", j.Name, "event", ev.Event, "error", err)
			return err
		}
		return nil
	})
	cut := false
	if rest := out[n:]; int64(len(rest)) >= g.Part && bytes.IndexByte(rest, '\n') < 0 {
		if g.Part >= machine.SpoolPart {
			// a line longer than a part: it could never be read whole, and would hold up every hook after it
			slog.Warn("a job's spool has a line longer than a part: skipped", "job", j.Name, "worker", j.Worker, "part", g.Part)
			n += len(rest)
		} else {
			cut = true // a full part may hold it whole
		}
	}
	m.wholeMu.Lock()
	if cut {
		if m.wholeParts == nil {
			m.wholeParts = map[string]bool{}
		}
		m.wholeParts[j.ID] = true
	} else {
		delete(m.wholeParts, j.ID)
	}
	m.wholeMu.Unlock()
	if gone || skipped+n == 0 {
		return
	}
	read := j.SpoolRead + int64(skipped+n)
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool {
		if !x.Started.Equal(j.Started) {
			return false
		}
		x.SpoolRead = read
		return true
	}); err != nil {
		slog.Error("saving how far a job's spool was read", "job", j.Name, "error", err)
	}
}

// handleSpool hands each whole line of a spool's new part, in order, to handle, and returns how many bytes were
// handled: up to the first line whose handling failed, so it is read again next time rather than lost. A line
// that isn't a hook is skipped; a part line at the end waits for the rest.
func handleSpool(out []byte, handle func(HookEvent) error) int {
	done := 0
	for {
		i := bytes.IndexByte(out[done:], '\n')
		if i < 0 {
			return done
		}
		line := out[done : done+i]
		var ev HookEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			slog.Warn("a job's spool has a line that isn't a hook", "error", err)
		} else if handle(ev) != nil {
			return done
		}
		done += i + 1
	}
}

// errNoWorkers is a start on a worker in a code-factory with no way to reach one.
var errNoWorkers = errors.New("this Code Factory can't reach workers")
