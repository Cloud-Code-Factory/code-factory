package jobs

// The PR and merge flow. When a job's turn ends, `gh` says where its pull request stands and the flow moves
// the job on:
//
//   - no pull request, and the session's last line reports NOTHING TO BUILD on a branch with no work of its own: it
//     waits for you to close the issues already built or end the job (nothing-to-build, in Needs you; nothing.go);
//   - no pull request after its work: /code-factory:pull-request is typed into its session (working);
//   - no pull request after that step: a failed job (window killed, claims released, worktree kept, and a
//     notification); the pull request is looked for from the job's branch and from the one its worktree has out;
//   - a pull request open: Merge Ask waits for your Merge click (awaiting-merge, in Needs you); Merge Auto types
//     /code-factory:merge (merging), or waits on you when a prompt on the screen won't let it (pr-open). Merge is
//     read live (mergeOf), and switching a repo to Auto merges its jobs waiting for the click (MergeSettingChanged);
//   - after the merge step, gh pr view decides: merged releases the claims, kills the window and removes the
//     worktree when nothing in it is unsaved (merged); anything else is a stuck merge (merge-stuck, in Needs you,
//     with the MERGE STUCK reason the merge skill ends on), a failed job that keeps its session for you;
//   - anything that stops the flow and is no prompt (gh can't read the pull request, tmux won't type): stalled, in
//     Needs you with why, without its slot.
//
// Merged is never taken from the session's word: only from `gh pr view`.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// The skill lines the flow types.
const (
	PullRequestLine = "/code-factory:pull-request"
	MergeLine       = "/code-factory:merge"
)

// The waits the flow puts in Needs you.
const (
	WaitMergeClick = "its pull request waits for your Merge click"
	noResult       = "the merge step stopped without saying merged or stuck; its pull request is still open — check its window"
	noWindow       = "the merge step stopped without saying merged or stuck, and its window is gone; its pull request is still open"
)

var (
	stuckLine  = regexp.MustCompile(`^MERGE STUCK: (.+)$`)
	mergedLine = regexp.MustCompile(`^MERGED: (\S+)$`)
)

// busy says whether a job in this status has its session at work: working, or merging.
func busy(status state.Status) bool { return status == state.Working || status == state.Merging }

// busyStatus is the status a job whose session is at work has: merging in its merge step, otherwise working.
func busyStatus(j state.Job) state.Status {
	if j.Step == state.StepMerge {
		return state.Merging
	}
	return state.Working
}

// afterMove starts the flow when a job's turn has just ended. It runs on its own: a hook gets its answer at once.
func (m *Manager) afterMove(ctx context.Context, before, after state.Job) {
	if after.Status == state.TurnEnded && before.Status != state.TurnEnded {
		go m.turnEnded(context.WithoutCancel(ctx), after.ID)
	}
}

// turnEnded moves a job whose turn ended on to its next step.
func (m *Manager) turnEnded(ctx context.Context, id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.Store.Job(id)
	if !ok || j.Status != state.TurnEnded {
		return
	}
	repo, ok := m.repoOf(j)
	if !ok {
		m.wait(ctx, j, state.Stalled, "no repo "+j.Repo+" in the config: its pull request can't be read")
		return
	}
	pr, branches, err := m.jobPR(ctx, repo.Name, &j)
	if err != nil {
		m.wait(ctx, j, state.Stalled, "couldn't read its pull request: "+err.Error())
		return
	}
	if pr == nil && j.Step != state.StepMerge && m.nothingToBuild(ctx, repo, j) {
		return
	}
	switch {
	case pr == nil && j.Step == "":
		m.typeStep(ctx, j, PullRequestLine, state.StepPullRequest, state.Working, 0, "")
	case pr == nil && j.Step == state.StepPullRequest:
		m.failTurn(ctx, j, NoPullRequest+" from "+strings.Join(branches, " or "))
	case pr == nil:
		m.wait(ctx, j, state.MergeStuck, "its pull request is gone: no pull request for "+j.Branch)
	case pr.State == "MERGED":
		m.merged(ctx, j, repo, pr)
	case pr.State != "OPEN":
		m.failTurn(ctx, j, fmt.Sprintf("its pull request #%d was closed", pr.Number))
	case j.Step == state.StepMerge:
		m.wait(ctx, j, state.MergeStuck, m.stuckReason(ctx, j, pr))
	case m.mergeOf(j, repo) == config.MergeAuto:
		m.typeStep(ctx, j, MergeLine, state.StepMerge, state.Merging, pr.Number, pr.URL)
	default:
		m.setPR(ctx, j.ID, pr, state.AwaitingMerge, WaitMergeClick)
	}
}

