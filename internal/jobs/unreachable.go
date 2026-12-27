package jobs

// A worker that drops off: the network, the worker asleep, the Mac asleep. Its jobs are kept: they never
// fail for it, keep their slots, and show their worker unreachable (Unreachable), outside Needs you. The spool watch
// tries the worker again with backoff (workers.Reach); once a command gets through, the hooks its sessions fired
// meanwhile are acted on in order, from where each spool was last read (ReadSpools), and catchUp does what waited for
// it. A turn that ended with nothing in the spool ends on the screen check's lost-Stop fallback, which reads the
// session's transcript on the worker (machine.Transcript).

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// Unreachable is since when the worker live job j runs on can't be reached; false for a job on the Mac, one
// that isn't live, or one whose worker answers.
func (m *Manager) Unreachable(j state.Job) (time.Time, bool) {
	if j.Worker == "" || !j.Status.Live() {
		return time.Time{}, false
	}
	since, _, down := m.Reach.Down(j.Worker)
	return since, down
}

// WorkerReachable says whether the worker alias answered its last command: Auto places nothing on one that didn't.
func (m *Manager) WorkerReachable(alias string) bool {
	_, _, down := m.Reach.Down(alias)
	return !down
}

// downNow says whether j runs on a worker known to be unreachable: the screen check leaves it alone until it is back.
func (m *Manager) downNow(j state.Job) bool {
	_, down := m.Unreachable(j)
	return down
}

// catchUp does what waits for worker alias to answer: it kills the windows of jobs that ended and blank terminals closed
// while it couldn't be reached.
func (m *Manager) catchUp(ctx context.Context, alias string) {
	m.killStopped(ctx, alias)
	m.closeOnReach(ctx, alias)
}

// killStopped kills the windows on worker alias of the jobs that ended while it couldn't be reached
// (KillOnReach), through its machine (machine.End), keeping their worktrees. A window is killed only while it still
// has the id and the job's name: after a restart of the worker's tmux server, another window may have its id.
func (m *Manager) killStopped(ctx context.Context, alias string) {
	for _, j := range m.Store.Jobs() {
		// Read again: its worker may have been removed while the ones before it were ended.
		if j, _ = m.Store.Job(j.ID); j.Worker != alias || j.KillOnReach == "" {
			continue
		}
		e := machine.Ending{Window: jobWindow(j, j.KillOnReach), Rule: machine.Keep, Images: j.ID}
		if _, err := m.end(ctx, alias, e); err != nil {
			slog.Warn("killing the window of a job that ended while its worker was away", "job", j.Name, "worker", alias, "error", err)
			if errors.Is(err, machine.ErrUnreachable) {
				return
			}
			continue
		}
		if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.KillOnReach = ""; return true }); err != nil {
			slog.Error("saving an ended job's window killed", "job", j.Name, "error", err)
			continue
		}
		slog.Info("ended job's window killed now its worker is back", "job", j.Name, "worker", alias)
	}
}

// ForgetLeft forgets what was still to end (KillOnReach) on workers that were removed, here or by the CLI: their windows
// and worktrees there are left as they are. A job stays on the state file, with nothing left to end; a closed blank
// terminal goes off it.
func (m *Manager) ForgetLeft() {
	jobs := slices.DeleteFunc(m.Store.Jobs(), func(j state.Job) bool { return j.Worker == "" || j.KillOnReach == "" })
	terminals := slices.DeleteFunc(m.Store.Terminals(), func(t state.Terminal) bool { return t.Worker == "" || t.KillOnReach == "" })
	if len(jobs) == 0 && len(terminals) == 0 {
		return
	}
	// The CLI may have removed a worker, and added another under its alias, since the config was last read.
	_, _ = m.Cfg.ReloadWorkers() // a config file that doesn't load leaves the workers known
	for _, j := range jobs {
		if !m.removedSince(j.Worker, j.Started) {
			continue
		}
		if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.KillOnReach = ""; return true }); err != nil {
			slog.Error("forgetting the window of an ended job on a removed worker", "job", j.Name, "worker", j.Worker, "error", err)
			continue
		}
		slog.Info("ended job's window forgotten with its removed worker: it is left there as it is", "job", j.Name, "worker", j.Worker)
	}
	for _, t := range terminals {
		if !m.removedSince(t.Worker, t.Created) {
			continue
		}
		if _, err := m.Store.RemoveTerminal(t.ID); err != nil {
			slog.Error("taking a closed blank terminal of a removed worker off", "terminal", t.Name, "worker", t.Worker, "error", err)
			continue
		}
		slog.Info("closed blank terminal dropped with its removed worker: its window and worktree there are left as they are", "terminal", t.Name, "worker", t.Worker)
	}
}

// removedSince says whether the worker alias that something was started on then was removed: it is out of the config, and
// not about to be put back (KeepLeft), or the one there now was added later.
func (m *Manager) removedSince(alias string, then time.Time) bool {
	m.keepMu.Lock() // over both reads, so a removal neither begins nor is undone between them
	defer m.keepMu.Unlock()
	w, ok := m.Cfg.Worker(alias)
	if !ok {
		return m.keepLeft[alias] == 0
	}
	added, err := time.Parse(time.RFC3339Nano, w.Added)
	return err == nil && !then.IsZero() && then.Before(added)
}

// KeepLeft keeps what is still to end on the worker alias (ForgetLeft) until done is called, though it is out of the
// config: its removal is under way, and puts it back if it fails.
func (m *Manager) KeepLeft(alias string) (done func()) {
	m.keepMu.Lock()
	defer m.keepMu.Unlock()
	if m.keepLeft == nil {
		m.keepLeft = map[string]int{}
	}
	m.keepLeft[alias]++
	return sync.OnceFunc(func() {
		m.keepMu.Lock()
		defer m.keepMu.Unlock()
		if m.keepLeft[alias]--; m.keepLeft[alias] == 0 {
			delete(m.keepLeft, alias)
		}
	})
}
