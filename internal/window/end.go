package window

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// unopened is what is still to end of a terminal whose window never opened, on a worker that couldn't be reached to
// discard its worktree: there is no window, and its worktree and branch go once the worker is back.
const unopened = "unopened"

// Windows ends windows, now or once their machine is back.
type Windows struct {
	Store    *state.Store
	Cfg      *config.Config
	Reach    *workers.Reach
	Removals *Removals
	// Machine is machine.End on the machine alias names ("" the Mac).
	Machine func(ctx context.Context, alias string, e machine.Ending) (machine.Ended, error)
}

// Step ends a window and sees to its worktree, on its machine; pushed is machine.Ending's Pushed. It can be called
// again.
type Step func(pushed ...string) (machine.Ended, error)

// Round is what an owner does around the step that ends its window. It calls the step, and returns what that did; a
// machine that can't be reached is machine.ErrUnreachable. nil: nothing.
type Round func(end Step) (machine.Ended, error)

func (r Round) run(end Step) (machine.Ended, error) {
	if r == nil {
		return end()
	}
	return r(end)
}

// Ended is what End did.
type Ended struct {
	machine.Ended
	// Later: its machine can't be reached, so what went there, if anything, isn't known. Record has what is still to end.
	Later bool
	// Record is what its owner keeps of the window from now on, on its entry: the machine, and what is still to end there.
	Record state.WindowRecord
}

// Left is whether something is still to end once its machine is back. Later alone doesn't say so: there may have been no
// window, and a worktree that is kept.
func (e Ended) Left() bool { return e.Record.KillOnReach != "" }

// Unreachable is why it is Later, as an error (machine.ErrUnreachable); nil when it isn't.
func (e Ended) Unreachable() error {
	if !e.Later {
		return nil
	}
	return fmt.Errorf("worker %s %w", e.Record.Worker, machine.ErrUnreachable)
}

// Away is since when the worker w is on can't be reached; false for a window on the Mac, one that isn't open, and one
// whose worker answers.
func (ws Windows) Away(w Window) (time.Time, bool) {
	if w.Worker == "" || !w.open {
		return time.Time{}, false
	}
	since, _, down := ws.Reach.Down(w.Worker)
	return since, down
}

// End ends w, while it is still its owner's, and applies rule to its worktree. On a worker that can't be reached, known
// to be away (it isn't waited on then) or dropping midway alike, it is no error: it is Later, and EndLeft ends it once
// the worker is back. Any other error is the window not ended, or not readable. The caller puts Ended.Record on w's
// owner.
func (ws Windows) End(ctx context.Context, w Window, rule machine.Rule, round Round) (Ended, error) {
	got, err := round.run(func(pushed ...string) (machine.Ended, error) {
		if _, away := ws.Away(w); away {
			return machine.Ended{}, machine.ErrUnreachable
		}
		return ws.step(ctx, w, w.Window, rule, pushed)
	})
	out := Ended{Ended: got, Record: state.WindowRecord{Worker: w.Worker}}
	if !errors.Is(err, machine.ErrUnreachable) {
		return out, err
	}
	out.Later, out.Record.KillOnReach = true, w.Window
	if w.Window == "" && rule == machine.Discard && w.worktree != "" {
		out.Record.KillOnReach = unopened
	}
	return out, nil
}

// step ends the window numbered id as w, and applies rule to w's worktree, on w's machine.
func (ws Windows) step(ctx context.Context, w Window, id string, rule machine.Rule, pushed []string) (machine.Ended, error) {
	if id == "" && (rule == machine.Keep || w.worktree == "") {
		return machine.Ended{}, nil
	}
	e := machine.Ending{Worktree: w.worktree, Rule: rule, Branch: w.branch, Base: w.base, KeepBranch: w.keepBranch, Pushed: pushed, Images: w.Owner}
	if id != "" {
		e.Window = w.own
		e.Window.ID = id
	}
	return ws.Machine(ctx, w.Worker, e)
}

// LeftOn is the windows still to end on the worker alias.
func (ws Windows) LeftOn(alias string) []Window {
	var out []Window
	for _, w := range All(ws.Store.Jobs(), ws.Store.Terminals()) {
		if w.Worker == alias && w.Left() {
			out = append(out, w)
		}
	}
	return out
}

