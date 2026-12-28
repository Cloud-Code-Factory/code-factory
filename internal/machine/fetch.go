package machine

// The Mac's base for a new worktree: the fetch before it, and which commit it starts from.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// defaultFetchLimit is how long the fetch before a worktree on the Mac may take, with its wait for another start's.
const defaultFetchLimit = 30 * time.Second

// macBase picks the commit a worktree on the Mac starts from, by what was last fetched: origin's default branch, unless
// the checkout is on that branch and has all of origin's commits (level, or with unpushed ones on top), when it is the
// checkout's HEAD. When that branch has diverged from origin's, its own commits are left out, and $left says so. With no
// origin, or no default branch known for it here (refs/remotes/origin/HEAD), it is the checkout's HEAD.
const macBase = `if git -C "$d" remote get-url origin >/dev/null 2>&1 &&
	ref=$(git -C "$d" symbolic-ref -q refs/remotes/origin/HEAD) &&
	origin=$(git -C "$d" rev-parse -q --verify "$ref^{commit}")
then
	base=$origin
	if [ "$(git -C "$d" symbolic-ref -q HEAD)" = "refs/heads/${ref#refs/remotes/origin/}" ] &&
		head=$(git -C "$d" rev-parse -q --verify 'HEAD^{commit}')
	then
		if git -C "$d" merge-base --is-ancestor "$origin" "$head"; then base=$head
		elif ! git -C "$d" merge-base --is-ancestor "$head" "$origin"; then left=` + leftOutMark + `
		fi
	fi
else
	base=$(git -C "$d" rev-parse HEAD)
fi
`

// fetches has a lock (a channel holding one) for each checkout being fetched, by folder: two fetches of one checkout
// at once would fail on each other's ref locks.
var fetches sync.Map

// fetch fetches origin into the operator's checkout, changing nothing there but its remote-tracking refs: no tags, no
// FETCH_HEAD, no submodules, no maintenance. It never asks for credentials: it runs in a session of its own, so
// neither git nor ssh has a terminal to ask on, and no askpass program. It has a time limit, which sh on a Mac has no
// command for, so it isn't part of the worktree's script. A repo with no origin has nothing to fetch.
//
// It fetches only the default branch macBase reads, into its remote-tracking ref whatever the checkout's own refspecs
// say (--refmap=): those may write local branches, and another branch's ref that can't be written would fail it. With
// no default branch known, the base is the checkout's HEAD whatever origin has, so there is nothing to fetch. A branch
// asked for is fetched the same way beside it, or alone when the two together fail, and then no origin is an error.
func (m mac) fetch(ctx context.Context, repo repoPrep, branch string) error {
	if exec.CommandContext(ctx, "git", "-C", repo.folder, "remote", "get-url", "origin").Run() != nil {
		if branch != "" {
			return errors.New("the checkout has no origin")
		}
		return nil
	}
	ref, _ := exec.CommandContext(ctx, "git", "-C", repo.folder, "symbolic-ref", "-q", "refs/remotes/origin/HEAD").Output()
	var refspecs []string
	if base, ok := strings.CutPrefix(strings.TrimSpace(string(ref)), "refs/remotes/origin/"); ok && base != branch {
		refspecs = append(refspecs, "+refs/heads/"+base+":refs/remotes/origin/"+base)
	}
	if branch != "" {
		refspecs = append(refspecs, "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
	}
	if len(refspecs) == 0 {
		return nil
	}
	limit := m.fetchLimit
	if limit == 0 {
		limit = defaultFetchLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	l, _ := fetches.LoadOrStore(repo.folder, make(chan struct{}, 1))
	lock := l.(chan struct{})
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return fmt.Errorf("another fetch of it was still running: %w", ctx.Err())
	}

	err := fetchRefs(ctx, repo.folder, refspecs)
	if err != nil && branch != "" && len(refspecs) > 1 && ctx.Err() == nil {
		// One ref origin hasn't got fails them all, and the default branch known here can be one it renamed since: the
		// branch asked for doesn't need it.
		err = fetchRefs(ctx, repo.folder, refspecs[1:])
	}
	return err
}

// fetchRefs is fetch's git fetch of refspecs into folder, until ctx's limit.
func fetchRefs(ctx context.Context, folder string, refspecs []string) error {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", folder, "fetch", "-q", "--no-tags", "--no-prune-tags", "--no-write-fetch-head",
		"--no-recurse-submodules", "--no-auto-maintenance", "--refmap=", "origin"}, refspecs...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := unasked(ctx, cmd)
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("git fetch hit its time limit: %w", ctx.Err())
	}
	return fmt.Errorf("git fetch: %w %s", err, urlUser.ReplaceAllString(strings.TrimSpace(stderr.String()), "://"))
}

// unasked runs cmd, made with ctx, a git or a gh that reaches GitHub, so that it can never ask for anything: in a session
// of its own, with no terminal and no askpass program.
func unasked(ctx context.Context, cmd *exec.Cmd) error {
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "SSH_ASKPASS_REQUIRE=never", "GCM_INTERACTIVE=never",
		"GH_PROMPT_DISABLED=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// When ctx ends (a time limit, say) git is asked to stop, so it takes its lock files with it, and what is left of its process group
	// (ssh, a credential helper) is killed after.
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		return nil // only a background child (ssh's shared connection) kept its output open
	}
	return err
}

// urlUser is the user and password in a URL, which git's messages may repeat and the log must not.
var urlUser = regexp.MustCompile(`://[^/@\s]+@`)
