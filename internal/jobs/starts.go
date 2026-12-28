package jobs

import (
	"context"
	"fmt"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The starts of jobs and blank terminals under way. The console doesn't remove a worker with one (uses.Uses.Remove), but
// the CLI, another process, can't see them: once it removed a worker, those there are cut short (EndStarts), and
// one that got through all the same isn't kept (uses.Uses.Keep) and is undone.

// startsLimit is the most EndStarts waits for a start to be undone, and quitLimit the most StopStarts does.
const (
	startsLimit = 20 * time.Second
	quitLimit   = 5 * time.Second
)

// starting is a start under way, from before it asks for its machine until its record is saved or it was given up.
type starting struct {
	m    *Manager
	kind uses.Kind // uses.Job or uses.Terminal
	on   uses.Worker
	// ctx is for the slow steps on the machine before its window opens: it ends with the start, and once the worker is
	// removed. Opening the window isn't cut short, as it could open all the same, unseen.
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{} // closed once it is over
}

// startOn begins a start on worker, to be ended with end; refused when there is no such worker. It is noted before the
// machine is asked for: a removal either finds it here, or is one that the machine is refused for.
func (m *Manager) startOn(ctx context.Context, kind uses.Kind, worker string) (*starting, error) {
	on, err := m.Uses.Now(worker)
	if err != nil {
		return nil, noWorker(worker)
	}
	s := &starting{m: m, kind: kind, on: on, done: make(chan struct{})}
	s.ctx, s.cancel = context.WithCancel(ctx)
	m.startsMu.Lock()
	defer m.startsMu.Unlock()
	if m.starts == nil {
		m.starts = map[*starting]bool{}
	}
	m.starts[s] = true
	if m.quitting {
		s.cancel()
	}
	return s, nil
}

func (s *starting) end() {
	s.m.startsMu.Lock()
	delete(s.m.starts, s)
	s.m.startsMu.Unlock()
	s.cancel()
	close(s.done)
}

// gone says whether the worker was removed since the start began.
func (s *starting) gone() bool { return uses.Now(s.m.Uses.Now).Gone(s.on) != nil }

// stopped says whether the start was stopped before its window opened, as code-factory quits: nothing went wrong, so it
// is refused and leaves no failed job.
func (s *starting) stopped() bool { return s.ctx.Err() != nil && !s.gone() }

// errStopped refuses a start that was stopped.
var errStopped = Refused{"the start was stopped, as Code Factory is quitting"}

// refused is the refusal err, or that there is no such worker when that is why.
func (s *starting) refused(err error) error {
	if err != nil && s.gone() {
		return noWorker(s.on.Alias)
	}
	return err
}

// EndStarts ends the starts of this kind, uses.Job or uses.Terminal, on a worker that was removed, and waits until each has
// left nothing running there, for startsLimit at most.
func (m *Manager) EndStarts(kind uses.Kind, worker string) {
	m.startsMu.Lock()
	var all []*starting
	for s := range m.starts {
		if s.kind == kind && uses.Now(m.Uses.Now).Ends(s.on, worker) {
			s.cancel()
			all = append(all, s)
		}
	}
	m.startsMu.Unlock()
	awaitStarts(all, startsLimit)
}

// StopStarts stops every start under way, and any that comes after, as code-factory quits: the slow steps before its
// window opens, a clone among them, end now rather than run on without it. It waits for them, for quitLimit at most.
func (m *Manager) StopStarts() {
	m.startsMu.Lock()
	m.quitting = true
	var all []*starting
	for s := range m.starts {
		s.cancel()
		all = append(all, s)
	}
	m.startsMu.Unlock()
	awaitStarts(all, quitLimit)
}

// awaitStarts waits until all are over, for atMost.
func awaitStarts(all []*starting, atMost time.Duration) {
	limit := time.NewTimer(atMost)
	defer limit.Stop()
	for _, s := range all {
		select {
		case <-s.done:
		case <-limit.C:
			return
		}
	}
}

// noWorker refuses a start on a worker the config hasn't got.
func noWorker(worker string) error {
	return RefusedBy(worker, "", workers.Says(fmt.Sprintf("no worker named %q in the config", worker)))
}
