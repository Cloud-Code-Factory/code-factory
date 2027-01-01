package github

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	// kept is how long gh's sign-in and login are kept before they are looked up again, and retry how soon after a lookup
	// that failed while the last one known stands in for it.
	kept  = time.Hour
	retry = time.Minute
	// lookupTimeout is the longest a lookup may take, and staleTimeout the longest a read waits for one when the last one
	// known can be used.
	lookupTimeout = 2 * time.Minute
	staleTimeout  = 15 * time.Second
)

// memory keeps what read looks up, gh's sign-in or its login. Calls to get that need a lookup at the same moment share one.
type memory[T comparable] struct {
	read func(ctx context.Context) (T, error)
	warn func(err error, lastUsed bool) // logs that a lookup failed, and whether the last one known is used
	// finish lets a lookup nobody waits for any more run to its end.
	finish bool

	mu       sync.Mutex
	last     T          // the last one known; zero for none
	from     int        // the number of the lookup it is from
	begun    int        // the lookups begun so far, which numbers them
	due      time.Time  // when it is looked up again
	warned   bool       // a lookup failed and that was logged; none has worked since
	underWay *lookup[T] // the lookup a get that needs one waits for; nil: it starts one
}

type lookup[T comparable] struct {
	number  int
	done    chan struct{} // closed once found and err are set
	found   T
	err     error
	waiting int                // the calls to get waiting for it, under memory.mu
	cancel  context.CancelFunc // stops it, once nobody waits
}

func (m *memory[T]) get(ctx context.Context) (T, error) {
	v, _, err := m.getFrom(ctx)
	return v, err
}

// known is the last one known, zero for none, however old: it looks nothing up.
func (m *memory[T]) known() T {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// getFrom is get, and the number of the lookup that the answer is from, for again.
func (m *memory[T]) getFrom(ctx context.Context) (T, int, error) {
	var none T
	m.mu.Lock()
	if m.last != none && time.Now().Before(m.due) {
		defer m.mu.Unlock()
		return m.last, m.from, nil
	}
	l := m.underWay
	if l == nil {
		l = m.start(ctx)
	}
	l.waiting++
	if m.last != none {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, staleTimeout)
		defer cancel()
	}
	m.mu.Unlock()

	var gaveUp error
	select {
	case <-l.done:
	case <-ctx.Done():
		gaveUp = fmt.Errorf("asking gh how it is signed in: %w", ctx.Err())
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	l.waiting--
	err := gaveUp
	if gaveUp == nil {
		if l.err == nil {
			return l.found, l.number, nil
		}
		err = l.err
	} else if m.underWay == l {
		if errors.Is(gaveUp, context.DeadlineExceeded) { // not a caller that went away
			m.failed(gaveUp)
		}
		if l.waiting == 0 && !m.finish {
			m.underWay = nil
		}
	}
	if l.waiting == 0 && !m.finish {
		l.cancel()
	}
	if m.last != none {
		return m.last, m.from, nil
	}
	return none, 0, err
}

// start starts a lookup, which goes on after ctx ends for the others that wait for it. m.mu is held.
func (m *memory[T]) start(ctx context.Context) *lookup[T] {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupTimeout)
	m.begun++
	l := &lookup[T]{number: m.begun, done: make(chan struct{}), cancel: cancel}
	m.underWay = l
	go func() {
		defer cancel()
		found, err := m.read(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		l.found, l.err = found, err
		close(l.done)
		if m.underWay != l {
			return // abandoned, or begun before a Refresh: it says nothing of how gh is signed in now
		}
		m.underWay = nil
		if err != nil {
			m.failed(err)
			return
		}
		m.last, m.from, m.due, m.warned = found, l.number, time.Now().Add(kept), false
	}()
	return l
}

// failed notes that a lookup failed: the last one known stays in use, unless GitHub refused the sign-in. m.mu is held.
func (m *memory[T]) failed(err error) {
	var none T
	if isRefused(err) {
		m.last = none
	}
	m.due = time.Now().Add(retry)
	if !m.warned {
		m.warned = true
		m.warn(err, m.last != none)
	}
}

// lost is a lookup that couldn't even begin: none is known now.
func (m *memory[T]) lost(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none T
	m.last = none
	m.failed(err)
}

// keepIf forgets the last one known unless ok.
func (m *memory[T]) keepIf(ok func(T) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none T
	if m.last != none && !ok(m.last) {
		m.last = none
	}
}

// again is getFrom for a caller whose request was refused with what lookup number from gave: it looks up again, unless a
// later lookup has answered already.
func (m *memory[T]) again(ctx context.Context, from int) (T, int, error) {
	m.mu.Lock()
	if m.from == from {
		m.due = time.Time{}
	}
	m.mu.Unlock()
	return m.getFrom(ctx)
}

// expire has the next get look it up again, or wait for the lookup under way.
func (m *memory[T]) expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.due = time.Time{}
}

// forgetLookup is expire, but the next get doesn't make do with a lookup already under way.
func (m *memory[T]) forgetLookup() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.due, m.underWay = time.Time{}, nil
}
