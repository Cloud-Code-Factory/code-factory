package machine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// oddBranch is a branch name git and GitHub allow that a shell would run, were it not quoted.
const oddBranch = "fix/it's-$(touch${IFS}pwned);`id`&\"x\""

// withOrigin is r with an origin its checkout is a clone of, on either machine: the origin's folder, with branch made
// there one commit past main. main stays checked out there, so branch can be pushed to.
func withOrigin(t *testing.T, r rig, branch string) (src string) {
	t.Helper()
	src = r.origin
	if src == "" {
		src = testharness.GitRepo(t)
		git(t, r.repo.Folder, "remote", "add", "origin", src)
		git(t, r.repo.Folder, "fetch", "-q", "origin")
		git(t, r.repo.Folder, "reset", "-q", "--hard", "origin/main")
		git(t, r.repo.Folder, "remote", "set-head", "origin", "main")
	}
	git(t, src, "branch", branch)
	commitOn(t, src, branch, "first")
	return src
}

// commitOn adds an empty commit to branch in dir, which has another one checked out, and gives its ID.
func commitOn(t *testing.T, dir, branch, msg string) string {
	t.Helper()
	ref := "refs/heads/" + branch
	id := git(t, dir, "commit-tree", "-p", ref, "-m", msg, ref+"^{tree}")
	git(t, dir, "update-ref", ref, id)
	return id
}

func begun(t *testing.T, r rig) *Start {
	t.Helper()
	s, err := r.machine.Begin(context.Background(), What{Kind: Claude, Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A worktree on a branch of origin's has it checked out under its own name, at origin's newest commit, tracking origin,
// whatever the name holds. It is one round trip on a worker.
func TestContractAWorktreeOnABranchOfOrigins(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, oddBranch)
		if _, err := begun(t, r).Checkout(ctx); err != nil { // the clone is made, and then falls behind
			t.Fatal(err)
		}
		want := commitOn(t, src, oddBranch, "pushed since")
		start, before := begun(t, r), 0
		if r.trips != nil {
			before = r.trips()
		}
		wt, err := start.BranchWorktree(ctx, "term-ab12", oddBranch)
		if err != nil {
			t.Fatal(err)
		}
		if r.trips != nil && r.trips()-before != 1 {
			t.Errorf("it took %d round trips, want 1", r.trips()-before)
		}
		if wt.Branch != oddBranch || wt.Name != "term-ab12" || filepath.Base(wt.Path) != "term-ab12" || wt.Base != want || wt.Notice != "" {
			t.Errorf("worktree %+v, want %s at %s", wt, oddBranch, want)
		}
		for _, c := range []struct{ want, arg string }{{oddBranch, "HEAD"}, {"origin/" + oddBranch, "@{upstream}"}} {
			if got := git(t, wt.Path, "rev-parse", "--abbrev-ref", c.arg); got != c.want {
				t.Errorf("%s is %q, want %q", c.arg, got, c.want)
			}
		}
		if head := git(t, wt.Path, "rev-parse", "HEAD"); head != want {
			t.Errorf("it is at %s, want origin's newest %s", head, want)
		}
		mine := commit(t, wt.Path, "a fix")
		git(t, wt.Path, "push", "-q")
		if got := git(t, src, "rev-parse", "refs/heads/"+oddBranch); got != mine {
			t.Errorf("a plain push left origin's branch at %s, want %s", got, mine)
		}
	})
}

// A branch checked out in another worktree there, the checkout itself among them, is refused, naming it, and nothing is made.
func TestContractABranchCheckedOutElsewhereIsRefused(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		withOrigin(t, r, "gears")
		first, err := begun(t, r).BranchWorktree(ctx, "term-ab12", "gears")
		if err != nil {
			t.Fatal(err)
		}
		checkout := strings.TrimSuffix(first.Path, "/.claude/worktrees/term-ab12")
		refused := func(at string) {
			t.Helper()
			_, err := begun(t, r).BranchWorktree(ctx, "term-cd34", "gears")
			var in BranchInUse
			if !errors.As(err, &in) || in.Branch != "gears" || in.Path != at {
				t.Errorf("%v, want it in use at %s", err, at)
			}
			if _, err := os.Stat(filepath.Join(checkout, ".claude", "worktrees", "term-cd34")); !os.IsNotExist(err) {
				t.Errorf("a worktree was made: %v", err)
			}
		}
		refused(first.Path)
		git(t, checkout, "worktree", "remove", first.Path)
		git(t, checkout, "checkout", "-q", "gears")
		refused(checkout)
	})
}

