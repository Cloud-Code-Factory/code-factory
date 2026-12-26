package resources

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync"
)

// A worker's figures (ADR 0007), read over its connection with a shell script rather than this machine's own calls:
// a worker runs macOS or Linux, and code-factory installs nothing there to read them.
//
// Memory pressure on a worker:
//   - macOS: kern.memorystatus_vm_pressure_level, the same measure as this machine's.
//   - Linux: pressure stall information (PSI). In a container with a memory limit (a cgroup v2 namespace, whose
//     /sys/fs/cgroup has memory.max) it is the container's own memory.pressure and its limit, not the whole host's or
//     VM's /proc/pressure/memory and /proc/meminfo. It is critical when every task was stalled on memory for
//     LinuxPSICritical percent of the last 10 seconds ("full avg10") or more, warn when some task was ("some avg10"),
//     and also critical when available memory is below LinuxAvailableCritical of the total (warn below
//     LinuxAvailableWarn): the rule when PSI can't be read at all. Outside such a container, memory a VM's virtio
//     balloon holds (a Fly Sprite's) counts as available: the guest takes it back on demand, but /proc/meminfo leaves
//     it out of MemAvailable, so an idle VM would read as nearly full. Its size is balloon_inflate less
//     balloon_deflate in /proc/vmstat, in pages; a machine without those counters has no balloon. Only a balloon that
//     deflates on OOM (VIRTIO_BALLOON_F_DEFLATE_ON_OOM) counts: without it the guest takes the balloon out of MemTotal
//     too, so MemAvailable is already right.

// The Linux pressure thresholds.
const (
	LinuxPSICritical       = 10.0 // full avg10, percent: critical
	LinuxPSIWarn           = 10.0 // some avg10, percent: warn
	LinuxAvailableCritical = 0.05 // available memory under this fraction of the total: critical
	LinuxAvailableWarn     = 0.10 // under this: warn
)

// pressureScript prints the machine's figures as "key value" lines, for macOS or Linux; ParseRemote reads them.
const pressureScript = `os=$(uname -s)
echo "os $os"
case "$os" in
Darwin)
	echo "level $(sysctl -n kern.memorystatus_vm_pressure_level 2>/dev/null)"
	echo "memsize $(sysctl -n hw.memsize 2>/dev/null)"
	echo "ncpu $(sysctl -n hw.ncpu 2>/dev/null)"
	echo "cpupct $(ps -A -o %cpu= 2>/dev/null | awk '{s+=$1} END {print s+0}')"
	vm_stat 2>/dev/null | sed 's/^/vm /'
	;;
Linux)
	head -n 1 /proc/stat
	grep -E '^(MemTotal|MemAvailable):' /proc/meminfo
	cg=/sys/fs/cgroup
	if [ -r $cg/memory.max ] && [ "$(cat $cg/memory.max)" != max ]; then
		echo "cgmax $(cat $cg/memory.max)"
		echo "cgcurrent $(cat $cg/memory.current 2>/dev/null)"
		echo "cginactive $(awk '$1=="inactive_file"{print $2}' $cg/memory.stat 2>/dev/null)"
		if [ -r $cg/memory.pressure ]; then sed 's/^/psi /' $cg/memory.pressure; fi
	elif [ -r /proc/pressure/memory ]; then
		sed 's/^/psi /' /proc/pressure/memory
	fi
	# Only a balloon that deflates on OOM (feature bit 2) is still in MemTotal: without it, the guest drops it from there.
	bf=$(cat /sys/bus/virtio/drivers/virtio_balloon/virtio*/features 2>/dev/null | head -n 1)
	if [ "$(printf '%s' "$bf" | cut -c3)" = 1 ]; then
		awk '$1=="balloon_inflate"{i=$2;b=1} $1=="balloon_deflate"{d=$2} END{if(b)print "balloon", i-d}' /proc/vmstat 2>/dev/null
	fi
	echo "pagesize $(getconf PAGESIZE 2>/dev/null)"
	;;
esac
# Whether the figures are there says whether the read worked, not the last command's status.
true
`

// addressScript prints the machine's addresses, loopback ones left out, as "addr address" lines.
const addressScript = `case "$os" in
Darwin) ifconfig 2>/dev/null | awk '/^[^ \t]/{i=$1} i!="lo0:"&&($1=="inet"||$1=="inet6"){print "addr", $2}' ;;
Linux)
	a=$(hostname -I 2>/dev/null) || a=$(ip -o addr 2>/dev/null | awk '$2!="lo"&&($3=="inet"||$3=="inet6"){sub("/.*","",$4); print $4}')
	for i in $a; do echo "addr $i"; done
	;;
esac
`

