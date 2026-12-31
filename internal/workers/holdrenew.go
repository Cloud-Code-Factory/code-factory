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
	// renewalShows is how long after a Sprite was given a token its refused mark is that token's: by then the hold loop,
	// which looks every HoldEvery, has tried it. A mark before that may be the old token's, from a hold still under way.
	renewalShows = HoldEvery + 30*time.Second
	// renewalHolds is how long after a try the mark must stay away for the token there to count as one that works.
	renewalHolds = 3 * time.Minute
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
	failing bool          // none could be given, or the one given was refused too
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
		age := h.now().Sub(st.tried)
		since := func(d time.Duration) bool { return age < 0 || age >= d } // below 0, the clock was set back
		if !refused {
			if since(renewalHolds) {
				delete(h.m, alias)
			}
			return nil
		}
		if since(renewalShows) {
			st.failing = true
		}
		if !since(st.wait) {
			return nil
		}
	}
	st.trying = true
	return func(err error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		st.trying, st.tried = false, h.now()
		st.wait = min(max(2*st.wait, firstRenewal), lastRenewal)
		st.failing = st.failing || err != nil
	}
}

// Failing says whether the Sprite alias has a refused token that no new one has replaced: none could be given, or
// the new one was refused too.
func (h *HoldRenewals) Failing(alias string) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.m[alias]
	return st != nil && st.failing
}

// Retry drops the trouble of the Sprite alias, whose token source seems able to give it a token now, as once the operator
// has signed in to fly: a token still refused is replaced at its jobs' next read, whatever the wait had grown to. A
// renewal under way goes on.
func (h *HoldRenewals) Retry(alias string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if st := h.m[alias]; st != nil && st.failing && !st.trying {
		delete(h.m, alias)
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
