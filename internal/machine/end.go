package machine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// Window is a window to end, as plain values: its tmux id, and what tells it is still its owner's. With neither Name
// nor Terminal, the id alone does.
type Window struct {
	ID string // "@N"; empty: no window to kill
	// Name, when set, is the name the window must still have: a job's, or a blank terminal's window that carries no
	// mark (one opened before code-factory marked them).
	Name string
	// Terminal, when set, is the blank terminal the window must be marked for (tmux.TerminalOption); a window with no
	// mark is the terminal's while it has Name.
	Terminal string
}

// Rule is what End does with a window's worktree.
type Rule int

const (
	// Keep keeps the worktree and its branch (a stopped or failed job).
	Keep Rule = iota
	// RemoveIfClean removes the worktree when nothing in it is unsaved, and keeps its branch (a merged job).
	RemoveIfClean
	// RemoveIfUntouched removes the worktree and its branch when nothing in it is unsaved, it still has its own branch
	// checked out, and that branch has no commits since its base (a closed blank Claude terminal).
	RemoveIfUntouched
	// RemoveIfPushed removes the worktree and its branch when nothing in it is unsaved, it still has its own branch
	// checked out, and origin has every commit of it, as last fetched or pushed there or as Ending.Pushed says (a closed
	// review terminal). Origin's own branch stays.
	RemoveIfPushed
	// Discard removes the worktree and its branch whatever is in them (a blank terminal whose window never opened).
	Discard
)

// Ending is a window to end and what to do with its worktree. The worktree is one Start.Worktree made:
// <checkout>/.claude/worktrees/<name>, or Start.BranchWorktree. Branch and Base are its own branch and the commit it
// started at, for every rule that removes the branch.
type Ending struct {
	Window   Window
	Worktree string // "" none
	Rule     Rule
	Branch   string
	Base     string
	// KeepBranch keeps the branch when a rule that removes it removes the worktree: it was there before the worktree
	// (Worktree.HadBranch).
	KeepBranch bool
	// Pushed are commits known to be on GitHub, by ID: for RemoveIfPushed, each counts as origin's, with all it is made
	// on, though no branch of origin's here has it (the branch was deleted there, and its remote-tracking ref pruned).
	Pushed []string
	// Images is whose pasted images go once the window has (SaveImage's owner); "" none.
	Images string
}

// Ended is what End did: whether it killed the window, and a note that says what it did with the worktree and, when
// it kept any of it, why ("" when there was nothing to do).
type Ended struct {
	Killed bool
	Note   string
	// Unpushed: RemoveIfPushed kept the worktree for commits not known to be on origin. Ending it again with
	// Ending.Pushed removes it when they are.
	Unpushed bool
}

// endLimit bounds End: on a worker, a connection that dropped without a word answers nothing (ErrUnreachable), and
// on the Mac a tmux that hangs would hold End's caller. An End that removes a worktree, on the Mac or a worker, is
// given worktreeLimit instead: removing a large one (its node_modules, on a slow disk) can take longer than endLimit,
// and one cut short leaves the worktree half removed and its branch kept. Variables so a test can shorten them.
var (
	endLimit      = 20 * time.Second
	worktreeLimit = 5 * time.Minute
)

// worktreeMark is the line End's step prints once the window is seen to and it starts on the worktree: the machine
// answered, so a deadline that passes after it is a slow removal, not a machine that can't be reached.
const worktreeMark = "worktree"

