// Package slowness decides when the Mac is slow (GLOSSARY.md, Slow Mac): it is told of every tmux call on the Mac, and
// is asked by whatever does less, or says so, meanwhile. It is kept in memory only: a Mac isn't slow until it is seen to
// be.
package slowness

import (
	"log/slog"
	"sync"
	"time"
)

const (
	usualLate     = 5 * time.Second
	usualRecovery = time.Minute
	slowAfter     = 2 // the late calls in a row that make the Mac slow
)

// Mac is how slow the Mac is, from its tmux calls: slow after 2 late ones in a row, until a minute has passed in which
// every call was in time. A nil *Mac, as a worker's tmux has, counts nothing and is never slow.
type Mac struct {
	Late     time.Duration // a call that takes longer is late; 0: 5 seconds
	Recovery time.Duration // how long every call must be in time for a slow Mac to recover; 0: a minute

	mu       sync.Mutex
	row      int       // the late calls since the last one in time
	waiting  int       // the late calls that haven't ended yet
	lastLate time.Time // when a call last became late, or ended late
	slow     bool
	since    time.Time // when it became slow
	changed  func()    // OnChange's
}

func or(d, usual time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return usual
}

// Slow is whether the Mac is slow now.
func (m *Mac) Slow() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.slow
}

// OnChange has changed called each time the Mac becomes slow or recovers, once Slow says so. It is called as a tmux call
// ends or turns late, so it must be quick and make none itself.
func (m *Mac) OnChange(changed func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changed = changed
}

// Begin counts a tmux call on the Mac that starts now. It is late as soon as its time is up, still waiting or not. ended
// must be called once, when the call is over: answered is whether tmux answered it, with an error or not. One given up
// sooner than it would be late says nothing of the Mac.
func (m *Mac) Begin() (ended func(answered bool)) {
	if m == nil {
		return func(bool) {}
	}
	var late, over bool // m.mu is held for both
	timer := time.AfterFunc(or(m.Late, usualLate), func() {
		m.mu.Lock()
		if over {
			m.mu.Unlock()
			return
		}
		late = true
		m.waiting++
		m.row++
		m.lastLate = time.Now()
		became := !m.slow && m.row >= slowAfter
		if became {
			m.slow, m.since = true, m.lastLate
		}
		changed := m.changed
		m.mu.Unlock()
		if became {
			slog.Warn("the Mac is slow: its tmux answers late")
			if changed != nil {
				changed()
			}
		}
	})
	return func(answered bool) {
		timer.Stop()
		m.mu.Lock()
		over = true
		now := time.Now()
		if late {
			m.waiting--
			m.lastLate = now
		} else if answered {
			m.row = 0
		}
		recovered := m.slow && !late && answered && m.waiting == 0 && now.Sub(m.lastLate) >= or(m.Recovery, usualRecovery)
		if recovered {
			m.slow = false
		}
		took, changed := now.Sub(m.since), m.changed
		m.mu.Unlock()
		if recovered {
			slog.Info("the Mac is no longer slow", "after", took.Round(time.Second))
			if changed != nil {
				changed()
			}
		}
	}
}
