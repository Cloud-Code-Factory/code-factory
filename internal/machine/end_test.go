package machine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// window opens a window named name in code-factory's tmux session on r's machine, beside a home window that keeps
// the session up, marked for the blank terminal terminal ("" none).
func window(t *testing.T, r rig, name, terminal string) tmux.Window {
	t.Helper()
	ctx := context.Background()
	if _, err := r.tmux.Run(ctx, "has-session", "-t", "="+sessions.TmuxSession); err != nil {
		if _, err := r.tmux.Run(ctx, "new-session", "-d", "-s", sessions.TmuxSession, "-n", "home", "sleep", "600"); err != nil {
			t.Fatal(err)
		}
	}
	w, err := r.tmux.NewWindow(ctx, sessions.TmuxSession, name, t.TempDir(), false, terminal, []string{"sleep", "600"})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// there is whether the window w is still on r's machine.
func there(t *testing.T, r rig, w tmux.Window) bool {
	t.Helper()
	ws, err := r.tmux.Windows(context.Background(), sessions.TmuxSession)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ws {
		if x.ID == w.ID {
			return true
		}
	}
	return false
}

// worktree makes a worktree named name on r's machine.
func worktree(t *testing.T, r rig, name string) Worktree {
	t.Helper()
	ctx := context.Background()
	start, err := r.machine.Begin(ctx, What{Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	w, err := start.Worktree(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// hasBranch is whether the worktree's checkout still has branch.
func hasBranch(t *testing.T, w Worktree, branch string) bool {
	t.Helper()
	checkout := strings.TrimSuffix(w.Path, "/.claude/worktrees/"+w.Name)
	return gitOK(checkout, "rev-parse", "-q", "--verify", "refs/heads/"+branch)
}

func gitOK(dir string, args ...string) bool {
	return exec.Command("git", append([]string{"-C", dir}, args...)...).Run() == nil
}

// End kills the window while it is its owner's and applies the worktree rule, in one round trip on a worker; called
// again, it finds nothing to kill or remove and reports no error.
func TestContractEndKillsTheWindowAndAppliesTheRuleOnce(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		wt := worktree(t, r, "term-ab12")
		w := window(t, r, "widgets-claude-ab12", "ab12cd")
		e := Ending{Window: Window{ID: w.ID, Name: "widgets-claude-ab12", Terminal: "ab12cd"}, Worktree: wt.Path,
			Rule: RemoveIfUntouched, Branch: wt.Branch, Base: wt.Base}
		before := 0
		if r.trips != nil {
			before = r.trips()
		}
		got, err := r.machine.End(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		if r.trips != nil && r.trips()-before != 1 {
			t.Errorf("End took %d round trips, want 1", r.trips()-before)
		}
		if !got.Killed || got.Note != "worktree and branch removed" {
			t.Errorf("End: %+v", got)
		}
		if there(t, r, w) {
			t.Error("the window is still there")
		}
		if _, err := os.Stat(wt.Path); !os.IsNotExist(err) || hasBranch(t, wt, wt.Branch) {
			t.Errorf("the worktree or its branch is still there: %v", err)
		}
		again, err := r.machine.End(ctx, e)
		if err != nil || again.Killed || again.Note != "" {
			t.Errorf("End again: %+v %v", again, err)
		}
	})
}

// A window that isn't its owner's any more, by name for a job's or by the terminal mark for a blank terminal's, is
// left alone; a window with no mark is a terminal's while it has its name. With no tmux server there, nothing is
// killed and that is no error.
func TestContractEndKillsOnlyTheOwnersWindow(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		job := window(t, r, "other-job", "")
		marked := window(t, r, "widgets-claude-ab12", "zz99")
		for what, win := range map[string]Window{
			"another name":      {ID: job.ID, Name: "widgets-7"},
			"another terminal":  {ID: marked.ID, Name: "widgets-claude-ab12", Terminal: "ab12cd"},
			"no window id":      {},
			"an id that's gone": {ID: "@999", Name: "widgets-7"},
		} {
			got, err := r.machine.End(ctx, Ending{Window: win})
			if err != nil || got.Killed {
				t.Errorf("%s: %+v %v", what, got, err)
			}
		}
		if !there(t, r, job) || !there(t, r, marked) {
			t.Fatal("a window that isn't the owner's was killed")
		}
		unmarked := window(t, r, "widgets-shell-cd34", "")
		if got, err := r.machine.End(ctx, Ending{Window: Window{ID: unmarked.ID, Name: "widgets-shell-cd34", Terminal: "cd34ef"}}); err != nil || !got.Killed {
			t.Errorf("an unmarked terminal window with its name: %+v %v", got, err)
		}
		if got, err := r.machine.End(ctx, Ending{Window: Window{ID: job.ID}}); err != nil || !got.Killed || there(t, r, job) {
			t.Errorf("a job's window by its id: %+v %v", got, err)
		}
		_ = tmuxRun(r, "kill-server")
		if got, err := r.machine.End(ctx, Ending{Window: Window{ID: marked.ID, Terminal: "zz99"}}); err != nil || got.Killed {
			t.Errorf("no tmux server: %+v %v", got, err)
		}
	})
}

// tmuxRun runs tmux with args on r's server.
func tmuxRun(r rig, args ...string) error {
	_, err := r.tmux.Run(context.Background(), args...)
	return err
}

// Each worktree rule keeps and removes what it says, with a note that says what it kept and why.
func TestContractEndAppliesEachWorktreeRule(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		cases := []struct {
			name           string
			rule           Rule
			change         func(t *testing.T, wt Worktree)
			note           string
			gone, branchOn bool
		}{
			{"keep", Keep, func(t *testing.T, wt Worktree) {}, "", false, true},
			{"clean, if clean", RemoveIfClean, func(t *testing.T, wt Worktree) {}, "worktree removed", true, true},
			{"unsaved, if clean", RemoveIfClean, unsaved, "worktree kept: it has unsaved changes", false, true},
			{"unsaved, if untouched", RemoveIfUntouched, unsaved, "worktree kept: it has unsaved changes", false, true},
			{"own commit, if untouched", RemoveIfUntouched, func(t *testing.T, wt Worktree) {
				git(t, wt.Path, "commit", "-q", "--allow-empty", "-m", "mine")
			}, "worktree kept: code-factory/%s has commits of its own", false, true},
			{"other branch, if untouched", RemoveIfUntouched, func(t *testing.T, wt Worktree) {
				git(t, wt.Path, "checkout", "-q", "-b", "elsewhere")
			}, `worktree kept: it has "elsewhere" checked out, not code-factory/%s`, false, true},
			{"unsaved, discard", Discard, unsaved, "worktree and branch removed", true, false},
		}
		for i, c := range cases {
			name := "rule-" + string(rune('a'+i))
			wt := worktree(t, r, name)
			c.change(t, wt)
			got, err := r.machine.End(ctx, Ending{Worktree: wt.Path, Rule: c.rule, Branch: wt.Branch, Base: wt.Base})
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
				continue
			}
			want := c.note
			if strings.Contains(want, "%s") {
				want = strings.ReplaceAll(want, "%s", wt.Name)
			}
			if got.Note != want {
				t.Errorf("%s: note %q, want %q", c.name, got.Note, want)
			}
			_, statErr := os.Stat(wt.Path)
			if gone := os.IsNotExist(statErr); gone != c.gone {
				t.Errorf("%s: worktree gone %v, want %v", c.name, gone, c.gone)
			}
			if on := hasBranch(t, wt, wt.Branch); on != c.branchOn {
				t.Errorf("%s: branch there %v, want %v", c.name, on, c.branchOn)
			}
		}
	})
}

