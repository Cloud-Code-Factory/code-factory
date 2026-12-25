package state

import (
	"slices"
	"time"
)

// WorkerMemory is what is kept of a worker's memory while jobs ran there at its two numbers as they are now, which the
// suggestion after real jobs comes from (workers.AfterJobs). A change of either number starts another.
type WorkerMemory struct {
	Worker string `json:"worker"` // its alias
	// Added, Changed, Sessions and Implementers say which worker and numbers it is of: config.Worker's Added and
	// NumbersChanged, and its two numbers.
	Added        string `json:"added,omitempty"`
	Changed      string `json:"changed,omitempty"`
	Sessions     int    `json:"sessions"`
	Implementers int    `json:"implementers"`
	// Since is from when a job started there runs at these numbers.
	Since time.Time `json:"since"`
	// Jobs are the ids of the jobs, started since, that its memory was read during.
	Jobs []string `json:"jobs,omitempty"`
	// Peak is the most of its memory seen in use then, as a fraction of its total; 0 when none could be read.
	Peak float64 `json:"peak,omitempty"`
	// Paused: it was memory-paused then.
	Paused bool `json:"paused,omitempty"`
	// Dismissed is the implementers at once whose suggestion the operator dismissed; 0: none.
	Dismissed int `json:"dismissed,omitempty"`
}

// WorkerMemory is what is kept for the worker alias (a copy).
func (s *Store) WorkerMemory(alias string) (WorkerMemory, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.WorkerMemory, func(m WorkerMemory) bool { return m.Worker == alias })
	if i < 0 {
		return WorkerMemory{}, false
	}
	m := s.f.WorkerMemory[i]
	m.Jobs = slices.Clone(m.Jobs)
	return m, true
}

// UpdateWorkerMemory changes what is kept for the worker alias, an empty one when nothing is yet, and saves the file when
// change returns true.
func (s *Store) UpdateWorkerMemory(alias string, change func(*WorkerMemory) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.WorkerMemory, func(m WorkerMemory) bool { return m.Worker == alias })
	m := WorkerMemory{Worker: alias}
	if i >= 0 {
		m = s.f.WorkerMemory[i]
		m.Jobs = slices.Clone(m.Jobs)
	}
	if !change(&m) {
		return nil
	}
	if i >= 0 {
		s.f.WorkerMemory[i] = m
	} else {
		s.f.WorkerMemory = append(s.f.WorkerMemory, m)
	}
	return s.save()
}

// DropWorkerMemory forgets what is kept for each worker drop names, and saves the file when there was any.
func (s *Store) DropWorkerMemory(drop func(alias string) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.f.WorkerMemory, func(m WorkerMemory) bool { return drop(m.Worker) }) {
		return nil
	}
	s.f.WorkerMemory = slices.DeleteFunc(s.f.WorkerMemory, func(m WorkerMemory) bool { return drop(m.Worker) })
	return s.save()
}
