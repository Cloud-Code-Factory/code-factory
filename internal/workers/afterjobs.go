package workers

import (
	"math"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// A worker's implementers at once after real jobs: the pass that reads each worker's memory pressure notes the most
// memory in use while jobs ran there (NoteMemory), and after some jobs at the same numbers one more or one fewer is
// suggested (AfterJobs). Nothing here changes a number: the operator does, by accepting.

// Starting points, not measurements.
const (
	jobsBefore = 3    // how many jobs have run at the current numbers before anything is suggested
	peakLow    = 0.60 // a peak under this fraction of its memory: one more implementer
	peakHigh   = 0.90 // over this: one fewer
)

// NoteMemory notes a reading of the worker w's memory, taken while the jobs of jobs that work on it ran: used is the
// fraction of its memory in use (0: not read), and critical says the reading memory-pauses it. While a job that started
// before a number last changed, or with other implementers at once, still works there, the reading says nothing of the numbers as they are now, so it isn't
// counted. A cloud worker's is never kept.
func NoteMemory(store *state.Store, w config.Worker, jobs []state.Job, used float64, critical bool) error {
	if w.Cloud != nil {
		return nil
	}
	return store.UpdateWorkerMemory(w.Alias, func(m *state.WorkerMemory) bool {
		changed := !memoryOf(*m, w)
		if changed {
			*m = newMemory(*m, w)
		}
		var running []string
		for _, j := range jobs {
			if j.Worker != w.Alias || !j.Status.HoldsSlot() {
				continue
			}
			// The second is one that started before a change by the CLI was taken in.
			if j.Started.Before(m.Since) || j.Implementers != 0 && j.Implementers != m.Implementers {
				return changed
			}
			running = append(running, j.ID)
		}
		if len(running) == 0 {
			return changed
		}
		if critical && !m.Paused {
			m.Paused, changed = true, true
		}
		if used > m.Peak {
			m.Peak, changed = used, true
		}
		if jobsRun(*m, jobs) >= jobsBefore {
			return changed // enough: no more need be kept
		}
		for _, id := range running {
			if !slices.Contains(m.Jobs, id) {
				m.Jobs, changed = append(m.Jobs, id), true
			}
		}
		return changed
	})
}

// newMemory is an empty one of w at its numbers, after was. They count from when they changed, or from now when that
// isn't known: they never changed since that is kept, or the config file was edited by hand.
func newMemory(was state.WorkerMemory, w config.Worker) state.WorkerMemory {
	m := state.WorkerMemory{Worker: w.Alias, Added: w.Added, Changed: w.NumbersChanged, Sessions: w.SessionsAtOnce,
		Implementers: w.Implementers(), Since: time.Now().UTC()}
	byHand := was.Sessions != 0 && was.Added == w.Added && was.Changed == w.NumbersChanged
	if t, err := time.Parse(time.RFC3339Nano, w.NumbersChanged); err == nil && !byHand {
		m.Since = t
	}
	return m
}

// memoryOf says whether m is of the worker w at the numbers it has now.
func memoryOf(m state.WorkerMemory, w config.Worker) bool {
	return m.Added == w.Added && m.Changed == w.NumbersChanged && m.Sessions == w.SessionsAtOnce && m.Implementers == w.Implementers()
}

// jobsRun counts m's jobs that have ended.
func jobsRun(m state.WorkerMemory, jobs []state.Job) int {
	n := len(m.Jobs)
	for _, j := range jobs {
		if slices.Contains(m.Jobs, j.ID) && !j.Status.Finished() {
			n--
		}
	}
	return n
}

// AfterJobs is what the jobs run on the worker w at its numbers suggest: one more implementer at once, or one fewer. nil
// when that is nothing, or the operator dismissed it, and for a cloud worker or one being set up.
func AfterJobs(store *state.Store, w config.Worker) *JobSuggestion {
	m, ok := store.WorkerMemory(w.Alias)
	if !ok || w.Cloud != nil || w.SettingUp || !memoryOf(m, w) || jobsRun(m, store.Jobs()) < jobsBefore {
		return nil
	}
	s := &JobSuggestion{MemoryPaused: m.Paused}
	switch {
	case m.Paused || m.Peak > peakHigh:
		s.Implementers, s.Peak = m.Implementers-1, int(math.Ceil(m.Peak*100))
	case m.Peak > 0 && m.Peak < peakLow:
		s.Implementers, s.Peak = m.Implementers+1, int(m.Peak*100)
	default:
		return nil
	}
	if s.Implementers < 1 || s.Implementers > config.MaxImplementersAtOnce || s.Implementers == m.Dismissed {
		return nil
	}
	return s
}

// DismissAfterJobs hides the suggestion of this many implementers at once for the worker w until either of its numbers
// changes. One that isn't suggested now is left alone: the numbers changed since the page showed it.
func DismissAfterJobs(store *state.Store, w config.Worker, implementers int) error {
	if s := AfterJobs(store, w); s == nil || s.Implementers != implementers {
		return nil
	}
	return store.UpdateWorkerMemory(w.Alias, func(m *state.WorkerMemory) bool {
		if !memoryOf(*m, w) {
			return false
		}
		m.Dismissed = implementers
		return true
	})
}
