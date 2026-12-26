package server

import (
	"math"
	"net/netip"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Resource use on the wall display: every machine's current figures, and the last half hour's of the worker the display
// is on. All of it comes from the background samples (SampleWorkers); only the Mac's own figures are read for an answer.

const (
	usePoint  = 30 * time.Second // what one point of a worker's history averages
	usePoints = 60               // the most points it holds: 30 minutes
	// sampleCurrent is how old a worker's sample may be and still show as current: a few rounds of WatchWorkerUse, a slow
	// one included.
	sampleCurrent = 20 * time.Second
	// addressFresh is how long an unreachable worker's addresses hold against another worker that has them since.
	addressFresh = usePoint * usePoints
)

// workerHistory is what the wall display knows of a worker beyond its last sample (Server.histories): in memory only.
type workerHistory struct {
	points    []useAverage // the oldest first, only those with a figure, usePoints at most
	addresses []netip.Addr // as its last answered sample had them
	learned   time.Time    // when that was
}

// useAverage is one point of a history: the samples of the usePoint that starts at the at-th since the epoch.
type useAverage struct {
	at          int64
	cpu, memory average
}

type average struct {
	sum float64
	n   int
}

func (a *average) add(v float64) { a.sum, a.n = a.sum+v, a.n+1 }

// percent is the average as a whole percentage; nil without a figure.
func (a average) percent() *int {
	if a.n == 0 {
		return nil
	}
	return percent(a.sum / float64(a.n))
}

func percent(v float64) *int {
	p := int(math.Round(min(max(v, 0), 100)))
	return &p
}

func pointAt(t time.Time) int64 { return t.Unix() / int64(usePoint/time.Second) }

// add takes a sample's figures in; none when the read failed, which leaves a gap.
func (h *workerHistory) add(m *resources.Machine, now time.Time) {
	at := pointAt(now)
	// Points from after now, when the clock was set back, would be out of order.
	h.points = slices.DeleteFunc(h.points, func(p useAverage) bool { return p.at <= at-usePoints || p.at > at })
	if m == nil || m.MemoryTotal <= 0 {
		return
	}
	if len(h.points) == 0 || h.points[len(h.points)-1].at != at {
		h.points = append(h.points, useAverage{at: at})
	}
	p := &h.points[len(h.points)-1]
	p.memory.add(memoryPercent(m))
	if m.CPUPercent != nil {
		p.cpu.add(*m.CPUPercent)
	}
}

func memoryPercent(m *resources.Machine) float64 {
	return float64(m.MemoryUsed) / float64(m.MemoryTotal) * 100
}

// graph is the history of the worker alias as the display draws it, nil when there is none. It ends at the point under
// way, or at the one before while that has no sample yet, so its end isn't a gap for the first seconds of each point.
func (h *workerHistory) graph(alias string, now time.Time) *DisplayGraph {
	end := pointAt(now)
	if !slices.ContainsFunc(h.points, func(p useAverage) bool { return p.at == end }) {
		end--
	}
	g := &DisplayGraph{Worker: alias, CPU: make([]*int, usePoints), Memory: make([]*int, usePoints)}
	found := false
	for _, p := range h.points {
		if i := usePoints - 1 - (end - p.at); i >= 0 && i < usePoints {
			g.CPU[i], g.Memory[i], found = p.cpu.percent(), p.memory.percent(), true
		}
	}
	if !found {
		return nil
	}
	return g
}

// noteWorkerUse keeps a worker's sample for the state reads and its history and addresses for the wall display, unless the
// worker was removed, or removed and added again, while it was read.
func (s *Server) noteWorkerUse(w config.Worker, sm workerSample, addresses []netip.Addr) {
	s.samplesMu.Lock()
	defer s.samplesMu.Unlock()
	if now, ok := s.cfg.Worker(w.Alias); !ok || now.Added != w.Added {
		return
	}
	if s.samples == nil {
		s.samples = map[string]workerSample{}
	}
	if s.histories == nil {
		s.histories = map[string]*workerHistory{}
	}
	s.samples[w.Alias] = sm
	h := s.histories[w.Alias]
	if h == nil {
		h = &workerHistory{}
		s.histories[w.Alias] = h
	}
	h.add(sm.machine, sm.at)
	if len(addresses) > 0 {
		h.addresses, h.learned = addresses, sm.at
	}
}

// forgetWorkerUse drops a removed worker's figures, history and addresses.
func (s *Server) forgetWorkerUse(alias string) {
	if s.WorkerResources != nil {
		s.WorkerResources.Forget(alias)
	}
	s.samplesMu.Lock()
	defer s.samplesMu.Unlock()
	delete(s.samples, alias)
	delete(s.histories, alias)
}

// workerAt is the worker with the address from, "" when none has it or more than one does. A worker that hasn't answered
// for addressFresh gives way to another that has the address since: its lease has passed on.
func (s *Server) workerAt(from netip.Addr, now time.Time) string {
	if !from.IsValid() {
		return ""
	}
	s.samplesMu.Lock()
	defer s.samplesMu.Unlock()
	var fresh, stale []string
	for _, w := range s.cfg.WorkerList() {
		h := s.histories[w.Alias]
		switch {
		case h == nil || !slices.Contains(h.addresses, from):
		case now.Sub(h.learned) <= addressFresh:
			fresh = append(fresh, w.Alias)
		default:
			stale = append(stale, w.Alias)
		}
	}
	if len(fresh) == 0 {
		fresh = stale
	}
	if len(fresh) != 1 {
		return ""
	}
	return fresh[0]
}

// workerGraph is the worker alias's history for the display on it.
func (s *Server) workerGraph(alias string, now time.Time) *DisplayGraph {
	s.samplesMu.Lock()
	defer s.samplesMu.Unlock()
	if h := s.histories[alias]; h != nil {
		return h.graph(alias, now)
	}
	return nil
}

// displayWorkerFigures are a ready worker's current figures, nil when it has none: an old sample isn't current.
func (s *Server) displayWorkerFigures(alias string, now time.Time) *DisplayFigures {
	if s.Workers == nil {
		return nil
	}
	if r, ok := s.Workers.Last(alias); !ok || r.Status != workers.Ready {
		return nil
	}
	s.samplesMu.Lock()
	defer s.samplesMu.Unlock()
	sm, ok := s.samples[alias]
	if !ok || now.Sub(sm.at) > sampleCurrent {
		return nil
	}
	return displayFigures(sm.machine)
}

func displayFigures(m *resources.Machine) *DisplayFigures {
	if m == nil || m.MemoryTotal <= 0 {
		return nil
	}
	f := &DisplayFigures{Memory: *percent(memoryPercent(m)), Level: m.Level}
	if m.CPUPercent != nil {
		f.CPU = percent(*m.CPUPercent)
	}
	return f
}