// mergeOf is the job's repo's Merge as the config has it now: unlike the job's other settings, a change to it
// applies to running jobs. A job whose repo is no longer in the config goes by the Merge it started with (saved).
func (m *Manager) mergeOf(j state.Job, saved config.Repo) string {
	if live, ok := m.Cfg.Repo(j.Repo); ok {
		return live.Merge
	}
	return saved.Merge
}

// MergeSettingChanged is a repo's Merge just edited: under Auto, each of its jobs waiting for the Merge click gets
// /code-factory:merge typed, as the click does (merging), or waits on you when a prompt on its screen won't take it
// (pr-open). Under Ask nothing moves: a merge already running carries on, and later turns wait for the click. Jobs
// waiting on you for another reason (pr-open, merge-stuck, stalled) are left alone.
func (m *Manager) MergeSettingChanged(ctx context.Context, repo string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	live, ok := m.Cfg.Repo(repo)
	if !ok || live.Merge != config.MergeAuto {
		return
	}
	for _, j := range m.Store.Jobs() {
		if j.Repo != repo || j.Status != state.AwaitingMerge {
			continue
		}
		m.typeStepFrom(ctx, state.AwaitingMerge, j, MergeLine, state.StepMerge, state.Merging, j.PR, j.PRURL)
	}
}

// Merge is your Merge click: it types /code-factory:merge into a job whose pull request is open and waits (for the
// click, after Merge Auto couldn't type it, or after a stuck merge). Any other job is Refused, as is a session that
// shows a prompt (nothing is typed then).
func (m *Manager) Merge(ctx context.Context, id string) (state.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.Store.Job(id)
	if !ok {
		return state.Job{}, NotFound{id}
	}
	if !j.Status.CanMerge() {
		return j, Refused{fmt.Sprintf("job %s has no pull request waiting to merge: it's %s", j.Name, j.Status)}
	}
	if err := m.TmuxOf(j).TypeLine(ctx, j.Pane, MergeLine); err != nil {
		return j, Refused{"couldn't type " + MergeLine + ": " + err.Error()}
	}
	err := m.move(ctx, id, func(j *state.Job) bool {
		j.Status, j.Step, j.Waiting, j.WaitKind, j.Error = state.Merging, state.StepMerge, "", "", ""
		return true
	})
	j, _ = m.Store.Job(id)
	return j, err
}

// typeStep types a skill line into the job's session and puts the job in status; when the session won't take it
// for a prompt on its screen, the job waits on you instead: pr-open when a pull request is open, needs you
// otherwise. Any other failure to type stalls it.
func (m *Manager) typeStep(ctx context.Context, j state.Job, line, step string, status state.Status, pr int, url string) {
	m.typeStepFrom(ctx, state.TurnEnded, j, line, step, status, pr, url)
}

// typeStepFrom is typeStep for a job still in status from.
func (m *Manager) typeStepFrom(ctx context.Context, from state.Status, j state.Job, line, step string, status state.Status, pr int, url string) {
	// From the line typed until the job is moved on, its session reads busy while the job is still in from: the screen
	// check leaves it alone then (typing), or it would put it back to working first and the step would be lost.
	key := j.ID + " typing"
	m.startSettle(key)
	defer m.endSettle(key)
	if err := m.TmuxOf(j).TypeLine(ctx, j.Pane, line); err != nil {
		why := "Code Factory couldn't type " + line + ": " + err.Error()
		waiting := state.Stalled
		if errors.As(err, new(tmux.Blocked)) {
			waiting = state.NeedsYou
			if pr != 0 {
				waiting = state.PROpen
			}
		}
		if pr != 0 {
			m.setPRFrom(ctx, from, j.ID, &prInfo{Number: pr, URL: url, State: "OPEN"}, waiting, why)
		} else {
			m.waitFrom(ctx, from, j, waiting, why)
		}
		return
	}
	m.changeFrom(ctx, j.ID, from, func(x *state.Job) {
		x.Status, x.Step, x.Waiting, x.WaitKind = status, step, "", ""
		if pr != 0 {
			x.PR, x.PRURL = pr, url
		}
	})
}

// wait puts the job in a status that waits on you, with why.
func (m *Manager) wait(ctx context.Context, j state.Job, status state.Status, why string) {
	m.waitFrom(ctx, state.TurnEnded, j, status, why)
}

func (m *Manager) waitFrom(ctx context.Context, from state.Status, j state.Job, status state.Status, why string) {
	m.changeFrom(ctx, j.ID, from, func(x *state.Job) {
		x.Status, x.Waiting, x.WaitKind = status, why, "flow"
		if status == state.MergeStuck {
			x.Error = why
		}
	})
}

func (m *Manager) setPR(ctx context.Context, id string, pr *prInfo, status state.Status, why string) {
	m.setPRFrom(ctx, state.TurnEnded, id, pr, status, why)
}

