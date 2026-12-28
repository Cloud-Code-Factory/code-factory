package jobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

func TestWaitingFor(t *testing.T) {
	for _, c := range []struct {
		rows     []string
		question bool
		want     string
	}{
		{[]string{"WAITING FOR YOU: tell me once Colima is back"}, false, "tell me once Colima is back"},
		{[]string{"  WAITING FOR YOU: which database?  "}, true, "which database?"},
		{[]string{"All committed.", "WAITING FOR YOU: tell me once", "Colima is back"}, false, "tell me once Colima is back"},
		{[]string{"WAITING FOR YOU"}, true, ""},
		{[]string{"WAITING FOR YOU: "}, true, ""},
		{[]string{"I am WAITING FOR YOU: hurry"}, true, ""},
		{[]string{"waiting for you: an answer"}, true, ""},
		{[]string{"Shall I go on?"}, false, ""},
		{[]string{"Shall I go on?"}, true, "Shall I go on?"},
		{[]string{"**Shall I go on (or wait?)**"}, true, "**Shall I go on (or wait?)**"},
		{[]string{"Colima is down. Shall I", "go on?"}, true, "Colima is down. Shall I go on?"},
		{[]string{"Shall I go on? I'll wait."}, true, ""},
		{[]string{""}, true, ""},
		{nil, true, ""},
	} {
		if got := waitingFor(c.rows, c.question); got != c.want {
			t.Errorf("waitingFor(%q, %v) = %q, want %q", c.rows, c.question, got, c.want)
		}
	}
}

// screenTmux is a tmux whose every pane shows screen.
func screenTmux(t *testing.T, screen string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "screen"), []byte(screen), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\ncase \"$*\" in\n*display-message*) echo 0 ;;\n*capture-pane*) cat '" + dir + "/screen' ;;\nesac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// A turn's end that came with no message is read from the screen, where the report can be wrapped.
func TestAWaitIsReadFromTheScreenWithNoMessage(t *testing.T) {
	const report = "⏺ All committed.\n\n  WAITING FOR YOU: tell me once Colima\n  is back\n\n✻ Worked for 3s\n\n> \n"
	const question = "⏺ Colima is down. Shall I go\n  on without it?\n\n✻ Worked for 3s\n\n> \n"
	open := &prInfo{Number: 12, URL: "https://github.com/acme/widgets/pull/12", State: "OPEN"}
	for name, c := range map[string]struct {
		screen, step string
		pr           *prInfo
		want         state.Status
		why          string
	}{
		"a work turn":                      {report, "", nil, state.NeedsYou, "tell me once Colima is back"},
		"the pull request step":            {report, state.StepPullRequest, nil, state.NeedsYou, "tell me once Colima is back"},
		"a pull request open":              {report, state.StepPullRequest, open, state.PROpen, "tell me once Colima is back"},
		"a question":                       {question, state.StepPullRequest, nil, state.NeedsYou, "Colima is down. Shall I go on without it?"},
		"a question after a work turn":     {question, "", nil, state.TurnEnded, ""},
		"a question with its pull request": {question, state.StepPullRequest, open, state.TurnEnded, ""},
		"a report from an earlier turn":    {report + "⏺ Done\n\n✻ Worked for 3s\n", state.StepPullRequest, nil, state.TurnEnded, ""},
	} {
		t.Run(name, func(t *testing.T) {
			j := state.Job{ID: "j1", Name: "acme-1", Status: state.TurnEnded, Step: c.step, Pane: "%1"}
			m := stopManager(t, screenTmux(t, c.screen), j)
			moved := m.waitForAnswer(context.Background(), j, c.pr)
			got, _ := m.Store.Job("j1")
			if moved != (c.want != state.TurnEnded) || got.Status != c.want || got.Waiting != c.why || got.Step != c.step {
				t.Errorf("moved %v: %+v", moved, got)
			}
			if c.want == state.PROpen && (got.PR != 12 || got.PRURL != c.pr.URL) {
				t.Errorf("pull request: %d %q", got.PR, got.PRURL)
			}
		})
	}
}

