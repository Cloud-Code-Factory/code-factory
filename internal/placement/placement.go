// Package placement answers whether a machine, the Mac or a worker, can take a repo's work now, and why not: for a job
// started by hand and for a blank terminal. The jobs module asks it before every start (Refuses), and what the console
// shows against each machine comes from it too (Shown). Which reason stops which work is stated once, in effects
// (reason.go). It is below the jobs and the scheduler modules.
//
// The gate (machine.Begin) still makes its own fresh check of the machine before every start, and can refuse.
package placement

import (
	"context"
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
	// (jobs.Manager.WorkerHeld); nil: none is.
	Testing func(alias string) bool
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

// Shown is why repo's work can't start on worker ("" the Mac), as the console shows it, or the zero Reason. It goes by
// the last answers: it makes no call, and wakes no asleep Fly Sprite.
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

// LastCloud is why worker, a cloud worker, takes no job of repo by Code Factory Cloud's last answers (the account's,
// then the GitHub App's), or the zero Reason: always that for a self-run worker. Auto passes it over for it.
func (c *Checker) LastCloud(repo config.Repo, worker string) Reason {
	w := c.worker(worker)
	for _, k := range []Kind{CloudRefuses, NoApp} {
		if why := c.holds(k, repo, w, c.lastCloudWhy); why.Kind != None {
			return why
		}
	}
	return Reason{}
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
	on, said := false, ""
	switch k {
	case OffWorkers:
		on = w.Alias != "" && !repo.MayRunOnWorkers()
	case SettingUp:
		on = w.SettingUp
	case Testing:
		on = c.Testing != nil && c.Testing(w.Alias)
	case Unreachable:
		if w.Alias != "" && c.Readiness != nil {
			r, ok := c.Readiness(w.Alias)
			on = ok && r.Status == workers.Unreachable
		}
	case CloudRefuses:
		if w.Cloud != nil && c.CloudWhy != nil {
			said = cloudWhy()
		}
		on = said != ""
	case NoApp:
		if w.Cloud != nil {
			said = noAppAnswer
			if c.GitHubApp != nil {
				said = c.GitHubApp(repo.Name)
			}
		}
		on = said != ""
	case SlotsFull:
		if w.SessionsAtOnce == 0 {
			return Reason{} // no cap
		}
		return Slots(w.SessionsAtOnce, SlotsOn(c.Store.Jobs(), w.Alias))
	}
	if !on {
		return Reason{}
	}
	return Reason{Kind: k, said: said}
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