// EndLeft ends what is still to end of w, whose worker is back: its window while it is still its owner's, and its
// worktree by its owner's rule for that. Its owner's entry then goes or stays, with nothing left to end. It is read
// again first: nothing is done for one already ended, and one whose worker was removed meanwhile is forgotten. What went
// wrong is logged, and returned; it stays to be ended then.
func (ws Windows) EndLeft(ctx context.Context, w Window, round Round) error {
	if !ws.again(&w) || !w.Left() {
		return nil
	}
	_, _ = ws.Cfg.ReloadWorkers() // as in Forget
	if ws.removed(w) {
		return ws.forget(w)
	}
	id, rule := w.KillOnReach, w.later
	if id == unopened {
		id, rule = "", machine.Discard
	}
	_, err := round.run(func(pushed ...string) (machine.Ended, error) { return ws.step(ctx, w, id, rule, pushed) })
	if err != nil {
		slog.Warn("ending a window left while its worker was away", w.owner.what, w.Name, "worker", w.Worker, "error", err)
		return err
	}
	if err := ws.settle(w); err != nil {
		slog.Error("saving that a window left while its worker was away has ended", w.owner.what, w.Name, "worker", w.Worker, "error", err)
		return err
	}
	slog.Info("window ended now its worker is back", w.owner.what, w.Name, "worker", w.Worker)
	return nil
}

// again reads w's owner's entry again; false when it is gone.
func (ws Windows) again(w *Window) bool {
	if w.owner == terminal {
		t, ok := ws.Store.Terminal(w.Owner)
		*w = OfTerminal(t)
		return ok
	}
	j, ok := ws.Store.Job(w.Owner)
	*w = OfJob(j)
	return ok
}

// settle records that nothing of w is still to end.
func (ws Windows) settle(w Window) error {
	if w.owner.goes {
		_, err := ws.Store.RemoveTerminal(w.Owner)
		return err
	}
	_, _, err := ws.Store.Update(w.Owner, func(j *state.Job) bool { j.KillOnReach = ""; return true })
	return err
}

// Forget forgets what was still to end on workers that were removed, here or by the CLI: the windows and worktrees there
// are left as they are.
func (ws Windows) Forget() {
	var left []Window
	for _, w := range All(ws.Store.Jobs(), ws.Store.Terminals()) {
		if w.Left() {
			left = append(left, w)
		}
	}
	if len(left) == 0 {
		return
	}
	// The CLI may have removed a worker, and added another under its alias, since the config was last read.
	_, _ = ws.Cfg.ReloadWorkers() // a config file that doesn't load leaves the workers known
	for _, w := range left {
		if ws.removed(w) {
			_ = ws.forget(w) // logged there
		}
	}
}

func (ws Windows) forget(w Window) error {
	if err := ws.settle(w); err != nil {
		slog.Error("forgetting a window on a removed worker", w.owner.what, w.Name, "worker", w.Worker, "error", err)
		return err
	}
	slog.Info("window forgotten with its removed worker: it is left there as it is", w.owner.what, w.Name, "worker", w.Worker)
	return nil
}

// removed says whether the worker w is on was removed: it is out of the config, and not about to be put back
// (Removals.Keep), or the one there now was added after w's owner started.
func (ws Windows) removed(w Window) bool {
	if w.Worker == "" {
		return false
	}
	ws.Removals.mu.Lock() // over both reads, so a removal neither begins nor is undone between them
	defer ws.Removals.mu.Unlock()
	now, ok := ws.Cfg.Worker(w.Worker)
	if !ok {
		return ws.Removals.under[w.Worker] == 0
	}
	added, err := time.Parse(time.RFC3339Nano, now.Added)
	return err == nil && !w.since.IsZero() && w.since.Before(added)
}

// Removals are the removals of workers under way that may still put theirs back in the config.
type Removals struct {
	mu    sync.Mutex
	under map[string]int // how many, by worker alias
}

// Keep keeps what is still to end on the worker alias (Windows.Forget) until done is called, though it is out of the
// config: its removal is under way, and puts it back if it fails.
func (r *Removals) Keep(alias string) (done func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.under == nil {
		r.under = map[string]int{}
	}
	r.under[alias]++
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.under[alias]--; r.under[alias] == 0 {
			delete(r.under, alias)
		}
	})
}
