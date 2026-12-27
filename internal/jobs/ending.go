package jobs

// How a job ends. Whatever ends it (its turn's end, a merge seen on GitHub, a session gone, the restart check, a Stop,
// the last step of Close and End job) names the outcome, and endAs does the rest, in one order: the job is read again,
// its window ended and its worktree seen to, its claims released and the queue read again, and the outcome written on
// its record in one go.
//
// Up to the window's end, a job that moved since the caller read it is left alone (jobMoved): its session may have gone
// back to work, and its next turn end or check deals with it. From there on the outcome wins, whatever the job's status
// has become: a job without a window must not stay live. What differs between outcomes is in endings, and nowhere else.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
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
	report     string  // stopped by Close or End job: what became of its report of nothing to build, for its Note
}

func mergedWith(pr *prInfo) outcome { return outcome{status: state.Merged, pr: pr} }

func failedFor(why string) outcome { return outcome{status: state.Failed, why: why} }

func stopped() outcome { return outcome{status: state.Stopped} }

func endedWithNothing(report string) outcome { return outcome{status: state.Stopped, report: report} }

// ending is what an outcome does its own way.
type ending struct {
	worktree machine.Rule
	released func(outcome) string // what the release comment on its issues says of the job
	// anyStatus: it doesn't rest on what the job was doing, so one that moved is ended all the same while it is live in
	// its window. Close and End job (outcome.report) do rest on it: the job waits with nothing to build.
	anyStatus bool
	// needsWindow: a window that can't be ended leaves the job running, with its claims, and the caller is told. Without
	// it the job ends anyway, and its Error says so. A worker that can't be reached is neither: its window goes later.
	needsWindow bool
	// tellsCaller: claims GitHub refused to take off go to the caller, not in the job's Error, which stays as it was.
	tellsCaller bool
}

var endings = map[state.Status]ending{
	state.Merged: {worktree: machine.RemoveIfClean, released: func(o outcome) string { return "was merged: " + o.pr.URL }},
	state.Failed: {worktree: machine.Keep, released: func(o outcome) string { return "failed: " + o.why }},
	state.Stopped: {worktree: machine.Keep, released: func(outcome) string { return "was stopped" },
		anyStatus: true, needsWindow: true, tellsCaller: true},
}

// jobMoved is a job that wasn't ended, with nothing touched: it moved on after its caller read it.
type jobMoved struct{ seen, now state.Job }

func (e jobMoved) Error() string {
	return fmt.Sprintf("job %s moved on before it was ended: it was %s, and is now %s", e.seen.Name, e.seen.Status, e.now.Status)
}

// Unwrap makes it Refused for a click on a job that ended meanwhile.
func (e jobMoved) Unwrap() error {
	if e.now.Status.Live() {
		return nil
	}
	return notRunning(e.now)
}

// notRunning refuses a click on a job that has no session to end.
func notRunning(j state.Job) Refused {
	return Refused{fmt.Sprintf("job %s isn't running: it's %s", j.Name, j.Status)}
}

// endAs ends job seen, as its caller read it when it decided on o, and returns the job as it now is. A job that moved
// since is jobMoved, and one no longer there NotFound: nothing was touched. What went wrong on the way (its window, a
// claim GitHub kept) is in the job's Error or returned, as endings has it for o. An outcome the record couldn't take is
// returned too. The caller logs what a click gets back; the rest is logged here. The caller holds m.mu; the hooks and
// the screen check don't, so the job can move at any point.
func (m *Manager) endAs(ctx context.Context, seen state.Job, o outcome) (state.Job, error) {
	ctx = context.WithoutCancel(ctx) // once begun it is finished, though the page that asked for it goes away
	rule := endings[o.status]
	j, ok := m.Store.Job(seen.ID)
	if !ok {
		slog.Error("ending a job", "job", seen.Name, "repo", seen.Repo, "as", o.status, "error", NotFound{seen.ID})
		return j, NotFound{seen.ID}
	}
	moved := j.Status != seen.Status || !j.Since.Equal(seen.Since)
	if !j.Status.Live() || j.Window != seen.Window || moved && (!rule.anyStatus || o.report != "") {
		err := jobMoved{seen: seen, now: j}
		slog.Info("a job is left as it is", "job", j.Name, "repo", j.Repo, "not", o.status, "why", err)
		return j, err
	}

	after := j // with what its window's end and the release change on it
	note, werr := m.endWindow(ctx, &after, rule.worktree)
	if werr != nil && rule.needsWindow {
		return j, werr
	}
	rerr := m.release(ctx, &after, rule.released(o))
	var refused error // for the caller
	if rule.tellsCaller {
		refused, rerr = rerr, nil
	}

	why := o.why
	if err := errors.Join(werr, rerr); err != nil {
		if why != "" {
			why += "; "
		}
		why += err.Error()
	}
	now, err := m.recordEnd(ctx, j, func(x *state.Job) {
		x.Status, x.Waiting, x.WaitKind, x.Window, x.Pane = o.status, "", "", "", ""
		x.Claimed, x.ServerLost = after.Claimed, o.serverLost
		// Ended while it waited with nothing to build: the report still stands, and its Error, why an earlier click didn't
		// finish, goes.
		x.NothingToBuild = j.Status == state.NothingToBuild || o.report != ""
		if !rule.tellsCaller || x.NothingToBuild {
			x.Error = why
		}
		if o.pr != nil {
			x.PR, x.PRURL = o.pr.Number, o.pr.URL
		}
		if rule.worktree != machine.Keep {
			x.Note = note
		}
		if o.report != "" {
			x.Note = o.report
		}
		if after.KillOnReach != "" {
			x.KillOnReach = after.KillOnReach
		}
	})
	if err != nil {
		slog.Error("recording a job's end", "job", j.Name, "repo", j.Repo, "as", o.status, "why", why, "error", err)
	}
	return now, errors.Join(refused, err)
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
	return j, fmt.Errorf("its end in window %q can't be recorded: %w", seen.Window, notRunning(j))
}

// jobWindow is the window id of j's to end: killed only while it still has j's name. A tmux server that took the place of
// the one j ran on gives out the same ids again, so another job's window, or yours, may have it.
func jobWindow(j state.Job, id string) machine.Window {
	return machine.Window{ID: id, Name: tmux.WindowName(j.Name)}
}

// endWindow ends j's window (jobWindow) and applies rule to its worktree (machine.End), and returns the note on its
// worktree. On a worker that can't be reached, known down or dropping midway alike, the window is noted on j to kill
// once the worker is back (KillOnReach, killStopped), its worktree is kept, and that is no error. When End fails
// otherwise (its window unreadable or unkillable), a worktree the rule would have removed is kept, and the note says so
// and why.
func (m *Manager) endWindow(ctx context.Context, j *state.Job, rule machine.Rule) (string, error) {
	if j.Window == "" && (rule == machine.Keep || j.Worktree == "") {
		return "", nil
	}
	e := machine.Ending{Window: jobWindow(*j, j.Window), Worktree: j.Worktree, Rule: rule, Branch: j.Branch, Images: j.ID}
	var err error
	ended := machine.Ended{}
	if m.downNow(*j) { // known down: don't wait on it
		err = machine.ErrUnreachable
	} else {
		ended, err = m.end(ctx, j.Worker, e)
	}
	if errors.Is(err, machine.ErrUnreachable) {
		j.KillOnReach = j.Window
		slog.Info("a job ends while its worker can't be reached: its window goes once the worker is back", "job", j.Name, "worker", j.Worker)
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
