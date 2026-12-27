package scheduler

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Placement (ADR 0007): which machine a job starts on. A job holds a slot on its repo (the repo's sessions at once,
// across every machine) and on its machine (the machine's sessions at once, across every repo: a worker's is set when
// it is added; this machine's is none unless you set one). A memory-paused machine (memory.go) takes no Auto job. Auto puts a job on a worker first: the ready worker with
// free slots, most free slots first, then by alias. It uses this machine only when no worker can take it, or the repo
// may not run on workers, and never when the repo runs on workers only: its jobs then wait in the queue for a worker. Start by hand may pick any machine that can take the job now.

// free is how many more jobs the machine can take: unlimited without a cap.
func (m Machine) free() int {
	if m.SessionsAtOnce == 0 {
		return math.MaxInt
	}
	return m.SessionsAtOnce - m.SlotsHeld
}

// Not ready yet: why a worker with no readiness check is passed over.
const notCheckedYet = "its readiness check hasn't finished yet"

// unreachableWhy is why a worker its last readiness check couldn't reach takes no job.
const unreachableWhy = "it is unreachable"

// offWorkers is why a worker can't take a job of a repo that may not run on workers: it names the setting.
const offWorkers = "this repo may not run on workers (Where jobs run, in its settings, is The Mac only)"

// settingUp is why a worker whose setup isn't finished takes no job, by Auto or by hand.
const settingUp = "it is being set up: press Finish in Settings › Workers once it is ready"

// offTheMac is why Auto puts no job of a repo that runs on workers only on this machine. A start by hand still may.
const offTheMac = "Auto starts this repo's jobs on workers only"

// noWorkers is what a repo that runs on workers only says when the config has none.
const noWorkers = "Nothing can start: this repo's jobs run on workers only, and there are no workers. Add one in Settings › Workers, " +
	"change Where jobs run in the repo's settings, or pick the Mac under Machine to start a job there by hand."

// Machines are the machines a job of repo could start on, this machine first, then the workers in the config's
// order, each with why it can't take one now, from Auto or by hand, and why no terminal opens there, and Auto's pick
// marked. It asks nothing of a worker or of Code Factory Cloud.
func (s *Scheduler) Machines(repo config.Repo) []Machine {
	jobs := s.Store.Jobs()
	here := Machine{SlotsHeld: SlotsOn(jobs, "")}
	var ws []config.Worker
	if s.Cfg != nil {
		here.SessionsAtOnce = s.Cfg.MachineSessionsAtOnce()
		ws = s.Cfg.WorkerList()
	}
	here.Why = fullWhy(here)
	if s.memoryPaused("") {
		here.Why = memoryWhy
	}
	if repo.OnlyOnWorkers() && fullWhy(here) == "" { // full slots stop a start by hand too, so they are named first
		here.Why = offTheMac
	}
	if s.testing("") { // it has no jobs then, and no start by hand gets past it either
		here.Why = machine.HeldWhy
	}
	s.byHand(repo, config.Worker{}, &here)
	ms := []Machine{here}
	for _, w := range ws {
		m := Machine{Worker: w.Alias, SessionsAtOnce: w.SessionsAtOnce, SlotsHeld: SlotsOn(jobs, w.Alias)}
		s.byHand(repo, w, &m)
		if m.Why = m.TerminalWhy; m.Why == "" { // what keeps a terminal off it keeps every job off too
			m.Why = s.readyWhy(w.Alias)
			switch {
			case m.Why != "":
			case s.cloudWhy(w) != "":
				m.Why = s.cloudWhy(w)
			case s.appWhy(w, repo) != "":
				m.Why = s.appWhy(w, repo)
			case s.heldBack(w.Alias, repo) != "":
				m.Why = s.heldBack(w.Alias, repo)
			case s.otherLogin(w.Alias, repo.Account):
				m.Why = otherLoginWhy(repo.Account)
			case s.memoryPaused(w.Alias):
				m.Why = memoryWhy
			default:
				m.Why = fullWhy(m)
			}
		}
		ms = append(ms, m)
	}
	if p, ok := pick(ms); ok {
		for i := range ms {
			ms[i].Pick = ms[i].Worker == p.Worker
		}
	}
	return ms
}

// byHand sets why m, which is w (the zero Worker is this machine), takes no blank terminal and no job started by hand,
// and whether the Machine menu disables it.
func (s *Scheduler) byHand(repo config.Repo, w config.Worker, m *Machine) {
	switch {
	case w.Alias != "" && !repo.MayRunOnWorkers():
		m.TerminalWhy = offWorkers
	case w.SettingUp:
		m.TerminalWhy = settingUp
	case s.testing(w.Alias):
		m.TerminalWhy = machine.HeldWhy
	}
	down := ""
	if w.Alias != "" && s.readyWhy(w.Alias) == unreachableWhy {
		down = unreachableWhy
	}
	m.StartWhy = cmp.Or(m.TerminalWhy, down, fullWhy(*m))
	m.MenuDisabled = m.TerminalWhy != "" || down != ""
}

// testing says whether the worker alias ("" the Mac) is running a capacity test.
func (s *Scheduler) testing(alias string) bool {
	return s.Testing != nil && s.Testing(alias)
}

// readyWhy is why the worker takes no repo's jobs, from its last readiness check, or "" when it does: what the machine
// itself lacks. An account that isn't usable there holds back only its own repos (heldBack). An asleep Fly Sprite
// is as its last check found it, or ready when none ran: its start checks it afresh, which wakes it.
func (s *Scheduler) readyWhy(alias string) string {
	if s.Readiness == nil {
		return notCheckedYet
	}
	r, ok := s.Readiness(alias)
	asleep := ok && r.Status == workers.Asleep
	if asleep {
		r.Status = r.LastStatus
		if r.Status == "" || r.Status == workers.Unreachable {
			r.Status = workers.Ready
		}
	}
	missing := strings.Join(r.MachineMissing(), ", ")
	switch {
	case !ok:
		return notCheckedYet
	case r.Status == workers.Ready, r.Status == workers.NotReady && missing == "":
		return ""
	case r.Status == workers.Unreachable:
		return unreachableWhy
	case asleep:
		// Nothing checks an asleep Sprite on a timer, which would keep it awake: Check again checks it once it is fixed.
		return "it isn't ready: it needs " + missing + " (it is asleep: press Check again in Settings › Workers once that is fixed)"
	default:
		return "it isn't ready: it needs " + missing
	}
}

// otherLogin says whether the worker's last readiness check found the account signed in there to another login than
// here.
func (s *Scheduler) otherLogin(alias, account string) bool {
	if s.Readiness == nil {
		return false
	}
	r, ok := s.Readiness(alias)
	return ok && r.OtherLogin(account)
}

// accountUnchecked says whether no readiness check of the worker has looked at the account, so otherLogin can't tell.
func (s *Scheduler) accountUnchecked(alias, account string) bool {
	if alias == "" || s.Readiness == nil || s.CheckWorker == nil {
		return false
	}
	r, _ := s.Readiness(alias)
	_, looked := r.Account(account)
	return !looked
}

// otherLoginWhy is why a worker signed in to another login for the repo's account takes none of its jobs from Auto.
func otherLoginWhy(account string) string {
	label := "the default account"
	if account != "" {
		label = "the " + account + " account"
	}
	return label + " is signed in to another login there than on the Mac, so its jobs would spend that login's usage: " +
		"use Sign in beside it in Settings › Workers"
}

// heldBack is why the worker takes none of the repo's jobs while it takes others', from its last readiness check, or "".
func (s *Scheduler) heldBack(alias string, repo config.Repo) string {
	if s.Readiness == nil {
		return ""
	}
	r, _ := s.Readiness(alias)
	return r.HoldsBack(repo, workers.StartsJob)
}

// fullWhy says the machine's own slots are all held, or is "".
func fullWhy(m Machine) string {
	if m.free() > 0 {
		return ""
	}
	if m.SessionsAtOnce == 1 {
		return "its 1 session at once is in use"
	}
	return fmt.Sprintf("its %d sessions at once are in use", m.SessionsAtOnce)
}

// pick is Auto's machine among ms: the worker that can take a job with the most free slots (ties by alias), or this
// machine when no worker can; false when no machine can.
func pick(ms []Machine) (Machine, bool) {
	var best Machine
	found := false
	for _, m := range ms {
		if m.Worker == "" || m.Why != "" {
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
		if m.Worker == "" && m.Why == "" {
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
func (s *Scheduler) noteRefusals(repo string, refusedBy map[string]string) {
	s.refusals.Lock()
	defer s.refusals.Unlock()
	if s.refusedStarts == nil {
		s.refusedStarts = map[string]map[string]string{}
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
		if ms[i].Worker != "" && ms[i].Why == "" {
			ms[i].Why = s.refusedStarts[repo][ms[i].Worker]
		}
	}
	return ms
}

// waitingWhy names each worker of ms with why it can't take a job, such as "Waiting for a worker: mini's 1 session at
// once is in use; max is unreachable".
func waitingWhy(ms []Machine) string {
	var whys []string
	for _, m := range ms {
		if m.Worker == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(m.Why, "its "); ok {
			whys = append(whys, m.Worker+"'s "+rest)
		} else if rest, ok := strings.CutPrefix(m.Why, "it "); ok {
			whys = append(whys, m.Worker+" "+rest)
		} else if rest, ok := strings.CutPrefix(m.Why, "worker "+m.Worker); ok { // a refused start's (jobs.WorkerNotReady)
			whys = append(whys, m.Worker+rest)
		} else {
			whys = append(whys, m.Worker+": "+m.Why)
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
		whys = append(whys, name+": "+m.Why)
	}
	return "no machine can take a job (" + strings.Join(whys, "; ") + ")"
}

// CanTake refuses a start by hand of repo's job on worker ("" this machine) when the repo may not run on workers or the
// machine's slots are full, or while the worker is being set up or the machine runs a capacity test. A worker's readiness isn't asked here, so one last seen unreachable (StartWhy) isn't
// refused: the start checks it afresh; nor is a memory pause: starts by hand don't ask.
func (s *Scheduler) CanTake(repo config.Repo, worker string) error {
	for _, m := range s.Machines(repo) {
		if m.Worker != worker {
			continue
		}
		why := cmp.Or(m.TerminalWhy, fullWhy(m))
		if why == "" && repo.MayRunOnWorkers() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			why = s.cloudRefuses(ctx, worker)
			cancel()
		}
		if wk, ok := s.worker(worker); ok && why == "" && repo.MayRunOnWorkers() {
			why = s.appWhy(wk, repo)
		}
		if why == "" {
			return nil
		}
		name := worker
		if name == "" {
			name = "the Mac"
		}
		return fmt.Errorf("%s can't take %s's job now: %s", name, repo.Name, why)
	}
	return nil // a worker the config hasn't got: the start refuses it
}
