package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The memory pause, per machine. A machine whose memory pressure is critical, this one or a worker, is
// memory-paused: placement passes it over (Machines), so Auto places nothing new on it, and its running jobs carry
// on. The other machines are unaffected. Placement passes over a slow Mac (package slowness) in the same way. Only when
// every machine is held back, by a memory pause or by being slow, is Auto held back as a whole (settleHold,
// state.Store.MachinesHeld), which its paused time counts.

// workerPressureTimeout bounds one worker's pressure read, so a slow worker doesn't hold up the pass.
const workerPressureTimeout = 15 * time.Second

// checkAllMemory reads every machine's memory pressure: this machine's, and each ready worker's over its connection
// (at once). A worker being set up, or whose machine isn't ready, takes no job anyway, so it isn't read, and isn't paused; nor is an asleep Fly
// Sprite: reading it would keep it awake. The same reading is noted for the suggestion after real jobs (noteJobsMemory).
func (s *Scheduler) checkAllMemory(ctx context.Context) {
	if s.WorkerPressure != nil && s.Cfg != nil {
		ws := s.Cfg.WorkerList()
		s.forgetRemoved()
		p := s.placement()
		got := make([]bool, len(ws))
		var wg sync.WaitGroup
		for i, w := range ws {
			if w.SettingUp || !p.Ready(w.Alias) || s.asleep(w.Alias) {
				continue
			}
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(ctx, workerPressureTimeout)
				defer cancel()
				jobs := s.Store.Jobs() // before the reading: those that ran while it was taken
				r, err := s.WorkerPressure(ctx, w.Alias)
				got[i] = s.noteWorkerPressure(w.Alias, r.Pressure, err)
				if err == nil {
					s.noteJobsMemory(w, jobs, r)
				}
			})
		}
		wg.Wait()
		s.memMu.Lock()
		was := s.mem
		s.mem = map[string]bool{"": was[""]}
		for i, w := range ws {
			if got[i] {
				s.mem[w.Alias] = true
				if !was[w.Alias] {
					slog.Info("Auto: a worker's memory pressure is critical: it takes no new jobs", "worker", w.Alias)
				}
			}
		}
		s.memMu.Unlock()
	}
	s.checkMemory()
}

// noteJobsMemory notes r, a reading of the worker w's memory while jobs ran, at the numbers w has by now
// (workers.NoteMemory): nothing for one removed meanwhile, even when another was added under its alias.
func (s *Scheduler) noteJobsMemory(w config.Worker, jobs []state.Job, r resources.Reading) {
	now, ok := s.Cfg.Worker(w.Alias)
	if !ok || now.Added != w.Added {
		return
	}
	used := 0.0
	if r.MemoryTotal > 0 {
		used = float64(r.MemoryUsed) / float64(r.MemoryTotal)
	}
	if err := workers.NoteMemory(s.Store, now, jobs, used, r.Pressure == resources.PressureCritical); err != nil {
		slog.Warn("Auto: saving a worker's memory use", "worker", w.Alias, "error", err)
	}
}

// forgetRemoved drops what is kept of the memory of workers the config no longer has, as one the CLI removed while
// code-factory wasn't running.
func (s *Scheduler) forgetRemoved() {
	if err := s.Store.DropWorkerMemory(func(alias string) bool { _, ok := s.Cfg.Worker(alias); return !ok }); err != nil {
		slog.Warn("Auto: forgetting a removed worker's memory use", "error", err)
	}
}

// asleep says whether the worker is an asleep Fly Sprite, as its last readiness says.
func (s *Scheduler) asleep(alias string) bool {
	r, ok := s.readiness(alias)
	return ok && r.Status == workers.Asleep
}

// noteWorkerPressure says whether the worker's reading is critical; a failed read is no pause, logged once until a
// read works again.
func (s *Scheduler) noteWorkerPressure(alias, p string, err error) bool {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	if err != nil || p == "" {
		if !s.memUnreadable[alias] {
			slog.Warn("Auto: a worker's memory pressure can't be read", "worker", alias, "error", err, "memoryPause", "none")
		}
		if s.memUnreadable == nil {
			s.memUnreadable = map[string]bool{}
		}
		s.memUnreadable[alias] = true
		return false
	}
	delete(s.memUnreadable, alias)
	return p == resources.PressureCritical
}

