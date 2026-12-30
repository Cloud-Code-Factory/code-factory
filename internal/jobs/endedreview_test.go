package jobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A review terminal on the Mac whose session has ended is out of the state once that was read, though it stays on the state
// file until its worktree has been seen to, which can take as long as GitHub does.
func TestAnEndedReviewTerminalIsOffTheStateWhileItIsSeenTo(t *testing.T) {
	dir := t.TempDir()
	bin, listed, carryOn := filepath.Join(dir, "tmux"), filepath.Join(dir, "listed"), filepath.Join(dir, "carry-on")
	// The first listing of the windows is answered, without the terminal's; ending the terminal waits.
	script := "#!/bin/sh\ncase \"$*\" in *list-panes*) exit 0 ;; esac\n" +
		"if [ -e '" + listed + "' ]; then while [ ! -e '" + carryOn + "' ]; do sleep 0.02; done; fi\n" +
		"touch '" + listed + "'\necho '@9 %9 0  home'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	m := withTerminals(t, state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-review-20", PullRequest: 20, Branch: "gears",
		WindowRecord: state.WindowRecord{Window: "@1", Pane: "%1"}})
	m.Tmux = &tmux.Tmux{Bin: bin}
	if got := m.LastTerminals(context.Background()); len(got) != 1 {
		t.Fatalf("before its end was read: %+v", got)
	}
	m.ReadMacTmux(context.Background())
	if _, ok := m.Store.Terminal("t1"); !ok {
		t.Fatal("it is off the state file already: the test holds nothing up")
	}
	if got := m.LastTerminals(context.Background()); len(got) != 0 {
		t.Errorf("still in the state: %+v", got)
	}
	if err := os.WriteFile(carryOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m.awaitEnd("t1")()
	if ts := m.Store.Terminals(); len(ts) != 0 {
		t.Errorf("still on the state file: %+v", ts)
	}
}

// So is one whose Close still sees to its worktree, as soon as its window was read as gone.
func TestATerminalBeingClosedIsOffTheStateOnceItsWindowIsGone(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncase \"$*\" in *list-panes*) exit 0 ;; esac\necho '@9 %9 0  home'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	m := withTerminals(t, state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermClaude, Name: "r-review-20", PullRequest: 20, Branch: "gears",
		WindowRecord: state.WindowRecord{Window: "@1", Pane: "%1"}})
	m.Tmux = &tmux.Tmux{Bin: bin}
	done := m.awaitEnd("t1") // as Close has it
	m.ReadMacTmux(context.Background())
	if got := m.LastTerminals(context.Background()); len(got) != 0 {
		t.Errorf("still in the state: %+v", got)
	}
	done()
	if got := m.LastTerminals(context.Background()); len(got) != 1 {
		t.Errorf("not in the state again after a Close that failed: %+v", got)
	}
}
