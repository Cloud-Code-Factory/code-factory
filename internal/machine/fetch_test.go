package machine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// clonedMac is the Mac's rig with an origin (a repo of the test's own) its checkout is level with, on main, and with
// origin's default branch known; the function it returns adds a commit to origin's main and gives its ID.
func clonedMac(t *testing.T) (rig, string, func() string) {
	t.Helper()
	r := macRig(t)
	src := testharness.GitRepo(t)
	git(t, r.repo.Folder, "remote", "add", "origin", src)
	git(t, r.repo.Folder, "fetch", "-q", "origin")
	git(t, r.repo.Folder, "reset", "-q", "--hard", "origin/main")
	git(t, r.repo.Folder, "remote", "set-head", "origin", "main")
	return r, src, func() string { return commit(t, src, "merged on origin") }
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	git(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

func madeFrom(t *testing.T, m Machine, r rig, kind Kind) Worktree {
	t.Helper()
	start, err := m.Begin(context.Background(), What{Kind: kind, Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	defer start.Done()
	wt, err := start.Worktree(context.Background(), "widgets-3")
	if err != nil {
		t.Fatal(err)
	}
	if head := git(t, wt.Path, "rev-parse", "HEAD"); head != wt.Base {
		t.Errorf("the worktree is at %s, its base says %s", head, wt.Base)
	}
	return wt
}

// Which commit a worktree on the Mac starts from, after a fetch: each case changes origin and the checkout, and gives
// the commit wanted.
func TestTheMacsBase(t *testing.T) {
	cases := map[string]struct {
		change func(t *testing.T, folder string, merge func() string) string
		notice string
	}{
		"level with origin": {change: func(t *testing.T, folder string, _ func() string) string {
			return git(t, folder, "rev-parse", "HEAD")
		}},
		"unpushed commits on top": {change: func(t *testing.T, folder string, _ func() string) string {
			return commit(t, folder, "unpushed")
		}},
		"behind origin": {change: func(_ *testing.T, _ string, merge func() string) string { return merge() }},
		"diverged from origin": {notice: LeftOut, change: func(t *testing.T, folder string, merge func() string) string {
			commit(t, folder, "unpushed")
			return merge()
		}},
		"on another branch": {change: func(t *testing.T, folder string, merge func() string) string {
			git(t, folder, "checkout", "-q", "-b", "feature")
			commit(t, folder, "on feature")
			return merge()
		}},
		"a detached HEAD": {change: func(t *testing.T, folder string, merge func() string) string {
			git(t, folder, "checkout", "-q", "--detach")
			commit(t, folder, "on nothing")
			return merge()
		}},
		"no origin": {change: func(t *testing.T, folder string, _ func() string) string {
			git(t, folder, "remote", "remove", "origin")
			return commit(t, folder, "here")
		}},
		"no default branch known": {change: func(t *testing.T, folder string, merge func() string) string {
			git(t, folder, "remote", "set-head", "origin", "--delete")
			git(t, folder, "config", "remote.origin.followRemoteHEAD", "never") // whatever the git
			merge()
			return git(t, folder, "rev-parse", "HEAD")
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, _, merge := clonedMac(t)
			want := c.change(t, r.repo.Folder, merge)
			wt := madeFrom(t, r.machine, r, Claude)
			if wt.Base != want {
				t.Errorf("base %s, want %s", wt.Base, want)
			}
			if wt.Notice != c.notice {
				t.Errorf("notice %q, want %q", wt.Notice, c.notice)
			}
		})
	}
}

// A fetch that fails leaves the table applied to what was last fetched, with the notice that the base may be out of
// date, beside the one about commits left out.
func TestAFailedFetchStillMakesTheWorktree(t *testing.T) {
	r, src, merge := clonedMac(t)
	fetched := merge()
	git(t, r.repo.Folder, "fetch", "-q", "origin")
	merge()
	if err := os.Rename(src, src+"-gone"); err != nil {
		t.Fatal(err)
	}
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != fetched || wt.Notice != StaleBase {
		t.Errorf("behind: %+v, want base %s", wt, fetched)
	}
	commit(t, r.repo.Folder, "unpushed")
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != fetched || wt.Notice != StaleBase+" "+LeftOut {
		t.Errorf("diverged: %+v, want base %s", wt, fetched)
	}
}

// A fetch that hangs is stopped at its time limit, with what it started, and the worktree is still made.
func TestAFetchThatHangsIsStopped(t *testing.T) {
	r, _, _ := clonedMac(t)
	head := git(t, r.repo.Folder, "rev-parse", "HEAD")
	dir := t.TempDir()
	pidFile, ssh := filepath.Join(dir, "pid"), filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\ntrap '' TERM\necho $$ > '"+pidFile+"'\nwhile :; do sleep 1; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, r.repo.Folder, "remote", "set-url", "origin", "ssh://git@example.invalid/acme/widgets.git")
	git(t, r.repo.Folder, "config", "core.sshCommand", ssh)
	t.Setenv("GIT_SSH_COMMAND", ssh)
	a := r.machine.a.(mac)
	a.fetchLimit = 3 * time.Second
	began := time.Now()
	wt := madeFrom(t, Machine{a: a}, r, Claude)
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
	if wt.Base != head || wt.Notice != StaleBase {
		t.Errorf("%+v, want base %s", wt, head)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the fetch never reached ssh: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the fetch's ssh still runs")
		}
	}
}

// The operator's checkout is the same after a worktree is made: its branch, HEAD, index, uncommitted changes, local
// branches, tags and FETCH_HEAD. Only its remote-tracking refs move.
func TestTheCheckoutIsLeftAlone(t *testing.T) {
	r, src, merge := clonedMac(t)
	folder := r.repo.Folder
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one\n")
	git(t, folder, "add", "a.txt")
	commit(t, folder, "a file")
	git(t, folder, "checkout", "-q", "-b", "feature")
	write("a.txt", "staged\n")
	write("b.txt", "staged\n")
	git(t, folder, "add", "a.txt", "b.txt")
	write("a.txt", "not staged\n")
	write("c.txt", "untracked\n")
	tip := merge()
	git(t, src, "tag", "v1")
	fetchHead, _ := os.ReadFile(filepath.Join(folder, ".git", "FETCH_HEAD"))
	look := func() string {
		return strings.Join([]string{git(t, folder, "symbolic-ref", "HEAD"), git(t, folder, "rev-parse", "HEAD"),
			git(t, folder, "ls-files", "--stage"), git(t, folder, "diff"), git(t, folder, "status", "--porcelain", "--", "*.txt"),
			git(t, folder, "for-each-ref", "refs/heads", "refs/tags", "--exclude=refs/heads/code-factory")}, "\n")
	}
	before := look()
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != tip {
		t.Errorf("base %s, want %s", wt.Base, tip)
	}
	if after := look(); after != before {
		t.Errorf("the checkout changed:\n%s\nwas:\n%s", after, before)
	}
	if now, _ := os.ReadFile(filepath.Join(folder, ".git", "FETCH_HEAD")); string(now) != string(fetchHead) {
		t.Errorf("FETCH_HEAD is now %q", now)
	}
	if got := git(t, folder, "rev-parse", "origin/main"); got != tip {
		t.Errorf("origin/main is %s, want %s", got, tip)
	}
}

// A refspec of the checkout's own that writes local branches doesn't move them, nor stop the fetch.
func TestTheFetchIgnoresTheCheckoutsRefspecs(t *testing.T) {
	r, _, merge := clonedMac(t)
	folder := r.repo.Folder
	git(t, folder, "config", "--add", "remote.origin.fetch", "+refs/heads/main:refs/heads/main")
	tip := merge()
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != tip || wt.Notice != "" {
		t.Errorf("on main: %+v, want base %s", wt, tip)
	}
	local := commit(t, folder, "unpushed")
	git(t, folder, "checkout", "-q", "-b", "feature")
	tip = merge()
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != tip || wt.Notice != "" {
		t.Errorf("on feature: %+v, want base %s", wt, tip)
	}
	if got := git(t, folder, "rev-parse", "main"); got != local {
		t.Errorf("the local main moved to %s, was %s", got, local)
	}
}

// With no default branch known the base is the checkout's HEAD whatever origin has, so nothing is fetched: the
// remote-tracking refs stay as they are, and an origin that can't be reached gives no notice.
func TestNoDefaultBranchKnownFetchesNothing(t *testing.T) {
	r, src, merge := clonedMac(t)
	folder := r.repo.Folder
	git(t, folder, "config", "fetch.prune", "true")
	git(t, folder, "update-ref", "refs/remotes/origin/pr/1", "HEAD")
	git(t, folder, "remote", "set-head", "origin", "--delete")
	merge()
	git(t, src, "branch", "another")
	head, refs := git(t, folder, "rev-parse", "HEAD"), git(t, folder, "for-each-ref", "refs/remotes")
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != head || wt.Notice != "" {
		t.Errorf("%+v, want base %s and no notice", wt, head)
	}
	if now := git(t, folder, "for-each-ref", "refs/remotes"); now != refs {
		t.Errorf("the remote-tracking refs are now:\n%s\nwere:\n%s", now, refs)
	}
	if err := os.Rename(src, src+"-gone"); err != nil {
		t.Fatal(err)
	}
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != head || wt.Notice != "" {
		t.Errorf("origin gone: %+v, want base %s and no notice", wt, head)
	}
}

// Another branch of origin's whose remote-tracking ref can't be written (foo/bar, where a deleted foo's still is)
// doesn't make the base look out of date.
func TestAnotherBranchsConflictIsNoFailedFetch(t *testing.T) {
	r, src, merge := clonedMac(t)
	git(t, r.repo.Folder, "config", "fetch.prune", "false")
	git(t, src, "branch", "foo")
	git(t, r.repo.Folder, "fetch", "-q", "origin")
	git(t, src, "branch", "-D", "foo")
	git(t, src, "branch", "foo/bar")
	tip := merge()
	if wt := madeFrom(t, r.machine, r, Claude); wt.Base != tip || wt.Notice != "" {
		t.Errorf("%+v, want base %s and no notice", wt, tip)
	}
}

// A shell's checkout on the Mac isn't fetched.
func TestAShellsCheckoutIsntFetched(t *testing.T) {
	r, _, merge := clonedMac(t)
	before := git(t, r.repo.Folder, "rev-parse", "origin/main")
	merge()
	start, err := r.machine.Begin(context.Background(), What{Kind: Shell, Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	defer start.Done()
	if _, err := start.Checkout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if now := git(t, r.repo.Folder, "rev-parse", "origin/main"); now != before {
		t.Errorf("origin/main moved to %s", now)
	}
}

// What git says of a failed fetch reaches the log without the user and password a URL may hold.
func TestAFailedFetchHidesCredentials(t *testing.T) {
	r, _, _ := clonedMac(t)
	git(t, r.repo.Folder, "remote", "set-url", "origin", "nosuch://me:secret@example.invalid/x")
	err := r.machine.a.fetch(context.Background(), r.machine.a.repo(r.repo), "")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err)
	}
}
