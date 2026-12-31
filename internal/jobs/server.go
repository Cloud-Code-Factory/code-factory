package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// serverWatch is what code-factory knows of a machine's tmux server, the one the jobs' windows there are on: its
// pid, so a server that goes (killed, crashed, its worker rebooted) is logged once and named as the reason its jobs
// failed, rather than each job's session seeming to have ended by itself. Each machine has its own: the Mac's, which
// the screen check reads (and Recover, before it), and each worker's, which rides the round trips made to it anyway
// (a collect, a read of a job's screen there).
type serverWatch struct {
	pid    int       // the server's pid at the last read; 0 when none ran
	seenAt time.Time // when that pid was last read
	lost   int       // the last server that went: its pid
	lostAt time.Time // when it was last seen running: a job started before then had its window there
}

// note records pid, read at now, and says what changed: the first server seen, one that went, one that took its
// place.
func (w *serverWatch) note(pid int, now time.Time) (was int, changed bool) {
	if pid == w.pid {
		w.seenAt = now
		return pid, false
	}
	was = w.pid
	if w.pid != 0 {
		w.lost, w.lostAt = w.pid, w.seenAt
	}
	w.pid, w.seenAt = pid, now
	return was, true
}

// lostWith is whether j's session ended because the server it ran on went, and that server's pid: j started while
// a server since gone still ran.
func (w serverWatch) lostWith(j state.Job) (int, bool) {
	return w.lost, w.lost != 0 && !j.Started.After(w.lostAt)
}

// noteServer reads the Mac's tmux server's pid and logs a change: the first server seen, one that went, one that
// took its place. The screen check calls it with no jobs too, so that a slow Mac is always seen to recover. An error is
// that read's, logged already.
func (m *Manager) noteServer(ctx context.Context) error {
	pid, err := m.Tmux.ServerPID(ctx)
	if err != nil {
		if !m.Tmux.FromSlowMac(err) {
			slog.Warn("reading the tmux server's pid", "error", err.Error())
		}
		return err
	}
	was, changed := m.server.note(pid, time.Now())
	if changed {
		logServer(was, pid, "socket", socketName(m.Tmux.Socket))
	}
	return nil
}

// noteWorkerServer records the pid of worker alias's tmux server, as a round trip to it read it, and logs a change.
func (m *Manager) noteWorkerServer(alias string, pid int) {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if m.servers == nil {
		m.servers = map[string]*serverWatch{}
	}
	w := m.servers[alias]
	if w == nil {
		w = &serverWatch{}
		m.servers[alias] = w
	}
	if was, changed := w.note(pid, time.Now()); changed {
		logServer(was, pid, "worker", alias)
	}
}

func logServer(was, pid int, where ...any) {
	switch {
	case was == 0:
		slog.Info("tmux server", append([]any{"pid", pid}, where...)...)
	case pid == 0:
		slog.Warn("the tmux server is gone", append([]any{"pid", was}, where...)...)
	default:
		slog.Warn("the tmux server is gone; another runs in its place", append([]any{"pid", was, "now", pid}, where...)...)
	}
}

// lostWith is whether j's session ended because the tmux server it ran on, on its own machine, went, and that
// server's pid.
func (m *Manager) lostWith(j state.Job) (int, bool) {
	if j.Worker == "" {
		return m.server.lostWith(j)
	}
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if w := m.servers[j.Worker]; w != nil {
		return w.lostWith(j)
	}
	return 0, false
}

// serverLostWhy is a job's Error when the Mac's tmux server went, and lostWhy when the server of the machine it ran
// on (the Mac, or worker) went.
func serverLostWhy(pid int) string {
	return fmt.Sprintf("the tmux server stopped (pid %d), ending its session", pid)
}

func lostWhy(worker string, pid int) string {
	if worker == "" {
		return serverLostWhy(pid)
	}
	return fmt.Sprintf("the tmux server on %s stopped (pid %d), ending its session", worker, pid)
}

// noteWorkerWindows records the windows of code-factory's session on worker alias, as a round trip to it read them:
// its unknown windows are among them (Unknown). A window code-factory ended there since (forgetWorkerWindow) is left
// out: the read may have been under way as it went.
func (m *Manager) noteWorkerWindows(alias string, ws []tmux.Window) {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if m.workerWindows == nil {
		m.workerWindows = map[string][]tmux.Window{}
	}
	ended := m.endedWindows[alias]
	for id := range ended {
		if !slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.ID == id }) {
			delete(ended, id) // gone from the server: a read from now on won't have it
		}
	}
	if len(ended) == 0 {
		delete(m.endedWindows, alias)
	}
	m.workerWindows[alias] = slices.DeleteFunc(slices.Clone(ws), func(w tmux.Window) bool { return ended[w.ID] })
}

// end is machine.End on the machine alias names: a window it killed is no longer listed (forgetWorkerWindow; on the Mac,
// macTmux.forget, and there one that was gone already too, as it was last read before that).
func (m *Manager) end(ctx context.Context, alias string, e machine.Ending) (machine.Ended, error) {
	ended, err := m.machineFor(alias).End(ctx, e)
	switch {
	case alias == "" && e.Window.ID != "" && (ended.Killed || err == nil):
		m.mac.forget(e.Window.ID)
	case ended.Killed: // even when its worktree's removal then failed
		m.forgetWorkerWindow(alias, e.Window.ID)
	}
	return ended, err
}

// forgetWorkerWindow drops window (an id) from those last read on worker alias, once code-factory has ended it there,
// and from a read under way as it went: it isn't listed as unknown. Nothing for the Mac (macTmux.forget).
func (m *Manager) forgetWorkerWindow(alias, window string) {
	if alias == "" || window == "" {
		return
	}
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if m.endedWindows == nil {
		m.endedWindows = map[string]map[string]bool{}
	}
	if m.endedWindows[alias] == nil {
		m.endedWindows[alias] = map[string]bool{}
	}
	m.endedWindows[alias][window] = true
	if ws, ok := m.workerWindows[alias]; ok {
		m.workerWindows[alias] = slices.DeleteFunc(slices.Clone(ws), func(w tmux.Window) bool { return w.ID == window })
	}
}

// forgetWorkerWindows drops the windows read on the workers not in keep: one with nothing on it isn't asked any more,
// so its windows aren't listed.
func (m *Manager) forgetWorkerWindows(keep []string) {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	maps.DeleteFunc(m.workerWindows, func(alias string, _ []tmux.Window) bool { return !slices.Contains(keep, alias) })
	maps.DeleteFunc(m.workerPIDs, func(alias string, _ map[string]int) bool { return !slices.Contains(keep, alias) })
}

// noteWorkerPIDs records the root process of each live pane on worker alias's tmux server, as a round trip to it read them.
func (m *Manager) noteWorkerPIDs(alias string, pids map[string]int) {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if m.workerPIDs == nil {
		m.workerPIDs = map[string]map[string]int{}
	}
	m.workerPIDs[alias] = pids
}

// WorkerPanePIDs is every live pane on worker alias's tmux server with its root process's pid, as last read (collect);
// false when it wasn't yet. The map isn't to be changed.
func (m *Manager) WorkerPanePIDs(alias string) (map[string]int, bool) {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	pids, ok := m.workerPIDs[alias]
	return pids, ok
}

// lastWorkerWindows is the windows last read on each worker, by alias.
func (m *Manager) lastWorkerWindows() map[string][]tmux.Window {
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	return maps.Clone(m.workerWindows)
}

func socketName(s string) string {
	if s == "" {
		return "default"
	}
	return s
}