func (m *Manager) setPRFrom(ctx context.Context, from state.Status, id string, pr *prInfo, status state.Status, why string) {
	m.changeFrom(ctx, id, from, func(x *state.Job) {
		x.Status, x.Waiting, x.WaitKind, x.PR, x.PRURL = status, why, "flow", pr.Number, pr.URL
	})
}

// change applies a flow step to a job still in turn ended; a job something else moved meanwhile is left alone.
func (m *Manager) change(ctx context.Context, id string, f func(*state.Job)) {
	m.changeFrom(ctx, id, state.TurnEnded, f)
}

// changeFrom is move for a job the caller expects in status from: f is applied only to a job still in it. It returns
// the job as it now is, and whether it changed; a job in another status is left as it is, and nothing fires.
func (m *Manager) changeFrom(ctx context.Context, id string, from state.Status, f func(*state.Job)) (state.Job, bool, error) {
	j, ok, err := m.moved(ctx, id, func(j *state.Job) bool {
		if j.Status != from {
			return false
		}
		f(j)
		return true
	})
	if err != nil {
		slog.Error("moving a job on", "job", id, "error", err)
	}
	return j, ok, err
}

// NoPullRequest starts the Error of a job whose session ended its turns without a pull request: Auto doesn't start
// its item again until one of its issues changes.
const NoPullRequest = "its turn ended with no pull request"

// failTurn makes the job a failed one: its window goes, its claims are released, its worktree and branch stay.
func (m *Manager) failTurn(ctx context.Context, j state.Job, why string) {
	failed := m.fail(ctx, j, why)
	if _, err := m.recordEnd(ctx, j, func(x *state.Job) { failedAs(x, failed) }); err != nil {
		slog.Error("recording a job as failed", "job", j.Name, "repo", j.Repo, "why", why, "error", err)
	}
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

// CheckPRs is the refresh's look at jobs whose pull request waits on you (for the Merge click, after Merge Auto
// couldn't type the merge step, or on a stuck merge): one merged outside the session (on GitHub, by hand) finishes
// its job as a merge from the session does. It looks at the open review terminals' pull requests too (checkReviews).
func (m *Manager) CheckPRs(ctx context.Context) {
	defer m.checkReviews(ctx)()
	for _, j := range m.Store.Jobs() {
		if !j.Status.CanMerge() {
			continue
		}
		repo, ok := m.repoOf(j)
		if !ok {
			continue
		}
		pr, err := findPR(ctx, repo.Name, j.Branch)
		if err != nil {
			slog.Warn("reading a pull request", "job", j.Name, "repo", j.Repo, "error", err)
			continue
		}
		if pr == nil || pr.State != "MERGED" {
			continue
		}
		m.mu.Lock()
		if now, ok := m.Store.Job(j.ID); ok && now.Status == j.Status {
			m.merged(ctx, now, repo, pr)
		}
		m.mu.Unlock()
	}
}

// merged finishes a job whose pull request gh says is merged: its window goes, its claims are released, and its
// worktree is removed when nothing in it is unsaved (a dirty one is kept, and the note says so).
func (m *Manager) merged(ctx context.Context, j state.Job, repo config.Repo, pr *prInfo) {
	seen := j
	var errs []error
	note, err := m.endJob(ctx, &j, machine.RemoveIfClean)
	errs = append(errs, err)
	j.Status, j.Waiting, j.WaitKind, j.Error, j.Window, j.Pane = state.Merged, "", "", "", "", ""
	j.PR, j.PRURL = pr.Number, pr.URL
	errs = append(errs, m.release(ctx, &j, "was merged: "+pr.URL))
	j.Note = note
	if err := errors.Join(errs...); err != nil {
		j.Error = err.Error()
	}
	_, err = m.recordEnd(ctx, seen, func(x *state.Job) { // only what the merge changed, on the record as it is now
		x.Status, x.Waiting, x.WaitKind, x.Error, x.Window, x.Pane = j.Status, j.Waiting, j.WaitKind, j.Error, j.Window, j.Pane
		x.PR, x.PRURL, x.Claimed, x.Note = j.PR, j.PRURL, j.Claimed, j.Note
		if j.KillOnReach != "" {
			x.KillOnReach = j.KillOnReach
		}
	})
	if err != nil {
		slog.Error("recording a job as merged", "job", j.Name, "repo", j.Repo, "pr", pr.URL, "error", err)
	}
}

// jobWindow is the window id of j's to end: killed only while it still has j's name. A tmux server that took the place of
// the one j ran on gives out the same ids again, so another job's window, or yours, may have it.
func jobWindow(j state.Job, id string) machine.Window {
	return machine.Window{ID: id, Name: tmux.WindowName(j.Name)}
}

// endJob ends j's window (jobWindow) and applies rule to its worktree (machine.End), and returns the note on its
// worktree. On a worker that can't be reached, the window is noted on j to kill once the worker is back (KillOnReach,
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
		err = fmt.Errorf("worker %s %w", j.Worker, machine.ErrUnreachable)
	} else {
		ended, err = m.end(ctx, j.Worker, e)
	}
	if errors.Is(err, machine.ErrUnreachable) {
		j.KillOnReach = j.Window
		if rule == machine.Keep || j.Worktree == "" {
			return "", nil
		}
		return "worktree kept: " + err.Error(), nil
	}
	if err != nil && ended.Note == "" && rule != machine.Keep && j.Worktree != "" {
		return "worktree kept: " + err.Error(), err
	}
	return ended.Note, err
}

