package scheduler

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Placing Auto's jobs (ADR 0007): which machine a job starts on. Whether a machine can take one, and why not, is package
// placement's, as for a start by hand and a blank terminal; choosing among those that can is here. A job holds a slot on
// its repo (the repo's sessions at once, across every machine) and on its machine (the machine's sessions at once, across
// every repo: a worker's is set when it is added; this machine's is none unless you set one). Auto puts a job on a worker
// first: the one that can take it with the most free slots, then by alias. It uses this machine only when no worker can
// take it, or the repo's jobs run on the Mac only, and never when they run on workers only: they then wait in the
// queue for a worker. Start by hand may pick any machine that can take the job now.

// free is how many more jobs the machine can take: unlimited without a cap.
func (m Machine) free() int {
	if m.SessionsAtOnce == 0 {
		return math.MaxInt
	}
	return m.SessionsAtOnce - m.SlotsHeld
}

// noWorkers is what a repo that runs on workers only says when the config has none.
const noWorkers = "Nothing can start: this repo's jobs run on workers only, and there are no workers. Add one in Settings › Workers, " +
	"change where Auto runs on the repo's card, or pick The Mac under By hand on to start a job there."

// Machines are the machines a job of repo could start on, this machine first, then the workers in the config's
// order, each with why it can't take one now, from Auto or by hand, and why no terminal opens there (placement), and
// Auto's pick marked. It asks nothing of a worker or of Code Factory Cloud.
func (s *Scheduler) Machines(repo config.Repo) []Machine {
	jobs, p := s.Store.Jobs(), s.placement()
	machine := func(worker string, kind config.MachineKind, atOnce int) Machine {
		auto, start, terminal := p.Shown(repo, worker, placement.Auto), p.Shown(repo, worker, placement.ByHand), p.Shown(repo, worker, placement.Terminal)
		return Machine{Worker: worker, Kind: kind, SessionsAtOnce: atOnce, SlotsHeld: placement.SlotsOn(jobs, worker),
			StartWhy: start.String(), TerminalWhy: terminal.String(),
			MenuDisabled: terminal.Kind != placement.None || start.Kind == placement.Unreachable}.passedOver(auto)
	}
	var ms []Machine
	if s.Cfg == nil {
		ms = append(ms, machine("", config.TheMac, 0))
	} else {
		ms = append(ms, machine("", config.TheMac, s.Cfg.MachineSessionsAtOnce()))
		for _, w := range s.Cfg.WorkerList() {
			ms = append(ms, machine(w.Alias, w.Kind(), w.SessionsAtOnce))
		}
	}
	markPick(ms)
	return ms
}

// ShownMachines are Machines as the console shows them: a worker that refused repo's start in the last pass can't take
// one, and isn't Auto's pick. Auto itself goes by Machines, so the next pass tries that worker again.
func (s *Scheduler) ShownMachines(repo config.Repo) []Machine {
	ms := s.withRefusals(repo.Name, s.Machines(repo))
	for i := range ms {
		ms[i].Why = ms[i].why.Unnamed() // the card names the machine beside it
	}
	markPick(ms)
	return ms
}

// markPick marks Auto's pick among ms, and no other.
func markPick(ms []Machine) {
	best, ok := pick(ms)
	for i := range ms {
		ms[i].Pick = ok && ms[i].Worker == best.Worker
	}
}

// placement is Placement, or one that knows only the config and the state file, with the memory pauses, which are read
// here (memory.go).
func (s *Scheduler) placement() *placement.Checker {
	p := placement.Checker{Cfg: s.Cfg, Store: s.Store}
	if s.Placement != nil {
		p = *s.Placement
	}
	p.MemoryPaused = s.memoryPaused
	return &p
}

// readiness is the worker's last readiness check, and false when none ran.
func (s *Scheduler) readiness(alias string) (workers.Readiness, bool) {
	if s.Placement == nil || s.Placement.Readiness == nil {
		return workers.Readiness{}, false
	}
	return s.Placement.Readiness(alias)
}

// accountUnchecked says whether no readiness check of the worker has looked at the account, so placement can't tell that
// it is signed in to another login there.
func (s *Scheduler) accountUnchecked(alias, account string) bool {
	if alias == "" || s.CheckWorker == nil {
		return false
	}
	r, _ := s.readiness(alias)
	_, looked := r.Account(account)
	return !looked
}