func unsaved(t *testing.T, wt Worktree) {
	if err := os.WriteFile(filepath.Join(wt.Path, "new.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A machine that can't be reached ends nothing: End says so, as ErrUnreachable.
func TestContractEndOnAMachineThatCantBeReached(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		if r.down == nil {
			return
		}
		w := window(t, r, "widgets-7", "")
		r.down(true)
		defer r.down(false)
		_, err := r.machine.End(context.Background(), Ending{Window: Window{ID: w.ID}})
		if !errors.Is(err, ErrUnreachable) {
			t.Errorf("End: %v", err)
		}
		if !there(t, r, w) {
			t.Error("the window was killed")
		}
	})
}

// Branch is the branch a worktree has checked out: "" when it is detached or gone.
func TestContractBranchIsWhatTheWorktreeHasCheckedOut(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		wt := worktree(t, r, "widgets-9")
		if b, err := r.machine.Branch(ctx, wt.Path); err != nil || b != wt.Branch {
			t.Errorf("Branch: %q %v", b, err)
		}
		git(t, wt.Path, "checkout", "-q", "-b", "integration")
		if b, err := r.machine.Branch(ctx, wt.Path); err != nil || b != "integration" {
			t.Errorf("Branch after a checkout: %q %v", b, err)
		}
		git(t, wt.Path, "checkout", "-q", "--detach")
		if b, err := r.machine.Branch(ctx, wt.Path); err != nil || b != "" {
			t.Errorf("Branch detached: %q %v", b, err)
		}
		if b, err := r.machine.Branch(ctx, filepath.Join(wt.Path, "gone")); err != nil || b != "" {
			t.Errorf("Branch of no worktree: %q %v", b, err)
		}
	})
}

