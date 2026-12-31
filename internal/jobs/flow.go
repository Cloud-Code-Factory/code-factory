package jobs

// The PR and merge flow. When a job's turn ends, GitHub says where its pull request stands and the flow moves
// the job on:
//
//   - no pull request, and the session's last line reports NOTHING TO BUILD on a branch with no work of its own: it
//     waits for you to close the issues already built or end the job (nothing-to-build, in Needs you; nothing.go);
//   - no merged or closed pull request, outside the merge step, and the session's last line reports WAITING FOR YOU: it
//     waits for your answer (needs-you, or pr-open with a pull request open; waiting.go), and nothing is typed. So does a
//     pull request step that ended with no pull request and no report, but on a question;
//   - no pull request after its work: /code-factory:pull-request is typed into its session (working);
//   - no pull request after that step: a failed job (window killed, claims released, worktree kept, and a
//     notification); the pull request is looked for from the job's branch and from the one its worktree has out. A
//     job that was resumed is stalled instead, its window and claims kept, and the same goes for one whose pull request
//     was closed;
//   - a pull request open: Merge Ask waits for your Merge click (awaiting-merge, in Needs you); Merge Auto types
//     /code-factory:merge (merging), or waits on you when a prompt on the screen won't let it (pr-open). Merge is
//     read live (mergeOf), and switching a repo to Auto merges its jobs waiting for the click (MergeSettingChanged);
//   - after the merge step, what GitHub says of it decides: merged releases the claims, kills the window and removes the
//     worktree when nothing in it is unsaved (merged); anything else is a stuck merge (merge-stuck, in Needs you,
//     with the MERGE STUCK reason the merge skill ends on), a failed job that keeps its session for you;
//   - a session that isn't responding, with nothing typed, or a read that GitHub's rate limit stops: the step is taken again
//     once the session responds and GitHub may be asked (stepWaits);
//   - anything that stops the flow and is no prompt (the pull request can't be read, tmux won't type): stalled, in
//     Needs you with why, without its slot.
//
// Merged is never taken from the session's word: only from GitHub's.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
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

// turnEnded moves a job whose turn ended on to its next step. One that is over ends as endAs has it, which logs what
// went wrong.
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
	if m.stepWaits(j, err) {
		return
	}
	if err != nil {
		m.wait(ctx, j, state.Stalled, "couldn't read its pull request: "+err.Error())
		return
	}
	if pr == nil && j.Step != state.StepMerge && m.nothingToBuild(ctx, repo, j) {
		return
	}
	if (pr == nil || pr.State == "OPEN") && j.Step != state.StepMerge && m.waitForAnswer(ctx, j, pr) {
		return
	}
	switch {
	case pr == nil && j.Step == "":
		m.typeStep(ctx, j, PullRequestLine, state.StepPullRequest, state.Working, 0, "")
	case pr == nil && j.Step == state.StepPullRequest:
		m.noPullRequest(ctx, j, NoPullRequest+" from "+strings.Join(branches, " or "))
	case pr == nil:
		m.wait(ctx, j, state.MergeStuck, "its pull request is gone: no pull request for "+j.Branch)
	case pr.State == "MERGED":
		_, _ = m.endAs(ctx, j, mergedWith(pr))
	case pr.State != "OPEN":
		m.noPullRequest(ctx, j, fmt.Sprintf("its pull request #%d was closed", pr.Number))
	case j.Step == state.StepMerge:
		why, err := m.stuckReason(ctx, j, pr)
		if m.stepWaits(j, err) {
			return
		}
		m.wait(ctx, j, state.MergeStuck, why)
	case m.mergeOf(j, repo) == config.MergeAuto:
		m.typeStep(ctx, j, MergeLine, state.StepMerge, state.Merging, pr.Number, pr.URL)
	default:
		m.setPR(ctx, j.ID, pr, state.AwaitingMerge, WaitMergeClick)
	}
}

// noPullRequest is a turn that ended with no pull request to go on with: the job fails or, once it was resumed by hand,
// waits on you with its window and claims kept (stalled), as you may be working in it.
func (m *Manager) noPullRequest(ctx context.Context, j state.Job, why string) {
	if j.Resumed() {
		m.wait(ctx, j, state.Stalled, why)
		return
	}
	_, _ = m.endAs(ctx, j, failedFor(why))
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
	m.mergeWaiting(ctx, func(j state.Job) bool { return j.Repo == repo })
}

// mergeWaiting types the merge step into each job waiting for the Merge click that which picks, where Merge is Auto now.
func (m *Manager) mergeWaiting(ctx context.Context, which func(state.Job) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.Store.Jobs() {
		if j.Status != state.AwaitingMerge || !which(j) {
			continue
		}
		if !m.mergesByItself(j.Repo) {
			continue
		}
		m.typeStepFrom(ctx, state.AwaitingMerge, j, MergeLine, state.StepMerge, state.Merging, j.PR, j.PRURL)
	}
}

// mergesByItself is whether repo's Merge is Auto now.
func (m *Manager) mergesByItself(repo string) bool {
	live, ok := m.Cfg.Repo(repo)
	return ok && live.Merge == config.MergeAuto
}

