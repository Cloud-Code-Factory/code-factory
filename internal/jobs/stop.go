package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// NotFound is a job id the state file doesn't have.
type NotFound struct{ ID string }

func (e NotFound) Error() string { return "no job " + e.ID }

// Running is whether a job still has a session the server looks after: a live status, and a window.
func Running(j state.Job) bool {
	return j.Status.Live() && j.Window != ""
}

// Stop kills the job's tmux window and releases its claims; its worktree and branch stay. The job is stopped, not
// failed, through move, which records when (the estimate's busy time ends there) and asks Auto for a pass (OnChange):
// its slot is free. A job that isn't running is Refused, with nothing touched. A job whose worker can't be reached is
// stopped and its claims released at once; its window goes once the worker is back (stopUnreachable).
func (m *Manager) Stop(ctx context.Context, id string) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.Store.Job(id)
	if !ok {
		return state.Job{}, NotFound{id}
	}
	if !Running(j) {
		return j, Refused{fmt.Sprintf("job %s isn't running: it's %s", j.Name, j.Status)}
	}
	if m.downNow(j) {
		return m.stopUnreachable(ctx, j)
	}
	if _, err := m.end(ctx, j.Worker, machine.Ending{Window: machine.Window{ID: j.Window}, Rule: machine.Keep, Images: j.ID}); errors.Is(err, machine.ErrUnreachable) {
		return m.stopUnreachable(ctx, j)
	} else if err != nil {
		return j, err
	}
	j.NothingToBuild = j.Status == state.NothingToBuild
	err := m.release(ctx, &j, "was stopped")
	stopped, serr := m.markStopped(ctx, j, "")
	return stopped, errors.Join(err, serr)
}

// markStopped records running job seen stopped, through move, on the record as it is now: its window gone (or, with
// killOnReach, noted to kill once its worker is back), its claims as seen has them after their release. One ended with
// nothing to build (seen.NothingToBuild) keeps that, and seen's note. A job no longer running in seen's window
// (something else ended it meanwhile) is left as it is, and Refused.
func (m *Manager) markStopped(ctx context.Context, seen state.Job, killOnReach string) (state.Job, error) {
	j, ok, err := m.moved(ctx, seen.ID, func(x *state.Job) bool {
		if !Running(*x) || x.Window != seen.Window {
			return false
		}
		x.Status, x.Window, x.Pane, x.Claimed = state.Stopped, "", "", seen.Claimed
		if seen.NothingToBuild {
			x.NothingToBuild, x.Note, x.Error, x.Waiting, x.WaitKind = true, seen.Note, "", "", ""
		}
		if killOnReach != "" {
			x.KillOnReach = killOnReach
		}
		return true
	})
	if err == nil && !ok {
		err = Refused{fmt.Sprintf("job %s isn't running: it's %s", j.Name, j.Status)}
	}
	return j, err
}

// release takes the job's claims off, if it holds any, and records that on j.
func (m *Manager) release(ctx context.Context, j *state.Job, why string) error {
	if !j.Claimed {
		return nil
	}
	repo, ok := m.repoOf(*j)
	if !ok {
		return fmt.Errorf("can't release %s's claims: no repo %s in the config", j.Name, j.Repo)
	}
	left := slices.DeleteFunc(slices.Clone(j.Numbers), func(n int) bool { return slices.Contains(j.Released, n) })
	err := claims.Release(context.WithoutCancel(ctx), repo, left, j.Name, why)
	m.refreshAfterChange(ctx, repo)
	if err != nil {
		return fmt.Errorf("releasing its claims: %w", err)
	}
	j.Claimed = false
	return nil
}

// windowAlive is whether the code-factory tmux session j's window is in (here, or on its worker) still has it.
func (m *Manager) windowAlive(ctx context.Context, j state.Job) bool {
	window := j.Window
	ws, err := m.TmuxOf(j).Windows(ctx, sessions.TmuxSession)
	if err != nil {
		return true // can't tell: assume it is
	}
	for _, w := range ws {
		if w.ID == window {
			return true
		}
	}
	return false
}

// Send types your text (one line, already cleaned: tmux.CleanText) into a running job's session and presses Enter,
// answering the folder-trust check and Claude Code's first-run setup too (tmux.SendLine). A job with no running
// session, or a session showing a permission prompt or menu (nothing is typed then), is Refused.
func (m *Manager) Send(ctx context.Context, id, text string) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.Store.Job(id)
	if !ok {
		return state.Job{}, NotFound{id}
	}
	if !j.Status.Live() || j.Pane == "" {
		return j, Refused{fmt.Sprintf("job %s has no running session: it's %s", j.Name, j.Status)}
	}
	if err := m.TmuxOf(j).SendLine(ctx, j.Pane, text); err != nil {
		return j, Refused{"nothing was sent: " + err.Error()}
	}
	return j, nil
}
