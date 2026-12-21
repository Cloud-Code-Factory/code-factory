package term

import (
	"context"
	"sync"
	"time"
)

// modes is one poll of tmux's copy-mode state, shared by every open terminal: it asks tmux which panes are in a mode
// every interval, only while someone is watching, and hands each watcher the whole answer.
type modes struct {
	poll     func(context.Context) (map[string]bool, error)
	interval time.Duration                        // between polls while tmux answers
	maxWait  time.Duration                        // the longest wait while tmux keeps failing
	after    func(time.Duration) <-chan time.Time // time.After; tests see the waits through it

	mu      sync.Mutex
	watch   map[chan map[string]bool]struct{}
	running bool
	stop    chan struct{} // closed to stop the poll that is running
}

func newModes(poll func(context.Context) (map[string]bool, error)) *modes {
	return &modes{
		poll:     poll,
		interval: 500 * time.Millisecond,
		maxWait:  8 * time.Second,
		after:    time.After,
		watch:    map[chan map[string]bool]struct{}{},
	}
}

// subscribe starts watching: each answer arrives on the channel, which holds only the newest one not yet read. The
// first watcher starts the poll; cancel stops watching, and the last to stop stops the poll.
func (m *modes) subscribe() (<-chan map[string]bool, func()) {
	ch := make(chan map[string]bool, 1)
	m.mu.Lock()
	m.watch[ch] = struct{}{}
	if !m.running {
		m.running = true
		m.stop = make(chan struct{})
		go m.run(m.stop)
	}
	m.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			delete(m.watch, ch)
			if len(m.watch) == 0 && m.running {
				close(m.stop)
				m.running = false
			}
		})
	}
}

func (m *modes) isRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// backoff is the wait after a failed poll that followed a wait of d: twice d, at most the cap, which is never below the
// interval.
func (m *modes) backoff(d time.Duration) time.Duration {
	limit := max(m.maxWait, m.interval)
	return min(2*d, limit)
}

// run polls, at once and then after each wait, until stop closes.
func (m *modes) run(stop chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-stop
		cancel()
	}()
	// The first poll goes at once, so a terminal opened on a pane already in copy mode hears so straight away.
	wait := m.interval
	for {
		select {
		case <-stop:
			return
		default:
		}
		if answer, err := m.poll(ctx); err != nil {
			wait = m.backoff(wait)
		} else {
			wait = m.interval
			m.deliver(stop, answer)
		}
		select {
		case <-stop:
			return
		case <-m.after(wait):
		}
	}
}

// deliver hands answer to every watcher without blocking: one that hasn't read the last answer gets this one instead.
func (m *modes) deliver(stop chan struct{}, answer map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-stop:
		return // stopped while polling: these watchers belong to another poll now
	default:
	}
	for ch := range m.watch {
		select {
		case <-ch: // drop the stale answer
		default:
		}
		select {
		case ch <- answer:
		default:
		}
	}
}
