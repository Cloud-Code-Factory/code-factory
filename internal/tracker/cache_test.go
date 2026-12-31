package tracker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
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

// While GitHub limits requests, the last queue read stays, with the limit as its error and when it was read; an item claimed
// since is gone. The next read that works takes its place. The caller of a refused read gets no queue: nothing may start
// from the old one.
func TestTheLastQueueStaysWhileGitHubLimitsRequests(t *testing.T) {
	limit := github.RateLimit{Until: time.Now().Add(time.Hour)}
	var q Queue
	var fails error
	c := &Cache{Read: func(context.Context, config.Repo, []int) (Queue, error) { return q, fails }}
	r := config.Repo{Name: "acme/widgets"}
	read := func(now Queue, err error) (Queue, error) {
		q, fails = now, err
		return c.Refresh(t.Context(), r, nil)
	}
	good := Queue{Items: []Item{{Kind: Spec, Number: 1}, {Kind: Issues, Issues: []Issue{{Number: 2}, {Number: 3}}}, {Kind: Spec, Number: 4}},
		Held: []Held{{Number: 5, StartAnyway: true}, {Number: 6}}, MissingLabels: []MissingLabel{{Name: "a"}, {Name: "b"}}, Pulls: []PullRequest{{Number: 9}}}

	_, _ = read(Queue{}, limit)
	if got, was, err := c.Last(r.Name, nil); !was || !github.IsRateLimit(err) || got.Known(err) {
		t.Errorf("limited before any read: %+v, %v, %v", got, was, err)
	}
	before := time.Now()
	_, _ = read(good, nil)
	for range 2 {
		if got, err := read(Queue{Pulls: []PullRequest{{Number: 10}}}, fmt.Errorf("reading: %w", limit)); !github.IsRateLimit(err) || len(got.Items) != 0 {
			t.Errorf("the refused read gave its caller %+v, %v", got, err)
		}
	}
	c.Claimed(r.Name, []int{3, 5})
	c.LabelMade(r.Name, "a")
	got, _, err := c.Last(r.Name, nil)
	if !github.IsRateLimit(err) || !got.Known(err) || got.ReadAt.Before(before) {
		t.Errorf("after a refused read: known %v, read at %v, %v", got.Known(err), got.ReadAt, err)
	}
	if len(got.Items) != 2 || got.Items[0].Number != 1 || got.Items[1].Number != 4 || len(got.Held) != 1 || got.Held[0].Number != 6 ||
		got.Missing("a") || !got.Missing("b") || got.Pulls[0].Number != 9 {
		t.Errorf("the queue kept: %+v", got)
	}
	if len(good.Items) != 3 || good.Items[1].Kind != Issues {
		t.Errorf("a queue already given out changed: %+v", good.Items)
	}
	_, _ = read(Queue{}, nil)
	if got, _, err := c.Last(r.Name, nil); err != nil || len(got.Items) != 0 {
		t.Errorf("after a read that worked: %+v, %v", got, err)
	}
	_, _ = read(good, nil)
	_, _ = read(Queue{}, errors.New("no access"))
	_, _ = read(Queue{}, limit)
	if got, _, err := c.Last(r.Name, nil); got.Known(err) {
		t.Errorf("a queue came back after another error took its place: %+v", got)
	}
}

// numbersOf are the numbers of q's items.
func numbersOf(q Queue) (out []int) {
	for _, it := range q.Items {
		out = append(out, it.Numbers()...)
	}
	return out
}

// An item skipped after the queue was read isn't in it, and is again once it is unskipped, with no read between.
func TestAnUnskippedItemIsBackInTheLastQueueRead(t *testing.T) {
	c := &Cache{Read: func(context.Context, config.Repo, []int) (Queue, error) {
		return Queue{Items: []Item{{Kind: Spec, Number: 1}, {Kind: Spec, Number: 2}}}, nil
	}}
	r := config.Repo{Name: "acme/widgets"}
	for _, skipped := range [][]int{nil, {2}, nil} {
		want := []int{1, 2}[:2-len(skipped)]
		get, _ := c.Get(t.Context(), r, skipped)
		peeked, _, _ := c.Peek(t.Context(), r, skipped)
		last, _, _ := c.Last(r.Name, skipped)
		for _, q := range []Queue{get, peeked, last} {
			if got := numbersOf(q); !slices.Equal(got, want) {
				t.Errorf("with %v skipped: %v, want %v", skipped, got, want)
			}
		}
	}
}

// A read under way as an issue is claimed may not know of it: it lands without the issue. One begun after says for itself.
func TestAReadUnderWayDoesntOfferWhatIsClaimedMeanwhile(t *testing.T) {
	c, release, started := gatedCache()
	r := config.Repo{Name: "acme/widgets"}
	c.Peek(t.Context(), r, nil)
	waitFor(t, "the read to start", func() bool { return started.Load() == 1 })
	c.Claimed(r.Name, []int{1})
	close(release)
	waitFor(t, "the read to land", func() bool { _, read, _ := c.Last(r.Name, nil); return read })
	if q, _, _ := c.Last(r.Name, nil); len(q.Items) != 0 {
		t.Errorf("a claimed issue is offered: %+v", q.Items)
	}
	_, _ = c.Refresh(t.Context(), r, nil)
	if q, _, _ := c.Last(r.Name, nil); len(q.Items) != 1 || len(c.since[r.Name]) != 0 {
		t.Errorf("after a read begun since: %+v, noted %+v", q.Items, c.since[r.Name])
	}
}

// A queue that other settings chose doesn't stay while GitHub limits requests; one that settings of no matter to it follow does.
func TestAQueueOtherSettingsChoseDoesntStay(t *testing.T) {
	limit := github.RateLimit{Until: time.Now().Add(time.Hour)}
	was := config.Repo{Name: "acme/widgets", SkipLabels: []string{"waiting"}}
	for name, c := range map[string]struct {
		edit  func(*config.Repo)
		stays bool
	}{
		"nothing":          {func(*config.Repo) {}, true},
		"merge":            {func(r *config.Repo) { r.Merge = config.MergeAuto }, true},
		"labels":           {func(r *config.Repo) { r.Labels.Ready = "go" }, false},
		"skip labels":      {func(r *config.Repo) { r.SkipLabels = nil }, false},
		"only assigned":    {func(r *config.Repo) { r.OnlyAssignedToMe = true }, false},
		"issues per group": {func(r *config.Repo) { r.IssuesPerGroup = 2 }, false},
	} {
		var fails error
		cache := &Cache{Read: func(context.Context, config.Repo, []int) (Queue, error) {
			return Queue{Items: []Item{{Kind: Spec, Number: 1}}}, fails
		}}
		_, _ = cache.Refresh(t.Context(), was, nil)
		now := was
		c.edit(&now)
		fails = limit
		_, _ = cache.Refresh(t.Context(), now, nil)
		if q, _, err := cache.Last(was.Name, nil); q.Known(err) != c.stays || len(q.Items) == 1 != c.stays {
			t.Errorf("%s changed: %+v, %v", name, q.Items, err)
		}
	}
}
