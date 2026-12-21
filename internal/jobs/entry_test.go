package jobs

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Every change to a job's status goes through one entry (move, and changeFrom for a status the caller expects; add
// for a new job's first): it records Since, notifies you when the job starts waiting on you or fails, and calls
// OnChange. These tests run each way a job ends or starts waiting through it.

// seen records what the entry did besides the write: the notifications and the OnChange calls.
type seen struct {
	mu      sync.Mutex
	titles  []string
	changes [][2]state.Job
}

func (s *seen) Notify(_ context.Context, title, _ string, _ notify.Target) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.titles = append(s.titles, title)
	return nil
}

func (s *seen) onChange(before, after state.Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changes = append(s.changes, [2]state.Job{before, after})
}

// watched hangs a recorder on m's notifications and OnChange.
func watched(m *Manager) *seen {
	s := &seen{}
	m.Notify, m.OnChange = s, s.onChange
	return s
}

// notified waits for the notification titled title (they are sent on their own); want false checks none came.
func (s *seen) notified(t *testing.T, title string, want bool) {
	t.Helper()
	wait := time.Second
	if !want {
		wait = 100 * time.Millisecond
	}
	for end := time.Now().Add(wait); ; time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		got := slices.Contains(s.titles, title)
		titles := slices.Clone(s.titles)
		s.mu.Unlock()
		if got && want {
			return
		}
		if got && !want {
			t.Fatalf("notified %q: want no notification", title)
		}
		if time.Now().After(end) {
			if want {
				t.Fatalf("notifications %q, want %q", titles, title)
			}
			if len(titles) > 0 {
				t.Fatalf("notifications %q, want none", titles)
			}
			return
		}
	}
}

// changed checks OnChange was called once, from status from to status to, and returns that call.
func (s *seen) changed(t *testing.T, from, to state.Status) [2]state.Job {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.changes) != 1 {
		t.Fatalf("%d OnChange calls, want 1", len(s.changes))
	}
	c := s.changes[0]
	if c[0].Status != from || c[1].Status != to {
		t.Fatalf("OnChange from %q to %q, want from %q to %q", c[0].Status, c[1].Status, from, to)
	}
	return c
}

// stamped checks the stored job is in status want with Since stamped between before and now, in UTC.
func stamped(t *testing.T, m *Manager, id string, want state.Status, before time.Time) state.Job {
	t.Helper()
	got, _ := m.Store.Job(id)
	if got.Status != want {
		t.Fatalf("status %q (%q), want %q", got.Status, got.Error, want)
	}
	if got.Since.Before(before) || got.Since.After(time.Now().UTC()) || got.Since.Location() != time.UTC {
		t.Errorf("Since %v, want the time of the change (after %v), in UTC", got.Since, before)
	}
	return got
}

func TestStoppedOnAReachableWorkerGoesThroughTheEntry(t *testing.T) {
	m := stopManager(t, "true", runningJob(time.Now().UTC().Add(-time.Hour)))
	s := watched(m)
	before := time.Now().UTC()
	if _, err := m.Stop(context.Background(), "j1"); err != nil {
		t.Fatal(err)
	}
	got := stamped(t, m, "j1", state.Stopped, before)
	if c := s.changed(t, state.Working, state.Stopped); !c[1].Since.Equal(got.Since) {
		t.Errorf("OnChange's after has Since %v, stored %v", c[1].Since, got.Since)
	}
	s.notified(t, "", false)
}

func TestStoppedOnAnUnreachableWorkerGoesThroughTheEntry(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	j.Worker = "mini"
	m := stopManager(t, stuckTmux(t), j)
	m.Reach.Note("mini", workers.UnreachableError{Msg: "ssh mini: no answer in time"})
	s := watched(m)
	before := time.Now().UTC()
	if _, err := m.Stop(context.Background(), "j1"); err != nil {
		t.Fatal(err)
	}
	if got := stamped(t, m, "j1", state.Stopped, before); got.KillOnReach != "@1" {
		t.Errorf("KillOnReach %q, want @1", got.KillOnReach)
	}
	s.changed(t, state.Working, state.Stopped)
	s.notified(t, "", false)
}

