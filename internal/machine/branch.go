package machine

// A worktree on a branch origin already has, such as a pull request's, beside Start.Worktree's new branch.

import (
	"context"
	"fmt"
	"path"
	"strings"
)

// BranchInUse is a branch BranchWorktree was asked for that another worktree on the machine has checked out.
type BranchInUse struct{ Branch, Path string }

func (e BranchInUse) Error() string {
	return fmt.Sprintf("the branch %s is checked out in another worktree there, %s", e.Branch, e.Path)
}

// BranchAhead is a local branch on the machine with commits origin's branch of that name hasn't got.
type BranchAhead struct{ Branch string }

func (e BranchAhead) Error() string {
	return fmt.Sprintf("the local branch %s there has commits that aren't on origin's", e.Branch)
}

// BranchWorktree makes a worktree for the window named name with origin's branch checked out under its own name, fetched
// first and tracking origin: <checkout>/.claude/worktrees/<name>, the name taking -2, -3 and so on when it is taken. Its
// Base is origin's commit. A local branch of that name moves up to origin's when origin's has all of it (HadBranch). Refused, with
// nothing made: a branch that can't be fetched (origin hasn't got it, say), one checked out in another worktree there
// (BranchInUse), and a local one with commits of its own (BranchAhead). It is one round trip on a worker.
//
// branch is untrusted text (whoever opened the pull request named it): one that is no branch name git makes, or that
// git could read as an option, is refused, and it reaches sh quoted.
func (s *Start) BranchWorktree(ctx context.Context, name, branch string) (Worktree, error) {
	return s.branchWorktree(ctx, name, branch, false)
}

// WorktreeAtBranch is BranchWorktree for work that only reads: a branch checked out in another worktree there isn't
// refused. The worktree is then on a new branch of its own, code-factory/<name>, at origin's commit of the one asked for,
// tracking nothing, and InUse says where that one is checked out. That other worktree is left as it is.
func (s *Start) WorktreeAtBranch(ctx context.Context, name, branch string) (Worktree, error) {
	return s.branchWorktree(ctx, name, branch, true)
}

func (s *Start) branchWorktree(ctx context.Context, name, branch string, orOwn bool) (Worktree, error) {
	if !validBranch(branch) {
		return Worktree{}, fmt.Errorf("%q isn't a branch name Code Factory can check out", branch)
	}
	if err := s.m.a.fetch(ctx, s.repo, branch); err != nil {
		return Worktree{}, fmt.Errorf("couldn't fetch the branch %s: %w", branch, err)
	}
	own := "" // the prefix of a branch of its own, when it may have one
	if orOwn {
		own = Branches
	}
	script := "set -- " + quote(name) + "\nbranch=" + quote(branch) + "\nown=" + quote(own) + "\n" + s.prepare() + s.repo.fetchBranch + branchScript
	out, err := s.m.a.run(ctx, script, nil)
	if err != nil {
		return Worktree{}, s.failed("the worktree", err)
	}
	said := strings.TrimSpace(string(out))
	if at, ok := strings.CutPrefix(said, "in-use\t"); ok {
		return Worktree{}, BranchInUse{Branch: branch, Path: at}
	}
	if said == "ahead" {
		return Worktree{}, BranchAhead{Branch: branch}
	}
	f := strings.Split(said, "\n")
	inUse, apart := "", false
	if orOwn && len(f) == 4 {
		inUse, apart = strings.CutPrefix(f[3], "own\t")
	}
	if len(f) != 4 || !s.asked(name, f) {
		return Worktree{}, fmt.Errorf("the worktree%s isn't the one asked for (%s): the machine said %q", s.m.a.on(), name, out)
	}
	if apart {
		return Worktree{Path: path.Clean(f[0]), Name: f[1], Branch: Branches + f[1], Base: f[2], InUse: inUse}, nil
	}
	return Worktree{Path: path.Clean(f[0]), Name: f[1], Branch: branch, Base: f[2], HadBranch: f[3] == "had"}, nil
}

// branchScript is BranchWorktree's and WorktreeAtBranch's step once origin's $branch is fetched, with $1 the worktree's
// name, $d the checkout and $own the prefix of the branch it gets when $branch is in use ("": that is refused). It prints
// the worktree's folder, name and commit, and "had" or "new" for the local branch or "own" and where $branch is in use,
// or why there is none: "in-use" and where, or "ahead". The
// upstream is written as config, not with --track, which needs the checkout's own refspecs to cover the branch. git
// leaves the worktree it made when the repo's post-checkout hook fails: it goes, or it would keep the branch in use, with
// the local branch when there was none before.
const branchScript = `tip=$(git -C "$d" rev-parse -q --verify "refs/remotes/origin/$branch^{commit}")
list=$(git -C "$d" worktree list --porcelain)
at= used=
while IFS= read -r line; do
	case $line in
	"worktree "*) at=${line#worktree } ;;
	"branch refs/heads/$branch") used=$at ;;
	esac
done <<EOF
$list
EOF
if [ -n "$used" ] && [ -z "$own" ]; then printf 'in-use\t%s\n' "$used"; exit 0; fi
if [ -n "$used" ]; then
	taken() { [ -e "$wt" ] || git -C "$d" rev-parse -q --verify "refs/heads/$own$name" >/dev/null; }
	` + freeName + `	git -C "$d" worktree add -q --no-track -b "$own$name" "$wt" "$tip" >&2 || {
		failed=$?
		git -C "$d" worktree remove --force "$wt" >/dev/null 2>&1 || :
		git -C "$d" branch -q -D "$own$name" >/dev/null 2>&1 || :
		exit "$failed"
	}
	printf '%s\n%s\n%s\nown\t%s\n' "$wt" "$name" "$tip" "$used"
	exit 0
fi
if git -C "$d" rev-parse -q --verify "refs/heads/$branch^{commit}" >/dev/null &&
	! git -C "$d" merge-base --is-ancestor "refs/heads/$branch" "$tip"
then echo ahead; exit 0; fi
taken() { [ -e "$wt" ]; }
` + freeName + `git -C "$d" config "branch.$branch.remote" origin
git -C "$d" config "branch.$branch.merge" "refs/heads/$branch"
had=$(git -C "$d" rev-parse -q --verify "refs/heads/$branch") || had=
git -C "$d" worktree add -q -B "$branch" "$wt" "$tip" >&2 || {
	failed=$?
	git -C "$d" worktree remove --force "$wt" >/dev/null 2>&1 || :
	[ -n "$had" ] || git -C "$d" branch -q -D "$branch" >/dev/null 2>&1 || :
	exit "$failed"
}
was=new
[ -z "$had" ] || was=had
printf '%s\n%s\n%s\n%s\n' "$wt" "$name" "$tip" "$was"
`

// validBranch is whether b is a branch name git makes (git check-ref-format --branch): with no leading "-", so never an
// option, and no space or control character, so one line and one word.
func validBranch(b string) bool {
	if b == "" || b == "@" || b == "HEAD" || b[0] == '-' || strings.HasSuffix(b, ".") ||
		strings.Contains(b, "..") || strings.Contains(b, "@{") || strings.ContainsAny(b, " ~^:?*[\\\x7f") ||
		strings.ContainsFunc(b, func(r rune) bool { return r < ' ' }) {
		return false
	}
	for part := range strings.SplitSeq(b, "/") {
		if part == "" || part[0] == '.' || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
