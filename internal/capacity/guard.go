package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// How a test's end is made sure of: its guard on the worker, the record here of the tests that aren't known to be gone,
// and the clearing of what is left of one.

const (
	beatEvery  = 10 * time.Second // well inside workers.CapacitySilence
	guardStart = 30 * time.Second // for the guard to say it is there
	guardEnd   = 30 * time.Second // for it to say all is gone
	// heldFor is how long a worker whose test couldn't be seen to be gone is still kept from jobs: by then the guard there
	// has heard nothing for workers.CapacitySilence and removed it.
	heldFor    = (workers.CapacitySilence + 30) * time.Second
	retryEvery = 10 * time.Second
	// leftTries is how often a worker that answers is asked to remove what it couldn't, before that waits for a restart.
	leftTries = 3
	// file has the ids of the tests that aren't known to be gone, by worker, in code-factory's folder.
	file = "capacity-tests.json"
)

// guard is a test's guard on its worker (workers.CapacityGuardScript), from here.
type guard struct {
	cancel context.CancelFunc
	stdin  io.WriteCloser
	here   chan struct{} // closed once it answered
	ready  chan struct{} // closed once it is, with what dead tests left removed: the test's own limit bounds that
	gone   chan struct{} // closed once its connection has ended
	mu     sync.Mutex
	clean  bool // it said that nothing of the test is left
}

// guard starts t's guard. When it is lost while the test runs, the test stops.
func (m *Manager) guard(worker string, t *test) *guard {
	ctx, cancel := context.WithCancel(context.Background())
	g := &guard{cancel: cancel, here: make(chan struct{}), ready: make(chan struct{}), gone: make(chan struct{})}
	cmd := m.command(ctx, worker, workers.CapacityGuardScript(t.id, int(Longest/time.Second)))
	var said tail
	cmd.Stderr = &said
	var here, ready sync.Once
	cmd.Stdout = &lines{each: func(l string) {
		switch l {
		case workers.CapacityHere:
			here.Do(func() { close(g.here) })
		case workers.CapacityReady:
			ready.Do(func() { close(g.ready) })
		case workers.CapacityClean:
			g.mu.Lock()
			g.clean = true
			g.mu.Unlock()
		}
	}}
	stdin, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		close(g.gone)
		m.stop(t, workers.StopError, couldntStart(worker)+": "+err.Error())
		return g
	}
	g.stdin = stdin
	late := time.AfterFunc(or(m.GuardStart, guardStart), func() {
		select {
		case <-g.here:
		default:
			m.stop(t, workers.StopError, name(worker)+" didn't answer")
		}
	})
	go func() {
		err := cmd.Wait()
		late.Stop()
		what := "the connection to " + worker + " was lost"
		if worker == Mac {
			what = "what watches over it on the Mac was ended"
		}
		select {
		case <-g.here:
		default:
			refused, ok := sshrefusal.In("", install.Text(said))
			if refused.SpendLimit {
				m.stop(t, workers.StopError, m.stopped(worker, refused))
				close(g.gone)
				return
			}
			if !workers.IsUnreachable(err) && !ok {
				what = "the test's folder couldn't be made there"
			}
		}
		m.stop(t, workers.StopError, what+why(strings.TrimSpace(install.Text(said)), nil))
		close(g.gone)
	}()
	go func() {
		beat := time.NewTicker(beatEvery)
		defer beat.Stop()
		for {
			select {
			case <-g.gone:
				return
			case <-beat.C:
				if _, err := io.WriteString(stdin, "beat\n"); err != nil {
					return
				}
			}
		}
	}()
	return g
}

// stopped is Stopped, or without one what it stands for.
func (m *Manager) stopped(worker string, refused sshrefusal.Error) string {
	if m.Stopped != nil {
		return m.Stopped(worker, refused)
	}
	return refused.Stopped(worker)
}

// wait waits until the guard is ready; false when ctx ends first.
func (g *guard) wait(ctx context.Context) bool {
	select {
	case <-g.ready:
		return true
	case <-ctx.Done():
		return false
	}
}

