package tracker

import (
	"context"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Cache keeps each repo's last queue read, so looking at a queue doesn't reach GitHub: it is read again on the
// refresh, and after a change code-factory makes to it (a claim, a release, a skip, a repo's settings). The zero
// Cache is empty and ready.
type Cache struct {
	mu   sync.Mutex
	seq  uint64
	last map[string]cached // by repo name
	// forgot is the seq at which each repo was last forgotten: a read started before it isn't kept.
	forgot map[string]uint64
	// reading is how many reads of each repo are under way, counting only those started since it was last forgotten.
	reading map[string]int
	// Read reads a queue from GitHub; nil is the package's Read. Tests set it, and PeekTimeout (0 is
	// firstReadTimeout).
	Read        func(ctx context.Context, r config.Repo, skipped []int) (Queue, error)
	PeekTimeout time.Duration
}

// firstReadTimeout is the longest a read Peek starts may take; one cut short isn't kept, and the next Peek starts
// another.
const firstReadTimeout = 5 * time.Minute

type cached struct {
	seq uint64 // the read's start: a slower, older read never replaces a newer one
	q   Queue
	err error
}

// Get is repo's last queue read, or a read now when there is none yet.
func (c *Cache) Get(ctx context.Context, r config.Repo, skipped []int) (Queue, error) {
	c.mu.Lock()
	e, ok := c.last[r.Name]
	c.mu.Unlock()
	if ok {
		return e.q, e.err
	}
	return c.Refresh(ctx, r, skipped)
}

// Last is repo's last queue read and its error, and read is false when there is none: it never reads, nor starts a read.
func (c *Cache) Last(repo string) (q Queue, read bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.last[repo]
	return e.q, ok, e.err
}

// Peek is repo's last queue read, without waiting on GitHub: read is false when there is none yet, and a read is
// then under way, this call's or one already started (which this call doesn't start again). The read Peek starts
// isn't tied to ctx's end, only to its values.
func (c *Cache) Peek(ctx context.Context, r config.Repo, skipped []int) (q Queue, read bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.last[r.Name]; ok {
		return e.q, true, e.err
	}
	if c.reading[r.Name] == 0 {
		seq := c.start(r.Name)
		go func() {
			// A read that never ends would leave the repo being read for good: none would start again.
			timeout := c.PeekTimeout
			if timeout == 0 {
				timeout = firstReadTimeout
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
			defer cancel()
			c.read(ctx, r, skipped, seq)
		}()
	}
	return Queue{}, false, nil
}

// Refresh reads repo's queue from GitHub now, keeps it, and returns it. A read cut short by ctx isn't kept.
func (c *Cache) Refresh(ctx context.Context, r config.Repo, skipped []int) (Queue, error) {
	c.mu.Lock()
	seq := c.start(r.Name)
	c.mu.Unlock()
	return c.read(ctx, r, skipped, seq)
}

// start counts a read of repo as under way and returns its seq. c.mu is held.
func (c *Cache) start(repo string) uint64 {
	c.seq++
	if c.reading == nil {
		c.reading = map[string]int{}
	}
	c.reading[repo]++
	return c.seq
}

// read reads repo's queue for the read start numbered seq, and keeps it unless a newer read or a Forget came since.
func (c *Cache) read(ctx context.Context, r config.Repo, skipped []int, seq uint64) (Queue, error) {
	readQueue := c.Read
	if readQueue == nil {
		readQueue = Read
	}
	q, err := readQueue(ctx, r, skipped)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.forgot[r.Name] < seq {
		if c.reading[r.Name]--; c.reading[r.Name] <= 0 {
			delete(c.reading, r.Name)
		}
	}
	if ctx.Err() != nil {
		return q, err
	}
	if c.last == nil {
		c.last = map[string]cached{}
	}
	if c.last[r.Name].seq < seq && c.forgot[r.Name] < seq {
		c.last[r.Name] = cached{seq: seq, q: q, err: err}
	}
	return q, err
}

// Forget drops repo's last queue read, as for a repo taken out of the config. A read under way when it is called
// isn't kept either.
func (c *Cache) Forget(repo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	delete(c.last, repo)
	delete(c.reading, repo)
	if c.forgot == nil {
		c.forgot = map[string]uint64{}
	}
	c.forgot[repo] = c.seq
}