// A stop doesn't overwrite what changed on the job between its read and its write: here, the last line a hook saved.
func TestStopKeepsWhatChangedMeanwhile(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	m := stopManager(t, "true", j)
	if _, _, err := m.Store.Update("j1", func(x *state.Job) bool { x.LastLine = "done"; return true }); err != nil {
		t.Fatal(err)
	}
	stale, err := m.markStopped(context.Background(), j, "")
	if err != nil {
		t.Fatal(err)
	}
	if stale.LastLine != "done" {
		t.Errorf("LastLine %q, want the one saved meanwhile", stale.LastLine)
	}
}

// A job that fails to start notifies you and asks Auto for a pass (OnChange, from no status), as a later failure does.
func TestFailedAtStartGoesThroughTheEntry(t *testing.T) {
	m := stopManager(t, "true", state.Job{ID: "other", Status: state.Merged})
	s := watched(m)
	before := time.Now().UTC()
	j := state.Job{ID: "j1", Name: "acme-1", Status: state.Failed, Error: "claiming: no"}
	if _, err := m.add(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	stamped(t, m, "j1", state.Failed, before)
	s.changed(t, "", state.Failed)
	s.notified(t, "Code Factory: acme-1 failed", true)
}

// A job whose window opened is recorded working through the entry too.
func TestStartedGoesThroughTheEntry(t *testing.T) {
	m := stopManager(t, "true", state.Job{ID: "other", Status: state.Merged})
	s := watched(m)
	before := time.Now().UTC()
	if _, err := m.add(context.Background(), state.Job{ID: "j1", Name: "acme-1", Status: state.Working, Window: "@1"}); err != nil {
		t.Fatal(err)
	}
	stamped(t, m, "j1", state.Working, before)
	s.changed(t, "", state.Working)
	s.notified(t, "", false)
}

func TestFailedLaterGoesThroughTheEntry(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	j.Status = state.TurnEnded
	m := stopManager(t, "true", j)
	s := watched(m)
	before := time.Now().UTC()
	m.failTurn(context.Background(), j, NoPullRequest)
	stamped(t, m, "j1", state.Failed, before)
	s.changed(t, state.TurnEnded, state.Failed)
	s.notified(t, "Code Factory: acme-1 failed", true)
}

// The restart check's failures notify you, one per job, like any other failure.
func TestFailedAtRestartGoesThroughTheEntry(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \"$*\" in *list-windows*) echo '@9 %9 0  other';; esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := stopManager(t, bin, runningJob(time.Now().UTC().Add(-time.Hour)))
	s := watched(m)
	before := time.Now().UTC()
	if err := m.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	stamped(t, m, "j1", state.Failed, before)
	s.changed(t, state.Working, state.Failed)
	s.notified(t, "Code Factory: acme-1 failed", true)
}

func TestMergedGoesThroughTheEntry(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	j.Status = state.AwaitingMerge
	m := stopManager(t, "true", j)
	s := watched(m)
	before := time.Now().UTC()
	m.merged(context.Background(), j, config.Repo{Name: j.Repo}, &prInfo{Number: 7, URL: "https://x/7", State: "MERGED"})
	stamped(t, m, "j1", state.Merged, before)
	s.changed(t, state.AwaitingMerge, state.Merged)
	s.notified(t, "", false)
}

func TestNeedsYouGoesThroughTheEntry(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	j.Pane, j.HookToken = "", "tok"
	m := stopManager(t, "true", j)
	s := watched(m)
	before := time.Now().UTC()
	if err := m.Hook(context.Background(), "j1", "tok", HookEvent{Event: "Notification", NotificationType: "permission_prompt"}); err != nil {
		t.Fatal(err)
	}
	stamped(t, m, "j1", state.NeedsYou, before)
	s.changed(t, state.Working, state.NeedsYou)
	s.notified(t, "Code Factory: acme-1 needs you", true)
}

// A change to a job not in the status its caller expects writes nothing and fires nothing, and the caller can tell.
func TestAChangeFromAnotherStatusDoesNothing(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	m := stopManager(t, "true", j)
	s := watched(m)
	got, ok, err := m.changeFrom(context.Background(), "j1", state.TurnEnded, func(x *state.Job) { x.Status = state.Failed })
	if err != nil || ok {
		t.Fatalf("changed %v, error %v; want unchanged, no error", ok, err)
	}
	if got.Status != state.Working || !got.Since.Equal(j.Since) {
		t.Errorf("returned %s since %v, want the job as it is", got.Status, got.Since)
	}
	if stored, _ := m.Store.Job("j1"); stored.Status != state.Working || !stored.Since.Equal(j.Since) {
		t.Errorf("stored %s since %v, want working since %v", stored.Status, stored.Since, j.Since)
	}
	s.mu.Lock()
	calls := len(s.changes)
	s.mu.Unlock()
	if calls != 0 {
		t.Errorf("%d OnChange calls, want none", calls)
	}
	s.notified(t, "", false)
}

// A failure made on a copy of the job read earlier (the flow's, the restart check's, the screen check's) applies only
// what the failure changes to the record as it is now: what was saved on the job meanwhile stays.
func TestAFailureKeepsWhatChangedMeanwhile(t *testing.T) {
	j := runningJob(time.Now().UTC().Add(-time.Hour))
	j.Status = state.TurnEnded
	m := stopManager(t, "true", j)
	if _, _, err := m.Store.Update("j1", func(x *state.Job) bool { x.LastLine, x.PR = "done", 7; return true }); err != nil {
		t.Fatal(err)
	}
	m.failTurn(context.Background(), j, NoPullRequest)
	got, _ := m.Store.Job("j1")
	if got.Status != state.Failed || got.Error != NoPullRequest || got.Window != "" || got.Pane != "" {
		t.Errorf("stored %s (%q) in %q %q, want failed for %q with no window", got.Status, got.Error, got.Window, got.Pane, NoPullRequest)
	}
	if got.LastLine != "done" || got.PR != 7 {
		t.Errorf("LastLine %q, PR %d: want those saved meanwhile", got.LastLine, got.PR)
	}
}

// failedAs takes from the failure only what fail sets, onto the record as it is now.
func TestFailedAsTakesOnlyTheFailure(t *testing.T) {
	now := state.Job{ID: "j1", Status: state.Working, Window: "@1", Pane: "%1", Claimed: true, LastLine: "done", PR: 7, Hooked: true}
	f := state.Job{ID: "j1", Status: state.Failed, Error: "its tmux window was gone", ServerLost: true, KillOnReach: "@1"}
	failedAs(&now, f)
	want := state.Job{ID: "j1", Status: state.Failed, Error: "its tmux window was gone", ServerLost: true, KillOnReach: "@1",
		LastLine: "done", PR: 7, Hooked: true}
	if !reflect.DeepEqual(now, want) {
		t.Errorf("got %+v, want %+v", now, want)
	}
}

// A state file that can't be saved still leaves the change in the store, which the server goes by: a failed start
// notifies you and asks Auto for a pass all the same, and the caller gets the error.
func TestAFailedStartTheStateFileCantSaveStillGoesOn(t *testing.T) {
	m := stopManager(t, "true", state.Job{ID: "other", Status: state.Merged})
	s := watched(m)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	store, err := state.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	m.Store = store
	if _, err := m.add(context.Background(), state.Job{ID: "j1", Name: "acme-1", Status: state.Failed, Error: "claiming: no"}); err == nil {
		t.Fatal("no error from a state file that can't be saved")
	}
	s.changed(t, "", state.Failed)
	s.notified(t, "Code Factory: acme-1 failed", true)
}