// readScript is pressureScript, the addresses, and then a process listing, as System's ps prints it.
const readScript = pressureScript + addressScript + "echo ps\nps -A -o pid=,ppid=,time=,rss=\n"

// ParseRemote reads what the worker's script printed: its figures and its process listing (after a "ps" line). An
// OS other than macOS or Linux, or output without memory figures, is an error.
func ParseRemote(out string) (Reading, []Proc, error) {
	head, listing, _ := strings.Cut(out, "\nps\n")
	f := map[string]string{}
	var vm, psi []string
	var addrs []netip.Addr
	for _, l := range strings.Split(head, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(l), " ")
		v = strings.TrimSpace(v)
		switch k {
		case "vm":
			vm = append(vm, v)
		case "psi":
			psi = append(psi, v)
		case "addr":
			if a, err := netip.ParseAddr(v); err == nil && !a.Unmap().IsLoopback() {
				addrs = append(addrs, a.Unmap().WithZone(""))
			}
		case "":
		default:
			f[strings.TrimSuffix(k, ":")] = v
		}
	}
	var r Reading
	var err error
	switch f["os"] {
	case "Darwin":
		r, err = parseDarwin(f, vm)
	case "Linux":
		r, err = parseLinux(f, psi)
	default:
		err = fmt.Errorf("a worker on %q: no figures", f["os"])
	}
	if err != nil {
		return Reading{}, nil, err
	}
	r.Addresses = addrs
	return r, ParseListing(listing), nil
}

func num(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSuffix(strings.Fields(s + " x")[0], "."), 10, 64)
	return n
}

func parseDarwin(f map[string]string, vm []string) (Reading, error) {
	r := Reading{MemoryTotal: num(f["memsize"]), Pressure: pressureName(int(num(f["level"])))}
	if r.MemoryTotal <= 0 {
		return Reading{}, errors.New("no hw.memsize")
	}
	if n := num(f["ncpu"]); n > 0 {
		if pct, err := strconv.ParseFloat(f["cpupct"], 64); err == nil {
			pct = min(pct/float64(n), 100)
			r.CPU = &pct
		}
	}
	// vm_stat: memory used as Activity Monitor counts it, as this machine's (machine_darwin.go).
	var page int64
	pages := map[string]int64{}
	for _, l := range vm {
		if _, rest, ok := strings.Cut(l, "page size of "); ok {
			page = num(rest)
			continue
		}
		if k, v, ok := strings.Cut(l, ":"); ok {
			pages[strings.Trim(k, `"`)] = num(strings.TrimSpace(v))
		}
	}
	if page > 0 {
		app := max(pages["Anonymous pages"]-pages["Pages purgeable"], 0)
		r.MemoryUsed = (app + pages["Pages wired down"] + pages["Pages occupied by compressor"]) * page
	}
	return r, nil
}

func parseLinux(f map[string]string, psi []string) (Reading, error) {
	var r Reading
	// cpu user nice system idle iowait irq softirq steal …, in USER_HZ (100 a second).
	if c := strings.Fields(f["cpu"]); len(c) >= 4 {
		var t [8]uint64
		for i := 0; i < len(c) && i < 8; i++ {
			t[i], _ = strconv.ParseUint(c[i], 10, 64)
		}
		busy := t[0] + t[1] + t[2] + t[5] + t[6] + t[7]
		r.Ticks = Ticks{Busy: busy, Total: busy + t[3] + t[4]}
	}
	total, avail := num(f["MemTotal"])*1024, num(f["MemAvailable"])*1024
	if cgmax := num(f["cgmax"]); cgmax > 0 && (total == 0 || cgmax < total) {
		// The container's limit: its own memory, less the file cache it could drop.
		total, avail = cgmax, max(cgmax-num(f["cgcurrent"])+num(f["cginactive"]), 0)
	} else if balloon := num(f["balloon"]); balloon > 0 {
		// A VM's balloon: the guest takes it back on demand, so it is available.
		page := num(f["pagesize"])
		if page <= 0 {
			page = 4096
		}
		avail = min(avail+balloon*page, total)
	}
	if total <= 0 {
		return Reading{}, errors.New("no MemTotal")
	}
	r.MemoryTotal, r.MemoryUsed = total, min(max(total-avail, 0), total)
	r.Pressure = linuxPressure(psi, float64(avail)/float64(total))
	return r, nil
}

