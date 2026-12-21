package state

import (
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

// clockAt opens the state file at path with its clock set to *now.
func clockAt(t *testing.T, path string, now *time.Time) *Store {
	t.Helper()
	s, err := openAt(path, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func turnOn(t *testing.T, s *Store, at time.Time) {
	t.Helper()
	if _, err := s.UpdateAuto("acme/widgets", func(a *Auto) bool { a.On, a.Since = true, at; return true }); err != nil {
		t.Fatal(err)
	}
}

func setPause(t *testing.T, s *Store, on bool) {
	t.Helper()
	if _, err := s.UpdateAuto("acme/widgets", func(a *Auto) bool {
		a.Pauses = nil
		if on {
			a.Pauses = []Pause{{Kind: "usage-cap", Reason: "at the cap"}}
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
}

func autoTime(s *Store, now time.Time) time.Duration { return s.AutoOf("acme/widgets").AutoTime(now) }

// Auto time leaves out the time the repo's own pauses held Auto back, and that survives a restart.
func TestAutoTimeLeavesOutTheRepoPausesAcrossARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := t0
	s := clockAt(t, path, &now)
	turnOn(t, s, now)
	now = t0.Add(30 * time.Minute)
	setPause(t, s, true)

	now = t0.Add(90 * time.Minute)
	s = clockAt(t, path, &now) // a restart while paused
	if got := autoTime(s, now); got != 30*time.Minute {
		t.Errorf("while paused: %v, want 30m", got)
	}
	setPause(t, s, false)
	now = t0.Add(2*time.Hour + 30*time.Minute)
	if got := autoTime(clockAt(t, path, &now), now); got != 90*time.Minute {
		t.Errorf("after the pause: %v, want 1h30m", got)
	}
}

// The global Pause counts as paused time too, also for a repo turned on while it is on.
func TestAutoTimeLeavesOutTheGlobalPause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := t0
	s := clockAt(t, path, &now)
	turnOn(t, s, now)
	now = t0.Add(time.Hour)
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(3 * time.Hour)
	if got := autoTime(s, now); got != time.Hour {
		t.Errorf("while paused: %v, want 1h", got)
	}
	if err := s.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(4 * time.Hour)
	if got := autoTime(s, now); got != 2*time.Hour {
		t.Errorf("after the Pause: %v, want 2h", got)
	}

	// Off, then on again while the global Pause is on: measured afresh, from the moment the Pause lifts.
	if _, err := s.UpdateAuto("acme/widgets", func(a *Auto) bool { a.On = false; return true }); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(5 * time.Hour)
	turnOn(t, s, now)
	now = t0.Add(6 * time.Hour)
	if err := s.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(6*time.Hour + 15*time.Minute)
	if got := autoTime(s, now); got != 15*time.Minute {
		t.Errorf("turned on again: %v, want 15m", got)
	}
}

// A memory pause counts as paused time, like the global Pause. It isn't kept in the state file: a restart starts
// with none, and the paused time it had ended at the restart.
func TestAutoTimeLeavesOutAMemoryPause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := t0
	s := clockAt(t, path, &now)
	turnOn(t, s, now)
	now = t0.Add(time.Hour)
	if err := s.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	if !s.MemoryPaused() {
		t.Fatal("no memory pause after setting it")
	}
	if !s.AutoOf("acme/widgets").PausedNow(s.Paused() || s.MemoryPaused()) {
		t.Error("Auto isn't paused now under a memory pause")
	}
	now = t0.Add(3 * time.Hour)
	if got := autoTime(s, now); got != time.Hour {
		t.Errorf("under a memory pause: %v, want 1h", got)
	}
	if err := s.SetMemoryPaused(false); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(4 * time.Hour)
	if got := autoTime(s, now); got != 2*time.Hour {
		t.Errorf("after the memory pause: %v, want 2h", got)
	}

	// The global Pause on through a memory pause: lifting one leaves Auto paused by the other.
	if err := s.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(5 * time.Hour)
	if err := s.SetMemoryPaused(false); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(6 * time.Hour)
	if err := s.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(7 * time.Hour)
	if got := autoTime(s, now); got != 3*time.Hour {
		t.Errorf("after both pauses: %v, want 3h", got)
	}

	// A restart while a memory pause is on: no memory pause after it. The pause ends at the last save before the
	// restart (7h), not at the restart, so the downtime isn't paused time.
	if err := s.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(8 * time.Hour)
	s = clockAt(t, path, &now)
	if s.MemoryPaused() {
		t.Error("a memory pause after a restart")
	}
	if a := s.AutoOf("acme/widgets"); a.PausedNow(s.Paused() || s.MemoryPaused()) || len(a.Pauses) != 0 {
		t.Errorf("after the restart: %+v", a)
	}
	now = t0.Add(9 * time.Hour)
	if got := autoTime(s, now); got != 5*time.Hour {
		t.Errorf("after the restart: %v, want 5h", got)
	}
}

// A memory pause that lasts is saved again now and then (at most once a minute) while it is read as on, so a restart
// ends it at the last time it was known to be on, not at the restart.
func TestAMemoryPauseEndsAtTheLastKnownTimeAcrossARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := t0
	s := clockAt(t, path, &now)
	turnOn(t, s, now)
	now = t0.Add(time.Hour)
	if err := s.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(time.Hour + 30*time.Second) // read again within the minute: not saved again
	if err := s.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	now = t0.Add(2 * time.Hour) // still critical an hour on: saved again
	if err := s.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	// code-factory stops here, and starts again three hours later.
	now = t0.Add(5 * time.Hour)
	s = clockAt(t, path, &now)
	now = t0.Add(6 * time.Hour)
	// On 1h, paused 1h to 2h, then Auto time again from 2h: the downtime isn't paused time.
	if got := autoTime(s, now); got != 5*time.Hour {
		t.Errorf("after the restart: %v, want 5h", got)
	}
}
