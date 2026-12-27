package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Triage and review terminals open one at a time for an issue or pull request, while another's opens alongside: itemMu isn't held across
// an opening.
func TestItemLockIsPerItem(t *testing.T) {
	m := &Manager{}
	unlock := m.itemLock("acme/widgets", 9)
	other := make(chan struct{})
	go func() {
		m.itemLock("acme/widgets", 10)()
		close(other)
	}()
	select {
	case <-other:
	case <-time.After(5 * time.Second):
		t.Fatal("issue 10's triage waited on issue 9's")
	}
	same := make(chan struct{})
	go func() {
		m.itemLock("acme/widgets", 9)()
		close(same)
	}()
	select {
	case <-same:
		t.Fatal("a second triage for issue 9 didn't wait for the first")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case <-same:
	case <-time.After(5 * time.Second):
		t.Fatal("the second triage for issue 9 still waits once the first is done")
	}
	m.itemMu.Lock()
	defer m.itemMu.Unlock()
	if len(m.itemLocks) != 0 {
		t.Errorf("locks kept: %v", m.itemLocks)
	}
}

// A blank terminal is named for its repo, kind and id; a triage terminal for its repo and issue, and a
// review terminal for its repo and pull request, whole however long the repo's name is.
func TestTerminalName(t *testing.T) {
	long := "acme/" + strings.Repeat("widget-", 8) + "store"
	for _, c := range []struct {
		repo, kind string
		issue, pr  int
		want       string
	}{
		{"acme/widgets", state.TermClaude, 0, 0, "widgets-claude-abcd"},
		{"acme/widgets", state.TermShell, 0, 0, "widgets-shell-abcd"},
		{"acme/widgets", state.TermClaude, 9, 0, "widgets-triage-9"},
		{"acme/wid.gets", state.TermClaude, 9, 0, "wid-gets-triage-9"},
		{long, state.TermClaude, 9, 0, "widget-widget-widget-widget-wid-triage-9"},
		{long, state.TermClaude, 12345, 0, "widget-widget-widget-widget-triage-12345"},
		{"acme/widgets", state.TermClaude, 0, 20, "widgets-review-20"},
		{long, state.TermClaude, 0, 12345, "widget-widget-widget-widget-review-12345"},
	} {
		got := terminalName(state.Terminal{ID: "abcd1234", Repo: c.repo, Kind: c.kind, Issue: c.issue, PullRequest: c.pr})
		if got != c.want || len(got) > 40 {
			t.Errorf("terminalName(%q, %q, issue %d, pull request %d) = %q, want %q", c.repo, c.kind, c.issue, c.pr, got, c.want)
		}
	}
}

// An unmarked window with a terminal's id and name is its own only while the name can't be another's: a triage
// terminal named for its issue owns a window by its mark alone, one named for its id (from before) by its name too.
func TestAnUnmarkedWindowIsNotATriageTerminalsByName(t *testing.T) {
	for _, c := range []struct {
		name, mark string
		issue      int
		want       bool
	}{
		{"widgets-triage-9", "", 9, false},
		{"widgets-triage-9", "abcd1234", 9, true},
		{"widgets-triage-9", "ef567890", 9, false},
		{"widgets-claude-abcd", "", 9, true},
		{"widgets-claude-abcd", "", 0, true},
	} {
		term := state.Terminal{ID: "abcd1234", Repo: "acme/widgets", Kind: state.TermClaude, Name: c.name, Issue: c.issue, Window: "@1"}
		if got := ownsWindow(term, tmux.Window{ID: "@1", Name: c.name, Terminal: c.mark}); got != c.want {
			t.Errorf("ownsWindow(%s, issue %d, mark %q) = %v, want %v", c.name, c.issue, c.mark, got, c.want)
		}
	}
}

// Two terminals of one name opening at once each keep the name marked until both are done.
func TestOpeningTerminalsOfTheSameName(t *testing.T) {
	m := &Manager{}
	m.markOpening("widgets-triage-9", true)
	m.markOpening("widgets-triage-9", true)
	m.markOpening("widgets-triage-9", false)
	if m.openingNow()["widgets-triage-9"] == 0 {
		t.Error("the first one done cleared the second's mark")
	}
	m.markOpening("widgets-triage-9", false)
	if o := m.openingNow(); len(o) != 0 {
		t.Errorf("marks left: %v", o)
	}
}