// The answer to a wait can start background work and end its turn before the screen check sees the session busy: the Stop
// hook that lists that work sets the job working again in its step.
func TestAnAnswerThatLeavesBackgroundWorkIsWorking(t *testing.T) {
	for _, status := range []state.Status{state.NeedsYou, state.PROpen} {
		j := state.Job{ID: "j1", Name: "acme-1", Status: status, WaitKind: WaitAnswer, Waiting: "go on?", Step: state.StepPullRequest,
			Pane: "%1", HookToken: "tok", Since: time.Now().Add(-time.Hour)}
		m := stopManager(t, screenTmux(t, "✻ Worked for 3s\n\n> \n"), j)
		ev := HookEvent{Event: "Stop", LastAssistantMessage: "Waiting on the tests."}
		ev.BackgroundTasks = append(ev.BackgroundTasks, struct {
			Status string `json:"status"`
		}{"running"})
		if err := m.Hook(context.Background(), "j1", "tok", ev); err != nil {
			t.Fatal(err)
		}
		if got, _ := m.Store.Job("j1"); got.Status != state.Working || !got.Background || got.Waiting != "" || got.WaitKind != "" || got.Step != state.StepPullRequest {
			t.Errorf("from %s: %+v", status, got)
		}
	}
}

// A prompt that comes up after you answered, before a screen check saw the session busy, is what the job waits on now.
func TestAPromptAfterAnAnswerReplacesTheWait(t *testing.T) {
	for _, status := range []state.Status{state.NeedsYou, state.PROpen} {
		j := state.Job{ID: "j1", Name: "acme-1", Status: status, WaitKind: WaitAnswer, Waiting: "go on?", Pane: "%1", Since: time.Now().Add(-time.Hour)}
		m := stopManager(t, screenTmux(t, "Which database?\n\n❯ 1. Postgres\n  2. SQLite\n\nEnter to select\n"), j)
		m.CheckScreens(context.Background(), time.Second)
		if got, _ := m.Store.Job("j1"); got.Status != state.NeedsYou || got.WaitKind != waitScreen || got.Waiting != "a question on its screen" {
			t.Errorf("from %s: %+v", status, got)
		}
	}
}

// A menu you open while the job waits, such as /model's, and close again leaves it waiting as it was, notified no second
// time; a session at work once the prompt has gone is working.
func TestAMenuOverAWaitLeavesItWaiting(t *testing.T) {
	const menu = "Select model\n\n❯ 1. Opus\n  2. Sonnet\n\nEnter to select\n"
	for status, pr := range map[state.Status]int{state.NeedsYou: 0, state.PROpen: 12} {
		j := state.Job{ID: "j1", Name: "acme-1", Status: status, WaitKind: WaitAnswer, Waiting: "go on?", PR: pr, Pane: "%1"}
		m := stopManager(t, screenTmux(t, ""), j)
		shows := func(screen string) state.Job {
			m.Tmux.Bin = screenTmux(t, screen)
			if _, _, err := m.Store.Update("j1", func(x *state.Job) bool { x.Since = time.Now().Add(-time.Hour); return true }); err != nil {
				t.Fatal(err)
			}
			m.CheckScreens(context.Background(), time.Second)
			got, _ := m.Store.Job("j1")
			return got
		}
		if got := shows(menu); got.WaitKind != waitScreen {
			t.Fatalf("the menu, from %s: %+v", status, got)
		}
		if got := shows("✻ Worked for 3s\n\n> \n"); got.Status != status || got.WaitKind != WaitAnswer || got.Waiting != "go on?" || got.Asked != "" {
			t.Errorf("closed, from %s: %+v", status, got)
		}
		shows(menu)
		if got := shows("✶ Flibbertigibbeting… (1m 59s · esc to interrupt)\n"); got.Status != state.Working || got.WaitKind != "" {
			t.Errorf("at work, from %s: %+v", status, got)
		}
	}
}
