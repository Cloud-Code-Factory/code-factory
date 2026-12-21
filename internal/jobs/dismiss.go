package jobs

import (
	"fmt"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// Dismiss takes a finished job (failed, stopped or merged) off the page's Jobs list for good. It touches nothing
// else: not its worktree, its branch, nor how it counts towards the failed-jobs pause. A job that hasn't finished is
// Refused, with nothing changed.
func (m *Manager) Dismiss(id string) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var refused error
	j, ok, err := m.Store.Update(id, func(j *state.Job) bool {
		if !j.Status.Finished() {
			refused = Refused{fmt.Sprintf("job %s hasn't finished: it's %s", j.Name, j.Status)}
			return false
		}
		if j.Dismissed {
			return false
		}
		j.Dismissed = true
		return true
	})
	switch {
	case !ok:
		return state.Job{}, NotFound{id}
	case refused != nil:
		return j, refused
	}
	return j, err
}

// DismissFinished is Clear finished: it dismisses every finished job not yet dismissed, and returns them.
func (m *Manager) DismissFinished() ([]state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []state.Job
	for _, j := range m.Store.Jobs() {
		if j.Dismissed || !j.Status.Finished() {
			continue
		}
		d, ok, err := m.Store.Update(j.ID, func(j *state.Job) bool {
			if j.Dismissed || !j.Status.Finished() {
				return false
			}
			j.Dismissed = true
			return true
		})
		if err != nil {
			return out, err
		}
		if ok && d.Dismissed {
			out = append(out, d)
		}
	}
	return out, nil
}
