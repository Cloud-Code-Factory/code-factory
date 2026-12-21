package state

import (
	"slices"
	"time"
)

// Auto is a repo's Auto switch (off until you turn it on) and the pauses holding it back.
type Auto struct {
	Repo string `json:"repo"`
	On   bool   `json:"on"`
	// Since is when Auto was last turned on: the failed-jobs rule counts only jobs that ended after it.
	Since  time.Time `json:"since,omitzero"`
	Pauses []Pause   `json:"pauses,omitempty"`
	// PausedFor is how long Auto has been paused since Since (by its own pauses, a memory pause or the global
	// Pause), not counting
	// the pause going on now, which started at PausedSince. Both reset when Auto is turned on.
	PausedFor   time.Duration `json:"pausedFor,omitempty"`
	PausedSince time.Time     `json:"pausedSince,omitzero"`
}

// AutoTime is how long Auto has been on and not paused since it was last turned on, as of now.
func (a Auto) AutoTime(now time.Time) time.Duration {
	if !a.On || a.Since.IsZero() {
		return 0
	}
	d := now.Sub(a.Since) - a.PausedFor
	if !a.PausedSince.IsZero() {
		d -= now.Sub(a.PausedSince)
	}
	return max(d, 0)
}

// PausedNow says whether Auto is on but held back: by its own pauses, or by a machine-wide one (global: the global
// Pause or a memory pause).
func (a Auto) PausedNow(global bool) bool {
	return a.On && (len(a.Pauses) > 0 || global)
}

// settle keeps a's paused time up to date with whether it is paused now, and says whether it changed.
func (a *Auto) settle(global bool, now time.Time) bool {
	switch paused := a.PausedNow(global); {
	case paused && a.PausedSince.IsZero():
		a.PausedSince = now
	case !paused && !a.PausedSince.IsZero():
		a.PausedFor += now.Sub(a.PausedSince)
		a.PausedSince = time.Time{}
	default:
		return false
	}
	return true
}

// Pause is one reason Auto starts nothing in a repo for now. Kind names the rule that paused it (the scheduler's
// Pause* constants); each kind is on at most once.
type Pause struct {
	Kind   string    `json:"kind"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// AutoOf is repo's Auto switch and pauses (a copy); a repo never switched is off.
func (s *Store) AutoOf(repo string) Auto {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.autoIndex(repo); i >= 0 {
		a := s.f.Auto[i]
		a.Pauses = slices.Clone(a.Pauses)
		return a
	}
	return Auto{Repo: repo}
}

// UpdateAuto changes repo's Auto in place, under the store's lock, and saves the file when change returns true.
func (s *Store) UpdateAuto(repo string, change func(*Auto) bool) (Auto, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.autoIndex(repo)
	a := Auto{Repo: repo}
	if i >= 0 {
		a = s.f.Auto[i]
		a.Pauses = slices.Clone(a.Pauses)
	}
	since := a.Since
	if !change(&a) {
		return a, nil
	}
	if !a.Since.Equal(since) { // turned on afresh: the paused time counts from now
		a.PausedFor, a.PausedSince = 0, time.Time{}
	}
	a.settle(s.held(), s.clock())
	if i >= 0 {
		s.f.Auto[i] = a
	} else {
		s.f.Auto = append(s.f.Auto, a)
	}
	return a, s.save()
}

func (s *Store) autoIndex(repo string) int {
	return slices.IndexFunc(s.f.Auto, func(a Auto) bool { return a.Repo == repo })
}

// Paused says whether the global Pause is on.
func (s *Store) Paused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.Paused
}

// SetPaused turns the global Pause on or off and saves the file.
func (s *Store) SetPaused(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.Paused == on {
		return nil
	}
	s.f.Paused = on
	return s.settleAll()
}

// MemoryPaused says whether a memory pause is on: this machine's memory pressure was critical when last read.
func (s *Store) MemoryPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memoryPaused
}

// memoryMark is how often a memory pause read as on again saves the file, so the file's Saved time, at which a
// restart ends the pause, is never much before the pause last was on.
const memoryMark = time.Minute

// SetMemoryPaused turns the memory pause on or off. It is kept in memory only, never in the file (a restart starts
// with none), but the paused time it changes is saved: when it starts or lifts, and while it stays on, at most every
// memoryMark, so a restart ends it close to when it last was on.
func (s *Store) SetMemoryPaused(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.memoryPaused == on {
		if on && s.clock().Sub(s.f.Saved) >= memoryMark {
			return s.save()
		}
		return nil
	}
	s.memoryPaused = on
	return s.settleAll()
}

// held says whether something machine-wide holds every repo's Auto back: the global Pause or a memory pause.
func (s *Store) held() bool { return s.f.Paused || s.memoryPaused }

// settleAll brings every repo's paused time up to date with held, and saves the file.
func (s *Store) settleAll() error {
	now, held := s.clock(), s.held()
	for i := range s.f.Auto {
		s.f.Auto[i].settle(held, now)
	}
	return s.save()
}
