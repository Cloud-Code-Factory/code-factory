package jobs

// Nothing to build. A session that finds nothing to build (its issues are already built, or none of them can be) ends its
// last message with the NOTHING TO BUILD line the skills give. The flow takes its word only when the job's worktree holds
// no work of its own; the job then waits on you (state.NothingToBuild) with the session's reason, and you end it: Close
// (CloseBuilt) closes the issues it says are already built, End job (EndJob) closes none. No issue is closed without
// that click.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// nothingLine is the report: "NOTHING TO BUILD (#12, #15): <reason>" names the issues already built, and
// "NOTHING TO BUILD: <reason>" names none.
var nothingLine = regexp.MustCompile(`^NOTHING TO BUILD(?: \((#\d+(?:,? *#\d+)*)\))?: (.+)$`)

// report is a session's word that there is nothing to build: why, and the issues it says are already built.
type report struct {
	why   string
	built []int
}

func parseReport(line string) (report, bool) {
	f := nothingLine.FindStringSubmatch(strings.TrimSpace(line))
	if f == nil {
		return report{}, false
	}
	r := report{why: f[2]}
	for _, w := range strings.FieldsFunc(f[1], func(c rune) bool { return c == '#' || c == ',' || c == ' ' }) {
		if n, err := strconv.Atoi(w); err == nil && !slices.Contains(r.built, n) {
			r.built = append(r.built, n)
		}
	}
	return r, true
}

// reported is the report j's turn ended on: its last message's last line or, when no message came, the one on its
// screen. An error is a screen that couldn't be read because its worker can't be reached.
func (m *Manager) reported(ctx context.Context, j state.Job) (report, bool, error) {
	if j.LastLine != "" {
		r, ok := parseReport(j.LastLine)
		return r, ok, nil
	}
	if j.Pane == "" {
		return report{}, false, nil
	}
	screen, err := m.TmuxOf(j.Worker).Capture(ctx, j.Pane, 0)
	if err != nil {
		if _, away := m.Away(window.OfJob(j)); away {
			return report{}, false, err
		}
		return report{}, false, nil
	}
	// Only the message the turn ended on counts, not a report further up from an earlier turn; its reason can be wrapped.
	rows := strings.Split(tmux.LastParagraph(screen), "\n")
	for i := range rows {
		if strings.HasPrefix(rows[i], "NOTHING TO BUILD") {
			r, ok := parseReport(strings.Join(rows[i:], " "))
			return r, ok, nil
		}
	}
	return report{}, false, nil
}

// nothingToBuild moves job j, whose turn ended with no pull request, on when its session reported nothing to build: to
// wait on you with the reason, or stalled when what the report is checked against can't be read. It is false, with j
// left alone, when there is no report, or one from a worktree with work of its own: the flow goes on as without it.
func (m *Manager) nothingToBuild(ctx context.Context, repo config.Repo, j state.Job) bool {
	r, ok, err := m.reported(ctx, j)
	if err != nil {
		m.wait(ctx, j, state.Stalled, "couldn't read its screen: "+err.Error())
		return true
	}
	if !ok {
		return false
	}
	own, err := m.machineFor(j.Worker).OwnWork(ctx, j.Worktree, j.Branch)
	if err != nil {
		m.wait(ctx, j, state.Stalled, "couldn't check that there is nothing to build: "+err.Error())
		return true
	}
	if own {
		slog.Info("a report of nothing to build ignored: its branch or worktree has work of its own", "job", j.Name, "repo", j.Repo, "why", r.why)
		return false
	}
	built, err := closable(ctx, repo.Name, j, r.built)
	if err != nil {
		m.wait(ctx, j, state.Stalled, "couldn't read its spec's sub-issues: "+err.Error())
		return true
	}
	m.change(ctx, j.ID, func(x *state.Job) {
		x.Status, x.Waiting, x.WaitKind, x.Error = state.NothingToBuild, r.why, "flow", ""
		x.Built, x.Commented = built, nil
		x.Step = "" // set working again, its next turn is a work turn: a pull request is asked for once more
	})
	return true
}