// slowGit makes git on the worker r take secs seconds over each git worktree remove.
func slowGit(t *testing.T, r rig, secs string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \" $* \" in *\" worktree remove \"*) sleep " + secs + ";; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(r.tools, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// On a worker, an End that removes a worktree has worktreeLimit, as on the Mac, not endLimit: a slow git worktree
// remove isn't cut short. One that outlasts even that is an error, but the worker answered: not ErrUnreachable, and
// the worker isn't noted down, so the job whose window it killed isn't left to kill once the worker is back.
func TestEndOnAWorkerGivesAWorktreeRemovalItsOwnLimit(t *testing.T) {
	r := workerRig(t)
	ctx := context.Background()
	defer func(e, w time.Duration) { endLimit, worktreeLimit = e, w }(endLimit, worktreeLimit)
	endLimit, worktreeLimit = 500*time.Millisecond, 20*time.Second
	slowGit(t, r, "2")
	wt := worktree(t, r, "slow-a")
	got, err := r.machine.End(ctx, Ending{Worktree: wt.Path, Rule: RemoveIfClean})
	if err != nil || got.Note != "worktree removed" {
		t.Errorf("a slow removal within worktreeLimit: %+v %v", got, err)
	}

	worktreeLimit = 700 * time.Millisecond
	wt = worktree(t, r, "slow-b")
	w := window(t, r, "widgets-8", "")
	got, err = r.machine.End(ctx, Ending{Window: Window{ID: w.ID}, Worktree: wt.Path, Rule: RemoveIfClean})
	if err == nil || errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "took longer than") {
		t.Errorf("a removal past worktreeLimit: %v", err)
	}
	if !got.Killed || there(t, r, w) {
		t.Errorf("the window wasn't reported killed: %+v", got)
	}
	if _, _, down := r.reach.Down("cf-test"); down {
		t.Error("the worker is noted down for a slow worktree removal")
	}
}

// OwnWork is true for uncommitted changes and for commits off the default branch, on the job's branch or on what the
// worktree has checked out; not for a fresh worktree, nor one reset to a newer default branch; and an error for no
// worktree.
func TestContractOwnWorkIsWhatTheDefaultBranchLacks(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		check := func(what string, wt Worktree, want bool) {
			t.Helper()
			if own, err := r.machine.OwnWork(ctx, wt.Path, wt.Branch); err != nil || own != want {
				t.Errorf("%s: %v %v, want %v", what, own, err, want)
			}
		}
		wt := worktree(t, r, "widgets-21")
		check("fresh", wt, false)
		if err := os.WriteFile(filepath.Join(wt.Path, "new.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		check("an untracked file", wt, true)
		git(t, wt.Path, "add", "new.txt")
		git(t, wt.Path, "commit", "-q", "-m", "work")
		check("a commit", wt, true)
		git(t, wt.Path, "checkout", "-q", "--detach", "HEAD~1")
		check("a commit on its branch, not checked out", wt, true)

		other := worktree(t, r, "widgets-22")
		git(t, other.Path, "checkout", "-q", "-b", "integration-22")
		check("another branch with nothing", other, false)
		git(t, other.Path, "commit", "-q", "--allow-empty", "-m", "work")
		check("a commit on another branch", other, true)

		if _, err := r.machine.OwnWork(ctx, filepath.Join(wt.Path, "gone"), wt.Branch); err == nil {
			t.Error("no worktree: no error")
		}
	})
}
