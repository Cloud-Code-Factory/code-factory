package tracker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// gatedCache is a Cache whose reads wait for release and count how many started.
func gatedCache() (c *Cache, release chan struct{}, started *atomic.Int32) {
	release, started = make(chan struct{}), &atomic.Int32{}
	c = &Cache{Read: func(ctx context.Context, r config.Repo, _ []int) (Queue, error) {
		started.Add(1)
		<-release
		return Queue{Items: []Item{{Kind: Spec, Number: 1, Title: r.Name}}}, nil
	}}
	return c, release, started
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A repo never read answers at once as not read yet, and two looks during its first read start only one read; once it
// lands, Peek has it.
func TestPeekStartsOneReadAndDoesNotWait(t *testing.T) {
	c, release, started := gatedCache()
	r := config.Repo{Name: "acme/widgets"}
	for range 2 {
		if _, read, _ := c.Peek(t.Context(), r, nil); read {
			t.Fatal("a repo never read peeked as read")
		}
	}
	waitFor(t, "the read to start", func() bool { return started.Load() == 1 })
	close(release)
	waitFor(t, "the read to land", func() bool {
		q, read, err := c.Peek(t.Context(), r, nil)
		return read && err == nil && len(q.Items) == 1
	})
	if n := started.Load(); n != 1 {
		t.Errorf("%d reads, want 1", n)
	}
}

// A read Peek starts outlives the context it was started from (a request's, which ends with its answer).
func TestPeekReadOutlivesItsContext(t *testing.T) {
	c, release, started := gatedCache()
	r := config.Repo{Name: "acme/widgets"}
	ctx, cancel := context.WithCancel(t.Context())
	c.Peek(ctx, r, nil)
	cancel()
	waitFor(t, "the read to start", func() bool { return started.Load() == 1 })
	close(release)
	waitFor(t, "the read to land", func() bool { _, read, _ := c.Peek(t.Context(), r, nil); return read })
}

// A repo forgotten while its first read is under way keeps nothing from that read.
func TestForgetDuringFirstReadKeepsNothing(t *testing.T) {
	c, release, started := gatedCache()
	r := config.Repo{Name: "acme/widgets"}
	c.Peek(t.Context(), r, nil)
	waitFor(t, "the read to start", func() bool { return started.Load() == 1 })
	c.Forget(r.Name)
	close(release)
	// The forgotten read isn't counted as under way: a Peek now starts a new one, and the old one, landing, keeps
	// nothing.
	if _, read, _ := c.Peek(t.Context(), r, nil); read {
		t.Fatal("peeked as read right after Forget")
	}
	waitFor(t, "a new read", func() bool { return started.Load() == 2 })
	c.Forget(r.Name)
	time.Sleep(50 * time.Millisecond)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.last[r.Name]; ok {
		t.Errorf("a forgotten repo's read was kept: %+v", c.last[r.Name])
	}
}

// A first read that runs past its deadline is cut short, keeps nothing, and counts as over: the next Peek starts
// another rather than show the repo being read for good.
func TestAFirstReadPastItsDeadlineIsReadAgain(t *testing.T) {
	var started atomic.Int32
	c := &Cache{PeekTimeout: 20 * time.Millisecond, Read: func(ctx context.Context, r config.Repo, _ []int) (Queue, error) {
		if started.Add(1) == 1 {
			<-ctx.Done() // a gh call that never answers
			return Queue{}, ctx.Err()
		}
		return Queue{}, nil
	}}
	r := config.Repo{Name: "acme/widgets"}
	waitFor(t, "a second read once the first was cut short", func() bool {
		c.Peek(t.Context(), r, nil)
		return started.Load() == 2
	})
	waitFor(t, "the second read to land", func() bool { _, read, err := c.Peek(t.Context(), r, nil); return read && err == nil })
}
