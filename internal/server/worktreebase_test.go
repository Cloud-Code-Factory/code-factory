package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	basemachine "github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// noticesState is what the console gets of the worktree base's notices.
type noticesState struct {
	Jobs []struct {
		ID, Worktree, Notice string
	} `json:"jobs"`
	Terminals []struct {
		ID, Notice string
	} `json:"terminals"`
	NeedsYou []json.RawMessage `json:"needsYou"`
}

// withOrigin gives the checkout folder an origin it is level with, and returns the origin's folder.
func withOrigin(t *testing.T, folder string) string {
	t.Helper()
	src := testharness.GitRepo(t)
	for _, args := range [][]string{{"remote", "add", "origin", src}, {"fetch", "-q", "origin"},
		{"reset", "-q", "--hard", "origin/main"}, {"remote", "set-head", "origin", "main"}} {
		if out, ok := git(t, folder, args...); !ok {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	return src
}

// A job, a Claude terminal and a triage terminal on the Mac start from origin's default branch, fetched, though the
// checkout is behind and on another branch. An untouched terminal's worktree still goes on Close.
func TestSessionsStartFromOriginsDefaultBranch(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	src := withOrigin(t, folder)
	git(t, folder, "checkout", "-q", "-b", "feature")
	git(t, folder, "commit", "-q", "--allow-empty", "-m", "on feature")
	at := func(what, wt string) {
		t.Helper()
		tip, _ := git(t, src, "rev-parse", "HEAD")
		if got, _ := git(t, wt, "rev-parse", "HEAD"); got != tip {
			t.Errorf("the %s starts at %s, want origin's %s", what, got, tip)
		}
	}
	merge := func() { git(t, src, "commit", "-q", "--allow-empty", "-m", "merged") }

	merge()
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	at("job", j.Worktree)
	merge()
	bt := openBlank(t, s, "acme/widgets", "claude")
	at("Claude terminal", termWorktree(folder, bt))
	merge()
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","issue":4}`)
	var triage struct {
		Terminal blankTerminal `json:"terminal"`
	}
	if err := json.Unmarshal(b, &triage); code != http.StatusOK || err != nil {
		t.Fatalf("triage: %d %s", code, b)
	}
	at("triage terminal", termWorktree(folder, triage.Terminal))

	if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if _, err := os.Stat(termWorktree(folder, bt)); !os.IsNotExist(err) {
		t.Errorf("the untouched worktree is still there: %v", err)
	}
	var st noticesState
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || st.Jobs[0].Notice != "" {
		t.Errorf("jobs: %+v", st.Jobs)
	}
}

// Both notices about the base reach the console with the job and the Claude terminal they concern, and put nothing in
// Needs you.
func TestTheBasesNoticesReachTheConsole(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	src := withOrigin(t, folder)
	git(t, folder, "commit", "-q", "--allow-empty", "-m", "unpushed")
	git(t, src, "commit", "-q", "--allow-empty", "-m", "merged")
	git(t, folder, "fetch", "-q", "origin")
	if err := os.Rename(src, src+"-gone"); err != nil {
		t.Fatal(err)
	}
	code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	openBlank(t, s, "acme/widgets", "claude")
	var st noticesState
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || len(st.Terminals) != 1 {
		t.Fatalf("state: %+v", st)
	}
	for what, got := range map[string]string{"job": st.Jobs[0].Notice, "terminal": st.Terminals[0].Notice} {
		if !strings.Contains(got, basemachine.StaleBase) || !strings.Contains(got, basemachine.LeftOut) {
			t.Errorf("the %s's notice: %q", what, got)
		}
	}
	if len(st.NeedsYou) != 0 {
		t.Errorf("needs you: %s", st.NeedsYou)
	}
}
