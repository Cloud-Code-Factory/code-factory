package resources

import (
	"context"
	"errors"
	"math"
	"os"
	"strconv"
	"testing"
	"time"
)

// A process listing as ps -A -o pid=,ppid=,time=,rss= prints it: CPU time as macOS prints it, rss in KiB.
const listing = `    1     0   0:00.50   12000
  100     1   0:02.00    4096
  200   100   1:35.00  102400
  201   100   0:45.00   51200
  300   200   0:20.00    1024
  400     1   1:20.00  999999
  garbage line
  500   400   0:01.00    1024
`

func TestParseCPUTime(t *testing.T) {
	for in, want := range map[string]float64{
		"0:00.00":     0,
		"1:25.96":     85.96,
		"635:00.64":   38100.64,
		"0:01,50":     1.5,
		"1:02:03":     3723,
		"1:02:03.25":  3723.25,
		"2-01:00:00":  2*86400 + 3600,
		"10-00:00:01": 10*86400 + 1,
		"12.5":        12.5,
	} {
		if got, ok := ParseCPUTime(in); !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("ParseCPUTime(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "x", "1:xx", "-1:00", "1-", "1:2:3:4", "a-01:00:00", "1:-5"} {
		if got, ok := ParseCPUTime(in); ok {
			t.Errorf("ParseCPUTime(%q) = %v, want it unread", in, got)
		}
	}
}

func TestParseListing(t *testing.T) {
	ps := ParseListing(listing)
	if len(ps) != 7 {
		t.Fatalf("%d processes, want 7: %+v", len(ps), ps)
	}
	if p := ps[2]; p != (Proc{PID: 200, PPID: 100, CPUTime: 95, RSS: 102400 * 1024}) {
		t.Errorf("process 200: %+v", p)
	}
}

func pids(ps []Proc) map[int]bool {
	m := map[int]bool{}
	for _, p := range ps {
		m[p.PID] = true
	}
	return m
}

// A tree is its root and every descendant, however deep, and nothing else.
func TestTreeIsTheWholeTree(t *testing.T) {
	ps := ParseListing(listing)
	tr, ok := Tree(ps, 100)
	if !ok {
		t.Fatal("no tree for a root in the listing")
	}
	if got := pids(tr); len(got) != 4 || !got[100] || !got[200] || !got[201] || !got[300] {
		t.Errorf("tree of 100: %v", got)
	}
	if tr, _ := Tree(ps, 300); len(tr) != 1 || tr[0].PID != 300 {
		t.Errorf("a leaf: %+v", tr)
	}
}

// A root that isn't in the listing has no live process: no tree.
func TestTreeOfAGoneRoot(t *testing.T) {
	if tr, ok := Tree(ParseListing(listing), 999); ok {
		t.Errorf("a gone root has a tree: %+v", tr)
	}
	if _, ok := Tree(nil, 0); ok {
		t.Error("pid 0 has a tree")
	}
}

// A listing with a loop in it (a pid reused while ps read) still ends.
func TestTreeSurvivesALoop(t *testing.T) {
	ps := []Proc{{PID: 10, PPID: 11}, {PID: 11, PPID: 10}}
	if tr, ok := Tree(ps, 10); !ok || len(tr) != 2 {
		t.Errorf("loop: %+v %v", tr, ok)
	}
}

func TestLevel(t *testing.T) {
	for _, c := range []struct {
		pressure string
		hot      int
		want     string
	}{
		{PressureNormal, 0, ""},
		{PressureNormal, 1, ""},
		{PressureNormal, 2, LevelWarn},
		{PressureNormal, 5, LevelWarn},
		{PressureWarn, 0, LevelWarn},
		{PressureCritical, 0, LevelCritical},
		{PressureCritical, 3, LevelCritical},
		{"", 0, ""},
	} {
		if got := level(c.pressure, c.hot); got != c.want {
			t.Errorf("level(%q, %d) = %q, want %q", c.pressure, c.hot, got, c.want)
		}
	}
}

// fakeSource gives the readings a test sets, one per Sample: the listings in turn, the last one repeated, and the
// machine readings likewise, a failure at each call in failAt.
type fakeSource struct {
	listings []string
	machine  []Reading
	failAt   map[int]bool
	calls    int
	procErr  error
	procRuns int
}

func (f *fakeSource) Procs(context.Context) ([]Proc, error) {
	l := ""
	if len(f.listings) > 0 {
		l = f.listings[min(f.procRuns, len(f.listings)-1)]
	}
	f.procRuns++
	return ParseListing(l), f.procErr
}

func (f *fakeSource) Machine(context.Context) (Reading, error) {
	call := f.calls
	f.calls++
	if len(f.machine) == 0 || f.failAt[call] {
		return Reading{}, errors.New("no machine figures here")
	}
	return f.machine[min(call, len(f.machine)-1)], nil
}

// clock is a test's time: it moves only when the test moves it.
type clock struct{ t time.Time }

func (c *clock) now() time.Time       { return c.t }
func (c *clock) wait(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                { return &clock{t: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)} }
func cpuOf(u Use) string              { return fmtCPU(u.CPU) }
func fmtCPU(p *float64) string {
	if p == nil {
		return "none"
	}
	return strconv.FormatFloat(*p, 'f', 2, 64)
}

func reading(busy, total uint64, pressure string) Reading {
	return Reading{Ticks: Ticks{Busy: busy, Total: total}, MemoryUsed: 6 << 30, MemoryTotal: 16 << 30, Pressure: pressure}
}

// The first sample has no CPU figure (it needs two readings), the next has the share of busy ticks between them.
func TestSamplerMachineCPUNeedsTwoReadings(t *testing.T) {
	src := &fakeSource{machine: []Reading{reading(100, 1000, PressureNormal), reading(150, 1100, PressureNormal)}}
	s := &Sampler{Src: src}
	m, _ := s.Sample(context.Background(), nil)
	if m == nil || m.CPUPercent != nil {
		t.Fatalf("first sample: %+v", m)
	}
	if m.MemoryUsed != 6<<30 || m.MemoryTotal != 16<<30 || m.Pressure != PressureNormal {
		t.Errorf("memory: %+v", m)
	}
	m, _ = s.Sample(context.Background(), nil)
	if m.CPUPercent == nil || *m.CPUPercent != 50 {
		t.Fatalf("second sample: %+v", m)
	}
}

// CPU above 90% turns the level amber only on the second poll in a row; one cool poll between starts over.
func TestSamplerHotCPUTwoPollsInARow(t *testing.T) {
	src := &fakeSource{machine: []Reading{
		reading(0, 0, PressureNormal),
		reading(95, 100, PressureNormal),  // 95%: once
		reading(190, 200, PressureNormal), // 95%: twice
		reading(200, 300, PressureNormal), // 10%
		reading(295, 400, PressureNormal), // 95%: once again
	}}
	s := &Sampler{Src: src}
	var levels []string
	for range 5 {
		m, _ := s.Sample(context.Background(), nil)
		levels = append(levels, m.Level)
	}
	want := []string{"", "", LevelWarn, "", ""}
	for i := range want {
		if levels[i] != want[i] {
			t.Fatalf("levels %q, want %q", levels, want)
		}
	}
}

func TestSamplerPressureLevels(t *testing.T) {
	for pressure, want := range map[string]string{PressureNormal: "", PressureWarn: LevelWarn, PressureCritical: LevelCritical} {
		s := &Sampler{Src: &fakeSource{machine: []Reading{reading(0, 0, pressure)}}}
		if m, _ := s.Sample(context.Background(), nil); m.Level != want {
			t.Errorf("pressure %s: level %q, want %q", pressure, m.Level, want)
		}
	}
}

// Two polls with no ticks between them (two consoles at once) keep the last CPU figure rather than dividing by zero.
func TestSamplerNoTicksBetweenKeepsTheLastFigure(t *testing.T) {
	src := &fakeSource{machine: []Reading{reading(0, 0, PressureNormal), reading(40, 100, PressureNormal), reading(40, 100, PressureNormal)}}
	s := &Sampler{Src: src}
	s.Sample(context.Background(), nil)
	s.Sample(context.Background(), nil)
	m, _ := s.Sample(context.Background(), nil)
	if m.CPUPercent == nil || *m.CPUPercent != 40 {
		t.Errorf("third sample: %+v", m)
	}
}

// Tick counters that went back (Mach's 32-bit counters wrap) start over from the new reading, so the CPU figure
// moves on at the next poll rather than staying stuck until the counters pass the old reading.
func TestSamplerCountersWrapStartOver(t *testing.T) {
	src := &fakeSource{machine: []Reading{reading(1000, 10000, PressureNormal), reading(1500, 11000, PressureNormal),
		reading(10, 100, PressureNormal), reading(30, 200, PressureNormal)}}
	s := &Sampler{Src: src}
	for range 3 {
		s.Sample(context.Background(), nil)
	}
	m, _ := s.Sample(context.Background(), nil)
	if m.CPUPercent == nil || *m.CPUPercent != 20 {
		t.Errorf("after the wrap: %+v", m)
	}
}

// A poll fewer than MinTicks after the last keeps the last figure and doesn't count towards hot CPU; the ticks
// carry over to the next poll.
func TestSamplerMinTicks(t *testing.T) {
	src := &fakeSource{machine: []Reading{reading(0, 0, PressureNormal), reading(95, 100, PressureNormal),
		reading(100, 110, PressureNormal), reading(195, 200, PressureNormal)}}
	s := &Sampler{Src: src, MinTicks: 50}
	var levels []string
	var cpus []float64
	for range 4 {
		m, _ := s.Sample(context.Background(), nil)
		levels = append(levels, m.Level)
		if m.CPUPercent != nil {
			cpus = append(cpus, *m.CPUPercent)
		}
	}
	if levels[2] != "" || levels[3] != LevelWarn {
		t.Errorf("levels %q: a too-soon poll counted as hot", levels)
	}
	if len(cpus) != 3 || cpus[0] != 95 || cpus[1] != 95 || cpus[2] != 100 {
		t.Errorf("cpu figures %v, want 95 kept through the too-soon poll, then 100 over the ticks since the last full one", cpus)
	}
}

// CPU above 90% on two polls in a row turns the level amber only when the polls are close together: after a long
// gap (no console open), the count starts over, so the first hot poll after it is only once.
func TestSamplerHotCountStartsOverAfterALongGap(t *testing.T) {
	c := newClock()
	src := &fakeSource{machine: []Reading{
		reading(0, 0, PressureNormal),
		reading(95, 100, PressureNormal),  // 95%: once
		reading(190, 200, PressureNormal), // 95%, but long after: once again
		reading(285, 300, PressureNormal), // 95%: twice
	}}
	s := &Sampler{Src: src, Now: c.now}
	var levels []string
	for _, gap := range []time.Duration{0, 5 * time.Second, time.Hour, 5 * time.Second} {
		c.wait(gap)
		m, _ := s.Sample(context.Background(), nil)
		levels = append(levels, m.Level)
	}
	want := []string{"", "", "", LevelWarn}
	for i := range want {
		if levels[i] != want[i] {
			t.Fatalf("levels %q, want %q", levels, want)
		}
	}
}

// A machine reading that failed starts the CPU over: the next success has no figure (a fresh baseline, not one from
// before the failure) and the hot count from before is gone.
func TestSamplerFailedMachineReadStartsOver(t *testing.T) {
	src := &fakeSource{machine: []Reading{
		reading(0, 0, PressureNormal),
		reading(95, 100, PressureNormal), // 95%: once
		{},                               // fails
		reading(1000, 2000, PressureNormal),
		reading(1095, 2100, PressureNormal), // 95%: once, not twice
	}, failAt: map[int]bool{2: true}}
	s := &Sampler{Src: src}
	s.Sample(context.Background(), nil)
	s.Sample(context.Background(), nil)
	if m, _ := s.Sample(context.Background(), nil); m != nil {
		t.Fatalf("figures from a failed read: %+v", m)
	}
	m, _ := s.Sample(context.Background(), nil)
	if m.CPUPercent != nil {
		t.Errorf("CPU right after a failed read: %v, want none until a second reading", *m.CPUPercent)
	}
	m, _ = s.Sample(context.Background(), nil)
	if m.CPUPercent == nil || *m.CPUPercent != 95 || m.Level != "" {
		t.Errorf("after the fresh baseline: cpu %s level %q, want 95 and no colour", fmtCPU(m.CPUPercent), m.Level)
	}
}

// An unknown memory pressure (the sysctl failed) gives no colour of its own.
func TestSamplerUnknownPressure(t *testing.T) {
	s := &Sampler{Src: &fakeSource{machine: []Reading{reading(0, 0, "")}}}
	if m, _ := s.Sample(context.Background(), nil); m.Pressure != "" || m.Level != "" {
		t.Errorf("unknown pressure: %+v", m)
	}
}

// Each root's tree, from one listing per sample: memory at once, CPU from the second reading, as the CPU time its
// processes used between the two over the wall time between them, in core-percent. A root with no live process is
// left out.
func TestSamplerTrees(t *testing.T) {
	c := newClock()
	later := `    1     0   0:00.50   12000
  100     1   0:02.00    4096
  200   100   1:40.00  102400
  201   100   0:47.00   51200
  300   200   0:21.00    1024
  400     1   1:24.95  999999
  500   400   0:01.00    1024
`
	src := &fakeSource{listings: []string{listing, later}}
	s := &Sampler{Src: src, Now: c.now}
	roots := map[string]int{"job": 100, "term": 400, "gone": 999}
	m, use := s.Sample(context.Background(), roots)
	if m != nil {
		t.Errorf("machine figures without any: %+v", m)
	}
	if use["job"].CPU != nil || use["term"].CPU != nil {
		t.Errorf("CPU from one reading: job %s, term %s; want none until the second", cpuOf(use["job"]), cpuOf(use["term"]))
	}
	if use["job"].Memory != (4096+102400+51200+1024)*1024 {
		t.Errorf("job memory: %d", use["job"].Memory)
	}
	if _, ok := use["gone"]; ok {
		t.Errorf("a gone root has figures: %+v", use["gone"])
	}
	c.wait(5 * time.Second)
	_, use = s.Sample(context.Background(), roots)
	// job: 5 + 2 + 1 = 8 s of CPU over 5 s; term: 4.95 s over 5 s.
	if cpuOf(use["job"]) != "160.00" || cpuOf(use["term"]) != "99.00" {
		t.Errorf("CPU: job %s, term %s; want 160 and 99", cpuOf(use["job"]), cpuOf(use["term"]))
	}
	if src.procRuns != 2 {
		t.Errorf("%d process listings, want 2", src.procRuns)
	}
	// No roots: no listing at all.
	s.Sample(context.Background(), nil)
	if src.procRuns != 2 {
		t.Errorf("listed processes with no roots to sum")
	}
}

// A process new since the last reading counts from 0, as does one whose CPU time went back (its pid was reused); a
// tree whose root is new since then has no CPU figure yet.
func TestSamplerTreesNewProcesses(t *testing.T) {
	c := newClock()
	first := `  100     1   0:10.00    1024
  200   100   0:30.00    1024
`
	second := `  100     1   0:11.00    1024
  200   100   0:02.00    1024
  201   100   0:01.50    1024
  600     1   0:03.00    1024
`
	s := &Sampler{Src: &fakeSource{listings: []string{first, second}}, Now: c.now}
	roots := map[string]int{"job": 100, "new": 600}
	s.Sample(context.Background(), roots)
	c.wait(10 * time.Second)
	_, use := s.Sample(context.Background(), roots)
	// 1 s (100) + 2 s (200, reused) + 1.5 s (201, new) over 10 s.
	if cpuOf(use["job"]) != "45.00" {
		t.Errorf("job CPU %s, want 45", cpuOf(use["job"]))
	}
	if u, ok := use["new"]; !ok || u.CPU != nil {
		t.Errorf("a new tree: %+v %v, want memory and no CPU yet", u, ok)
	}
}

// A poll too soon after the last (another console's) keeps each tree's last CPU figure and the baseline; a poll long
// after the last (no console open meanwhile) has no CPU figure, only a fresh baseline, so the figure is current.
func TestSamplerTreesTooSoonAndTooLate(t *testing.T) {
	c := newClock()
	at := func(secs string) string { return "  100     1   " + secs + "    1024\n" }
	src := &fakeSource{listings: []string{at("0:00.00"), at("0:05.00"), at("0:05.10"), at("0:07.50"), at("1:00.00"), at("1:05.00")}}
	s := &Sampler{Src: src, Now: c.now}
	roots := map[string]int{"job": 100}
	var got []string
	for _, gap := range []time.Duration{0, 5 * time.Second, 100 * time.Millisecond, 4900 * time.Millisecond, time.Hour, 5 * time.Second} {
		c.wait(gap)
		_, use := s.Sample(context.Background(), roots)
		got = append(got, cpuOf(use["job"]))
	}
	want := []string{"none", "100.00", "100.00", "50.00", "none", "100.00"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("CPU figures %q, want %q", got, want)
		}
	}
}

