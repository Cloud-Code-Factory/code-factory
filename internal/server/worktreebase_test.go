package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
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

// With the checkout on its default branch and level with origin, or with unpushed commits on top, sessions start from
// its own HEAD, with no notice.
func TestSessionsStartFromACheckoutThatHasAllOfOrigins(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	withOrigin(t, folder)
	for _, state := range []string{"level", "ahead"} {
		if state == "ahead" {
			git(t, folder, "commit", "-q", "--allow-empty", "-m", "unpushed")
		}
		head, _ := git(t, folder, "rev-parse", "HEAD")
		bt := openBlank(t, s, "acme/widgets", "claude")
		if got, _ := git(t, termWorktree(folder, bt), "rev-parse", "HEAD"); got != head {
			t.Errorf("%s: it starts at %s, want the checkout's HEAD %s", state, got, head)
		}
	}
	var st noticesState
	s.GetJSON("/api/state", &st)
	for _, bt := range st.Terminals {
		if bt.Notice != "" {
			t.Errorf("a notice: %q", bt.Notice)
		}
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

// An .nvmrc naming a Node that isn't installed starts the job all the same, and the console says so after what it says of
// the base; it puts nothing in Needs you.
func TestANodeThatIsntInstalledReachesTheConsole(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	if err := os.WriteFile(filepath.Join(folder, ".nvmrc"), []byte("24.3.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, folder, "add", ".nvmrc")
	git(t, folder, "commit", "-q", "-m", "pin Node")
	code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	var st noticesState
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || !strings.HasSuffix(st.Jobs[0].Notice, "The repo's .nvmrc asks for Node 24.3.0, which isn't installed in nvm, so this started on the default Node.") {
		t.Errorf("jobs: %+v", st.Jobs)
	}
	if len(st.NeedsYou) != 0 {
		t.Errorf("needs you: %s", st.NeedsYou)
	}
}

// A page that reloads or closes while origin is still being fetched doesn't fail the start it asked for: the job and
// the Claude terminal open all the same.
func TestAStartOutlivesItsPage(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	withOrigin(t, folder)
	dir := t.TempDir()
	reached, ssh := filepath.Join(dir, "reached"), filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\n: > '"+reached+"'\nsleep 2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, folder, "remote", "set-url", "origin", "ssh://git@example.invalid/acme/widgets.git")
	git(t, folder, "config", "core.sshCommand", ssh)
	leave := func(path, body string) {
		t.Helper()
		_ = os.Remove(reached)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := s.Request("POST", path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Origin", s.URL)
		done := make(chan struct{})
		go func() {
			defer close(done)
			if res, err := http.DefaultClient.Do(r); err == nil {
				_ = res.Body.Close()
			}
		}()
		s.WaitFor("the fetch to start", func() bool { _, err := os.Stat(reached); return err == nil })
		cancel()
		<-done
	}
	var st struct {
		Jobs []struct {
			Status, Error string
		} `json:"jobs"`
		Terminals []struct{ ID string } `json:"terminals"`
	}
	leave("/api/start", `{"repo":"acme/widgets","number":3}`)
	s.WaitFor("the job", func() bool { s.GetJSON("/api/state", &st); return len(st.Jobs) == 1 })
	if st.Jobs[0].Status == "failed" {
		t.Errorf("the job failed: %s", st.Jobs[0].Error)
	}
	leave("/api/terminal", `{"repo":"acme/widgets","kind":"claude"}`)
	s.WaitFor("the Claude terminal", func() bool { s.GetJSON("/api/state", &st); return len(st.Terminals) == 1 })
}
