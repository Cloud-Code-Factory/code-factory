// Package resources is resource use as the console and the wall display show it: this machine's CPU, memory and memory
// pressure, and the CPU and memory of each job's or blank terminal's process tree. This machine's are read only when one of
// them asks: no background sampler, nothing stored but the previous CPU readings, which a CPU figure needs. The one
// exception is the memory pressure alone (Pressure), which the scheduler reads on every pass for the memory pause.
package resources

import (
	"bytes"
	"context"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Proc is one process in a listing: its pid, its parent's, the CPU time it has used since it started, in seconds,
// and its resident memory in bytes.
type Proc struct {
	PID, PPID int
	CPUTime   float64
	RSS       int64
}

// Memory pressure as macOS reports it; "" when it can't be read (unknown).
const (
	PressureNormal   = "normal"
	PressureWarn     = "warn"
	PressureCritical = "critical"
)

// The colour the console gives the figures: none, amber or red.
const (
	LevelWarn     = "warn"
	LevelCritical = "critical"
)

// hotCPU is the machine CPU above which, on two polls in a row, the figures turn amber.
const hotCPU = 90.0

// TicksPerSecond is how many CPU ticks one core counts in a second (Mach's CLK_TCK).
const TicksPerSecond = 100

// Ticks are the CPU's busy and total ticks since boot, over all cores.
type Ticks struct{ Busy, Total uint64 }

// Reading is one reading of the machine's figures.
type Reading struct {
	Ticks       Ticks
	MemoryUsed  int64
	MemoryTotal int64
	Pressure    string
	// CPU is the CPU figure itself, over all cores, for a source with no tick counters (a macOS worker): used
	// instead of Ticks.
	CPU *float64
	// Addresses are the addresses a worker's machine has, loopback ones left out; none for this machine.
	Addresses []netip.Addr
}

// Source reads the figures: the process listing and the machine's.
type Source interface {
	Procs(ctx context.Context) ([]Proc, error)
	Machine(ctx context.Context) (Reading, error)
}

// ParseListing reads a listing as ps -A -o pid=,ppid=,time=,rss= prints it (time as ParseCPUTime reads it, rss in
// KiB); lines it can't read are left out.
func ParseListing(out string) []Proc {
	var ps []Proc
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) != 4 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		cpu, ok := ParseCPUTime(f[2])
		rss, err4 := strconv.ParseInt(f[3], 10, 64)
		if err1 != nil || err2 != nil || !ok || err4 != nil {
			continue
		}
		ps = append(ps, Proc{PID: pid, PPID: ppid, CPUTime: cpu, RSS: rss * 1024})
	}
	return ps
}

// ParseCPUTime reads a process's CPU time as ps prints it, in seconds: [days-][hours:]minutes:seconds, the seconds
// with a fraction or not (macOS prints minutes:seconds.hundredths, the minutes going past 59; others print
// days-hours:minutes:seconds), or bare seconds. A comma for the decimal point (some locales) reads as well.
func ParseCPUTime(s string) (float64, bool) {
	s = strings.Replace(s, ",", ".", 1)
	var whole uint64 // the seconds before the last field's
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.ParseUint(d, 10, 32)
		if err != nil {
			return 0, false
		}
		whole, s = n*86400, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, false
	}
	last := parts[len(parts)-1]
	secs, err := strconv.ParseFloat(last, 64)
	if err != nil || secs < 0 || strings.ContainsAny(last, "+-eEnN") {
		return 0, false
	}
	unit := uint64(60)
	for i := len(parts) - 2; i >= 0; i-- {
		n, err := strconv.ParseUint(parts[i], 10, 32)
		if err != nil {
			return 0, false
		}
		whole += n * unit
		unit *= 60
	}
	total := float64(whole) + secs
	return total, true
}

// Tree is root's process and every descendant's. ok is false when root isn't in the listing: no live process.
func Tree(ps []Proc, root int) (tree []Proc, ok bool) {
	return treeOf(ps, children(ps), root)
}

