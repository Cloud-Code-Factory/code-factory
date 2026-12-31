package workers

import (
	"sync"
	"time"
)

// Between tries to give a Sprite another keep-awake token, the wait grows from firstRenewal, doubled each time, to
// lastRenewal.
const (
	firstRenewal = 2 * time.Minute
	lastRenewal  = time.Hour
	// renewalShows is how long after a Sprite was given a token its refused mark is that token's: a mark before that may be
	// the old one's, from a hold still under way. The loop leaves the new one's only after holdRefusedAfter holds, one each
	// HoldEvery.
	renewalShows = HoldEvery + 30*time.Second
	// renewalHolds is how long after a try the mark must stay away for the token there to count as one that works.
	// It is longer than the loop takes to mark one that doesn't.
	renewalHolds = (holdRefusedAfter + 2) * HoldEvery
)

// HoldRenewals is when each Sprite whose jobs run with a refused keep-awake token (HoldRefusedFile) is given another, and
// whether that has failed. The caller says what each read of a Sprite with jobs found (Read) and gives the token
// (SSH.HoldAwake). Its zero value is ready to use; a nil one renews nothing.
type HoldRenewals struct {
	Now func() time.Time // the clock; nil: time.Now

	mu sync.Mutex
	m  map[string]*holdRenewal
}

// holdRenewal is one Sprite's tries since its token was last seen to work.
type holdRenewal struct {
	trying  bool          // one is under way
	tried   time.Time     // when the last one ended
	wait    time.Duration // from then to the next
	now     bool          // the next is due at once, whatever the wait (Retry)
	gave    bool          // the last one gave a token, which hasn't been seen refused
	failing bool          // none could be given, or the one given was refused too
}

// since says whether d has passed since the last try, or the clock was set back.
func (st *holdRenewal) since(now time.Time, d time.Duration) bool {
	age := now.Sub(st.tried)
	return age < 0 || age >= d
}

func (h *HoldRenewals) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now().Round(0) // the wall clock: the monotonic one stops while a Mac sleeps
}

// Read takes in whether the Sprite alias, which has jobs, had its token marked refused as just read. When it is due
// another token, tried isn't nil: the caller gives it one, then calls tried with how that went. No other is due meanwhile.
func (h *HoldRenewals) Read(alias string, refused bool) (tried func(error)) {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.m[alias]
	if st == nil {
		if !refused {
			return nil
		}
		st = &holdRenewal{}
		if h.m == nil {
			h.m = map[string]*holdRenewal{}
		}
		h.m[alias] = st
	}
	if st.trying {
		return nil
	}
	if st.wait > 0 { // tried before
		now := h.now()
		if !refused {
			if st.since(now, renewalHolds) {
				delete(h.m, alias)
			}
			return nil
		}
		if st.since(now, renewalShows) {
			st.failing, st.gave = true, false
		}
		if !st.now && !st.since(now, st.wait) {
			return nil
		}
	}
	st.trying = true
	return func(err error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		st.trying, st.now, st.gave, st.tried = false, false, err == nil, h.now()
		st.wait = min(max(2*st.wait, firstRenewal), lastRenewal)
		st.failing = st.failing || err != nil
	}
}

// Failing says whether the Sprite alias has a refused token that no new one has replaced: none could be given, or
// the new one was refused too. A new one not refused in renewalHolds has, also when the Sprite's jobs ended meanwhile, so
// that nothing reads it any more.
func (h *HoldRenewals) Failing(alias string) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.m[alias]
	return st != nil && st.failing && !(st.gave && st.since(h.now(), renewalHolds))
}

// Retry has a token of the Sprite alias that is still refused replaced at its jobs' next read, whatever the wait has grown
// to: its token source seems able to give one now, as once the operator has signed in to fly. That it seems so proves
// nothing, so the Sprite is still Failing until a token works, and the wait goes on growing.
func (h *HoldRenewals) Retry(alias string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if st := h.m[alias]; st != nil && st.failing {
		st.now = true
	}
}

// Forget drops what is known of the worker alias: it was removed.
func (h *HoldRenewals) Forget(alias string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.m, alias)
}
