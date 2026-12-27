package jobs

// A worker that drops off: the network, the worker asleep, the Mac asleep. Its jobs are kept: they never
// fail for it, keep their slots, and show their worker unreachable (Away), outside Needs you. The spool watch
// tries the worker again with backoff (workers.Reach); once a command gets through, the hooks its sessions fired
// meanwhile are acted on in order, from where each spool was last read (ReadSpools), and catchUp does what waited for
// it. A turn that ended with nothing in the spool ends on the screen check's lost-Stop fallback, which reads the
// session's transcript on the worker (machine.Transcript).

import (
	"context"
	"errors"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// windows is what ends the jobs' and blank terminals' windows, and knows what is still to end on a worker that couldn't
// be reached (internal/window).
func (m *Manager) windows() window.Windows {
	return window.Windows{Store: m.Store, Cfg: m.Cfg, Reach: m.Reach, Removals: &m.removals, Machine: m.end}
}

// Away is since when the worker w is on can't be reached; false for a window on the Mac, one whose job or terminal has
// ended, or one whose worker answers.
func (m *Manager) Away(w window.Window) (time.Time, bool) { return m.windows().Away(w) }

// WorkerReachable says whether the worker alias answered its last command: Auto places nothing on one that didn't.
func (m *Manager) WorkerReachable(alias string) bool {
	_, _, down := m.Reach.Down(alias)
	return !down
}

// catchUp does what waits for worker alias to answer: it ends the windows left there, of jobs that ended and blank
// terminals closed while it couldn't be reached, with the terminals' worktrees.
func (m *Manager) catchUp(ctx context.Context, alias string) {
	for _, w := range m.windows().LeftOn(alias) {
		done, _ := m.claimEnd(w.Owner)
		if done == nil {
			continue // a new Review is seeing to it (awaitReviewEnds)
		}
		err := m.endLeft(ctx, w)
		done()
		if errors.Is(err, machine.ErrUnreachable) {
			return
		}
	}
}

// endLeft ends what is still to end of w (window.Windows.EndLeft), with what a blank terminal does around it. The caller
// has claimed its owner (claimEnd).
func (m *Manager) endLeft(ctx context.Context, w window.Window) error {
	ctx = context.WithoutCancel(ctx)
	var round window.Round
	if t, ok := m.Store.Terminal(w.Owner); ok {
		round = m.aroundTerminal(ctx, t)
	}
	return m.windows().EndLeft(ctx, w, round)
}

// ForgetLeft forgets what was still to end on workers that were removed, here or by the CLI. A job stays on the state
// file; a closed blank terminal goes off it.
func (m *Manager) ForgetLeft() { m.windows().Forget() }

// KeepLeft keeps what is still to end on the worker alias (ForgetLeft) until done is called, though it is out of the
// config: its removal is under way, and puts it back if it fails.
func (m *Manager) KeepLeft(alias string) (done func()) { return m.removals.Keep(alias) }
