package machine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A worker's answers are checked before anything acts on them (#52): these are a worker's that lies, or whose shell
// says something of its own.

// answering has the worker's ssh give answer, as it is, to the next scripts that hold when, instead of running them;
// the function it returns ends that.
func (r rig) answering(t *testing.T, when, answer string) func() {
	t.Helper()
	ssh := r.machine.a.(worker).ssh
	real := ssh.Bin
	dir := t.TempDir()
	file := filepath.Join(dir, "answer")
	if err := os.WriteFile(file, []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$*\" in *'" + when + "'*) cat '" + file + "'; exit 0 ;; esac\nexec '" + real + "' \"$@\"\n"
	bin := filepath.Join(dir, "ssh")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ssh.Bin = bin
	return func() { ssh.Bin = real }
}

// A stated length above what was asked for, or above what came, is refused at the cost of that read alone: the machine
// answers the next one.
func TestAReadRefusesALengthTheWorkerMadeUp(t *testing.T) {
	r := workerRig(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(r.home, "a.txt"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	parts := []part{{path: "a.txt", max: 10}, {path: "logs/*.txt", max: 1000}}
	for name, answer := range map[string]string{
		"more than memory holds":     "9000000000000000000 9000000000000000000 a.txt\n0123456789",
		"more than asked for":        "11 11 a.txt\n0123456789x",
		"more than its own part":     "500 500 a.txt\n" + strings.Repeat("x", 500),
		"more than came":             "1000 1000 logs/b.txt\nshort",
		"a match, more than asked":   "2000 2000 logs/b.txt\n" + strings.Repeat("x", 2000),
		"less than nothing":          "10 -1 a.txt\n",
		"a file it wasn't asked for": "3 3 b.txt\nabc",
	} {
		end := r.answering(t, "wc -c", answer)
		if got, err := r.machine.a.read(ctx, parts); err == nil {
			t.Errorf("%s: %d files, no error", name, len(got))
		}
		end()
	}
	got, err := r.machine.a.read(ctx, parts)
	if err != nil || len(got) != 1 || string(got[0].data) != "0123456789" {
		t.Errorf("the next read: %+v, %v", got, err)
	}
}

// The worktree a worker says it made is taken only when it is the one asked for: its name, its folder under the
// checkout, and a commit to branch from.
func TestAWorktreeTheWorkerMadeUpIsRefused(t *testing.T) {
	r := workerRig(t)
	ctx := context.Background()
	start, err := r.machine.Begin(ctx, What{Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	defer start.Done()
	trees := filepath.Join(r.home, "code-factory", "acme", "widgets", ".claude", "worktrees")
	commit := strings.Repeat("0a", 20)
	said := func(path, name, base string) string { return path + "\n" + name + "\n" + base + "\n" }
	for name, answer := range map[string]string{
		"another name":                said(trees+"/other", "other", commit),
		"a suffix that isn't one":     said(trees+"/widgets-3-x", "widgets-3-x", commit),
		"a suffix it never gives":     said(trees+"/widgets-3-1", "widgets-3-1", commit),
		"shell characters":            said(trees+"/widgets-3;true", "widgets-3;true", commit),
		"up a folder":                 said(trees+"/../../../widgets-3", "widgets-3", commit),
		"elsewhere":                   said("/etc/widgets-3", "widgets-3", commit),
		"under another repo":          said(strings.Replace(trees, "widgets", "gadgets", 1)+"/widgets-3", "widgets-3", commit),
		"the path of another name":    said(trees+"/widgets-3", "widgets-3-2", commit),
		"a relative path":             said("widgets-3", "widgets-3", commit),
		"a branch for its base":       said(trees+"/widgets-3", "widgets-3", "main"),
		"an option for its base":      said(trees+"/widgets-3", "widgets-3", "--upload-pack=x"),
		"a short commit for its base": said(trees+"/widgets-3", "widgets-3", "0a0a0a0"),
		"no base":                     said(trees+"/widgets-3", "widgets-3", ""),
		"a line more":                 said(trees+"/widgets-3", "widgets-3", commit) + "more\n",
	} {
		end := r.answering(t, "worktree add", answer)
		if wt, err := start.Worktree(ctx, "widgets-3"); err == nil {
			t.Errorf("%s: taken: %+v", name, wt)
		}
		end()
	}
	for _, name := range []string{"widgets-3", "widgets-3-2", "widgets-3-14"} {
		end := r.answering(t, "worktree add", said(trees+"/"+name, name, commit))
		if wt, err := start.Worktree(ctx, "widgets-3"); err != nil || wt.Name != name || wt.Path != trees+"/"+name || wt.Base != commit {
			t.Errorf("%s: %+v, %v", name, wt, err)
		}
		end()
	}
	end := r.answering(t, "gh repo clone", "/etc\n")
	defer end()
	if dir, err := start.Checkout(ctx); err == nil {
		t.Errorf("a checkout elsewhere: taken: %s", dir)
	}
}
