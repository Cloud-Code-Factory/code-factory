package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// passWorld is a Scheduler whose passes are faked: each one waits for a go on release, and the world counts the passes
// made and the most under way at once.
type passWorld struct {
	s       *Scheduler
	release chan struct{}
	began   chan int // each pass's number as it begins
	passes  atomic.Int32
	now     atomic.Int32
	most    atomic.Int32
}

func newPassWorld() *passWorld {
	w := &passWorld{release: make(chan struct{}), began: make(chan int, 16)}
	w.s = &Scheduler{passBody: func(context.Context) {
		n := w.passes.Add(1)
		cur := w.now.Add(1)
		for m := w.most.Load(); cur > m && !w.most.CompareAndSwap(m, cur); m = w.most.Load() {
		}
		w.began <- int(n)
		<-w.release
		w.now.Add(-1)
	}}
	return w
}

// await waits for the next pass to begin and returns its number.
func (w *passWorld) await(t *testing.T) int {
	t.Helper()
	select {
	case n := <-w.began:
		return n
	case <-time.After(5 * time.Second):
		t.Fatal("no pass began")
		return 0
	}
}

// noPass fails if a pass begins within a short while.
func (w *passWorld) noPass(t *testing.T) {
	t.Helper()
	select {
	case n := <-w.began:
		t.Fatalf("pass %d began", n)
	case <-time.After(100 * time.Millisecond):
	}
}

// Refresh with no pass under way makes one, and returns once it has finished.
func TestRefreshMakesAPassAndWaitsForIt(t *testing.T) {
	w := newPassWorld()
	done := make(chan struct{})
	go func() { w.s.Refresh(context.Background()); close(done) }()
	w.await(t)
	select {
	case <-done:
		t.Fatal("Refresh returned while its pass ran")
	case <-time.After(50 * time.Millisecond):
	}
	w.release <- struct{}{}
	<-done
	if n := w.passes.Load(); n != 1 {
		t.Errorf("%d passes, want 1", n)
	}
}

// Refresh during a pass waits for it, then for one that began after it was called; two Refreshes at once share that
// pass, and no two passes are ever under way at once.
func TestRefreshDuringAPassWaitsForTheNextAndSharesIt(t *testing.T) {
	w := newPassWorld()
	go w.s.Fill(context.Background()) // the refresh's own pass
	w.await(t)

	var wg sync.WaitGroup
	var returned atomic.Int32
	for range 2 {
		wg.Go(func() { w.s.Refresh(context.Background()); returned.Add(1) })
	}
	time.Sleep(50 * time.Millisecond) // both wait on the pass under way
	w.release <- struct{}{}           // it ends: neither may return on it
	if n := w.await(t); n != 2 {
		t.Fatalf("pass %d began, want 2", n)
	}
	if n := returned.Load(); n != 0 {
		t.Fatalf("%d Refreshes returned on the pass that began before them", n)
	}
	w.noPass(t) // the second Refresh doesn't start its own pass alongside
	w.release <- struct{}{}
	wg.Wait()
	w.noPass(t)
	if n := w.passes.Load(); n != 2 {
		t.Errorf("%d passes, want 2", n)
	}
	if m := w.most.Load(); m != 1 {
		t.Errorf("%d passes at once", m)
	}
}

// Refresh waiting behind a pass that began after it was called but was cut short (its ctx ended) doesn't take it for
// a whole one: it makes its own.
func TestRefreshBehindACutShortPassMakesItsOwn(t *testing.T) {
	w := newPassWorld()
	w.s.fill.Lock() // as if a pass were under way: Refresh waits for the lock
	done := make(chan error, 1)
	go func() { done <- w.s.Refresh(context.Background()) }()
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	cut := make(chan struct{})
	go func() { w.s.runPass(ctx); close(cut) }() // a pass that began after the call, under the lock held
	w.await(t)
	cancel()
	w.release <- struct{}{}
	<-cut
	w.s.fill.Unlock()
	if n := w.await(t); n != 2 {
		t.Fatalf("pass %d began, want 2", n)
	}
	w.release <- struct{}{}
	if err := <-done; err != nil {
		t.Errorf("Refresh: %v", err)
	}
}

// Refresh whose own ctx ends cuts its pass short and says so.
func TestRefreshWhoseCtxEndsReturnsAnError(t *testing.T) {
	w := newPassWorld()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.s.Refresh(ctx) }()
	w.await(t)
	cancel()
	w.release <- struct{}{}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Refresh: %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Refresh hung")
	}
}