// closable are the issues of reported that are the job's to close: its own or, for a spec, the spec's open sub-issues,
// and the spec itself only with every open sub-issue reported too.
func closable(ctx context.Context, repo string, j state.Job, reported []int) ([]int, error) {
	own := slices.Clone(j.Numbers)
	if j.Kind == tracker.Spec && len(reported) > 0 {
		subs, elsewhere, err := tracker.OpenSubIssues(ctx, repo, j.Numbers[0])
		if err != nil {
			return nil, err
		}
		if elsewhere || slices.ContainsFunc(subs, func(n int) bool { return !slices.Contains(reported, n) }) {
			own = nil // the spec isn't done
		}
		own = append(own, subs...)
	}
	var out []int
	for _, n := range reported {
		if slices.Contains(own, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// CloseBuilt is the Close click on a job with nothing to build: it closes the issues its session says are already built,
// each with a comment giving the reason, and ends the job as EndJob does. numbers are the issues the click named, so
// one on a card that has since changed is Refused. When GitHub refuses any of it, the job keeps waiting, with the error
// on it, and another click does what is left.
func (m *Manager) CloseBuilt(ctx context.Context, id string, numbers []int) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.withNothing(id)
	if err != nil {
		return j, err
	}
	if len(numbers) == 0 || !slices.Equal(numbers, j.Built) {
		return j, Refused{fmt.Sprintf("job %s doesn't offer to close these issues now: look at it again", j.Name)}
	}
	return m.endNothing(ctx, j, j.Built)
}

// EndJob ends a job with nothing to build and closes no issue: its claims come off, its window goes, and its worktree and
// branch stay. The job is stopped, and Auto leaves its item alone until it changes. A refusal by GitHub leaves it
// waiting, as in CloseBuilt.
func (m *Manager) EndJob(ctx context.Context, id string) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.withNothing(id)
	if err != nil {
		return j, err
	}
	return m.endNothing(ctx, j, nil)
}

// withNothing is job id, which must be waiting with nothing to build.
func (m *Manager) withNothing(id string) (state.Job, error) {
	j, ok := m.Store.Job(id)
	if !ok {
		return state.Job{}, NotFound{id}
	}
	if j.Status != state.NothingToBuild {
		return j, Refused{fmt.Sprintf("job %s isn't waiting with nothing to build: it's %s", j.Name, j.Status)}
	}
	return j, nil
}

// endNothing closes the issues built, takes j's claims off, and ends it (endAs), in that order; each step done is saved,
// so a later click doesn't repeat it. The click finishes even if the page that made it goes away. A job whose session
// went back to work meanwhile isn't ended: the click is Refused, and its claims are put back (reclaim).
func (m *Manager) endNothing(ctx context.Context, j state.Job, built []int) (state.Job, error) {
	ctx = context.WithoutCancel(ctx)
	repo, ok := m.repoOf(j)
	if !ok {
		return m.keepsWaiting(j, fmt.Errorf("no repo %s in the config", j.Repo))
	}
	var errs []error
	note := func(change func(*state.Job)) {
		if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { change(x); return true }); err != nil {
			errs = append(errs, err)
		}
	}
	for _, n := range built {
		err := claims.CloseBuilt(ctx, repo, n, j.Name, j.Waiting, slices.Contains(j.Commented, n), func() {
			note(func(x *state.Job) { x.Commented = append(slices.Clone(x.Commented), n) })
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("closing #%d: %w", n, err))
		}
	}
	if len(errs) > 0 {
		m.refreshAfterChange(ctx, repo)
		return m.keepsWaiting(j, errors.Join(errs...))
	}
	if j.Claimed {
		note(func(x *state.Job) { x.Closed, x.Unclaiming = built, true })
		left := slices.DeleteFunc(slices.Clone(j.Numbers), func(n int) bool { return slices.Contains(j.Released, n) })
		if err := claims.ReleaseEach(ctx, repo, left, j.Name, "ended with nothing to build", func(n int) {
			note(func(x *state.Job) { x.Released = append(slices.Clone(x.Released), n) })
		}); err != nil {
			errs = append(errs, fmt.Errorf("releasing its claims: %w", err))
		}
		if len(errs) == 0 {
			note(func(x *state.Job) { x.Claimed = false })
		}
	}
	m.refreshAfterChange(ctx, repo)
	if len(errs) > 0 {
		return m.keepsWaiting(j, errors.Join(errs...))
	}
	report := "nothing to build: " + j.Waiting
	if len(built) > 0 {
		report = "closed " + refs(built) + ": " + j.Waiting
	}
	now, err := m.endAs(ctx, j, endedWithNothing(report))
	if errors.As(err, new(jobMoved)) && now.Status.Live() {
		// Its session went back to work meanwhile: it gets its claims back, also when it did so before they began to come
		// off, which afterChange can't see.
		go m.reclaim(ctx, j.ID)
		return now, Refused{fmt.Sprintf("job %s wasn't ended: its session is back, and it's %s", now.Name, now.Status)}
	}
	if err != nil {
		return m.keepsWaiting(j, err) // unless it has ended
	}
	return now, nil
}

// reclaim puts job id's claims back once its session works again after a Close or End job that had begun to take them
// off, on the issues that Close didn't close. When GitHub refuses, the job works on and its error says so.
func (m *Manager) reclaim(ctx context.Context, id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.Store.Job(id)
	if !ok || !j.Unclaiming || !j.Status.Live() || j.Status == state.NothingToBuild {
		return
	}
	repo, ok := m.repoOf(j)
	if !ok {
		return
	}
	open := slices.DeleteFunc(slices.Clone(j.Numbers), func(n int) bool { return slices.Contains(j.Closed, n) })
	err := claims.Claim(ctx, repo, open, j.Name)
	if err != nil {
		slog.Warn("claiming a job's issues again", "job", j.Name, "repo", j.Repo, "error", err)
	}
	if _, _, uerr := m.Store.Update(id, func(x *state.Job) bool {
		x.Unclaiming, x.Claimed, x.Released = false, true, slices.Clone(j.Closed)
		if err != nil {
			x.Error = "couldn't claim its issues again: " + err.Error()
		}
		return true
	}); uerr != nil {
		slog.Warn("saving a job's claims", "job", j.Name, "error", uerr)
	}
	m.refreshAfterChange(ctx, repo)
}

// keepsWaiting records why a Close or End job didn't finish on j, which goes on waiting. One that no longer waits
// is left as it is.
func (m *Manager) keepsWaiting(j state.Job, why error) (state.Job, error) {
	now, _, err := m.Store.Update(j.ID, func(x *state.Job) bool {
		if x.Status != state.NothingToBuild {
			return false
		}
		x.Error = why.Error()
		return true
	})
	return now, errors.Join(why, err)
}