// passedOver is m passed over by Auto for why; the zero Reason is that it isn't.
func (m Machine) passedOver(why placement.Reason) Machine {
	m.why, m.Why, m.WhyAutoOnly = why, why.String(), why.AutoOnly()
	return m
}

// pick is Auto's machine among ms: the worker that can take a job with the most free slots (ties by alias), or this
// machine when no worker can; false when no machine can.
func pick(ms []Machine) (Machine, bool) {
	var best Machine
	found := false
	for _, m := range ms {
		if m.Worker == "" || m.why.Kind != placement.None {
			continue
		}
		if !found || m.free() > best.free() || (m.free() == best.free() && cmp.Less(m.Worker, best.Worker)) {
			best, found = m, true
		}
	}
	if found {
		return best, true
	}
	for _, m := range ms {
		if m.Worker == "" && m.why.Kind == placement.None {
			return m, true
		}
	}
	return Machine{}, false
}

// WaitingForWorker is what the console says of a repo that runs on workers only while its jobs wait for a worker: each
// worker and why it can't take one. With no workers, that nothing can start, whatever its Auto and queue. "" when a
// worker can take a job, or none waits for one: Auto off or paused, the repo's own slots held, or nothing in the queue
// that Auto would start now. A worker that refused its start in the last pass counts as unable to take one. ms are its
// Machines, and q its queue as last read.
func (s *Scheduler) WaitingForWorker(repo config.Repo, ms []Machine, q tracker.Queue) string {
	if !repo.OnlyOnWorkers() {
		return ""
	}
	if !slices.ContainsFunc(ms, func(m Machine) bool { return m.Worker != "" }) {
		return noWorkers
	}
	ms = s.withRefusals(repo.Name, ms)
	a := s.Store.AutoOf(repo.Name)
	if _, ok := pick(ms); ok || !a.On || len(a.Pauses) > 0 || s.Store.Paused() || q.Missing(repo.Labels.InProgress) ||
		SlotsHeld(s.Store.Jobs(), repo.Name) >= repo.SessionsAtOnce {
		return ""
	}
	if !slices.ContainsFunc(q.Items, func(it tracker.Item) bool {
		return !s.stillHeld(repo.Name, it) && s.WaitsOn(repo.Name, it) == "" && !it.Settling(time.Now())
	}) {
		return ""
	}
	return waitingWhy(ms)
}

// noteRefusals keeps which workers refused repo's start in the pass that just ended for want of a machine, and why; nil
// when it didn't end so.
func (s *Scheduler) noteRefusals(repo string, refusedBy map[string]placement.Reason) {
	s.refusals.Lock()
	defer s.refusals.Unlock()
	if s.refusedStarts == nil {
		s.refusedStarts = map[string]map[string]placement.Reason{}
	}
	s.refusedStarts[repo] = maps.Clone(refusedBy)
}

// withRefusals is ms with the why of each worker that refused repo's start in the last pass (noteRefusals), where its
// Machine gives none: a cloud worker that can't reach GitHub, say, still passes its readiness check.
func (s *Scheduler) withRefusals(repo string, ms []Machine) []Machine {
	s.refusals.Lock()
	defer s.refusals.Unlock()
	ms = slices.Clone(ms)
	for i := range ms {
		if why, refused := s.refusedStarts[repo][ms[i].Worker]; refused && ms[i].Worker != "" && ms[i].why.Kind == placement.None {
			ms[i] = ms[i].passedOver(why)
		}
	}
	return ms
}

// waitingWhy names each worker of ms with why it can't take a job, such as "Waiting for a worker: mini's 1 session at
// once is in use; max is unreachable".
func waitingWhy(ms []Machine) string {
	var whys []string
	for _, m := range ms {
		if m.Worker != "" {
			whys = append(whys, m.why.On(m.Worker))
		}
	}
	return "Waiting for a worker: " + strings.Join(whys, "; ")
}

// noMachine is why Auto starts nothing more in a repo for want of a machine: each machine and its why; for a repo on
// workers only, what WaitingForWorker says.
func noMachine(repo config.Repo, ms []Machine) string {
	if repo.OnlyOnWorkers() {
		if len(ms) == 1 {
			return noWorkers
		}
		return waitingWhy(ms)
	}
	var whys []string
	for _, m := range ms {
		name := m.Worker
		if name == "" {
			name = "the Mac"
		}
		whys = append(whys, name+": "+m.why.String())
	}
	return "no machine can take a job (" + strings.Join(whys, "; ") + ")"
}
