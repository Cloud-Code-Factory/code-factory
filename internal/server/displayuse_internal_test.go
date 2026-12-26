package server

import (
	"net/netip"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func figures(cpu float64, memory int64) *resources.Machine {
	return &resources.Machine{CPUPercent: &cpu, MemoryUsed: memory, MemoryTotal: 100}
}

// at is a point's value: -1 for a gap.
func at(points []*int, i int) int {
	if points[i] == nil {
		return -1
	}
	return *points[i]
}

// A worker's history averages its samples into 30-second points, the last one now, and has gaps, never zeros, where
// samples are missing or failed.
func TestAHistoryAveragesAndHasGaps(t *testing.T) {
	testharness.Parallel(t)
	start := time.Unix(1_800_000_000, 0) // the start of a 30-second point
	h := &workerHistory{}
	if h.graph("pi", start) != nil {
		t.Error("a graph with no history")
	}
	h.add(&resources.Machine{MemoryUsed: 40, MemoryTotal: 100}, start) // the first reading has no CPU yet
	h.add(figures(10, 50), start.Add(10*time.Second))
	h.add(figures(30, 60), start.Add(29*time.Second))
	h.add(nil, start.Add(30*time.Second)) // the second point: only failed reads
	h.add(nil, start.Add(55*time.Second))
	h.add(figures(80, 70), start.Add(60*time.Second))

	g := h.graph("pi", start.Add(65*time.Second))
	if g.Worker != "pi" || len(g.CPU) != 60 || len(g.Memory) != 60 {
		t.Fatalf("graph %+v", g)
	}
	for i, want := range map[int][2]int{56: {-1, -1}, 57: {20, 50}, 58: {-1, -1}, 59: {80, 70}} {
		if got := [2]int{at(g.CPU, i), at(g.Memory, i)}; got != want {
			t.Errorf("point %d: CPU and memory %v, want %v", i, got, want)
		}
	}
	// A new point with no sample yet isn't drawn as a gap; one that has passed without a sample is.
	if g := h.graph("pi", start.Add(91*time.Second)); at(g.CPU, 59) != 80 {
		t.Errorf("a second into the next point: %d", at(g.CPU, 59))
	}
	if g := h.graph("pi", start.Add(121*time.Second)); at(g.CPU, 59) != -1 || at(g.CPU, 58) != 80 {
		t.Errorf("a whole point without a sample: %d, %d", at(g.CPU, 58), at(g.CPU, 59))
	}
}

// It holds 30 minutes at most, whatever has been sampled, and one that ended longer ago is no graph.
func TestAHistoryHoldsHalfAnHour(t *testing.T) {
	testharness.Parallel(t)
	start := time.Unix(1_800_000_000, 0)
	h := &workerHistory{}
	for i := range 720 { // an hour of samples, 5 seconds apart
		h.add(figures(float64(i/360*50), 50), start.Add(time.Duration(i)*5*time.Second))
	}
	if len(h.points) != 60 {
		t.Errorf("%d points kept, want 60", len(h.points))
	}
	end := start.Add(time.Hour - time.Second)
	if g := h.graph("pi", end); at(g.CPU, 0) != 50 || at(g.CPU, 59) != 50 {
		t.Errorf("the ends of the last half hour: %d and %d, want 50", at(g.CPU, 0), at(g.CPU, 59))
	}
	if g := h.graph("pi", end.Add(31*time.Minute)); g != nil {
		t.Errorf("a graph of nothing: %+v", g)
	}
	// The clock set back: the points from after it are dropped, not drawn out of order.
	h.add(figures(10, 50), start)
	if len(h.points) != 1 || at(h.graph("pi", start).CPU, 59) != 10 {
		t.Errorf("after the clock was set back: %+v", h.points)
	}
}

// An old sample never shows as current.
func TestAnOldSampleIsntCurrent(t *testing.T) {
	testharness.Parallel(t)
	now := time.Now()
	s := &Server{Workers: readyWorkers{}, samples: map[string]workerSample{"pi": {machine: figures(12.4, 41), at: now}}}
	if f := s.displayWorkerFigures("pi", now.Add(5*time.Second)); f == nil || *f.CPU != 12 || f.Memory != 41 {
		t.Errorf("a sample 5 seconds old: %+v", f)
	}
	if f := s.displayWorkerFigures("pi", now.Add(time.Minute)); f != nil {
		t.Errorf("a sample a minute old shows: %+v", f)
	}
}

// An unreachable worker keeps its address for its display, until another worker has had the address since for half an
// hour's worth of its silence. A sample read while its worker was removed is dropped.
func TestAnAddressPassesOn(t *testing.T) {
	testharness.Parallel(t)
	addr := []netip.Addr{netip.MustParseAddr("192.168.1.30")}
	old := config.Worker{Alias: "old"}
	s := New(&config.Config{Workers: []config.Worker{old, {Alias: "new"}}}, nil, nil)
	start := time.Now()
	s.noteWorkerUse(old, workerSample{at: start}, addr)
	if got := s.workerAt(addr[0], start.Add(time.Hour)); got != "old" {
		t.Errorf("an hour unreachable: %q, want old", got)
	}
	s.noteWorkerUse(config.Worker{Alias: "new"}, workerSample{at: start.Add(time.Hour)}, addr)
	if got := s.workerAt(addr[0], start.Add(time.Minute)); got != "" {
		t.Errorf("both have it: %q, want none", got)
	}
	if got := s.workerAt(addr[0], start.Add(time.Hour)); got != "new" {
		t.Errorf("once it has passed on: %q, want new", got)
	}
	s.noteWorkerUse(config.Worker{Alias: "gone"}, workerSample{machine: figures(1, 1), at: start}, addr)
	s.noteWorkerUse(config.Worker{Alias: "old", Added: "before"}, workerSample{machine: figures(1, 1), at: start}, addr)
	if _, ok := s.samples["gone"]; ok || s.samples["old"].machine != nil {
		t.Error("kept a sample of a worker removed while it was read")
	}
}
