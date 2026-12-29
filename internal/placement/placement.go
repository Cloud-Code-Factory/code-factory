// Package placement answers whether a machine, the Mac or a worker, can take a repo's work now, and why not: for a job
// Auto starts, a job started by hand and a blank terminal. The jobs module asks it before every start (Refuses), and which
// machines Auto passes over, and what the console shows against each, come from it too (Shown). Which reason stops which
// work is stated once, in effects (reason.go). It is below the jobs and the scheduler modules.
//
// The gate (machine.Begin) still makes its own fresh check of the machine before every start, and can refuse.
package placement

import (
	"context"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Checker answers from the config, the state file and what else is known of each machine.
type Checker struct {
	Cfg   *config.Config
	Store *state.Store
	// Readiness is a worker's last readiness check (workers.Monitor.Last); nil: none was checked.
	Readiness func(alias string) (workers.Readiness, bool)
	// Testing says whether the worker ("" the Mac) is running a capacity test, and takes no job or terminal
	// (uses.Uses.Testing); nil: none is.
	Testing func(alias string) bool
	// MemoryPaused says whether the machine ("" the Mac) is memory-paused, as last read: the scheduler reads it, and fills
	// this in where it asks for Auto. nil: none is.
	MemoryPaused func(alias string) bool
	// MacSlow says whether the Mac is slow now (jobs.Manager.MacSlow); nil: it never is.
	MacSlow func() bool
	// CloudWhy says why cloud workers take no job now (ADR 0013: signed out, not included, or the spend cap reached), ""
	// when they can: fresh asks the Code Factory Cloud account again, otherwise it is its last answer. nil: they are asked
	// nothing.
	CloudWhy func(ctx context.Context, fresh bool) string
	// GitHubApp is why a cloud worker can't take the repo's jobs for want of the Code Factory GitHub App, or "" when the
	// App is installed on it: a job there reaches GitHub only through it. nil: no cloud worker takes a job.
	GitHubApp func(repo string) string
}

// cloudTimeout bounds asking Code Factory Cloud afresh.
const cloudTimeout = 20 * time.Second

// noAppAnswer is why a cloud worker takes no job when nothing answers for the App (GitHubApp is nil).
const noAppAnswer = "whether the Code Factory GitHub App is installed on this repo isn't known here"

// Shown is why repo's work can't start on worker ("" the Mac), as the console shows it and Auto goes by, or the zero
// Reason. It goes by the last answers: it makes no call, and wakes no asleep Fly Sprite.
func (c *Checker) Shown(repo config.Repo, worker string, work Work) Reason {
	return c.first(repo, worker, work, func(e effect) bool { return e == stops || e == shown }, c.lastCloudWhy)
}

// Refuses is why repo's work may not start on worker ("" the Mac) now, or the zero Reason. It is asked once, as the work
// starts: a job on a cloud worker that nothing else stops asks Code Factory Cloud afresh, so none starts past the spend
// cap. A worker last seen unreachable isn't refused for that: the gate checks it afresh.
func (c *Checker) Refuses(ctx context.Context, repo config.Repo, worker string, work Work) Reason {
	if why := c.first(repo, worker, work, func(e effect) bool { return e == stops }, c.lastCloudWhy); why.Kind != None {
		return why
	}
	return c.first(repo, worker, work, func(e effect) bool { return e == atStart }, func() string {
		ctx, cancel := context.WithTimeout(ctx, cloudTimeout)
		defer cancel()
		return c.CloudWhy(ctx, true)
	})
}

// Ready says whether the worker is ready for some repo's jobs, by its last readiness check: it lacks nothing of its own.
// What one repo's account or tools lack there holds back only that repo (HoldsBack).
func (c *Checker) Ready(worker string) bool {
	k, _ := c.unready(worker)
	return k == None
}

func (c *Checker) lastCloudWhy() string { return c.CloudWhy(context.Background(), false) }

// first is the first kind of reason that holds among those whose effect on work counts.
func (c *Checker) first(repo config.Repo, worker string, work Work, counts func(effect) bool, cloudWhy func() string) Reason {
	w := c.worker(worker)
	for k := None + 1; k < kinds; k++ {
		if !counts(effects[k][work]) {
			continue
		}
		if why := c.holds(k, repo, w, cloudWhy); why.Kind != None {
			return why
		}
	}
	return Reason{}
}

// holds is the reason of kind k when it holds for repo on w (the zero Worker is the Mac), else the zero Reason. cloudWhy
// is the Code Factory Cloud account's answer; it is asked only of a cloud worker, when CloudWhy isn't nil.
func (c *Checker) holds(k Kind, repo config.Repo, w config.Worker, cloudWhy func() string) Reason {
	r := Reason{Kind: k}
	on, isWorker := false, w.Alias != ""
	switch k {
	case OffWorkers:
		on = isWorker && !repo.MayRunOnWorkers()
	case SettingUp:
		on = w.SettingUp
	case Testing:
		on = c.Testing != nil && c.Testing(w.Alias)
	case NotChecked, Unreachable, NotReady:
		if isWorker {
			unready, last := c.unready(w.Alias)
			on = unready == k
			r.missing, r.asleep = strings.Join(last.MachineMissing(), ", "), last.Status == workers.Asleep
		}
	case CloudRefuses:
		if w.Cloud != nil && c.CloudWhy != nil {
			why := cloudWhy()
			on, r.said = why != "", workers.Says(why)
		}
	case NoApp:
		if w.Cloud != nil {
			why := noAppAnswer
			if c.GitHubApp != nil {
				why = c.GitHubApp(repo.Name)
			}
			on, r.said = why != "", workers.Says(why)
		}
	case HoldsBack:
		if isWorker {
			last, _ := c.readiness(w.Alias)
			r.said = last.HeldBack(repo, workers.StartsJob)
			on = r.said != workers.Clause{}
		}
	case OtherLogin:
		if isWorker {
			last, _ := c.readiness(w.Alias)
			on, r.account = last.OtherLogin(repo.Account), repo.Account
		}
	case OffTheMac:
		on = !isWorker && repo.OnlyOnWorkers()
	case KeptToTheMac:
		on = isWorker && repo.AutoOffWorkers()
	case MemoryPause:
		on = c.MemoryPaused != nil && c.MemoryPaused(w.Alias)
	case MacSlow:
		on = !isWorker && c.MacSlow != nil && c.MacSlow()
	case SlotsFull:
		on, r.atOnce = c.full(w), w.SessionsAtOnce
	}
	if !on {
		return Reason{}
	}
	return r
}

// full says whether all w's own slots are held: never without a cap.
func (c *Checker) full(w config.Worker) bool {
	return w.SessionsAtOnce != 0 && SlotsOn(c.Store.Jobs(), w.Alias) >= w.SessionsAtOnce
}

// readiness is the worker's last readiness check, and false when none ran.
func (c *Checker) readiness(alias string) (workers.Readiness, bool) {
	if c.Readiness == nil {
		return workers.Readiness{}, false
	}
	return c.Readiness(alias)
}

// unready is the kind of reason the worker takes no repo's jobs for, from its last readiness check (last): NotChecked,
// Unreachable or NotReady, or None when it takes them. An asleep Fly Sprite is as its last check found it, or ready when
// none ran or that couldn't reach it: its start checks it afresh, which wakes it.
func (c *Checker) unready(alias string) (k Kind, last workers.Readiness) {
	last, ok := c.readiness(alias)
	status := last.Status
	if status == workers.Asleep {
		status = last.LastStatus
		if status == "" || status == workers.Unreachable {
			status = workers.Ready
		}
	}
	switch {
	case !ok:
		return NotChecked, last
	case status == workers.Ready, status == workers.NotReady && len(last.MachineMissing()) == 0:
		return None, last
	case status == workers.Unreachable:
		return Unreachable, last
	}
	return NotReady, last
}

// worker is the config's worker with this alias, or for "" the Mac: a Worker with no alias and its sessions at once. One
// the config hasn't got has only its alias.
func (c *Checker) worker(alias string) config.Worker {
	switch {
	case c.Cfg == nil:
	case alias == "":
		return config.Worker{SessionsAtOnce: c.Cfg.MachineSessionsAtOnce()}
	default:
		if w, ok := c.Cfg.Worker(alias); ok {
			return w
		}
	}
	return config.Worker{Alias: alias}
}

// SlotsOn is how many jobs, of every repo, hold a slot now on the worker alias ("" is the Mac).
func SlotsOn(jobs []state.Job, alias string) int {
	n := 0
	for _, j := range jobs {
		if j.Worker == alias && j.Status.HoldsSlot() {
			n++
		}
	}
	return n
}