// stuckReason is why a merge step ended with its pull request still open: the merge skill's MERGE STUCK line (from
// the Stop hook's message, or else its screen), or what it claimed against what GitHub says. Without a window to read
// (no pane, or tmux can't capture it) the reason says the window is gone rather than pointing at it.
func (m *Manager) stuckReason(ctx context.Context, j state.Job, pr *prInfo) string {
	if r := stuckLine.FindStringSubmatch(j.LastLine); r != nil {
		return r[1]
	}
	if mergedLine.MatchString(j.LastLine) {
		return fmt.Sprintf("the session said merged, but GitHub says pull request #%d is %s", pr.Number, strings.ToLower(pr.State))
	}
	if j.Pane == "" {
		return noWindow
	}
	screen, err := m.TmuxOf(j).Capture(ctx, j.Pane, 0)
	if err != nil {
		return noWindow
	}
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if r := stuckLine.FindStringSubmatch(strings.TrimSpace(lines[i])); r != nil {
			return r[1]
		}
	}
	return noResult
}

// jobPR is the job's pull request and the branches it looked on: the job's branch first, then the branch checked out
// in its worktree when the session moved to another one (an implement skill that made its own integration branch).
// A pull request found on that other branch makes it the job's branch, saved, so later looks (the refresh, the
// merge) find it too.
func (m *Manager) jobPR(ctx context.Context, repo string, j *state.Job) (*prInfo, []string, error) {
	branches := []string{j.Branch}
	pr, err := findPR(ctx, repo, j.Branch)
	if err != nil || pr != nil {
		return pr, branches, err
	}
	current, _ := m.machineFor(j.Worker).Branch(ctx, j.Worktree) // "" when it can't be read
	if current == "" || current == j.Branch {
		return nil, branches, nil
	}
	branches = append(branches, current)
	if pr, err = findPR(ctx, repo, current); err != nil || pr == nil {
		return pr, branches, err
	}
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.Branch = current; return true }); err != nil {
		slog.Error("saving a job's branch", "job", j.Name, "branch", current, "error", err)
	}
	j.Branch = current
	return pr, branches, nil
}

// prInfo is a job's pull request as gh reports it.
type prInfo struct {
	Number int    `json:"number"`
	State  string `json:"state"` // OPEN, MERGED or CLOSED
	URL    string `json:"url"`
}

// everyPR is a --limit that leaves no pull request out: gh reads pages until it has them all.
const everyPR = "1000000"

// findPR is the newest pull request from branch in repo itself, nil when there is none: `gh pr list` finds it,
// `gh pr view` says where it stands. --head matches a branch's name in any repository, so anyone can open one under
// that name from a fork: those are passed over, and all are read so that they can't push repo's own past a limit.
func findPR(ctx context.Context, repo, branch string) (*prInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := ghOut(ctx, "pr", "list", "--repo", repo, "--head", branch, "--state", "all", "--json", "number,isCrossRepository", "--limit", everyPR)
	if err != nil {
		return nil, err
	}
	var list []struct {
		Number          int
		CrossRepository bool `json:"isCrossRepository"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	number := 0
	for _, pr := range list { // newest first
		if !pr.CrossRepository {
			number = pr.Number
			break
		}
	}
	if number == 0 {
		return nil, nil
	}
	out, err = ghOut(ctx, "pr", "view", strconv.Itoa(number), "--repo", repo, "--json", "number,state,url")
	if err != nil {
		return nil, err
	}
	var pr prInfo
	if err := json.Unmarshal(out, &pr); err != nil {
		return nil, fmt.Errorf("gh pr view: %w", err)
	}
	return &pr, nil
}

func ghOut(ctx context.Context, args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("gh %s %s: %s", args[0], args[1], msg)
	}
	return out, nil
}

// lastLine is the last non-empty line of a turn's last message.
func lastLine(message string) string {
	lines := strings.Split(message, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}
