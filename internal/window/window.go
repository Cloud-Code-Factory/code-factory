// Package window has the rules for a window: the tmux window a job's session or a blank terminal runs in, on the Mac or
// on a worker. Its record (state.WindowRecord) is on its owner's entry in the state file; what is still to end on a
// worker that couldn't be reached is read and set here, and nowhere else. The machine does the ending (ADR 0010): a
// Window says which window it is, whose, and what to do when its machine can't be reached. It knows nothing of a job's
// statuses or claims, nor of a terminal's grant: those stay with their owner, around it.
package window

import (
	"fmt"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// owner is what differs between a job's window and a blank terminal's. What becomes of the worktree once a worker is
// back differs too, by terminal: Window.later.
type owner struct {
	what string // in the log
	uses string // before its name, in what keeps a worker in use
	// byNumber: a window tmux lists is its own by its number alone. Otherwise it also needs the mark it carries, or the
	// name when it carries none. Ending one always needs more than the number (Window.own).
	byNumber bool
	// goes: its entry in the state file goes once its window has ended, or its worker was removed. Otherwise it stays,
	// with nothing left to end.
	goes bool
}

var (
	job      = owner{what: "job", byNumber: true}
	terminal = owner{what: "terminal", uses: "terminal ", goes: true}
)

// Window is a window as its owner's entry had it when it was read.
type Window struct {
	state.WindowRecord
	Owner string // the job's or terminal's id
	Name  string // the job's or terminal's name

	owner owner
	open  bool           // its owner still runs in it, or is about to
	since time.Time      // when its owner started: a worker added later isn't the one it is on
	own   machine.Window // what a window must have to be ended as this one, its number aside

	worktree, branch, base string
	keepBranch             bool
	later                  machine.Rule // what becomes of the worktree once its worker is back
}

// OfJob is job j's window. It is told by its name when it is ended, and its worktree is kept once its worker is back.
func OfJob(j state.Job) Window {
	return Window{WindowRecord: j.WindowRecord, Owner: j.ID, Name: j.Name, owner: job, open: j.Status.Live(), since: j.Started,
		own: machine.Window{Name: tmux.WindowName(j.Name)}, worktree: j.Worktree, branch: j.Branch, later: machine.Keep}
}

// OfTerminal is blank terminal t's window. It is told by the mark it carries (tmux.TerminalOption), which survives a
// rename by hand, or by its name when it was opened before code-factory marked them; its worktree goes by CloseRule.
func OfTerminal(t state.Terminal) Window {
	w := Window{WindowRecord: t.WindowRecord, Owner: t.ID, Name: t.Name, owner: terminal, open: t.KillOnReach == "", since: t.Created,
		own: machine.Window{Terminal: t.ID}, worktree: t.Worktree, branch: t.Branch, base: t.Base, keepBranch: t.HadBranch,
		later: CloseRule(t)}
	if !SharedName(t) {
		w.own.Name = t.Name
	}
	return w
}

// All is the windows of jobs, then those of terminals.
func All(jobs []state.Job, terminals []state.Terminal) []Window {
	out := make([]Window, 0, len(jobs)+len(terminals))
	for _, j := range jobs {
		out = append(out, OfJob(j))
	}
	for _, t := range terminals {
		out = append(out, OfTerminal(t))
	}
	return out
}

// Open is whether its owner still runs: a live job, or a terminal that wasn't closed. Only an open window counts as
// using its machine: one still to end there (Left) never does, as a worker gone for good would never let it go.
func (w Window) Open() bool { return w.open }

// Left is whether something is still to end on its worker: it ended while the worker couldn't be reached.
func (w Window) Left() bool { return w.KillOnReach != "" }

// Is is whether listed, which tmux on w's machine lists, is w. For a terminal its number alone isn't enough: once the
// tmux server that held it exits (a terminal's exit can close the session's last window), a later server can give the
// number to another window, which hasn't its mark. A job's is matched by its number alone.
func (w Window) Is(listed tmux.Window) bool {
	switch {
	case w.Window == "" || listed.ID != w.Window:
		return false
	case w.owner.byNumber:
		return true
	case listed.Terminal != "":
		return listed.Terminal == w.own.Terminal
	}
	return w.own.Name != "" && listed.Name == w.own.Name
}

// Known is whether listed, a window on worker ("" the Mac), is one code-factory knows by w, so not an unknown one: w
// itself while it is open, or what is still to end there. A window with no mark yet counts by its name too, even a name
// others can have (SharedName): a worker's windows may have been read while it was being made, and here it is only
// listed or not.
func (w Window) Known(worker string, listed tmux.Window) bool {
	if w.Worker != worker {
		return false
	}
	unmarked := listed.Terminal == "" && listed.ID == w.Window && listed.Name == w.Name
	return w.open && (w.Is(listed) || unmarked) || w.Left() && w.KillOnReach == listed.ID
}

// InUse is what uses the machine alias ("" the Mac), and keeps a worker from being removed: its live jobs, by name, and
// its open blank terminals, as "terminal <name>".
func InUse(jobs []state.Job, terminals []state.Terminal, alias string) []string {
	var out []string
	for _, w := range All(jobs, terminals) {
		if w.open && w.Worker == alias {
			out = append(out, w.owner.uses+w.Name)
		}
	}
	return out
}

// InUseIn is InUse of the jobs and terminals in store.
func InUseIn(store *state.Store) func(alias string) []string {
	return func(alias string) []string { return InUse(store.Jobs(), store.Terminals(), alias) }
}

// CloseRule is what becomes of t's worktree when it ends. A review terminal's branch isn't its own, so what counts is
// whether origin has all of it. A fork's has a branch of its own, as any Claude terminal has.
func CloseRule(t state.Terminal) machine.Rule {
	if t.PullRequest > 0 && !t.Fork {
		return machine.RemoveIfPushed
	}
	return machine.RemoveIfUntouched
}

// TerminalName is the name blank terminal t is given: <repo>-<kind>-<id4>, for a triage terminal
// <repo>-triage-<issue>, for an explain terminal <repo>-explain-<issue>, or for a review terminal <repo>-review-<pull request>, with the repo shortened when the whole
// is too long for a window name.
func TerminalName(t state.Terminal) string {
	_, repo, _ := strings.Cut(t.Repo, "/")
	switch {
	case t.Issue > 0 && t.Explain != "":
		return tmux.WindowNameEnding(repo, fmt.Sprintf("-explain-%d", t.Issue))
	case t.Issue > 0:
		return tmux.WindowNameEnding(repo, fmt.Sprintf("-triage-%d", t.Issue))
	case t.PullRequest > 0:
		return tmux.WindowNameEnding(repo, fmt.Sprintf("-review-%d", t.PullRequest))
	}
	return tmux.WindowName(fmt.Sprintf("%s-%s-%s", repo, t.Kind, t.ID[:min(4, len(t.ID))]))
}

// SharedName is whether t's name can be another terminal's too: a triage, explain or review terminal named for its issue or pull
// request, not its id. An unmarked window of that name is never taken for t's: windows of such terminals are always
// marked, and one just made for a later terminal has no mark yet (tmux.NewWindow).
func SharedName(t state.Terminal) bool {
	return (t.Issue > 0 || t.PullRequest > 0) && t.Name == TerminalName(t)
}