// Merge is your Merge click: it types /code-factory:merge into a job whose pull request is open and waits (for the
// click, for your answer, after Merge Auto couldn't type it, or after a stuck merge). Any other job is Refused, as is a session that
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
	if err := m.TmuxOf(j.Worker).TypeLine(ctx, j.Pane, MergeLine); err != nil {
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
// otherwise. A session that isn't responding, with nothing typed, leaves the job where it is, to be tried again
// (stepWaits). Any other failure to type stalls it.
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
	if err := m.TmuxOf(j.Worker).TypeLine(ctx, j.Pane, line); err != nil {
		if m.stepWaits(j, err) {
			return
		}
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

// stepWaits is whether err says that job j's session wasn't responding, with nothing typed, or that GitHub limits requests:
// its next step then waits, and j keeps its status. Each check that reads its screen idle tries the step again (stepAgain):
// while GitHub still can't be asked that sends nothing, and it waits on. The wait is saved, so a restart doesn't lose it.
func (m *Manager) stepWaits(j state.Job, err error) bool {
	var n tmux.NotResponding
	if (!errors.As(err, &n) || n.Typed) && !github.IsRateLimit(err) {
		return false
	}
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool {
		if x.StepWaits || x.Status != j.Status || !x.Since.Equal(j.Since) {
			return false
		}
		x.StepWaits = true
		return true
	}); err != nil {
		slog.Error("saving that a job's next step waits", "job", j.Name, "error", err)
	}
	return true
}

// stepAgain takes the step of job id that waited (stepWaits), on its own: it reads GitHub and waits on m.mu.
// What the step is, is decided afresh: a merge that waits for your click by now is none.
func (m *Manager) stepAgain(ctx context.Context, id string) {
	key := id + " step"
	if !m.startSettle(key) {
		return // it is being taken
	}
	go func() {
		defer m.endSettle(key)
		ctx := context.WithoutCancel(ctx)
		m.turnEnded(ctx, id)
		m.mergeWaiting(ctx, func(j state.Job) bool { return j.ID == id && j.StepWaits })
		if _, _, err := m.Store.Update(id, func(x *state.Job) bool {
			if !x.StepWaits || x.Status != state.AwaitingMerge || m.mergesByItself(x.Repo) {
				return false
			}
			x.StepWaits = false
			return true
		}); err != nil {
			slog.Error("saving that a job's next step no longer waits", "job", id, "error", err)
		}
	}()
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

// CheckPRs is the refresh's look at jobs whose pull request waits on you (for the Merge click, for your answer,
// after Merge Auto couldn't type the merge step, or on a stuck merge): one merged outside the session (on GitHub, by hand) finishes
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
			warnUnread(err, "reading a pull request", "job", j.Name, "repo", j.Repo)
			continue
		}
		if pr == nil || pr.State != "MERGED" {
			continue
		}
		m.mu.Lock()
		_, _ = m.endAs(ctx, j, mergedWith(pr)) // left alone if it moved since it was listed
		m.mu.Unlock()
	}
}

// stuckReason is why a merge step ended with its pull request still open: the merge skill's MERGE STUCK line (from
// the Stop hook's message, or else its screen), or what it claimed against what GitHub says. Without a window to read
// (no pane, or tmux says it isn't there) the reason says the window is gone rather than pointing at it. An error is a
// session that isn't responding: its screen may have the reason.
func (m *Manager) stuckReason(ctx context.Context, j state.Job, pr *prInfo) (string, error) {
	if r := stuckLine.FindStringSubmatch(j.LastLine); r != nil {
		return r[1], nil
	}
	if mergedLine.MatchString(j.LastLine) {
		return fmt.Sprintf("the session said merged, but GitHub says pull request #%d is %s", pr.Number, strings.ToLower(pr.State)), nil
	}
	if j.Pane == "" {
		return noWindow, nil
	}
	screen, err := m.TmuxOf(j.Worker).Capture(ctx, j.Pane, 0)
	if tmux.Gone(err) {
		return noWindow, nil
	}
	if err != nil {
		return "", tmux.NotResponding{Err: err}
	}
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if r := stuckLine.FindStringSubmatch(strings.TrimSpace(lines[i])); r != nil {
			return r[1], nil
		}
	}
	return noResult, nil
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

// prInfo is a job's pull request as GitHub has it.
type prInfo struct {
	Number int    `json:"number"`
	State  string `json:"state"` // OPEN, MERGED or CLOSED
	URL    string `json:"url"`
}

// findPR is the newest pull request from branch in repo itself, nil when there is none. GitHub matches a branch's name in
// any repository, so anyone can open one under that name from a fork: those are passed over, however many there are.
func findPR(ctx context.Context, repo, branch string) (*prInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	type data struct {
		Repository struct {
			PullRequests struct {
				Nodes []struct {
					prInfo
					CrossRepository bool `json:"isCrossRepository"`
				} `json:"nodes"`
				PageInfo github.PageInfo `json:"pageInfo"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	owner, name, _ := strings.Cut(repo, "/")
	q := github.Question{Query: branchPullsQuery, Vars: map[string]any{"owner": owner, "name": name, "branch": branch}}
	var found *prInfo
	err := github.Query(ctx, q, func(d data) github.PageInfo {
		for _, pr := range d.Repository.PullRequests.Nodes { // newest first
			if !pr.CrossRepository {
				found = &pr.prInfo
				return github.PageInfo{}
			}
		}
		return d.Repository.PullRequests.PageInfo
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

const branchPullsQuery = `query($owner: String!, $name: String!, $branch: String!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(first: 100, headRefName: $branch, orderBy: {field: CREATED_AT, direction: DESC}, after: $endCursor) {
      nodes { number state url isCrossRepository }
      pageInfo { hasNextPage endCursor }
    }
  }
}`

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