func children(ps []Proc) map[int][]int {
	kids := map[int][]int{}
	for i, p := range ps {
		if p.PID != p.PPID {
			kids[p.PPID] = append(kids[p.PPID], i)
		}
	}
	return kids
}

func treeOf(ps []Proc, kids map[int][]int, root int) ([]Proc, bool) {
	if root <= 0 {
		return nil, false
	}
	start := -1
	for i, p := range ps {
		if p.PID == root {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, false
	}
	var tree []Proc
	seen := map[int]bool{}
	stack := []int{start}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		p := ps[i]
		if seen[p.PID] {
			continue
		}
		seen[p.PID] = true
		tree = append(tree, p)
		stack = append(stack, kids[p.PID]...)
	}
	return tree, true
}

// level is the figures' colour: red at critical pressure, amber at warn pressure or after two hot polls in a row.
func level(pressure string, hot int) string {
	switch {
	case pressure == PressureCritical:
		return LevelCritical
	case pressure == PressureWarn, hot >= 2:
		return LevelWarn
	}
	return ""
}

// staleAfter is the longest gap between two readings that still counts as polls in a row: a few of the console's
// 5-second polls. A CPU figure over a longer gap isn't current, and hot polls that far apart aren't in a row.
const staleAfter = 15 * time.Second

// maxCPUGap is the MaxGap of the samplers read all the time (Apart's and Remotes'): several of their polls, a slow one
// included.
const maxCPUGap = 30 * time.Second

// minTreeInterval is the shortest wall time a tree's CPU figure is read over: ps counts CPU time in hundredths, so a
// poll sooner after the last one (another console's, or the page's refresh after an action) keeps each tree's last
// figure rather than read it over a few milliseconds.
const minTreeInterval = time.Second

// Sampler reads resource use when asked, keeping only what the next reading needs: the previous CPU ticks, the last
// CPU figure and how many polls in a row the CPU has been hot, and the previous listing's CPU time per process and
// each tree's last CPU figure.
type Sampler struct {
	Src Source
	// MinTicks is the fewest CPU ticks (over all cores) a CPU figure is read over: a poll sooner after the last one
	// (another console's, or the page's refresh after an action) keeps the last figure and doesn't count as a poll
	// for the hot CPU, rather than reading CPU over a few milliseconds. 0: any interval.
	MinTicks uint64
	// MaxGap is the longest time between two readings a CPU figure is read over: after a longer one there is none until
	// the next reading, as the figure would be the average since a reading long past. 0: any gap.
	MaxGap time.Duration
	// Now is the time; nil: the clock's.
	Now func() time.Time

	mu      sync.Mutex
	prev    *Ticks
	prevAt  time.Time
	lastCPU *float64
	hot     int

	procs    map[int]float64 // each process's CPU time at procsAt; nil before the first listing
	procsAt  time.Time
	treeCPUs map[int]float64 // each tree's last CPU figure, by its root's pid
}

// Apart is a sampler of the same source with readings of its own, for a reader whose polls must not count as s's: s's
// CPU figures and hot polls stay as they are. It gives no CPU figure over a gap longer than maxCPUGap.
func (s *Sampler) Apart() *Sampler {
	return &Sampler{Src: s.Src, MinTicks: s.MinTicks, MaxGap: maxCPUGap, Now: s.Now}
}

func (s *Sampler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Sample reads the machine's figures (nil when they can't be read) and, from one process listing, the use of each
// root's tree, keyed as roots is. A root with no live process is left out.
//
// Both are read under the lock, so readings reach the sampler in the order they were taken: one taken before another
// poll's, but handled after it, would look like counters that went back.
func (s *Sampler) Sample(ctx context.Context, roots map[string]int) (*Machine, map[string]Use) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.machine(ctx), s.trees(ctx, roots)
}

