package jobs

// How a job ends. Whatever noticed that a job is over (its turn's end, a merge seen on GitHub, a session gone, the
// restart check) names the outcome, and endAs does the rest, in one order: the job is read again, its window ended and
// its worktree seen to, its claims released and the queue read again, and the outcome written on its record in one go.
//
// Up to the window's end, a job that moved since the caller read it is left alone (jobMoved): its session may have gone
// back to work, and its next turn end or check deals with it. From there on the outcome wins, whatever the job's status
// has become: a job without a window must not stay live. What differs between outcomes is in endings, and nowhere else.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// outcome is what a job ended as. Its status is a key of endings.
type outcome struct {
	status     state.Status
	pr         *prInfo // merged: its pull request
	why        string  // failed: the reason, which its Error starts with
	serverLost bool    // failed: its tmux server went, so it doesn't count towards the failed-jobs pause
}

func mergedWith(pr *prInfo) outcome { return outcome{status: state.Merged, pr: pr} }

func failedFor(why string) outcome { return outcome{status: state.Failed, why: why} }

// ending is what an outcome does its own way.
type ending struct {
	worktree machine.Rule
	released func(outcome) string // what the release comment on its issues says of the job
}

var endings = map[state.Status]ending{
	state.Merged: {worktree: machine.RemoveIfClean, released: func(o outcome) string { return "was merged: " + o.pr.URL }},
	state.Failed: {worktree: machine.Keep, released: func(o outcome) string { return "failed: " + o.why }},
}

// jobMoved is a job that wasn't ended, with nothing touched: it moved on after its caller read it.
type jobMoved struct{ seen, now state.Job }

func (e jobMoved) Error() string {
	return fmt.Sprintf("job %s moved on before it was ended: it was %s, and is now %s", e.seen.Name, e.seen.Status, e.now.Status)
}

// endAs ends job seen, as its caller read it when it decided on o, and returns the job as it now is. A job that moved
// since is jobMoved, and one no longer there NotFound: nothing was touched. What went wrong on the way (its window, a
// claim GitHub kept) is in the job's Error, not returned; the job has ended all the same. Any other error is an outcome
// the record couldn't take. Each is logged here. The caller holds m.mu; the hooks and the screen check don't, so the
// job can move at any point.
func (m *Manager) endAs(ctx context.Context, seen state.Job, o outcome) (state.Job, error) {
	ctx = context.WithoutCancel(ctx) // once begun it is finished, though the page that asked for it goes away
	rule := endings[o.status]
	j, ok := m.Store.Job(seen.ID)
	if !ok {
		slog.Error("ending a job", "job", seen.Name, "repo", seen.Repo, "as", o.status, "error", NotFound{seen.ID})
		return j, NotFound{seen.ID}
	}
	if !j.Status.Live() || j.Status != seen.Status || !j.Since.Equal(seen.Since) || j.Window != seen.Window {
		err := jobMoved{seen: seen, now: j}
		slog.Info("a job is left as it is", "job", j.Name, "repo", j.Repo, "not", o.status, "why", err)
		return j, err
	}

	after := j // with what its window's end and the release change on it
	note, werr := m.endJob(ctx, &after, rule.worktree)
	rerr := m.release(ctx, &after, rule.released(o))

	why := o.why
	if err := errors.Join(werr, rerr); err != nil {
		if why != "" {
			why += "; "
		}
		why += err.Error()
	}
	now, err := m.recordEnd(ctx, j, func(x *state.Job) {
		x.Status, x.Error, x.Waiting, x.WaitKind, x.Window, x.Pane = o.status, why, "", "", "", ""
		x.Claimed, x.ServerLost = after.Claimed, o.serverLost
		x.NothingToBuild = j.Status == state.NothingToBuild // it went while it waited: the report still stands
		if o.pr != nil {
			x.PR, x.PRURL = o.pr.Number, o.pr.URL
		}
		if rule.worktree != machine.Keep {
			x.Note = note
		}
		if after.KillOnReach != "" {
			x.KillOnReach = after.KillOnReach
		}
	})
	if err != nil {
		slog.Error("recording a job's end", "job", j.Name, "repo", j.Repo, "as", o.status, "why", why, "error", err)
	}
	return now, err
}

// recordEnd is move for an ending: once the window of job seen (as it was read before that) has been ended, or found
// gone, outcome is applied to its record as it is now, whatever its status has become meanwhile (its session's hooks and
// the screen check go on moving it), as long as it is still live in that window. A job that isn't, or is no longer
// there, is left as it is, with an error: the caller logs it, so no outcome is dropped without a word.
func (m *Manager) recordEnd(ctx context.Context, seen state.Job, outcome func(*state.Job)) (state.Job, error) {
	j, ok, err := m.moved(ctx, seen.ID, func(x *state.Job) bool {
		if !x.Status.Live() || x.Window != seen.Window {
			return false
		}
		outcome(x)
		return true
	})
	switch {
	case err != nil || ok:
		return j, err
	case j.ID == "":
		return j, NotFound{seen.ID}
	}
	return j, fmt.Errorf("job %s is no longer live in window %q: it's %s", j.Name, seen.Window, j.Status)
}

// jobWindow is the window id of j's to end: killed only while it still has j's name. A tmux server that took the place of
// the one j ran on gives out the same ids again, so another job's window, or yours, may have it.
func jobWindow(j state.Job, id string) machine.Window {
	return machine.Window{ID: id, Name: tmux.WindowName(j.Name)}
}

// endJob ends j's window (jobWindow) and applies rule to its worktree (machine.End), and returns the note on its
// worktree. On a worker that can't be reached, known down or dropping midway alike, the window is noted on j to kill once the worker is back (KillOnReach,
// killStopped), its worktree is kept, and that is no error. When End fails otherwise (its window unreadable or
// unkillable), a worktree the rule would have removed is kept, and the note says so and why.
func (m *Manager) endJob(ctx context.Context, j *state.Job, rule machine.Rule) (string, error) {
	if j.Window == "" && (rule == machine.Keep || j.Worktree == "") {
		return "", nil
	}
	e := machine.Ending{Window: jobWindow(*j, j.Window), Worktree: j.Worktree, Rule: rule, Branch: j.Branch, Images: j.ID}
	var err error
	ended := machine.Ended{}
	if m.downNow(*j) { // known down: don't wait on it (as Stop doesn't)
		err = machine.ErrUnreachable
	} else {
		ended, err = m.end(ctx, j.Worker, e)
	}
	if errors.Is(err, machine.ErrUnreachable) {
		j.KillOnReach = j.Window
		if rule == machine.Keep || j.Worktree == "" {
			return "", nil
		}
		return fmt.Sprintf("worktree kept: worker %s %v", j.Worker, machine.ErrUnreachable), nil
	}
	if err != nil && ended.Note == "" && rule != machine.Keep && j.Worktree != "" {
		return "worktree kept: " + err.Error(), err
	}
	return ended.Note, err
}
