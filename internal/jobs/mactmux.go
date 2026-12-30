package jobs

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/slowness"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// A read of the console's state never waits on the Mac's tmux, which can take seconds to answer on a busy Mac, or hang:
// what it shows of it was read in the background (WatchMacTmux). What code-factory itself does to the windows is in it
// at once (macTmux.ended; a window it opened is known by its owner's entry in the state file).

// macTmux is what was last read of the Mac's tmux. Every listing of code-factory's windows there made for the blank
// terminals or the unknown windows keeps its answer here (macWindows), a background read's or not.
type macTmux struct {
	mu      sync.Mutex
	begun   int            // the listings of the windows begun so far, which numbers them
	noted   int            // the listing windows and err are from
	windows []tmux.Window  // code-factory's windows
	err     error          // why they couldn't be read, by the last listing
	ended   map[string]int // the windows code-factory ended, by id, each with the last listing begun by then
	pids    map[string]int // every live pane's root process
	asks    chan chan struct{}
}

// errMacUnread is the Mac's windows before they were first read.
var errMacUnread = errors.New("the Mac's tmux hasn't been read yet")

// begin numbers a listing of the windows about to be made.
func (c *macTmux) begin() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.begun++
	return c.begun
}

// note keeps what listing n found, unless one begun after it has answered already. A window code-factory ended since it
// began is left out: it may have been read as the window went.
func (c *macTmux) note(n int, ws []tmux.Window, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n < c.noted {
		return
	}
	maps.DeleteFunc(c.ended, func(_ string, begun int) bool { return begun < n })
	c.noted, c.err = n, err
	c.windows = slices.DeleteFunc(slices.Clone(ws), func(w tmux.Window) bool { _, ended := c.ended[w.ID]; return ended })
}

// forget leaves the window id out, now that code-factory has ended it, and out of the listings under way.
func (c *macTmux) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended == nil {
		c.ended = map[string]int{}
	}
	c.ended[id] = c.begun
	c.windows = slices.DeleteFunc(slices.Clone(c.windows), func(w tmux.Window) bool { return w.ID == id })
}

// last is the windows as last read, or why they couldn't be.
func (c *macTmux) last() ([]tmux.Window, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.noted == 0 {
		return nil, errMacUnread
	}
	return c.windows, c.err
}

// asked is where AskMacTmux asks WatchMacTmux for a read; each ask is closed once it has been made.
func (c *macTmux) asked() chan chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.asks == nil {
		c.asks = make(chan chan struct{})
	}
	return c.asks
}

// macWindows lists code-factory's windows on the Mac now, waiting on its tmux, and keeps the answer for the state reads.
func (m *Manager) macWindows(ctx context.Context) ([]tmux.Window, error) {
	n := m.mac.begin()
	ws, err := m.Tmux.Windows(ctx, sessions.TmuxSession)
	if err == nil || ctx.Err() == nil { // a caller that gave up says nothing of tmux
		m.mac.note(n, ws, err)
	}
	return ws, err
}

// WatchMacTmux reads the Mac's tmux for the state reads (ReadMacTmux) until ctx ends: at once, then every so long after
// the last read was over, less often while the Mac answers late (slowness.Pace), and when AskMacTmux asks.
func (m *Manager) WatchMacTmux(ctx context.Context, every time.Duration) {
	pace := m.macPace(every)
	defer pace.Stop()
	asked := m.mac.asked()
	var done chan struct{}
	for {
		m.ReadMacTmux(ctx)
		if done != nil {
			close(done)
			done = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-pace.Next():
		case done = <-asked:
		}
	}
}

// AskMacTmux has WatchMacTmux read the Mac's tmux now, and returns once it has, or after atMost: a tmux that is slow
// mustn't hold the caller up.
func (m *Manager) AskMacTmux(atMost time.Duration) {
	late := time.NewTimer(atMost)
	defer late.Stop()
	done := make(chan struct{})
	select {
	case m.mac.asked() <- done:
	case <-late.C:
		return
	}
	select {
	case <-done:
	case <-late.C:
	}
}

// ReadMacTmux reads what the state shows of the Mac's tmux: code-factory's windows, which also says which blank terminals
// have ended (they come off the list, stillRunning), and, while a job or terminal runs there, the panes' process ids. What
// can't be read leaves the terminals on the list, and the process ids as they were. When the windows' read times out, the
// process ids aren't asked for.
func (m *Manager) ReadMacTmux(ctx context.Context) {
	// The terminals before the windows: one opened after the windows were read isn't among them.
	open := slices.DeleteFunc(m.openTerminals(), func(t state.Terminal) bool { return t.Worker != "" })
	ws, err := m.macWindows(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return
	}
	if err == nil {
		m.dropInBackground(ctx, open, ws)
	}
	if len(window.InUse(m.Store.Jobs(), m.Store.Terminals(), "")) == 0 {
		return
	}
	pids, err := m.Tmux.PanePIDs(ctx)
	if err != nil {
		return
	}
	m.mac.mu.Lock()
	defer m.mac.mu.Unlock()
	m.mac.pids = pids
}

// dropInBackground is stillRunning for the background read, which removing a worktree mustn't hold up: those of open that
// have ended are off the state at once (noteEnded), and dropped on their own. One noted already is being dropped.
func (m *Manager) dropInBackground(ctx context.Context, open []state.Terminal, ws []tmux.Window) {
	_, gone := whichRun(open, ws)
	gone = slices.DeleteFunc(gone, func(t state.Terminal) bool { return !m.noteEnded(t) })
	if len(gone) > 0 {
		go m.dropAll(ctx, gone)
	}
}

// MacSlow is whether the Mac is slow now, as its tmux calls show.
func (m *Manager) MacSlow() bool { return m.Tmux != nil && m.Tmux.Mac.Slow() }

// macPace is the pace of a read of the Mac's tmux made every so often.
func (m *Manager) macPace(every time.Duration) *slowness.Pace {
	var mac *slowness.Mac
	if m.Tmux != nil {
		mac = m.Tmux.Mac
	}
	return mac.Pace(every)
}

// MacPanePIDs is every live pane on the Mac's tmux server with its root process's pid, as last read (ReadMacTmux).
func (m *Manager) MacPanePIDs() map[string]int {
	m.mac.mu.Lock()
	defer m.mac.mu.Unlock()
	return m.mac.pids
}
