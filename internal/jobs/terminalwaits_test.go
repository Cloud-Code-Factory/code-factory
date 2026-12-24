package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// withTerminals is a Manager whose state file has ts, with a worker mini.
func withTerminals(t *testing.T, ts ...state.Terminal) *Manager {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range ts {
		if err := store.PutTerminal(term); err != nil {
			t.Fatal(err)
		}
	}
	return &Manager{Store: store, Cfg: &config.Config{Workers: []config.Worker{{Alias: "mini"}}}, Reach: &workers.Reach{}}
}

// The terminals' screen check reaches a worker only for an open Claude terminal there, and one it found unreachable
// not again: the spool pass tries that one, on its backoff.
func TestTheTerminalCheckLeavesWorkersAlone(t *testing.T) {
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "ssh"), filepath.Join(dir, "calls")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho call >> '"+log+"'\nexit 255\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	calls := func() int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "call")
	}
	m := withTerminals(t,
		state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermShell, Name: "r-shell-1", Worker: "mini", Window: "@1", Pane: "%1"},
		state.Terminal{ID: "t2", Repo: "o/r", Kind: state.TermClaude, Name: "r-claude-2", Worker: "mini", KillOnReach: "@2"})
	m.Workers = &workers.SSH{Bin: bin, ControlDir: filepath.Join(dir, "ctl")}
	m.CheckTerminals(context.Background())
	if n := calls(); n != 0 {
		t.Fatalf("%d calls to a worker with no open Claude terminal", n)
	}

	since := time.Now().UTC().Add(-time.Hour)
	if err := m.Store.PutTerminal(state.Terminal{ID: "t3", Repo: "o/r", Kind: state.TermClaude, Name: "r-claude-3", Worker: "mini", Window: "@3", Pane: "%3",
		Waiting: "a prompt on its screen", WaitKind: "screen", WaitSince: since}); err != nil {
		t.Fatal(err)
	}
	m.CheckTerminals(context.Background())
	if m.WorkerReachable("mini") {
		t.Fatal("the worker isn't noted unreachable")
	}
	was := calls()
	time.Sleep(600 * time.Millisecond) // past the first retry's backoff
	for range 3 {
		m.CheckTerminals(context.Background())
	}
	if n := calls(); n != was {
		t.Errorf("%d more calls to a worker known to be unreachable", n-was)
	}
	if got, _ := m.Store.Terminal("t3"); got.WaitKind != "screen" || !got.WaitSince.Equal(since) {
		t.Errorf("its wait changed: %+v", got)
	}
}

