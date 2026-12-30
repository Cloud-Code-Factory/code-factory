package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// NotFound is a job id the state file doesn't have.
type NotFound struct{ ID string }

func (e NotFound) Error() string { return "no job " + e.ID }

// Running is whether a job still has a session the server looks after: a live status, and a window.
func Running(j state.Job) bool {
	return j.Status.Live() && j.Window != ""
}

// Stop ends a running job as stopped (endAs): its window goes, its claims come off, and its worktree and branch stay. A
// job that isn't running is Refused, with nothing touched, and one whose window can't be ended runs on, with the error.
// A claim GitHub refused to take off is an error too, but the job has stopped. On a worker that can't be reached it
// stops at once, and its window goes once the worker is back.
func (m *Manager) Stop(ctx context.Context, id string) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.Store.Job(id)
	if !ok {
		return state.Job{}, NotFound{id}
	}
	if !Running(j) {
		return j, notRunning(j)
	}
	return m.endAs(ctx, j, stopped())
}

// windowAlive is whether the code-factory tmux session j's window is in (here, or on its worker) still has it.
func (m *Manager) windowAlive(ctx context.Context, j state.Job) bool {
	ws, err := m.TmuxOf(j.Worker).Windows(ctx, sessions.TmuxSession)
	if err != nil {
		return true // can't tell: assume it is
	}
	return slices.ContainsFunc(ws, window.OfJob(j).Is)
}

// Send types your text (one line, already cleaned: tmux.CleanText) into a running job's session and presses Enter,
// answering the folder-trust check and Claude Code's first-run setup too (tmux.SendLine). A job with no running
// session, or a session showing a permission prompt or menu or not responding (nothing is typed then), is Refused.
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
	if err := m.TmuxOf(j.Worker).SendLine(ctx, j.Pane, text); err != nil {
		if n := (tmux.NotResponding{}); errors.As(err, &n) && n.Typed {
			return j, Refused{err.Error()} // it may have been sent
		}
		return j, Refused{"nothing was sent: " + err.Error()}
	}
	return j, nil
}
