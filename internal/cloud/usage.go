package cloud

import (
	"context"
	"sync"
	"time"
)

const (
	// usageEvery is how long after one read of the usage the next is due.
	usageEvery = 5 * time.Minute
	// usageKept is how long after it was read the usage stands, while no read succeeds.
	usageKept = time.Hour
)

// Usage is what each of the account's cloud workers has used this month, as last read from Code Factory Cloud: in memory
// only, and only for the sign-in it was read with. Asking for it never reads it, nor waits for a read under way.
type Usage struct {
	// Client is Code Factory Cloud's client now; it returns nil when there is none here.
	Client func() *Client
	Now    func() time.Time // nil: time.Now

	mu sync.Mutex
	// The last read that succeeded: when, with which token, which of the reads it was, and each worker's usage by its ID.
	at    time.Time
	tok   string
	read  int
	cents map[string]int64
	// The last read started, whether it succeeded or not.
	reads    int
	tried    time.Time
	triedTok string
}

// Read reads the usage of every cloud worker, with one call. One that fails leaves the last values as they were, unless
// it finds the sign-in ended.
func (u *Usage) Read(ctx context.Context) error {
	c, tok := u.signIn()
	if c == nil {
		return errSignedOut
	}
	now := u.now()
	u.mu.Lock()
	u.reads++
	n := u.reads
	u.tried, u.triedTok = now, tok
	u.mu.Unlock()
	list, err := c.workersOf(ctx, tok)
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		if Is(err, CodeSignedOut) && u.tok == tok {
			u.tok, u.cents = "", nil
		}
		return err
	}
	if n < u.read {
		return nil // a read started later has answered already
	}
	u.at, u.tok, u.read, u.cents = now, tok, n, make(map[string]int64, len(list))
	for _, w := range list {
		u.cents[w.ID] = w.UsageCents
	}
	return nil
}

// Cents is each cloud worker's usage this month, in US cents, by its ID at Code Factory Cloud: a worker whose usage isn't
// known isn't in it. The map isn't changed afterwards, and isn't the caller's to change.
func (u *Usage) Cents() map[string]int64 {
	_, tok := u.signIn()
	now := u.now()
	u.mu.Lock()
	defer u.mu.Unlock()
	if tok != u.tok && u.tok != "" {
		u.triedTok = "" // due at once, in case the token only couldn't be read just now
	}
	if tok != u.tok || now.Sub(u.at) > usageKept {
		u.tok, u.cents = "", nil
	}
	return u.cents
}

// Due is whether to read the usage now: usageEvery after the last read, whoever asked for it and however it ended, or at
// once when there was none with this sign-in. Never while signed out.
func (u *Usage) Due() bool {
	c, tok := u.signIn()
	if c == nil {
		return false
	}
	now := u.now()
	u.mu.Lock()
	defer u.mu.Unlock()
	since := now.Sub(u.tried)
	return tok != u.triedTok || since >= usageEvery || since < 0 // the clock was set back
}

// signIn is the client and its token now; nil and "" while signed out.
func (u *Usage) signIn() (*Client, string) {
	c := u.Client()
	if c == nil {
		return nil, ""
	}
	tok, err := c.token()
	if err != nil {
		return nil, ""
	}
	return c, tok
}

// now is the wall clock's time: Go's monotonic clock stands still while the Mac sleeps, so by it old usage would last.
func (u *Usage) now() time.Time {
	now := time.Now
	if u.Now != nil {
		now = u.Now
	}
	return now().Round(0)
}