// trees is each root's tree's use. A tree's CPU figure is the CPU time its processes used since the previous listing
// over the wall time since then; a process new since then counts from 0, and so does one whose CPU time went back
// (its pid was reused). A tree whose root wasn't in the previous listing, or one listing with none recent before it,
// has no CPU figure yet.
func (s *Sampler) trees(ctx context.Context, roots map[string]int) map[string]Use {
	use := map[string]Use{}
	if len(roots) == 0 {
		return use
	}
	ps, err := s.Src.Procs(ctx)
	if err != nil {
		return use
	}
	at := s.now()
	elapsed := at.Sub(s.procsAt)
	fresh := s.procs != nil && elapsed >= 0 && elapsed <= staleAfter
	read := fresh && elapsed >= minTreeInterval
	cpus := map[int]float64{}
	kids := children(ps)
	for k, root := range roots {
		tree, ok := treeOf(ps, kids, root)
		if !ok {
			continue
		}
		var u Use
		for _, p := range tree {
			u.Memory += p.RSS
		}
		_, had := s.procs[root]
		switch {
		case read && had:
			var used float64
			for _, p := range tree {
				before := s.procs[p.PID] // 0 for a process new since then
				if p.CPUTime < before {
					before = 0
				}
				used += p.CPUTime - before
			}
			pct := used / elapsed.Seconds() * 100
			cpus[root] = pct
			u.CPU = &pct
		case fresh && !read:
			if v, ok := s.treeCPUs[root]; ok {
				u.CPU = &v
			}
		}
		use[k] = u
	}
	if !fresh || read {
		// A new baseline: the first listing, one long after the last, or one far enough after it to read.
		s.procs = make(map[int]float64, len(ps))
		for _, p := range ps {
			s.procs[p.PID] = p.CPUTime
		}
		s.procsAt = at
		s.treeCPUs = cpus
	}
	return use
}

// machine is the machine's figures, nil when they can't be read. A failed read starts the CPU figure over: the next
// one is a fresh baseline, with no hot polls before it.
func (s *Sampler) machine(ctx context.Context) *Machine {
	r, err := s.Src.Machine(ctx)
	if err != nil {
		s.prev, s.lastCPU, s.hot = nil, nil, 0
		return nil
	}
	at := s.now()
	if s.MaxGap > 0 && at.Sub(s.prevAt) > s.MaxGap {
		s.prev, s.lastCPU, s.hot = nil, nil, 0
	}
	m := &Machine{MemoryUsed: r.MemoryUsed, MemoryTotal: r.MemoryTotal, Pressure: r.Pressure}
	switch {
	case r.CPU != nil:
		pct := *r.CPU
		s.lastCPU = &pct
		if at.Sub(s.prevAt) > staleAfter {
			s.hot = 0
		}
		if pct > hotCPU {
			s.hot++
		} else {
			s.hot = 0
		}
		s.prevAt = at
	case s.prev == nil || r.Ticks.Total < s.prev.Total || r.Ticks.Busy < s.prev.Busy:
		// The first reading, or the counters went back (Mach's 32-bit tick counters wrap after weeks of uptime):
		// start over from this one rather than wait for the counters to pass the old reading again.
		t := r.Ticks
		s.prev, s.prevAt = &t, at
	case r.Ticks.Total > s.prev.Total && r.Ticks.Total-s.prev.Total >= s.MinTicks:
		pct := float64(r.Ticks.Busy-s.prev.Busy) / float64(r.Ticks.Total-s.prev.Total) * 100
		s.lastCPU = &pct
		if at.Sub(s.prevAt) > staleAfter {
			s.hot = 0 // the last hot poll was too long ago to be in a row with this one
		}
		if pct > hotCPU {
			s.hot++
		} else {
			s.hot = 0
		}
		t := r.Ticks
		s.prev, s.prevAt = &t, at
	}
	if s.lastCPU != nil {
		v := *s.lastCPU
		m.CPUPercent = &v
	}
	m.Level = level(r.Pressure, s.hot)
	return m
}

// System is the real Source: ps for the listing, and the machine's own figures where this build can read them
// (machine_darwin.go; elsewhere none).
type System struct{}

// Procs runs ps once for every process.
func (System) Procs(ctx context.Context) ([]Proc, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,time=,rss=")
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return ParseListing(out.String()), nil
}

// Machine reads this machine's figures.
func (System) Machine(ctx context.Context) (Reading, error) { return machine() }
