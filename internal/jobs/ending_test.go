package jobs

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// slowEnding is a folder with a fake tmux whose window @1, a dead pane of job acme-1, takes its time to be killed: the
// kill waits until during has run, and the window is gone after it. The fake gh beside it answers with pr, the state
// of pull request 7 (none when empty), and takes every claim off. Both are on the PATH.
func slowEnding(t *testing.T, pr string, during func()) (tmuxBin string) {
	t.Helper()
	dir := t.TempDir()
	list, view := "[]", ""
	if pr != "" {
		list = `[{"number":7,"isCrossRepository":false}]`
		view = `{"number":7,"state":"` + pr + `","url":"https://x/7"}`
	}
	for name, script := range map[string]string{
		"tmux": `case "$*" in
*kill-window*) touch "$d/killing"; while [ ! -e "$d/go" ]; do sleep 0.02; done; touch "$d/gone" ;;
*list-windows*pane_dead*) [ -e "$d/gone" ] && echo '@9 %9 0  other' || echo '@1 %1 1  acme-1' ;;
*list-windows*) [ -e "$d/gone" ] && echo '@9  other' || echo '@1  acme-1' ;;
*display-message*"-t %1"*) exit 1 ;;
esac`,
		"gh": `case "$*" in
"pr list"*) echo '` + list + `' ;;
"pr view"*) echo '` + view + `' ;;
"issue edit"*|"issue comment"*) ;;
*) exit 1 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nd='"+dir+"'\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(dir, "killing")); err == nil {
				during()
				break
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "go"), nil, 0o600) // the kill never waits for ever
	}()
	t.Cleanup(func() { <-done })
	return filepath.Join(dir, "tmux")
}

// A job whose session asks for permission while its window is being ended is still recorded with what ended it, rather
// than left live without a window for the screen check to fail as "its session ended". What the hooks saved meanwhile
// stays on it.
func TestAnEndingIsRecordedWhateverItsStatusBecame(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		pr     string // its pull request's state on GitHub
		job    func(*state.Job)
		end    func(*testing.T, *Manager)
		status state.Status
		why    string // how its error starts
	}{
		"its turn ended, merged": {
			pr:     "MERGED",
			job:    func(j *state.Job) { j.Status, j.Step = state.TurnEnded, state.StepMerge },
			end:    func(_ *testing.T, m *Manager) { m.turnEnded(ctx, "j1") },
			status: state.Merged,
		},
		"merged on GitHub": {
			pr:     "MERGED",
			job:    func(j *state.Job) { j.Status = state.AwaitingMerge },
			end:    func(_ *testing.T, m *Manager) { m.CheckPRs(ctx) },
			status: state.Merged,
		},
		"its turn ended, no pull request": {
			job:    func(j *state.Job) { j.Status, j.Step = state.TurnEnded, state.StepPullRequest },
			end:    func(_ *testing.T, m *Manager) { m.turnEnded(ctx, "j1") },
			status: state.Failed,
			why:    NoPullRequest,
		},
		"the restart check": {
			end: func(t *testing.T, m *Manager) {
				if err := m.Recover(ctx); err != nil {
					t.Error(err)
				}
			},
			status: state.Failed,
			why:    "its session had ended when Code Factory restarted",
		},
		"the restart check, once its worker is back": {
			job: func(j *state.Job) { j.Worker = "cf-test" },
			end: func(_ *testing.T, m *Manager) {
				m.recoverLater("cf-test", "j1")
				m.recoverWorker(ctx, "cf-test", []tmux.Window{{ID: "@1", Pane: "%1", Name: "acme-1", Dead: true}})
			},
			status: state.Failed,
			why:    "its session had ended when Code Factory restarted",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _, _, _ := spoolJob(t)
			j := runningJob(time.Now().UTC().Add(-time.Hour))
			j.HookToken, j.Claimed, j.LastLine, j.Hooked = "tok", true, "built", true
			j.RepoConfig = &config.Repo{Name: j.Repo}
			if c.job != nil {
				c.job(&j)
			}
			if err := m.Store.Put(j); err != nil {
				t.Fatal(err)
			}
			s := watched(m)
			during := func() {
				prompt := HookEvent{Event: "Notification", NotificationType: "permission_prompt"}
				for _, ev := range []HookEvent{prompt, {Event: "Stop", LastAssistantMessage: "said meanwhile"}, prompt} {
					if err := m.Hook(ctx, "j1", "tok", ev); err != nil {
						t.Errorf("the hook: %v", err)
					}
				}
				if now, _ := m.Store.Job("j1"); now.Status != state.NeedsYou {
					t.Errorf("status %s while its window is ended, want needs you", now.Status)
				}
			}
			bin := slowEnding(t, c.pr, during)
			m.Tmux = &tmux.Tmux{Bin: bin}
			m.Workers.Path = filepath.Dir(bin) + ":" + workers.DefaultPath
			before := time.Now().UTC()

			c.end(t, m)
			m.CheckScreens(ctx, time.Nanosecond)

			got := stamped(t, m, "j1", c.status, before)
			if c.why == "" && got.Error != "" || !strings.HasPrefix(got.Error, c.why) {
				t.Errorf("error %q, want %q", got.Error, c.why)
			}
			if got.Window != "" || got.Pane != "" || got.Waiting != "" || got.WaitKind != "" || got.Claimed {
				t.Errorf("window %q, pane %q, waiting %q (%q), claimed %v: want none left", got.Window, got.Pane, got.Waiting, got.WaitKind, got.Claimed)
			}
			if got.LastLine != "said meanwhile" {
				t.Errorf("last line %q, want the one a hook saved meanwhile", got.LastLine)
			}
			// Auto waits for a change to the issues of a job that failed with no pull request on it (endedWithNoPR), and
			// counts a job by its status: a merged one is no failure.
			if c.status == state.Failed && got.PR != 0 || c.status == state.Merged && got.PR != 7 {
				t.Errorf("pull request %d", got.PR)
			}
			failures := 0
			s.mu.Lock()
			for _, ch := range s.changes {
				if ch[1].Status == state.Failed {
					failures++
				}
			}
			s.mu.Unlock()
			if want := map[state.Status]int{state.Failed: 1}[c.status]; failures != want {
				t.Errorf("failed %d times, want %d", failures, want)
			}
			if c.status == state.Failed {
				s.notified(t, "Code Factory: acme-1 failed", true)
				return
			}
			time.Sleep(100 * time.Millisecond) // a notification is sent on its own
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, title := range s.titles {
				if strings.Contains(title, "failed") {
					t.Errorf("notified %q for a merged job", title)
				}
			}
		})
	}
}

// An outcome the job's record can't take, the job no longer live in the window that was ended, is logged and leaves the
// record as it is.
func TestAnOutcomeThatCantBeRecordedIsLogged(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	for name, end := range map[string]func(*Manager, state.Job){
		"merged": func(m *Manager, j state.Job) {
			m.merged(context.Background(), j, config.Repo{Name: j.Repo}, &prInfo{Number: 7, URL: "https://x/7", State: "MERGED"})
		},
		"failed": func(m *Manager, j state.Job) { m.failTurn(context.Background(), j, NoPullRequest) },
	} {
		log.Reset()
		j := runningJob(time.Now().UTC().Add(-time.Hour))
		stopped := j
		stopped.Status, stopped.Window, stopped.Pane = state.Stopped, "", ""
		m := stopManager(t, "true", stopped)
		end(m, j)
		if got, _ := m.Store.Job("j1"); got.Status != state.Stopped || got.PR != 0 || got.Error != "" {
			t.Errorf("%s: the record is %s (%q), PR %d: want it as it was", name, got.Status, got.Error, got.PR)
		}
		if !strings.Contains(log.String(), "level=ERROR") || !strings.Contains(log.String(), "acme-1") || !strings.Contains(log.String(), name) {
			t.Errorf("%s: logged %q, want the outcome that wasn't recorded", name, log.String())
		}
	}
}