// End kills the window if it is still its owner's, then applies the worktree rule, in one round trip on a worker. It
// can be called again: a window or worktree that is already gone is not an error. A window that can't be read or
// killed is an error, and then the worktree is left as it is. A worktree whose removal outlasts worktreeLimit is an
// error too, but not ErrUnreachable: the machine answered (the window was seen to), so a worker isn't noted down for
// it.
func (m Machine) End(ctx context.Context, e Ending) (Ended, error) {
	// Bounded on the Mac too: its callers hold the jobs' lock, and a tmux that doesn't answer mustn't hold it for ever.
	limit := endLimit
	if e.Worktree != "" && e.Rule != Keep {
		limit = worktreeLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	rule := [...]string{Keep: "keep", RemoveIfClean: "clean", RemoveIfUntouched: "untouched", RemoveIfPushed: "pushed", Discard: "discard"}[e.Rule]
	keep := ""
	if e.KeepBranch {
		keep = "keep"
	}
	args := []string{e.Window.ID, e.Window.Name, e.Window.Terminal, e.Worktree, rule, e.Branch, e.Base, strings.Join(slices.DeleteFunc(slices.Clone(e.Pushed), notCommitID), " "), keep}
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = quote(a)
	}
	images := ""
	if e.Images != "" {
		dir, err := m.imageFolder(e.Images)
		if err != nil {
			return Ended{}, err
		}
		images = dir
	}
	script := "set -- " + strings.Join(q, " ") + "\ntm() { " + m.a.tmux() + ` "$@"; }` + "\nsession=" + quote(sessions.TmuxSession) +
		"\nmark=" + quote(tmux.TerminalOption) + "\nimages=" + images + "\n" + endScript
	out, err := m.a.run(ctx, script, nil)
	var got Ended
	rest := string(out)
	if after, ok := strings.CutPrefix(rest, "killed\n"); ok {
		got.Killed, rest = true, after
	}
	rest, removing := strings.CutPrefix(rest, worktreeMark+"\n")
	rest, got.Unpushed = strings.CutPrefix(rest, unpushedMark+"\n")
	if err != nil {
		if removing && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			m.a.answered()
			return got, fmt.Errorf("removing its worktree%s took longer than %s: it may be partly removed", m.a.on(), limit)
		}
		return Ended{}, m.failed("ending its window", err)
	}
	switch {
	case strings.HasPrefix(rest, "unreadable\t"):
		return got, fmt.Errorf("reading its window%s: %s", m.a.on(), strings.TrimSpace(strings.TrimPrefix(rest, "unreadable\t")))
	case strings.HasPrefix(rest, "unkilled\t"):
		return got, fmt.Errorf("killing its window%s: %s", m.a.on(), strings.TrimSpace(strings.TrimPrefix(rest, "unkilled\t")))
	case strings.HasPrefix(rest, "note\t"):
		got.Note = strings.TrimSpace(strings.TrimPrefix(rest, "note\t"))
	case strings.TrimSpace(rest) != "":
		return got, fmt.Errorf("ending its window%s: the machine said %q", m.a.on(), out)
	}
	return got, nil
}

// unpushedMark is the line End's step prints before its note when it is Ended.Unpushed.
const unpushedMark = "unpushed"

// notCommitID is whether s isn't a full commit ID.
func notCommitID(s string) bool { return !commitID.MatchString(s) }

// NoteBranchKept is Ended's Note when the worktree went and its branch stayed for Ending.KeepBranch.
const NoteBranchKept = "worktree removed, branch kept: it was there before"

// endScript is End's step, with $1 to $9 the window's id, name and terminal, the worktree, the rule, the branch, the
// base, the commits known to be pushed and whether the branch stays, tm the machine's tmux, $session and $mark code-factory's tmux session and the terminal mark, and $images
// its owner's pasted images, which go unless the window couldn't be read or killed. It
// prints "killed" when it killed the window, then "worktree" (worktreeMark) when it goes on to the worktree, then one
// of: what it did with the worktree (note), or why the window
// couldn't be read (unreadable) or killed (unkilled), after which the worktree is left alone.
const endScript = `w=$1 wname=$2 term=$3 wt=$4 rule=$5 branch=$6 base=$7 pushed=$8 keep=$9
if [ -n "$w" ]; then
	if ws=$(tm list-windows -t "=$session" -F "#{window_id} #{$mark} #{window_name}" 2>&1); then
		own=
		while IFS= read -r line; do
			id=${line%% *} rest=${line#* }
			opt=${rest%% *} name=${rest#* }
			[ "$id" = "$w" ] || continue
			if [ -n "$term" ] && [ -n "$opt" ]; then
				[ "$opt" = "$term" ] && own=1
			elif [ -n "$wname" ]; then
				[ "$name" = "$wname" ] && own=1
			elif [ -z "$term" ]; then
				own=1
			fi
		done <<EOF
$ws
EOF
		if [ -n "$own" ]; then
			if said=$(tm kill-window -t "$w" 2>&1); then
				echo killed
			else
				printf 'unkilled\t%s\n' "$said"
				exit 0
			fi
		fi
	elif tm has-session -t "=$session" 2>/dev/null; then
		printf 'unreadable\t%s\n' "$ws"
		exit 0
	fi
fi
[ -z "$images" ] || rm -rf "$images" 2>/dev/null
note() { printf 'note\t%s\n' "$1"; exit 0; }
[ -n "$wt" ] && [ "$rule" != keep ] && [ -e "$wt" ] || exit 0
echo worktree
d=${wt%/.claude/worktrees/*}
force=
case $rule in
untouched | pushed)
	cur=$(git -C "$wt" branch --show-current 2>/dev/null) || cur=
	[ "$cur" = "$branch" ] || note "worktree kept: it has \"$cur\" checked out, not $branch"
	if [ "$rule" = pushed ]; then
		on=
		for c in $pushed; do # those not here say nothing of what is
			if git -C "$wt" cat-file -e "$c^{commit}" 2>/dev/null; then on="$on $c"; fi
		done
		own=$(git -C "$wt" rev-list -n 1 HEAD --not "$base" $on --remotes=origin -- 2>/dev/null) || note "worktree kept: git rev-list failed: exit status $?"
		if [ -n "$own" ]; then
			echo unpushed
			note "worktree kept: $branch has commits that aren't pushed"
		fi
	else
		tip=$(git -C "$wt" rev-parse HEAD 2>/dev/null) || note "worktree kept: git rev-parse failed: exit status $?"
		[ "$tip" = "$base" ] || note "worktree kept: $branch has commits of its own"
	fi
	;;
discard) force=--force ;;
esac
if [ "$rule" != discard ]; then
	st=$(git -C "$wt" status --porcelain 2>/dev/null) || note "worktree kept: git status failed: exit status $?"
	[ -z "$st" ] || note "worktree kept: it has unsaved changes"
fi
said=$(git -C "$d" worktree remove $force "$wt" 2>&1) || note "worktree kept: git worktree remove: $said"
[ "$rule" = clean ] && note "worktree removed"
[ -z "$keep" ] || note "` + NoteBranchKept + `"
said=$(git -C "$d" branch -D "$branch" 2>&1) || note "worktree removed, branch kept: git branch -D: $said"
note "worktree and branch removed"
`

