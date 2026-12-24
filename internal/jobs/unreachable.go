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
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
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

// catchUp does what waits for worker alias to answer: it kills the windows of jobs stopped and blank terminals closed
// while it couldn't be reached.
func (m *Manager) catchUp(ctx context.Context, alias string) {
	m.killStopped(ctx, alias)
	m.closeOnReach(ctx, alias)
}

// killStopped kills the windows on worker alias of the jobs stopped, or failed, while it couldn't be reached
// (KillOnReach), through its machine (machine.End), keeping their worktrees. A window is killed only while it still
// has the id and the job's name: after a restart of the worker's tmux server, another window may have its id.
func (m *Manager) killStopped(ctx context.Context, alias string) {
	for _, j := range m.Store.Jobs() {
		if j.Worker != alias || j.KillOnReach == "" {
			continue
		}
		e := machine.Ending{Window: machine.Window{ID: j.KillOnReach, Name: tmux.WindowName(j.Name)}, Rule: machine.Keep, Images: j.ID}
		if _, err := m.end(ctx, alias, e); err != nil {
			slog.Warn("killing the window of a job stopped while its worker was away", "job", j.Name, "worker", alias, "error", err)
			if errors.Is(err, machine.ErrUnreachable) {
				return
			}
			continue
		}
		if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.KillOnReach = ""; return true }); err != nil {
			slog.Error("saving a stopped job's window killed", "job", j.Name, "error", err)
			continue
		}
		slog.Info("stopped job's window killed now its worker is back", "job", j.Name, "worker", alias)
	}
}

// stopUnreachable is Stop for j, whose worker can't be reached: the job is stopped (Since now) and its claims released
// now, and its window is noted to kill once the worker is back (killStopped), which leaves Since alone.
func (m *Manager) stopUnreachable(ctx context.Context, j state.Job) (state.Job, error) {
	j.NothingToBuild = j.Status == state.NothingToBuild
	err := m.release(ctx, &j, "was stopped")
	stopped, serr := m.markStopped(ctx, j, j.Window)
	slog.Info("stopped while its worker can't be reached: its window goes once the worker is back", "job", j.Name, "worker", j.Worker)
	return stopped, errors.Join(err, serr)
}