// A blank terminal closed while its worker couldn't be reached goes off the state file once the worker is out of the
// config, as the CLI's remove leaves it: the spool pass drops it rather than wait for a worker that's gone.
func TestClosedTerminalsOfARemovedWorkerAreDropped(t *testing.T) {
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []state.Terminal{
		{ID: "t1", Repo: "o/r", Kind: state.TermShell, Name: "shell-1", Worker: "gone", KillOnReach: "@4"},
		{ID: "t2", Repo: "o/r", Kind: state.TermShell, Name: "shell-2"},
	} {
		if err := store.PutTerminal(term); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{Store: store, Cfg: &config.Config{}, Workers: &workers.SSH{}}
	m.ReadSpools(context.Background())
	if ts := store.Terminals(); len(ts) != 1 || ts[0].ID != "t2" {
		t.Errorf("terminals after the spool pass: %+v", ts)
	}
}

// Busy counts an open blank terminal or a live job on a worker, not one closed or ended while the worker was unreachable
// (KillOnReach), so a Fly Sprite can still go to sleep under those.
func TestBusyCountsOnlyWhatIsOpenOrLive(t *testing.T) {
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutTerminal(state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermShell, Name: "shell-1", Worker: "mini", KillOnReach: "@4"}); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: store, Cfg: &config.Config{}}
	if m.Busy("mini") {
		t.Error("a closed terminal keeps mini busy")
	}
	job := state.Job{ID: "j1", Repo: "o/r", Name: "o-r-1", Status: state.Stopped, Worker: "mini", KillOnReach: "@5"}
	if err := store.Put(job); err != nil {
		t.Fatal(err)
	}
	if m.Busy("mini") || len(m.InUse("mini")) != 0 {
		t.Error("a stopped job keeps mini busy")
	}
	job.Status, job.KillOnReach = state.Working, ""
	if err := store.Put(job); err != nil {
		t.Fatal(err)
	}
	if !m.Busy("mini") {
		t.Error("a live job doesn't keep mini busy")
	}
	job.Status = state.Stopped
	if err := store.Put(job); err != nil {
		t.Fatal(err)
	}
	if err := store.PutTerminal(state.Terminal{ID: "t2", Repo: "o/r", Kind: state.TermShell, Name: "shell-2", Worker: "mini"}); err != nil {
		t.Fatal(err)
	}
	if !m.Busy("mini") {
		t.Error("an open terminal doesn't keep mini busy")
	}
}

