package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// busyPane is a Manager with one working job whose pane reads busy on every look, through a fake tmux that logs each
// call to the file it returns.
func busyPane(t *testing.T) (*Manager, state.Job, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "tmux.log")
	bin := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\ncase \"$*\" in\n" +
		"*display-message*) echo 0 ;;\n" +
		"*capture-pane*) printf '✶ Flibbertigibbeting… (1m 59s · esc to interrupt)\\n' ;;\nesac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	j := state.Job{ID: "j1", Name: "widgets-1", Status: state.Working, Pane: "%1", HookToken: "tok",
		Since: time.Now().Add(-time.Hour)}
	if err := store.Put(j); err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: store, Tmux: &tmux.Tmux{Bin: bin}}, j, log
}

// idlePrompt is the idle_prompt Notification hook.
var idlePrompt = HookEvent{Event: "Notification", NotificationType: "idle_prompt", Message: "Claude is waiting for your input"}

// An idle_prompt that arrives while the screen reads busy, and still reads busy once stopSettle is up, isn't a wait on
// you: the session is still at work. The job stays working.
func TestIdlePromptOnAScreenStillBusyIsntNeedsYou(t *testing.T) {
	m, j, _ := busyPane(t)
	if err := m.Hook(context.Background(), j.ID, j.HookToken, idlePrompt); err != nil {
		t.Fatal(err)
	}
	time.Sleep(stopSettle + 5*stopSettleEvery)
	if got, _ := m.Store.Job(j.ID); got.Status != state.Working {
		t.Errorf("status %q (%q), want working", got.Status, got.Waiting)
	}
}

// Several idle_prompts on a busy screen read it again in one poller at a time, as Stop hooks do.
func TestIdlePromptsOnABusyScreenShareOnePoller(t *testing.T) {
	m, j, log := busyPane(t)
	const hooks = 5
	for range hooks {
		if err := m.Hook(context.Background(), j.ID, j.HookToken, idlePrompt); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(stopSettle + 5*stopSettleEvery)
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	reads := strings.Count(string(b), "capture-pane")
	// Each hook reads the screen once; one poller reads it about stopSettle/stopSettleEvery times more.
	if most := hooks + int(stopSettle/stopSettleEvery) + 2; reads > most {
		t.Errorf("%d screen reads, want at most %d (one poller)", reads, most)
	}
}

// The flow types a job's next step (the merge step, say) while the job is still turn ended, and moves it on once
// the line is in: the session reads busy in between, and the screen check, which would put the job back to working,
// leaves it alone then. Otherwise the flow's move from turn ended finds it working and the step is lost.
func TestTheScreenCheckLeavesAJobTheFlowIsTypingInto(t *testing.T) {
	m, j, _ := busyPane(t)
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.Status = state.TurnEnded; return true }); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m.startSettle(j.ID + " typing")
	m.CheckScreens(ctx, time.Millisecond)
	if got, _ := m.Store.Job(j.ID); got.Status != state.TurnEnded {
		t.Fatalf("while the flow types: status %q, want turn-ended", got.Status)
	}
	m.endSettle(j.ID + " typing")
	m.CheckScreens(ctx, time.Millisecond)
	if got, _ := m.Store.Job(j.ID); got.Status != state.Working {
		t.Errorf("a line typed after its turn ended, by someone else: status %q, want working", got.Status)
	}
}