// For work that only reads, a branch checked out in another worktree gives a worktree on a branch of its own at origin's
// newest commit, in one round trip on a worker, and the other worktree is left as it is. A free branch is checked out itself.
func TestContractAWorktreeAtABranchCheckedOutElsewhere(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, oddBranch)
		first, err := begun(t, r).WorktreeAtBranch(ctx, "term-ab12", oddBranch)
		if err != nil || first.Branch != oddBranch || first.InUse != "" {
			t.Fatalf("a free branch: %+v %v", first, err)
		}
		mine := commit(t, first.Path, "not pushed")
		want := commitOn(t, src, oddBranch, "pushed since")
		start, before := begun(t, r), 0
		if r.trips != nil {
			before = r.trips()
		}
		wt, err := start.WorktreeAtBranch(ctx, "term-cd34", oddBranch)
		if err != nil {
			t.Fatal(err)
		}
		if r.trips != nil && r.trips()-before != 1 {
			t.Errorf("it took %d round trips, want 1", r.trips()-before)
		}
		if wt.Branch != "code-factory/term-cd34" || wt.InUse != first.Path || wt.Base != want || wt.HadBranch {
			t.Errorf("%+v, want a branch of its own at %s, in use at %s", wt, want, first.Path)
		}
		if on, at := git(t, wt.Path, "branch", "--show-current"), git(t, wt.Path, "rev-parse", "HEAD"); on != wt.Branch || at != want {
			t.Errorf("it is on %s at %s", on, at)
		}
		if up := git(t, wt.Path, "for-each-ref", "--format=%(upstream)", "refs/heads/"+wt.Branch); up != "" {
			t.Errorf("it tracks %s", up)
		}
		if on, at := git(t, first.Path, "branch", "--show-current"), git(t, first.Path, "rev-parse", "HEAD"); on != oddBranch || at != mine {
			t.Errorf("the other worktree is on %s at %s, want %s", on, at, mine)
		}
		got, err := r.machine.End(ctx, Ending{Worktree: wt.Path, Rule: RemoveIfPushed, Branch: wt.Branch, Base: wt.Base})
		if err != nil || got.Note != "worktree and branch removed" || !hasBranch(t, first, oddBranch) {
			t.Errorf("End: %+v %v", got, err)
		}
	})
}

// A local branch of the name that origin's has all of moves up to origin's; one with commits of its own is refused and
// left as it is.
func TestContractALocalBranchOfTheName(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, "gears")
		checkout, err := begun(t, r).Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		git(t, checkout, "fetch", "-q", "origin")
		git(t, checkout, "branch", "--no-track", "gears", "origin/gears")
		want := commitOn(t, src, "gears", "pushed since")
		wt, err := begun(t, r).BranchWorktree(ctx, "term-ab12", "gears")
		if err != nil || wt.Base != want {
			t.Fatalf("a branch behind origin's: %+v %v, want %s", wt, err, want)
		}
		git(t, checkout, "worktree", "remove", wt.Path)
		own := commitOn(t, checkout, "gears", "not pushed")
		if _, err := begun(t, r).BranchWorktree(ctx, "term-cd34", "gears"); err == nil || !strings.Contains(err.Error(), "commits that aren't on origin") {
			t.Errorf("a branch with commits of its own: %v", err)
		}
		if got := git(t, checkout, "rev-parse", "gears"); got != own {
			t.Errorf("the branch moved to %s", got)
		}
	})
}

// A local branch that was there before the worktree stays when the worktree goes, under either rule that removes a
// branch; one BranchWorktree made goes with it.
func TestContractALocalBranchThatWasThereStays(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, "gears")
		checkout, err := begun(t, r).Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		git(t, checkout, "fetch", "-q", "origin")
		tip := git(t, src, "rev-parse", "refs/heads/gears")
		for _, rule := range []Rule{RemoveIfPushed, Discard} {
			for _, had := range []bool{true, false} {
				if had {
					git(t, checkout, "branch", "--no-track", "gears", "origin/gears")
				}
				wt, err := begun(t, r).BranchWorktree(ctx, "term-ab12", "gears")
				if err != nil || wt.HadBranch != had {
					t.Fatalf("%+v %v, want HadBranch %v", wt, err, had)
				}
				got, err := r.machine.End(ctx, Ending{Worktree: wt.Path, Rule: rule, Branch: wt.Branch, Base: wt.Base, KeepBranch: wt.HadBranch})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(wt.Path); !os.IsNotExist(err) || hasBranch(t, wt, "gears") != had {
					t.Errorf("rule %d, the branch there before %v: %+v, the worktree %v, the branch there now %v", rule, had, got, err, !had)
				}
				if had {
					if at := git(t, checkout, "rev-parse", "gears"); at != tip {
						t.Errorf("the branch is at %s, want %s", at, tip)
					}
					git(t, checkout, "branch", "-D", "gears")
				}
			}
		}
	})
}

// A branch origin hasn't got any more is refused, even where it was fetched before, as is a name that is no branch's.
func TestContractABranchThatIsntThereIsRefused(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, "gears")
		checkout, err := begun(t, r).Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		git(t, checkout, "fetch", "-q", "origin")
		git(t, src, "branch", "-D", "gears")
		for _, branch := range []string{"gears", "", "-gears", "--upload-pack=touch x", "a..b", "a b", "a\nb", "a.lock", "/a", "a/", "a:b", "a/.b", "HEAD", "@"} {
			if wt, err := begun(t, r).BranchWorktree(ctx, "term-ab12", branch); err == nil {
				t.Errorf("%q: made %+v", branch, wt)
			}
		}
		if out := git(t, checkout, "worktree", "list"); strings.Contains(out, "\n") {
			t.Errorf("worktrees made: %s", out)
		}
	})
}