// checkMemory reads this machine's memory pressure, turns its memory pause on (critical) or off (anything else), and
// brings the hold on Auto as a whole up to date (settleHold). A failed read (unknown) is no pause, and is logged once
// until a read works again. A build with no pressure source at all (resources.ErrNoPressure) is expected, so it is logged
// once at Info.
func (s *Scheduler) checkMemory() {
	on := false
	if s.Pressure != nil {
		p, err := s.Pressure()
		switch {
		case errors.Is(err, resources.ErrNoPressure):
			if !s.unreadable {
				slog.Info("Auto: no memory pressure on this platform, so no memory pause")
			}
			s.unreadable = true
		case err != nil || p == "":
			if !s.unreadable {
				slog.Warn("Auto: memory pressure can't be read", "error", err, "memoryPause", "none")
			}
			s.unreadable = true
		default:
			s.unreadable = false
		}
		on = p == resources.PressureCritical
	}
	s.memMu.Lock()
	if s.mem == nil {
		s.mem = map[string]bool{}
	}
	s.mem[""] = on
	s.memMu.Unlock()
	s.settleHold()
}

// settleHold brings the hold on Auto as a whole up to date, from the memory pauses as last read and whether the Mac is
// slow now: on while every machine is held back.
func (s *Scheduler) settleHold() {
	s.memMu.Lock() // to the end: of two at once, the later one's answer stays
	defer s.memMu.Unlock()
	s.heldWhy = s.allHeldWhy()
	if err := s.Store.SetMachinesHeld(s.heldWhy != ""); err != nil {
		slog.Warn("Auto: saving that every machine is held back", "error", err)
	}
}

// allHeldWhy is why every machine is held back from Auto, as the log says it, or "" when one isn't. The caller holds memMu.
func (s *Scheduler) allHeldWhy() string {
	slow := s.macSlow()
	if !s.mem[""] && !slow {
		return ""
	}
	workers := false
	if s.Cfg != nil {
		for _, w := range s.Cfg.WorkerList() {
			if w.SettingUp {
				continue // it takes no jobs anyway
			}
			if !s.mem[w.Alias] {
				return ""
			}
			workers = true
		}
	}
	switch {
	case s.mem[""] && workers:
		return "every machine's memory pressure is critical"
	case s.mem[""]:
		return "the Mac's memory pressure is critical"
	case workers:
		return "the Mac is slow, and every worker's memory pressure is critical"
	}
	return "the Mac is slow"
}

// machinesHeldWhy is why every machine was held back when that was last settled, or "".
func (s *Scheduler) machinesHeldWhy() string {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	return s.heldWhy
}

// macSlow is whether the Mac is slow now.
func (s *Scheduler) macSlow() bool {
	return s.Placement != nil && s.Placement.MacSlow != nil && s.Placement.MacSlow()
}

// MacSlowChanged is told as the Mac becomes slow or recovers (slowness.Mac.OnChange): Auto's hold follows at once. A pass,
// which would only add to the load of a slow Mac, is asked for once it keeps up.
func (s *Scheduler) MacSlowChanged() {
	s.settleHold()
	if !s.macSlow() {
		s.Kick()
	}
}

// memoryPaused says whether the machine (worker alias, "" this machine) is memory-paused, as last read.
func (s *Scheduler) memoryPaused(alias string) bool {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	return s.mem[alias]
}

// MemoryPausedOn are the machines memory-paused now, as last read: "" for this machine first, then the workers in the
// config's order.
func (s *Scheduler) MemoryPausedOn() []string {
	var ws []config.Worker
	if s.Cfg != nil {
		ws = s.Cfg.WorkerList()
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	var out []string
	if s.mem[""] {
		out = append(out, "")
	}
	for _, w := range ws {
		if s.mem[w.Alias] {
			out = append(out, w.Alias)
		}
	}
	return out
}