// ownWorkScript is OwnWork's step, with $1 the worktree and $2 its job's branch. The default branch is origin's as last
// fetched, with the checkout's own (a job can start from commits of it that aren't pushed), unless the worktree has
// that one checked out, or, with no origin/HEAD, what the checkout is on, which is where a worktree starts then.
const ownWorkScript = `set -e
cd "$1"
d=${1%/.claude/worktrees/*}
st=$(git status --porcelain)
if [ -n "$st" ]; then echo own; exit 0; fi
if ref=$(git symbolic-ref -q refs/remotes/origin/HEAD) && git rev-parse -q --verify "$ref^{commit}" >/dev/null; then
	base=refs/heads/${ref#refs/remotes/origin/}
	if [ "$(git symbolic-ref -q HEAD || :)" != "$base" ] && git rev-parse -q --verify "$base^{commit}" >/dev/null; then
		ref="$ref $base"
	fi
else
	ref=$(git -C "$d" rev-parse --verify 'HEAD^{commit}')
	for b in refs/remotes/origin/main refs/remotes/origin/master; do
		if git rev-parse -q --verify "$b^{commit}" >/dev/null; then ref="$ref $b"; fi
	done
fi
tips=HEAD
if git rev-parse -q --verify "refs/heads/$2^{commit}" >/dev/null; then tips="HEAD refs/heads/$2"; fi
first=$(git rev-list -n 1 $tips --not $ref --)
if [ -n "$first" ]; then echo own; else echo none; fi
`

// OwnWork says whether the worktree wt holds work of its own: uncommitted changes, or commits, on what it has checked
// out or on branch, that aren't on the repo's default branch. Anything that can't be read is an error.
func (m Machine) OwnWork(ctx context.Context, wt, branch string) (bool, error) {
	if wt == "" {
		return false, errors.New("reading its worktree: it has none")
	}
	ctx, cancel := context.WithTimeout(ctx, endLimit)
	defer cancel()
	out, err := m.a.run(ctx, "set -- "+quote(wt)+" "+quote(branch)+"\n"+ownWorkScript, nil)
	if err != nil {
		return false, m.failed("reading its worktree", err)
	}
	switch said := strings.TrimSpace(string(out)); said {
	case "own":
		return true, nil
	case "none":
		return false, nil
	default:
		return false, fmt.Errorf("reading its worktree%s: the machine said %q", m.a.on(), said)
	}
}

// Branch is the branch the worktree wt has checked out: "" when it is detached, or there is no worktree there.
func (m Machine) Branch(ctx context.Context, wt string) (string, error) {
	if wt == "" {
		return "", nil
	}
	if m.a.remote() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, endLimit)
		defer cancel()
	}
	out, err := m.a.run(ctx, "git -C "+quote(wt)+" branch --show-current 2>/dev/null; exit 0", nil)
	if err != nil {
		return "", m.failed("reading its worktree's branch", err)
	}
	return strings.TrimSpace(string(out)), nil
}