// end has the guard clean up, killing at once when hard, and is true once it says that nothing of the test is left.
func (g *guard) end(hard bool) bool {
	defer g.cancel()
	if g.stdin != nil {
		go func() { // which a connection that stalled may hold up
			if hard {
				_, _ = io.WriteString(g.stdin, workers.CapacityKill+"\n")
			}
			_ = g.stdin.Close()
		}()
	}
	select {
	case <-g.gone:
	case <-time.After(guardEnd):
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.clean
}

// clear removes what the test id left on the worker, in the background, trying again until the worker says it is gone.
// release is called, once, when it is or when the worker was held for long enough. A worker that answers and still can't
// remove it is left with it until the next restart.
func (m *Manager) clear(worker, id string, release func()) {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		release()
		return
	}
	closed := m.done()
	m.clears.Add(1)
	m.mu.Unlock()
	var once sync.Once
	free := func() { once.Do(release) }
	hold := time.AfterFunc(or(m.HeldFor, heldFor), free)
	go func() {
		defer m.clears.Done()
		defer free()
		defer hold.Stop()
		for left := 0; slices.Contains(m.remembered()[worker], id); { // forgotten once the worker is removed
			gone, said, err := m.removeLeft(worker, id, closed)
			if gone {
				m.forget(worker, id)
				return
			}
			if err == nil {
				if left++; left == leftTries {
					slog.Warn("what a capacity test left on a worker couldn't be removed", "worker", name(worker),
						"folder", "~/"+workers.CapacityDir+"/"+id, "said", said)
					return
				}
			}
			select {
			case <-closed:
				return
			case <-time.After(or(m.RetryEvery, retryEvery)):
			}
		}
	}()
}

// removeLeft has the worker remove what the test id left there; gone once it says nothing is. closed cuts it short.
func (m *Manager) removeLeft(worker, id string, closed <-chan struct{}) (gone bool, said string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), guardEnd)
	defer cancel()
	go func() {
		select {
		case <-closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	said, err = m.sh(ctx, worker, workers.CapacityCleanScript(id), nil, func(l string) { gone = gone || l == workers.CapacityClean })
	return gone, said, err
}

// Recover removes what the tests an earlier code-factory was running left on the workers, each kept from jobs until that
// is done (clear). known says whether a worker is still in the config. It is called before anything starts on a worker.
func (m *Manager) Recover(known func(worker string) bool) {
	for worker, ids := range m.remembered() {
		if !known(worker) {
			m.forget(worker, ids...)
			continue
		}
		release, err := m.Hold(worker)
		if err != nil {
			release = func() {}
		}
		var left sync.WaitGroup
		left.Add(len(ids))
		for _, id := range ids {
			m.clear(worker, id, left.Done)
		}
		go func() {
			left.Wait()
			release()
			m.released(worker)
		}()
	}
}

// remembered are the tests that aren't known to be gone from their workers, by worker.
func (m *Manager) remembered() map[string][]string {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	return m.load()
}

func (m *Manager) load() map[string][]string {
	out := map[string][]string{}
	b, err := os.ReadFile(filepath.Join(m.Dir, file))
	if errors.Is(err, os.ErrNotExist) {
		return out
	}
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		slog.Error("reading which capacity tests aren't known to be gone", "error", err.Error())
		return map[string][]string{}
	}
	return out
}

func (m *Manager) remember(worker, id string) error {
	return m.edit(func(all map[string][]string) { all[worker] = append(all[worker], id) })
}

func (m *Manager) forget(worker string, ids ...string) {
	err := m.edit(func(all map[string][]string) {
		all[worker] = slices.DeleteFunc(all[worker], func(id string) bool { return slices.Contains(ids, id) })
		if len(all[worker]) == 0 {
			delete(all, worker)
		}
	})
	if err != nil {
		slog.Error("forgetting a capacity test that is gone", "worker", name(worker), "error", err.Error())
	}
}

func (m *Manager) edit(change func(all map[string][]string)) error {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	all := m.load()
	change(all)
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	name := filepath.Join(m.Dir, file)
	if err := os.WriteFile(name+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(name+".new", name)
}
