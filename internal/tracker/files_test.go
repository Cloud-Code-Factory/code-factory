package tracker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// A file is kept for a while, then read again without the caller waiting. A read that gets no answer leaves what is kept,
// and is tried again sooner; a file gone from GitHub is gone here.
func TestFilesAreKeptForAWhile(t *testing.T) {
	var reads atomic.Int32
	var clock atomic.Int64
	type answer struct {
		content string
		err     error
	}
	answers := make(chan answer, 1)
	f := &Files{Now: func() time.Time { return time.Unix(clock.Load(), 0) },
		Read: func(context.Context, string, string) ([]byte, error) {
			a := <-answers
			reads.Add(1)
			if a.err != nil {
				return nil, a.err
			}
			return []byte(a.content), nil
		}}
	get := func() string { return string(f.Get("acme/widgets", "go.mod")) }
	pass := func(d time.Duration) { clock.Add(int64(d / time.Second)) }

	answers <- answer{content: "go 1.25"}
	if got := get(); got != "go 1.25" {
		t.Fatalf("first read: %q", got)
	}
	pass(fileKept - time.Second)
	if got := get(); got != "go 1.25" || reads.Load() != 1 {
		t.Errorf("while kept: %q after %d reads", got, reads.Load())
	}
	pass(time.Second)
	if got := get(); got != "go 1.25" { // the read is still waiting for its answer
		t.Errorf("while read again: %q", got)
	}
	answers <- answer{content: "go 1.26"}
	waitFor(t, "the new answer", func() bool { return get() == "go 1.26" })

	pass(fileKept)
	get()
	answers <- answer{err: errors.New("gh api: error connecting to api.github.com")}
	waitFor(t, "the failed read", func() bool { return reads.Load() == 3 })
	if got := get(); got != "go 1.26" {
		t.Errorf("after a read with no answer: %q", got)
	}
	answers <- answer{err: errors.New("gh api: gh: Not Found (HTTP 404)")}
	waitFor(t, "the file to be gone", func() bool { pass(fileRetry); return get() == "" })
}
