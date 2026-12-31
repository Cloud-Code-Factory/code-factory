package jobs

import (
	"maps"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// A session whose screen can't be read is not responding (GLOSSARY.md): nothing is decided on it, and the console marks
// its job or terminal, with when its screen was last read, until a read works. Kept in memory only.

// screenReads is what the reads of each session's screen found, by the pane it runs in. Its zero value is ready to use.
type screenReads struct {
	mu sync.Mutex
	m  map[paneKey]screenRead
}

// paneKey is one session's pane: a job that is resumed has another.
type paneKey struct{ owner, pane string }

type screenRead struct {
	last    time.Time // when it was last read; zero: never since code-factory started
	failing time.Time // the first of the reads that failed since; zero: the last one worked
	marked  bool      // it is the session that doesn't respond, not the worker it is on
}

func keyOf(w window.Window) paneKey { return paneKey{w.Owner, w.Pane} }

// unread is whether the last read of w's screen failed, whatever the reason.
func (r *screenReads) unread(w window.Window) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.m[keyOf(w)].failing.IsZero()
}

// keep drops what is known of every pane but those of ws that are open.
func (r *screenReads) keep(ws []window.Window) {
	open := map[paneKey]bool{}
	for _, w := range ws {
		if w.Open() {
			open[keyOf(w)] = true
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.m, func(k paneKey, _ screenRead) bool { return !open[k] })
}

// noteRead notes that w's screen was read just now, or that it couldn't be. On a worker a read that failed may be the
// worker's doing, which has its own message (Away): the session is marked only when the worker has answered something
// else since a read before this one failed, and hasn't dropped off meanwhile.
func (m *Manager) noteRead(w window.Window, ok bool) {
	r, now := &m.screens, time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[paneKey]screenRead{}
	}
	was := r.m[keyOf(w)]
	switch {
	case ok:
		was = screenRead{last: now}
	case was.failing.IsZero() || w.Worker != "" && m.Reach.CameBack(w.Worker, was.failing):
		was.failing, was.marked = now, w.Worker == ""
	default:
		was.marked = was.marked || m.WorkerReachable(w.Worker) && m.Reach.Answered(w.Worker, was.failing)
	}
	r.m[keyOf(w)] = was
}

// NotResponding is whether w's session is marked as not responding, and when its screen was last read: zero when it
// wasn't since code-factory started. Never for a window that isn't open, nor for one whose worker can't be reached.
func (m *Manager) NotResponding(w window.Window) (lastRead time.Time, is bool) {
	if _, away := m.Away(w); away || !w.Open() {
		return time.Time{}, false
	}
	m.screens.mu.Lock()
	defer m.screens.mu.Unlock()
	r := m.screens.m[keyOf(w)]
	if !r.marked || w.Worker != "" && m.Reach.CameBack(w.Worker, r.failing) {
		return time.Time{}, false
	}
	return r.last, true
}
