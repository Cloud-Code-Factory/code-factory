package term

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Twenty terminals watching copy mode cost one tmux call per tick, not twenty; once the last has gone, the poll stops
// and is marked not running, and a later watcher starts it again.
func TestModesShareOnePoll(t *testing.T) {
	var calls atomic.Int64
	m := newModes(func(context.Context) (map[string]bool, error) {
		n := calls.Add(1)
		return map[string]bool{"%1": n%2 == 0}, nil
	})
	m.interval = 5 * time.Millisecond

	const n = 20
	chans := make([]<-chan map[string]bool, n)
	cancels := make([]func(), n)
	for i := range n {
		chans[i], cancels[i] = m.subscribe()
	}
	for i, ch := range chans { // each hears the polls, twice over
		for range 2 {
			select {
			case got := <-ch:
				if _, ok := got["%1"]; !ok {
					t.Fatalf("subscriber %d got %v", i, got)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("subscriber %d heard nothing", i)
			}
		}
	}
	time.Sleep(50 * time.Millisecond)
	before := calls.Load()
	// Ten ticks of 5ms: about 10 calls for all twenty, nowhere near twenty a tick.
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load() - before; got > 15 || got == 0 {
		t.Errorf("%d tmux calls in 50ms at 5ms a tick with %d watchers, want one a tick", got, n)
	}

	for _, cancel := range cancels {
		cancel()
	}
	if m.isRunning() {
		t.Error("still marked running with no watchers")
	}
	time.Sleep(20 * time.Millisecond) // a poll under way may finish
	stopped := calls.Load()
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != stopped {
		t.Errorf("%d tmux calls after the last watcher left", got-stopped)
	}

	ch, cancel := m.subscribe()
	defer cancel()
	if !m.isRunning() {
		t.Error("a new watcher didn't start the poll again")
	}
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("a new watcher heard nothing")
	}
}

// A slow reader never holds up the poll: it has at most one answer waiting, the newest.
func TestModesKeepOnlyTheNewestForASlowReader(t *testing.T) {
	var calls atomic.Int64
	m := newModes(func(context.Context) (map[string]bool, error) {
		return map[string]bool{"%1": calls.Add(1) > 5}, nil
	})
	m.interval = 2 * time.Millisecond
	slow, cancelSlow := m.subscribe()
	defer cancelSlow()
	fast, cancelFast := m.subscribe()
	defer cancelFast()
	for calls.Load() < 10 { // the fast reader keeps up while the slow one reads nothing
		select {
		case <-fast:
		case <-time.After(2 * time.Second):
			t.Fatal("the poll was held up")
		}
	}
	if got := <-slow; !got["%1"] {
		t.Errorf("the slow reader got an old answer: %v", got)
	}
}

// While tmux fails, the poll waits twice as long each time, up to the cap, and tells nobody; the first answer brings
// it back to the base interval.
func TestModesBackOffWhileFailing(t *testing.T) {
	var mu sync.Mutex
	var waits []time.Duration
	fails := 5
	var calls atomic.Int64
	m := newModes(func(context.Context) (map[string]bool, error) {
		if calls.Add(1) <= int64(fails) {
			return nil, errors.New("tmux is busy")
		}
		return map[string]bool{"%1": true}, nil
	})
	m.interval = time.Millisecond
	m.maxWait = 8 * time.Millisecond
	m.after = func(d time.Duration) <-chan time.Time {
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
		return time.After(time.Microsecond)
	}
	ch, cancel := m.subscribe()
	for calls.Load() < int64(fails)+3 {
		select {
		case got := <-ch:
			if !got["%1"] {
				t.Fatalf("got %v", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no answer after tmux recovered")
		}
	}
	cancel()
	mu.Lock()
	defer mu.Unlock()
	ms := time.Millisecond
	// The first poll goes at once; each failure doubles the wait from the base interval, up to the cap.
	want := []time.Duration{2 * ms, 4 * ms, 8 * ms, 8 * ms, 8 * ms, ms, ms}
	if len(waits) < len(want) {
		t.Fatalf("waits %v, want at least %v", waits, want)
	}
	for i, w := range want {
		if waits[i] != w {
			t.Fatalf("waits %v, want %v first", waits, want)
		}
	}
}

// The first poll doesn't wait for an interval: a terminal opened on a pane already in copy mode hears so at once.
func TestModesPollAtOnce(t *testing.T) {
	m := newModes(func(context.Context) (map[string]bool, error) {
		return map[string]bool{"%1": true}, nil
	})
	m.after = func(time.Duration) <-chan time.Time { return nil } // no wait ever ends
	ch, cancel := m.subscribe()
	defer cancel()
	select {
	case got := <-ch:
		if !got["%1"] {
			t.Errorf("got %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the first answer waited for an interval")
	}
}

// The cap is never below the base interval.
func TestModesCapNeverBelowTheInterval(t *testing.T) {
	m := newModes(nil)
	m.interval = 10 * time.Second
	if got := m.backoff(m.interval); got != 10*time.Second {
		t.Errorf("backoff from 10s with an 8s cap: %v, want 10s", got)
	}
	m = newModes(nil)
	if m.interval != 500*time.Millisecond || m.maxWait != 8*time.Second {
		t.Errorf("defaults %v and %v, want 500ms and 8s", m.interval, m.maxWait)
	}
}
