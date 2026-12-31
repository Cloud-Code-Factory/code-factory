package server

import (
	"context"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// workerReadTimeout bounds one background sample of a worker's figures.
const workerReadTimeout = 5 * time.Second

// resourceUse fills in resource use on a state read, the only time it is sampled: the machine's figures, and each
// running job's and blank terminal's process tree, from each pane's root process as last read in the background
// (jobs.Manager.ReadMacTmux: a state read never waits on tmux) and one process listing. A job or terminal with no live process gets no figures.
func (s *Server) resourceUse(ctx context.Context, st *State, all []state.Job, terms []state.Terminal) {
	if s.Resources == nil {
		return
	}
	roots := map[string]int{}
	if s.Jobs != nil {
		pids := s.Jobs.MacPanePIDs()
		for _, j := range all {
			if jobs.Running(j) && j.Worker == "" && pids[j.Pane] > 0 { // a worker's panes aren't this machine's
				roots["job:"+j.ID] = pids[j.Pane]
			}
		}
		for _, t := range terms {
			if t.Worker == "" && pids[t.Pane] > 0 {
				roots["term:"+t.ID] = pids[t.Pane]
			}
		}
	}
	m, use := s.Resources.Sample(ctx, roots)
	st.Machine = m
	for k, u := range s.workerUse(st) {
		use[k] = u
	}
	for i := range st.Jobs {
		if u, ok := use["job:"+st.Jobs[i].ID]; ok {
			st.Jobs[i].Resources = &u
		}
	}
	for i := range st.Terminals {
		if u, ok := use["term:"+st.Terminals[i].ID]; ok {
			st.Terminals[i].Resources = &u
		}
	}
}

// machineUse is the machine's figures alone, for a state with no config loaded (no jobs or terminals): the header
// shows them on the setup screen too.
func (s *Server) machineUse(ctx context.Context) *resources.Machine {
	if s.Resources == nil {
		return nil
	}
	m, _ := s.Resources.Sample(ctx, nil)
	return m
}

// displayMachineUse is the machine's figures for a wall display, read now without a process listing, by a sampler of its
// own: a display's polls are none of the console's.
func (s *Server) displayMachineUse(ctx context.Context) *DisplayFigures {
	if s.Resources == nil {
		return nil
	}
	s.displaySamplerOnce.Do(func() { s.displaySampler = s.Resources.Apart() })
	m, _ := s.displaySampler.Sample(ctx, nil)
	return displayFigures(m)
}

// workerSample is a worker's last figures, sampled in the background (WatchWorkerUse): its machine's, its running
// jobs' process trees keyed as resourceUse keys them, and when they were read.
type workerSample struct {
	machine *resources.Machine
	use     map[string]resources.Use
	at      time.Time
}

// workerUse serves each ready worker's last sample into st.WorkerMachines, and returns its jobs' use. A state read
// never waits on a worker: the samples are read in the background (WatchWorkerUse). A worker not sampled yet, or no
// longer ready, has none.
func (s *Server) workerUse(st *State) map[string]resources.Use {
	use := map[string]resources.Use{}
	if s.Workers == nil {
		return use
	}
	s.samplesMu.Lock()
	defer s.samplesMu.Unlock()
	for _, w := range s.cfg.WorkerList() {
		sm, ok := s.samples[w.Alias]
		if r, ready := s.Workers.Last(w.Alias); !ok || !ready || r.Status != workers.Ready {
			continue
		}
		st.WorkerMachines = append(st.WorkerMachines, WorkerMachine{Worker: w.Alias, Machine: sm.machine,
			Sampled: sm.at.UTC().Format(time.RFC3339)})
		for k, v := range sm.use {
			use[k] = v
		}
	}
	return use
}

// WatchWorkerUse samples every ready worker's figures now and then every so often, until ctx ends, keeping the last
// sample of each for the state reads.
func (s *Server) WatchWorkerUse(ctx context.Context, every time.Duration) {
	for {
		s.SampleWorkers(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// SampleWorkers samples each ready worker at once, over its connection: one run of the figures' script,
// which gives its addresses too. Its running jobs' and blank terminals' panes are as last read there
// (jobs.Manager.WorkerPanePIDs), or read now when they weren't yet. Each worker's sample is kept as soon as it is read, so a slow
// one holds back only its own.
func (s *Server) SampleWorkers(ctx context.Context) {
	if s.WorkerResources == nil || s.Workers == nil {
		return
	}
	var all []state.Job
	var terms []state.Terminal
	if s.Jobs != nil {
		all, terms = s.Jobs.Store.Jobs(), s.Jobs.Store.Terminals()
	}
	var wg sync.WaitGroup
	for _, w := range s.cfg.WorkerList() {
		if r, ok := s.Workers.Last(w.Alias); !ok || r.Status != workers.Ready {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, workerReadTimeout)
			defer cancel()
			roots := map[string]int{}
			var on []state.Job
			for _, j := range all {
				if j.Worker == w.Alias && jobs.Running(j) {
					on = append(on, j)
				}
			}
			var onTerms []state.Terminal
			for _, t := range terms {
				if t.Worker == w.Alias && window.OfTerminal(t).Open() {
					onTerms = append(onTerms, t)
				}
			}
			if len(on) > 0 || len(onTerms) > 0 {
				pids, ok := s.Jobs.WorkerPanePIDs(w.Alias)
				if !ok {
					var err error
					pids, err = s.Jobs.TmuxOf(w.Alias).PanePIDs(ctx)
					ok = err == nil
				}
				if ok {
					for _, j := range on {
						if pids[j.Pane] > 0 {
							roots["job:"+j.ID] = pids[j.Pane]
						}
					}
					for _, t := range onTerms {
						if pids[t.Pane] > 0 {
							roots["term:"+t.ID] = pids[t.Pane]
						}
					}
				}
			}
			m, u := s.WorkerResources.Sample(ctx, w.Alias, roots)
			s.noteWorkerUse(w, workerSample{machine: m, use: u, at: time.Now()}, s.WorkerResources.Addresses(w.Alias))
		})
	}
	wg.Wait()
}
