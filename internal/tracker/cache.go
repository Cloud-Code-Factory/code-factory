package tracker

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// Cache keeps each repo's last queue read, so looking at a queue doesn't reach GitHub: it is read again on the
// refresh, and after a change code-factory makes to it (a claim, a release, a skip, a repo's settings). The zero
// Cache is empty and ready. While GitHub limits requests, a repo keeps the last queue that was read, with the github.RateLimit
// as its error (Queue.Known); any other error takes the queue's place, and so does a change of the settings that chose it.
// A queue is given out without what was skipped, claimed or made since it was read.
type Cache struct {
	mu   sync.Mutex
	seq  uint64
	last map[string]cached // by repo name
	// since is what code-factory changed in each repo since its last queue read began.
	since map[string][]change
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
	// from and by are the start of the read that q is from, and the repo's settings then: an older read than seq's while
	// GitHub limits requests.
	from uint64
	by   config.Repo
}

// change is what code-factory changed in GitHub that a read begun before it, at seq, may not say.
type change struct {
	seq     uint64
	claimed []int  // issues it claimed
	label   string // a label it created
}

// Get is repo's last queue read, or a read now when there is none yet.
func (c *Cache) Get(ctx context.Context, r config.Repo, skipped []int) (Queue, error) {
	c.mu.Lock()
	e, ok := c.last[r.Name]
	q := c.given(r.Name, e, skipped)
	c.mu.Unlock()
	if ok {
		return q, e.err
	}
	return c.Refresh(ctx, r, skipped)
}

// Last is repo's last queue read and its error, and read is false when there is none: it never reads, nor starts a read.
func (c *Cache) Last(repo string, skipped []int) (q Queue, read bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.last[repo]
	return c.given(repo, e, skipped), ok, e.err
}

// Peek is repo's last queue read, without waiting on GitHub: read is false when there is none yet, and a read is
// then under way, this call's or one already started (which this call doesn't start again). The read Peek starts
// isn't tied to ctx's end, only to its values.
func (c *Cache) Peek(ctx context.Context, r config.Repo, skipped []int) (q Queue, read bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.last[r.Name]; ok {
		return c.given(r.Name, e, skipped), true, e.err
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

// Refresh reads repo's queue from GitHub now, keeps it, and returns it. A read cut short by ctx isn't kept. One that GitHub's
// rate limit stops returns no queue, though the last one stays kept: nothing may start from that.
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
	if err == nil {
		q.ReadAt = time.Now()
	}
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
	if c.since == nil {
		c.since = map[string][]change{}
	}
	if c.last[r.Name].seq < seq && c.forgot[r.Name] < seq {
		now := cached{seq: seq, q: q, err: err, from: seq, by: r}
		if github.IsRateLimit(err) {
			now.q = Queue{}
			if was := c.last[r.Name]; !was.q.ReadAt.IsZero() && sameChoice(was.by, r) {
				now.q, now.from, now.by = was.q, was.from, was.by
			}
		}
		c.last[r.Name] = now
		c.since[r.Name] = slices.DeleteFunc(c.since[r.Name], func(ch change) bool { return ch.seq < now.from })
	}
	if github.IsRateLimit(err) {
		return Queue{}, err
	}
	return q, err
}

// sameChoice is whether the settings that say which issues are in a repo's queue, and in which group, are the same in a and b.
func sameChoice(a, b config.Repo) bool {
	return a.Labels == b.Labels && slices.Equal(a.SkipLabels, b.SkipLabels) && a.OnlyAssignedToMe == b.OnlyAssignedToMe &&
		a.IssuesPerGroup == b.IssuesPerGroup
}

// Claimed notes that code-factory claims the issues of numbers in repo: no queue whose read began before this offers them.
func (c *Cache) Claimed(repo string, numbers []int) {
	c.note(repo, change{claimed: slices.Clone(numbers)})
}

// LabelMade notes that repo has the label named name now: no queue whose read began before this has it missing.
func (c *Cache) LabelMade(repo, name string) { c.note(repo, change{label: name}) }

func (c *Cache) note(repo string, ch change) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	ch.seq = c.seq
	if c.since == nil {
		c.since = map[string][]change{}
	}
	c.since[repo] = append(c.since[repo], ch)
}

// given is the queue of e, repo's last read, as it is given out: without the items that have one of skipped, the numbers
// skipped now, and without what the changes since its read say is out of date. c.mu is held.
func (c *Cache) given(repo string, e cached, skipped []int) Queue {
	q := e.q
	without := func(numbers []int) {
		out := func(n int) bool { return slices.Contains(numbers, n) }
		q.Items = slices.DeleteFunc(slices.Clone(q.Items), func(it Item) bool { return slices.ContainsFunc(it.Numbers(), out) })
		q.Held = slices.DeleteFunc(slices.Clone(q.Held), func(h Held) bool { return out(h.Number) })
	}
	if len(skipped) > 0 {
		without(skipped)
	}
	for _, ch := range c.since[repo] {
		if ch.seq < e.from {
			continue
		}
		if len(ch.claimed) > 0 {
			without(ch.claimed)
		}
		if ch.label != "" {
			q.MissingLabels = slices.DeleteFunc(slices.Clone(q.MissingLabels), func(m MissingLabel) bool { return m.Name == ch.label })
		}
	}
	return q
}

// Forget drops repo's last queue read, as for a repo taken out of the config. A read under way when it is called
// isn't kept either.
func (c *Cache) Forget(repo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	delete(c.last, repo)
	delete(c.since, repo)
	delete(c.reading, repo)
	if c.forgot == nil {
		c.forgot = map[string]uint64{}
	}
	c.forgot[repo] = c.seq
}
