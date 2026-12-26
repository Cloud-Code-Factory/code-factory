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
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// TmuxOf is the tmux server j's window is on: the Mac's, or its worker's.
func (m *Manager) TmuxOf(j state.Job) *tmux.Tmux {
	if j.Worker == "" || m.Workers == nil {
		return m.Tmux
	}
	return m.workerTmux(j.Worker)
}

// TmuxOfWorker is the tmux server of the jobs and blank terminals on the worker alias (workerTmux).
func (m *Manager) TmuxOfWorker(alias string) *tmux.Tmux { return m.workerTmux(alias) }

// workerTmux is the jobs' tmux server on the worker alias, reached over its shared connection.
func (m *Manager) workerTmux(alias string) *tmux.Tmux {
	ssh := m.Workers
	return &tmux.Tmux{Bin: "tmux", Socket: m.WorkerSocket, Host: alias, Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
		return ssh.Cmd(ctx, alias, script, tty)
	}}
}

// WatchSpools follows the spools of the jobs on workers every interval until ctx ends (ReadSpools).
func (m *Manager) WatchSpools(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.ReadSpools(ctx)
		}
	}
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
	if m.Workers == nil {
		return
	}
	byWorker := map[string][]state.Job{}
	var order []string
	for _, j := range m.Store.Jobs() {
		live := j.Worker != "" && j.Spool != "" && j.Status.Live()
		if !live && (j.Worker == "" || j.KillOnReach == "") {
			continue
		}
		if _, ok := byWorker[j.Worker]; !ok {
			order = append(order, j.Worker)
			byWorker[j.Worker] = nil
		}
		if live {
			byWorker[j.Worker] = append(byWorker[j.Worker], j)
		}
	}
	// A worker with blank terminals on it is caught up with too: its closed ones' windows, and whether it answers. One
	// taken out of the config (the CLI's remove, from its own process) has only closed ones left, and they go with it.
	for _, t := range m.Store.Terminals() {
		if t.Worker == "" {
			continue
		}
		if _, ok := m.Cfg.Worker(t.Worker); !ok {
			if t.KillOnReach != "" {
				m.DropClosedTerminals(t.Worker)
			}
			continue
		}
		if _, ok := byWorker[t.Worker]; !ok {
			order = append(order, t.Worker)
			byWorker[t.Worker] = nil
		}
	}
	m.forgetWorkerWindows(order)
	m.pruneOnReach(byWorker)
	for _, alias := range order {
		m.collect(ctx, alias, byWorker[alias])
	}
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

// collect reads the spools of jobs, all live on worker alias, its usage files and its tmux server, in one round trip,
// and handles what came; then it does what waited for the worker to answer (the restart check's pass over its jobs,
// recoverWorker, and catchUp).
func (m *Manager) collect(ctx context.Context, alias string, jobs []state.Job) {
	spools := make([]machine.Spool, len(jobs))
	m.wholeMu.Lock()
	for i, j := range jobs {
		spools[i] = machine.Spool{Path: j.Spool, Read: j.SpoolRead, Whole: m.wholeParts[j.ID]}
	}
	m.wholeMu.Unlock()
	_, _, wasDown := m.Reach.Down(alias)
	c, err := m.machineFor(alias).Collect(ctx, spools)
	if _, _, down := m.Reach.Down(alias); down != wasDown {
		if down {
			slog.Warn("worker unreachable: its jobs are kept, and caught up with once it is back", "worker", alias, "error", err)
		} else {
			slog.Info("worker reachable again", "worker", alias)
		}
	}
	if errors.Is(err, machine.ErrUnreachable) {
		return
	}
	if err != nil {
		slog.Warn("reading a worker's spools and usage", "worker", alias, "error", err)
	} else {
		// A server that couldn't be read (-1) says nothing of its windows: an empty list then isn't a session gone. The
		// restart check's wait on the worker ends all the same: an unreadable server isn't a lost one, and the screen
		// check takes its jobs from here.
		if c.Tmux != nil && c.Tmux.Server >= 0 {
			m.noteWorkerServer(alias, c.Tmux.Server)
			m.noteWorkerWindows(alias, c.Tmux.Windows)
			m.recoverWorker(ctx, alias, c.Tmux.Windows)
		} else {
			m.endRecoverOnReach(alias, "its tmux server couldn't be read")
		}
		for i, j := range jobs {
			m.handleGained(ctx, j, c.Spools[i])
		}
		m.takeUsage(alias, c.Usage)
	}
	m.catchUp(ctx, alias)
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
		if !ok {
			gone = true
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
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.SpoolRead = read; return true }); err != nil {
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