// RemoveIfPushed removes the worktree and local branch when all they hold is on origin, whose branch stays, and keeps
// them while a commit isn't pushed or a change isn't saved.
func TestContractEndRemovesAPushedBranchsWorktree(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, oddBranch)
		wt, err := begun(t, r).BranchWorktree(ctx, "term-ab12", oddBranch)
		if err != nil {
			t.Fatal(err)
		}
		end := func(note string) {
			t.Helper()
			got, err := r.machine.End(ctx, Ending{Worktree: wt.Path, Rule: RemoveIfPushed, Branch: wt.Branch, Base: wt.Base})
			if err != nil || !strings.Contains(got.Note, note) {
				t.Errorf("End: %+v %v, want %q", got, err, note)
			}
		}
		if err := os.WriteFile(filepath.Join(wt.Path, "new.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		end("worktree kept: it has unsaved changes")
		git(t, wt.Path, "add", ".")
		mine := commit(t, wt.Path, "a fix")
		end("commits that aren't pushed")
		git(t, wt.Path, "checkout", "-q", "--detach")
		end("worktree kept: it has \"\" checked out")
		git(t, wt.Path, "checkout", "-q", oddBranch)
		git(t, wt.Path, "push", "-q")
		end("worktree and branch removed")
		if _, err := os.Stat(wt.Path); !os.IsNotExist(err) || hasBranch(t, wt, oddBranch) {
			t.Errorf("the worktree or its branch is still there: %v", err)
		}
		if got := git(t, src, "rev-parse", "refs/heads/"+oddBranch); got != mine {
			t.Errorf("origin's branch is at %s, want %s", got, mine)
		}
	})
}

// Once the branch is gone from origin and its remote-tracking ref pruned, RemoveIfPushed says it keeps the worktree for
// commits it can't tell are pushed, and removes it when the commits known to be pushed hold them all, not when they hold
// only some, or aren't here.
func TestContractEndGoesByTheCommitsKnownToBePushed(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		src := withOrigin(t, r, "gears")
		wt, err := begun(t, r).BranchWorktree(ctx, "term-ab12", "gears")
		if err != nil {
			t.Fatal(err)
		}
		first := commit(t, wt.Path, "a fix")
		last := commit(t, wt.Path, "another")
		git(t, wt.Path, "push", "-q")
		git(t, src, "branch", "-D", "gears")
		git(t, wt.Path, "fetch", "-q", "--prune", "origin")
		absent := strings.Repeat("ab", 20)
		for _, c := range []struct {
			pushed []string
			gone   bool
		}{{nil, false}, {[]string{absent}, false}, {[]string{first}, false}, {[]string{"HEAD", "--all", "$(touch pwned)"}, false}, {[]string{first, last, absent}, true}} {
			got, err := r.machine.End(ctx, Ending{Worktree: wt.Path, Rule: RemoveIfPushed, Branch: wt.Branch, Base: wt.Base, Pushed: c.pushed})
			if err != nil || got.Unpushed == c.gone {
				t.Errorf("with %q pushed: %+v %v", c.pushed, got, err)
			}
			if _, err := os.Stat(wt.Path); os.IsNotExist(err) != c.gone {
				t.Errorf("with %q pushed, the worktree: %v (%s)", c.pushed, err, got.Note)
			}
		}
		if hasBranch(t, wt, "gears") {
			t.Error("the local branch is still there")
		}
	})
}

// A default branch origin renamed since, which the checkout still names, doesn't keep a branch from being checked out.
func TestABranchIsFetchedWithoutTheDefaultBranch(t *testing.T) {
	r := macRig(t)
	src := withOrigin(t, r, "gears")
	git(t, src, "branch", "-m", "main", "trunk")
	want := commitOn(t, src, "gears", "pushed since")
	wt, err := begun(t, r).BranchWorktree(context.Background(), "term-ab12", "gears")
	if err != nil || wt.Base != want {
		t.Errorf("%+v %v, want it at %s", wt, err, want)
	}
}

// A post-checkout hook that fails leaves no worktree behind, which would keep the branch from the next one.
func TestContractAFailedCheckoutLeavesTheBranchFree(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		withOrigin(t, r, "gears")
		checkout, err := begun(t, r).Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(checkout, ".git", "hooks", "post-checkout")
		if err := os.MkdirAll(filepath.Dir(hook), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho no git-lfs here >&2\nexit 2\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := begun(t, r).BranchWorktree(ctx, "term-ab12", "gears"); err == nil || !strings.Contains(err.Error(), "no git-lfs here") {
			t.Errorf("%v, want what the hook said", err)
		}
		if got := git(t, checkout, "branch", "--list", "gears"); got != "" {
			t.Errorf("the local branch is left: %q", got)
		}
		if err := os.Remove(hook); err != nil {
			t.Fatal(err)
		}
		if wt, err := begun(t, r).BranchWorktree(ctx, "term-ab12", "gears"); err != nil || wt.Name != "term-ab12" {
			t.Errorf("again: %+v %v", wt, err)
		}
	})
}