// What is starting on a machine counts as using it, before it is on the state file's list.
func TestWhatIsStartingIsInUse(t *testing.T) {
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: store, Cfg: &config.Config{}}
	begun, err := m.machineFor("").Begin(context.Background(), machine.What{Kind: machine.Shell, Repo: config.Repo{Name: "o/r", Folder: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if uses := m.InUse(""); len(uses) != 1 {
		t.Errorf("in use by %q while one starts", uses)
	}
	begun.Done()
	if uses := m.InUse(""); len(uses) != 0 {
		t.Errorf("in use by %q once it is done", uses)
	}
}

// A Claude terminal opened on a worker before its branch was code-factory/term-<id> is on term-<id>; it still ends by
// the same rule, on the branch its record holds: untouched, its worktree and that branch go.
func TestAnOldWorkerTerminalEndsOnTheBranchItsRecordHolds(t *testing.T) {
	bin, home := testharness.FakeSSH(t)
	clone := filepath.Join(home, "code-factory", "acme", "widgets")
	if err := os.MkdirAll(filepath.Dir(clone), 0o700); err != nil {
		t.Fatal(err)
	}
	src := testharness.GitRepo(t)
	wt := filepath.Join(clone, ".claude", "worktrees", "term-abcd")
	for _, args := range [][]string{
		{"clone", "-q", src, clone},
		{"-C", clone, "worktree", "add", "-q", "-b", "term-abcd", wt, "HEAD"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	base, err := exec.Command("git", "-C", wt, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Cfg: &config.Config{}, Reach: &workers.Reach{},
		Workers: &workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}}
	if err := m.endTerminal(context.Background(), state.Terminal{ID: "abcd1234", Repo: "acme/widgets", Kind: state.TermClaude, Worker: "cf-test",
		Worktree: wt, Branch: "term-abcd", Base: strings.TrimSpace(string(base))}, "", machine.RemoveIfUntouched); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	if exec.Command("git", "-C", clone, "rev-parse", "--verify", "--quiet", "refs/heads/term-abcd").Run() == nil {
		t.Error("the branch term-abcd is still there")
	}
}

// A Claude terminal whose window didn't open on a worker that then couldn't be reached keeps nothing there: its new
// worktree and branch are discarded once the worker is back, as a closed terminal's window is (closeOnReach), and
// until then it isn't listed. Its Open is refused as a worker not ready is.
func TestAnUnopenedTerminalsWorktreeGoesOnceItsWorkerIsBack(t *testing.T) {
	bin, home := testharness.FakeSSH(t)
	clone := filepath.Join(home, "code-factory", "acme", "widgets")
	if err := os.MkdirAll(filepath.Dir(clone), 0o700); err != nil {
		t.Fatal(err)
	}
	src := testharness.GitRepo(t)
	wt := filepath.Join(clone, ".claude", "worktrees", "term-abcd")
	for _, args := range [][]string{
		{"clone", "-q", src, clone},
		{"-C", clone, "worktree", "add", "-q", "-b", "code-factory/term-abcd", wt, "HEAD"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Workers: []config.Worker{{Alias: "cf-test"}}}
	m := &Manager{Store: store, Cfg: cfg, Reach: &workers.Reach{},
		Workers: &workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}}
	down := filepath.Join(home, "..", "down")
	if err := os.WriteFile(down, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	term := state.Terminal{ID: "abcd1234", Repo: "acme/widgets", Kind: state.TermClaude, Name: "widgets-claude-abcd",
		Worker: "cf-test", Worktree: wt, Branch: "code-factory/term-abcd"}
	m.discardTerminal(context.Background(), term)
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("the worktree went while its worker couldn't be reached: %v", err)
	}
	if ts := m.Terminals(context.Background()); len(ts) != 0 {
		t.Errorf("listed: %+v", ts)
	}
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	m.Reach = &workers.Reach{} // due a try now
	m.ReadSpools(context.Background())
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there once the worker is back: %v", err)
	}
	if exec.Command("git", "-C", clone, "rev-parse", "--verify", "--quiet", "refs/heads/code-factory/term-abcd").Run() == nil {
		t.Error("the branch is still there")
	}
	if ts := store.Terminals(); len(ts) != 0 {
		t.Errorf("still on the state file: %+v", ts)
	}

	var refused WorkerNotReady
	if err := terminalUnreachable("cf-test", fmt.Errorf("worker cf-test %w", machine.ErrUnreachable)); !errors.As(err, &refused) {
		t.Errorf("an unreachable worker's refusal: %T %v", err, err)
	}
}

// A review terminal that ended just as its worker dropped off keeps its record, closed (KillOnReach), as its worktree
// there still has the pull request's branch. Once the worker is back, the spool pass sees to it, or a new Review of
// the pull request does, whichever is first, after a restart too.
func TestAnEndedReviewTerminalIsEndedOnceItsWorkerIsBack(t *testing.T) {
	for name, back := range map[string]func(m *Manager){
		"the spool pass": func(m *Manager) { m.ReadSpools(context.Background()) },
		"a new Review":   func(m *Manager) { m.awaitReviewEnds(context.Background(), "acme/widgets", 20, "cf-test") },
	} {
		t.Run(name, func(t *testing.T) {
			bin, home := testharness.FakeSSH(t)
			clone := filepath.Join(home, "code-factory", "acme", "widgets")
			if err := os.MkdirAll(filepath.Dir(clone), 0o700); err != nil {
				t.Fatal(err)
			}
			src := testharness.GitRepo(t)
			wt := filepath.Join(clone, ".claude", "worktrees", "term-abcd")
			for _, args := range [][]string{
				{"-C", src, "branch", "gears"},
				{"clone", "-q", src, clone},
				{"-C", clone, "worktree", "add", "-q", "-b", "gears", wt, "origin/gears"},
			} {
				if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			base, err := exec.Command("git", "-C", wt, "rev-parse", "HEAD").Output()
			if err != nil {
				t.Fatal(err)
			}
			term := state.Terminal{ID: "abcd1234", Repo: "acme/widgets", Kind: state.TermClaude, Name: "widgets-review-20", PullRequest: 20,
				Window: "@1", Pane: "%1", Worker: "cf-test", Worktree: wt, Branch: "gears", Base: strings.TrimSpace(string(base))}
			file := filepath.Join(t.TempDir(), "state.json")
			// restarted is Code Factory as it starts on the state file, with every worker due a try.
			restarted := func() *Manager {
				store, err := state.Open(file)
				if err != nil {
					t.Fatal(err)
				}
				return &Manager{Store: store, Cfg: &config.Config{Workers: []config.Worker{{Alias: "cf-test"}}}, Reach: &workers.Reach{},
					WorkerSocket: "cf-none-" + filepath.Base(t.TempDir()) + fmt.Sprint(time.Now().UnixNano()),
					Workers:      &workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}}
			}
			m := restarted()
			if err := m.Store.PutTerminal(term); err != nil {
				t.Fatal(err)
			}
			down := filepath.Join(home, "..", "down")
			if err := os.WriteFile(down, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := m.dropEnded(context.Background(), term); err != nil {
				t.Fatal(err)
			}
			m.awaitEnd(term.ID)()
			if got, ok := m.Store.Terminal(term.ID); !ok || got.KillOnReach != "@1" || got.Window != "" {
				t.Fatalf("its record while the worker is away: %+v %v", got, ok)
			}
			if _, ok := m.ReviewTerminal(context.Background(), "acme/widgets", 20); ok {
				t.Error("it is still the pull request's review terminal")
			}
			back(m)
			if _, err := os.Stat(wt); err != nil {
				t.Fatalf("the worktree went while the worker was away: %v", err)
			}
			if err := os.Remove(down); err != nil {
				t.Fatal(err)
			}
			m = restarted()
			back(m)
			if _, err := os.Stat(wt); !os.IsNotExist(err) {
				t.Errorf("the worktree is still there: %v", err)
			}
			if exec.Command("git", "-C", clone, "rev-parse", "--verify", "--quiet", "refs/heads/gears").Run() == nil {
				t.Error("the local branch is still there")
			}
			if ts := m.Store.Terminals(); len(ts) != 0 {
				t.Errorf("still on the state file: %+v", ts)
			}
		})
	}
}