// One wait is one notification with one start, whatever prompt follows the first before the screen reads busy or idle;
// a screen that couldn't be read ends no wait.
func TestATerminalsWaitLastsUntilItsScreenReadsBusyOrIdle(t *testing.T) {
	m := withTerminals(t, state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-triage-9", Issue: 9, Worktree: "/w"})
	s := watched(m)
	read := func(seen string) state.Terminal {
		m.noteTerminal(context.Background(), "t1", seen, tmux.AsksNo)
		got, _ := m.Store.Terminal("t1")
		return got
	}
	first := read(tmux.StateTrust)
	s.notified(t, "Code Factory: r-triage-9 needs you", true)
	if first.WaitKind != WaitTrust || first.WaitSince.IsZero() || len(m.WaitingTerminals()) != 1 {
		t.Fatalf("waiting: %+v", first)
	}
	for _, seen := range []string{tmux.StateFirstRun, tmux.StatePermission, tmux.StateInput, tmux.StateGone, tmux.StateDead} {
		if got := read(seen); got.WaitKind == "" || !got.WaitSince.Equal(first.WaitSince) {
			t.Errorf("then %s: %+v", seen, got)
		}
	}
	for _, seen := range []string{tmux.StateIdle, tmux.StateBusy} {
		read(tmux.StateInput)
		if got := read(seen); got.WaitKind != "" || got.Waiting != "" || !got.WaitSince.IsZero() || len(m.WaitingTerminals()) != 0 {
			t.Errorf("then %s: %+v", seen, got)
		}
	}
	time.Sleep(100 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.titles) != 2 {
		t.Errorf("notifications for two waits: %q", s.titles)
	}
	if len(s.changes) != 0 {
		t.Errorf("the scheduler heard of a terminal: %+v", s.changes)
	}
}

// A plain-text question is a wait of its own reason, and the same wait as a dialog that takes its place, or that it
// follows. An idle screen that doesn't show the last message ends no such wait, and starts none.
func TestATerminalsPlainQuestionIsAWait(t *testing.T) {
	m := withTerminals(t, state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-claude-1"})
	s := watched(m)
	read := func(seen string, asks tmux.Asks) state.Terminal {
		m.noteTerminal(context.Background(), "t1", seen, asks)
		got, _ := m.Store.Terminal("t1")
		return got
	}
	if got := read(tmux.StateIdle, tmux.AsksUnseen); got.WaitKind != "" {
		t.Errorf("unseen, with no wait: %+v", got)
	}
	first := read(tmux.StateIdle, tmux.AsksYes)
	s.notified(t, "Code Factory: r-claude-1 needs you", true)
	if first.WaitKind != waitScreen || first.Waiting != "a question in its last message" || first.WaitSince.IsZero() {
		t.Fatalf("waiting: %+v", first)
	}
	for _, c := range []struct {
		seen string
		asks tmux.Asks
		why  string
	}{
		{tmux.StateIdle, tmux.AsksUnseen, first.Waiting},
		{tmux.StateGone, tmux.AsksNo, first.Waiting},
		{tmux.StateInput, tmux.AsksNo, "a question on its screen"},
		{tmux.StatePermission, tmux.AsksNo, "a prompt on its screen"},
		{tmux.StateIdle, tmux.AsksYes, first.Waiting},
	} {
		if got := read(c.seen, c.asks); got.Waiting != c.why || !got.WaitSince.Equal(first.WaitSince) {
			t.Errorf("then %s, %v: %+v", c.seen, c.asks, got)
		}
	}
	for _, c := range []struct {
		seen string
		asks tmux.Asks
	}{{tmux.StateBusy, tmux.AsksNo}, {tmux.StateIdle, tmux.AsksNo}} {
		read(tmux.StateIdle, tmux.AsksYes)
		if got := read(c.seen, c.asks); got.WaitKind != "" || !got.WaitSince.IsZero() {
			t.Errorf("then %s, %v: %+v", c.seen, c.asks, got)
		}
	}
	read(tmux.StateInput, tmux.AsksNo)
	if got := read(tmux.StateIdle, tmux.AsksUnseen); got.WaitKind != "" {
		t.Errorf("an answered dialog, then unseen: %+v", got)
	}
	time.Sleep(100 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.titles) != 3 {
		t.Errorf("notifications for three waits: %q", s.titles)
	}
}

// A terminal whose machine is slow to answer holds up no job's screen check: the two run apart.
func TestASlowTerminalHoldsUpNoJobsScreenCheck(t *testing.T) {
	m, j, _ := busyPane(t)
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool {
		x.Status, x.WaitKind, x.Waiting = state.NeedsYou, "screen", "a prompt on its screen"
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.Store.PutTerminal(state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-claude-1", Worker: "mini", Window: "@1", Pane: "%1"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin, asked := filepath.Join(dir, "ssh"), filepath.Join(dir, "asked")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ntouch '"+asked+"'\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.Cfg, m.Reach = &config.Config{Workers: []config.Worker{{Alias: "mini"}}}, &workers.Reach{}
	m.Workers = &workers.SSH{Bin: bin, ControlDir: filepath.Join(dir, "ctl")}

	ctx, cancel := context.WithCancel(context.Background())
	var loops sync.WaitGroup
	defer loops.Wait()
	defer cancel()
	loops.Go(func() { m.WatchTerminals(ctx, 10*time.Millisecond) })
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	until("the terminal's worker to be asked", func() bool { _, err := os.Stat(asked); return err == nil })
	loops.Go(func() { m.WatchScreens(ctx, 10*time.Millisecond) })
	until("the job's answered prompt to be seen", func() bool { got, _ := m.Store.Job(j.ID); return got.Status == state.Working })
}

// A machine still being read is left out of the next check, which goes on with the others.
func TestASlowMachineHoldsUpNoOthersTerminals(t *testing.T) {
	dir := t.TempDir()
	bin, asked := filepath.Join(dir, "ssh"), filepath.Join(dir, "asked")
	// The worker slow answers nothing; each ask of quick is counted.
	script := "#!/bin/sh\ncase \"$*\" in *slow*) exec sleep 30;; esac\necho x >> '" + asked + "'\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	m := withTerminals(t, state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "a", Worker: "slow", Window: "@1", Pane: "%1"},
		state.Terminal{ID: "t2", Repo: "o/r", Kind: state.TermClaude, Name: "b", Worker: "quick", Window: "@1", Pane: "%1"})
	m.Cfg = &config.Config{Workers: []config.Worker{{Alias: "slow"}, {Alias: "quick"}}}
	m.Workers = &workers.SSH{Bin: bin, ControlDir: filepath.Join(dir, "ctl")}
	ctx, cancel := context.WithCancel(context.Background())
	var loops sync.WaitGroup
	defer loops.Wait()
	defer cancel()
	loops.Go(func() { m.WatchTerminals(ctx, 10*time.Millisecond) })
	for end := time.Now().Add(4 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if b, _ := os.ReadFile(asked); strings.Count(string(b), "x") >= 3 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the quick worker wasn't read again while the slow one was")
		}
	}
}

// A terminal is ended by one caller at a time: a check that sees its window gone while Close is still removing its
// worktree waits for that, and does nothing more.
func TestAnEndedTerminalIsEndedOnce(t *testing.T) {
	term := state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-claude-1", Window: "@1", Pane: "%1"}
	m := withTerminals(t, term)
	closing := m.awaitEnd("t1")
	left := make(chan []state.Terminal, 1)
	go func() { left <- m.stillRunning(context.Background(), []state.Terminal{term}, nil) }()
	select {
	case <-left:
		t.Fatal("the check didn't wait for the close under way")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := m.Store.RemoveTerminal("t1"); err != nil {
		t.Fatal(err)
	}
	closing()
	// Ending it again would reach for the Mac's tmux and git, which this Manager has none of.
	if got := <-left; len(got) != 0 {
		t.Errorf("still running: %+v", got)
	}

	// On a worker, where ending it is over ssh, a read doesn't wait.
	term.ID, term.Worker = "t2", "mini"
	if err := m.Store.PutTerminal(term); err != nil {
		t.Fatal(err)
	}
	closing = m.awaitEnd("t2")
	defer closing()
	if got := m.stillRunning(context.Background(), []state.Terminal{term}, nil); len(got) != 0 {
		t.Errorf("still running: %+v", got)
	}
	if _, ok := m.Store.Terminal("t2"); !ok {
		t.Error("the check took off a terminal another is ending")
	}
}

// A new Review of a pull request waits for its review terminal that is ending on the same machine, whose worktree still
// has the branch; one on another machine, or another pull request's, holds nothing up.
func TestAReviewWaitsForTheEndingOne(t *testing.T) {
	term := state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-review-20", PullRequest: 20, Branch: "gears"}
	m := withTerminals(t, term)
	ending := m.awaitEnd("t1")
	m.awaitReviewEnds(context.Background(), "o/r", 21, "")
	m.awaitReviewEnds(context.Background(), "o/r", 20, "mini")
	waited := make(chan struct{})
	go func() { m.awaitReviewEnds(context.Background(), "o/r", 20, ""); close(waited) }()
	select {
	case <-waited:
		t.Fatal("it didn't wait")
	case <-time.After(100 * time.Millisecond):
	}
	ending()
	<-waited
}