// A listing that failed gives no figures for any root.
func TestSamplerFailedListing(t *testing.T) {
	s := &Sampler{Src: &fakeSource{listings: []string{listing}, procErr: errors.New("ps failed")}}
	if _, use := s.Sample(context.Background(), map[string]int{"job": 100}); len(use) != 0 {
		t.Errorf("figures from a failed listing: %+v", use)
	}
}

// The pressure level's value as a name; anything else, a failed read among them, is unknown.
func TestPressureName(t *testing.T) {
	for in, want := range map[int]string{1: PressureNormal, 2: PressureWarn, 4: PressureCritical, 0: "", -1: ""} {
		if got := pressureName(in); got != want {
			t.Errorf("pressureName(%d) = %q, want %q", in, got, want)
		}
	}
}

// The real source reads the Mac: a listing that holds this test's own process.
func TestSystemListsThisProcess(t *testing.T) {
	ps, err := System{}.Procs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := Tree(ps, os.Getpid()); !ok {
		t.Errorf("this process (%d) isn't in the listing", os.Getpid())
	}
}

// A sampler of its own reads the same source and leaves the first one's CPU figure and its count of hot polls alone.
func TestSamplerApartDisturbsNothing(t *testing.T) {
	src := &fakeSource{machine: []Reading{
		{Ticks: Ticks{0, 0}}, {Ticks: Ticks{95, 100}}, // the console's: 95%, hot once
		{Ticks: Ticks{95, 200}}, {Ticks: Ticks{95, 300}}, // the other's: 0%
		{Ticks: Ticks{380, 400}}, // the console's again: 95% since its own last reading, hot twice
	}}
	console := &Sampler{Src: src}
	ctx := context.Background()
	console.Sample(ctx, nil)
	console.Sample(ctx, nil)
	apart := console.Apart()
	if m, _ := apart.Sample(ctx, nil); m.CPUPercent != nil {
		t.Errorf("the other sampler's first figure: %v", *m.CPUPercent)
	}
	if m, _ := apart.Sample(ctx, nil); m.CPUPercent == nil || *m.CPUPercent != 0 {
		t.Errorf("the other sampler's second figure: %v", m.CPUPercent)
	}
	if m, _ := console.Sample(ctx, nil); m.CPUPercent == nil || *m.CPUPercent != 95 || m.Level != LevelWarn {
		t.Errorf("the console's figures: %+v", m)
	}
	if src.procRuns != 0 {
		t.Errorf("%d process listings", src.procRuns)
	}
}

// With MaxGap, a CPU figure over a longer gap between readings isn't current: there is none until the next reading.
func TestSamplerMaxGap(t *testing.T) {
	now := time.Unix(1000, 0)
	src := &fakeSource{machine: []Reading{{Ticks: Ticks{0, 0}}, {Ticks: Ticks{50, 100}}, {Ticks: Ticks{100, 1000}}, {Ticks: Ticks{120, 1100}}}}
	s := &Sampler{Src: src, MaxGap: 30 * time.Second, Now: func() time.Time { return now }}
	read := func(after time.Duration) *float64 {
		now = now.Add(after)
		m, _ := s.Sample(context.Background(), nil)
		return m.CPUPercent
	}
	read(0)
	if v := read(5 * time.Second); v == nil || *v != 50 {
		t.Errorf("5 seconds later: %v", v)
	}
	if v := read(time.Hour); v != nil {
		t.Errorf("an hour later: %v", *v)
	}
	if v := read(5 * time.Second); v == nil || *v != 20 {
		t.Errorf("5 seconds after that: %v", v)
	}
}
