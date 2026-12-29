package jobs

// Waiting for an answer. A session that stops to wait for you (you asked for a pause, or something is yours to decide)
// ends its last message with the WAITING FOR YOU line the skills give. The job then waits on you with what it needs, in
// Needs you, and nothing is typed into its session: needs you with no pull request, pr-open with one open. It keeps its
// claims, window and slot. Once you answer, its session works again in the step it was in, and the end of that turn is
// decided afresh (turnEnded).

import (
	"context"
	"regexp"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// WaitAnswer is the wait kind of a job whose session ended its turn to wait for your answer. Its screen is idle all the
// while, so an idle screen doesn't say it was answered, as it does of a prompt.
const WaitAnswer = "answer"

// askedStatus is the status of a job that waits for your answer, by whether its pull request is open.
func askedStatus(prOpen bool) state.Status {
	if prOpen {
		return state.PROpen
	}
	return state.NeedsYou
}

const waitingPrefix = "WAITING FOR YOU"

// waitingLine is the report: what the session needs, in one line.
var waitingLine = regexp.MustCompile(`^` + waitingPrefix + `: (.+)$`)

// awaitsAnswer is whether j waits for your answer to what its session ended its turn on.
func awaitsAnswer(j state.Job) bool {
	return j.WaitKind == WaitAnswer && (j.Status == state.NeedsYou || j.Status == state.PROpen)
}

// lastWords is what j's turn ended on: its last message's last line or, when no message came, the rows of the last
// paragraph on its screen, where a line can be wrapped. An error is a screen that couldn't be read: its worker can't be
// reached, or the session isn't responding (tmux.NotResponding).
func (m *Manager) lastWords(ctx context.Context, j state.Job) ([]string, error) {
	if j.LastLine != "" {
		return []string{j.LastLine}, nil
	}
	if j.Pane == "" {
		return nil, nil
	}
	screen, err := m.TmuxOf(j.Worker).Capture(ctx, j.Pane, 0)
	if err != nil {
		if _, away := m.Away(window.OfJob(j)); away {
			return nil, err
		}
		if tmux.Gone(err) {
			return nil, nil
		}
		return nil, tmux.NotResponding{Err: err}
	}
	// Only the message the turn ended on counts, not a report further up from an earlier turn.
	return strings.Split(tmux.LastParagraph(screen), "\n"), nil
}

// reportLine is the report among rows that starts with prefix, its wrapped rows joined, or "".
func reportLine(rows []string, prefix string) string {
	for i := range rows {
		if strings.HasPrefix(strings.TrimSpace(rows[i]), prefix) {
			return strings.Join(rows[i:], " ")
		}
	}
	return ""
}

// waitingFor is what a session that ended its turn on rows waits for you for, or "": what its report says or, when
// question is true, a question it ended on.
func waitingFor(rows []string, question bool) string {
	if f := waitingLine.FindStringSubmatch(strings.TrimSpace(reportLine(rows, waitingPrefix))); f != nil {
		return strings.TrimSpace(f[1])
	}
	if question && len(rows) > 0 && tmux.EndsInQuestion(rows[len(rows)-1]) {
		return strings.Join(rows, " ")
	}
	return ""
}

// waitForAnswer moves job j, whose turn ended outside the merge step with pr open or nil, on when its session stopped to
// wait for you. It is false, with j left alone, when it didn't. A question with no report counts only where the job would
// otherwise fail: a pull request step that ended with no pull request.
func (m *Manager) waitForAnswer(ctx context.Context, j state.Job, pr *prInfo) bool {
	rows, err := m.lastWords(ctx, j)
	if m.stepWaits(j, err) {
		return true
	}
	if err != nil {
		if pr != nil {
			return false // the pull request says what is next
		}
		m.wait(ctx, j, state.Stalled, "couldn't read its screen: "+err.Error())
		return true
	}
	why := waitingFor(rows, pr == nil && j.Step == state.StepPullRequest)
	if why == "" {
		return false
	}
	m.change(ctx, j.ID, func(x *state.Job) {
		x.Status, x.Waiting, x.WaitKind = askedStatus(pr != nil), why, WaitAnswer
		if pr != nil {
			x.PR, x.PRURL = pr.Number, pr.URL
		}
	})
	return true
}
