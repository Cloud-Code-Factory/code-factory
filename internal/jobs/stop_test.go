package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/estimate"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// stopManager is a manager over a fresh state file holding j, whose tmux on the Mac is bin: "true" kills any
// window, stuckTmux kills none.
func stopManager(t *testing.T, bin string, j state.Job) *Manager {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(j); err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: store, Cfg: &config.Config{}, Tmux: &tmux.Tmux{Bin: bin}, Reach: &workers.Reach{}}
}

// stuckTmux is a tmux that can't kill window @1, which it still lists.
func stuckTmux(t *testing.T) string {
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \"$*\" in *kill-window*) exit 1;; *list-windows*) echo '@1 %1 0  acme-1';; esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// runningJob is a job working since long before now, in window @1.
func runningJob(started time.Time) state.Job {
	return state.Job{ID: "j1", Name: "acme-1", Repo: "acme/widgets", Kind: tracker.Issues, Numbers: []int{11},
		Status: state.Working, Window: "@1", Pane: "%1", Started: started, Since: started.Add(time.Minute)}
}

// stoppedAt checks the stored job is stopped, with Since stamped between before and after, in UTC.
func stoppedAt(t *testing.T, m *Manager, before, after time.Time) state.Job {
	t.Helper()
	got, _ := m.Store.Job("j1")
	if got.Status != state.Stopped {
		t.Fatalf("status %s, want stopped", got.Status)
	}
	if got.Since.Before(before) || got.Since.After(after) || got.Since.Location() != time.UTC {
		t.Errorf("Since %v, want the time of the Stop (between %v and %v), in UTC", got.Since, before, after)
	}
	return got
}

// Stop records when the job stopped, so its busy time runs from its start to the Stop: a job started 2 hours ago and
// stopped now, beside one that merged 4 issues an hour ago, is 2 hours busy, 2 issues an hour.
func TestStopRecordsWhen(t *testing.T) {
	started := time.Now().UTC().Add(-2 * time.Hour)
	m := stopManager(t, "true", runningJob(started))
	before := time.Now().UTC()
	j, err := m.Stop(context.Background(), "j1")
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC()
	got := stoppedAt(t, m, before, after)
	if !j.Since.Equal(got.Since) {
		t.Errorf("Stop returned Since %v, stored %v", j.Since, got.Since)
	}

	merged := state.Job{ID: "j2", Repo: "acme/widgets", Kind: tracker.Issues, Status: state.Merged,
		Numbers: []int{1, 2, 3, 4}, Started: started, Since: started.Add(time.Hour)}
	auto := state.Auto{Repo: "acme/widgets", On: true, Since: started.Add(-time.Hour)}
	e, _ := estimate.ForRepo(auto, false, []state.Job{got, merged}, tracker.Queue{}, after)
	if !e.HasRate || e.Rate < 1.99 || e.Rate > 2.01 {
		t.Errorf("rate %v, want 2 issues an hour over 2 hours busy", e.Rate)
	}
}

// A job on a worker that can't be reached is stopped now, and records when, though its window goes later.
func TestStopUnreachableRecordsWhen(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-2 * time.Hour))
	j.Worker = "mini"
	m := stopManager(t, stuckTmux(t), j)
	m.Reach.Note("mini", workers.UnreachableError{Msg: "ssh mini: no answer in time"})
	before := time.Now().UTC()
	if _, err := m.Stop(context.Background(), "j1"); err != nil {
		t.Fatal(err)
	}
	if got := stoppedAt(t, m, before, time.Now().UTC()); got.KillOnReach != "@1" {
		t.Errorf("KillOnReach %q, want @1", got.KillOnReach)
	}
}

// A Stop that is refused, the job not running, or that can't kill a live window leaves Since alone.
func TestStopThatDoesNothingKeepsSince(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-2 * time.Hour))
	failed := j
	failed.Status, failed.Window, failed.Pane = state.Failed, "", ""
	for name, c := range map[string]struct {
		bin string
		j   state.Job
	}{
		"refused":         {"true", failed},
		"window not gone": {stuckTmux(t), j},
	} {
		m := stopManager(t, c.bin, c.j)
		if _, err := m.Stop(context.Background(), "j1"); err == nil {
			t.Errorf("%s: no error", name)
		}
		if got, _ := m.Store.Job("j1"); got.Status != c.j.Status || !got.Since.Equal(c.j.Since) {
			t.Errorf("%s: %s since %v, want %s since %v", name, got.Status, got.Since, c.j.Status, c.j.Since)
		}
	}
}

// A merged job whose window couldn't be killed keeps its worktree, and its note says so and why, rather than saying
// nothing.
func TestAMergedJobsWorktreeKeptForItsWindowSaysWhy(t *testing.T) {
	j := runningJob(time.Now().Add(-time.Hour))
	j.Worktree = t.TempDir()
	m := stopManager(t, stuckTmux(t), j)
	note, err := m.endJob(context.Background(), &j, machine.RemoveIfClean)
	if err == nil {
		t.Fatal("no error for a window that couldn't be killed")
	}
	if !strings.HasPrefix(note, "worktree kept: ") || !strings.Contains(note, "killing its window") {
		t.Errorf("note %q: want the worktree kept, and why", note)
	}
	if _, err := os.Stat(j.Worktree); err != nil {
		t.Errorf("the worktree is gone: %v", err)
	}
}