// linuxPressure is the pressure's name from PSI's lines and the fraction of memory available: the worse of the two.
func linuxPressure(psi []string, avail float64) string {
	p := PressureNormal
	switch {
	case avail < LinuxAvailableCritical:
		return PressureCritical
	case avail < LinuxAvailableWarn:
		p = PressureWarn
	}
	for _, l := range psi {
		kind, rest, _ := strings.Cut(l, " ")
		for _, kv := range strings.Fields(rest) {
			v, ok := strings.CutPrefix(kv, "avg10=")
			if !ok {
				continue
			}
			x, err := strconv.ParseFloat(v, 64)
			switch {
			case err != nil:
			case kind == "full" && x >= LinuxPSICritical:
				return PressureCritical
			case kind == "some" && x >= LinuxPSIWarn:
				p = PressureWarn
			}
		}
	}
	return p
}

// RemotePressure reads a worker's memory pressure, with the figures the same run of the script prints (its processes
// aside), running it with run (over its connection).
func RemotePressure(ctx context.Context, run func(ctx context.Context, script string) ([]byte, error)) (Reading, error) {
	out, err := run(ctx, pressureScript)
	if err != nil {
		return Reading{}, err
	}
	r, _, err := ParseRemote(string(out))
	return r, err
}

// Remote is a worker's Source: one run of the script per sample reads its figures and its listing together.
type Remote struct {
	Run func(ctx context.Context, script string) ([]byte, error)

	mu    sync.Mutex
	procs []Proc // the listing Machine read, for the Procs that follows it
	had   bool
	addrs []netip.Addr // the addresses the last Machine read; none when it failed
}

// Machine runs the script and keeps the listing it printed for Procs.
func (r *Remote) Machine(ctx context.Context) (Reading, error) {
	out, err := r.Run(ctx, readScript)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.procs, r.had, r.addrs = nil, false, nil
	if err != nil {
		return Reading{}, err
	}
	reading, procs, err := ParseRemote(string(out))
	if err != nil {
		return Reading{}, err
	}
	r.procs, r.had, r.addrs = procs, true, reading.Addresses
	return reading, nil
}

// Procs is the listing the last Machine read, or a run of its own when there was none.
func (r *Remote) Procs(ctx context.Context) ([]Proc, error) {
	r.mu.Lock()
	if r.had {
		ps := r.procs
		r.procs, r.had = nil, false
		r.mu.Unlock()
		return ps, nil
	}
	r.mu.Unlock()
	out, err := r.Run(ctx, readScript)
	if err != nil {
		return nil, err
	}
	_, ps, err := ParseRemote(string(out))
	return ps, err
}

// Remotes are the workers' samplers, one per worker alias, made on first use.
type Remotes struct {
	// Run runs script on the worker alias over its connection.
	Run func(ctx context.Context, alias, script string) ([]byte, error)

	mu sync.Mutex
	s  map[string]*Sampler
}

// Sample is Sampler.Sample on the worker alias.
func (rs *Remotes) Sample(ctx context.Context, alias string, roots map[string]int) (*Machine, map[string]Use) {
	rs.mu.Lock()
	if rs.s == nil {
		rs.s = map[string]*Sampler{}
	}
	s, ok := rs.s[alias]
	if !ok {
		s = &Sampler{MinTicks: TicksPerSecond, MaxGap: maxCPUGap, Src: &Remote{Run: func(ctx context.Context, script string) ([]byte, error) { return rs.Run(ctx, alias, script) }}}
		rs.s[alias] = s
	}
	rs.mu.Unlock()
	return s.Sample(ctx, roots)
}

// Addresses are the addresses the worker alias's last Sample read along with its figures; none when it failed.
func (rs *Remotes) Addresses(alias string) []netip.Addr {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	s, ok := rs.s[alias]
	if !ok {
		return nil
	}
	r := s.Src.(*Remote)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.addrs
}

// Forget drops what is kept of the worker alias, once it is removed.
func (rs *Remotes) Forget(alias string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	delete(rs.s, alias)
}

// Pressure reads the worker alias's memory pressure and figures (RemotePressure).
func (rs *Remotes) Pressure(ctx context.Context, alias string) (Reading, error) {
	return RemotePressure(ctx, func(ctx context.Context, script string) ([]byte, error) { return rs.Run(ctx, alias, script) })
}
