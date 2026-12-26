package workers

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// How many sessions and implementers at once are suggested for a worker, from its CPUs and memory. A job is one Claude
// Code session, and its implementers are subagents inside it: so memory is set aside for each session, and what an
// implementer adds is mostly the builds and tests it runs.

const (
	// sessionMemory is the memory set aside for one session: claude itself and the MCP servers it starts, without the
	// commands it runs.
	//
	// Measured on 2026-12-25 on a Raspberry Pi 5 (Debian 13, Linux 6.18 arm64, 16 KB pages, 4 CPUs, 8 GB) with Claude
	// Code 2.1.358: every 15 seconds for 23 minutes (94 samples), the proportional set size (Pss in
	// /proc/<pid>/smaps_rollup, and SwapPss too in the last 17 minutes) of a session that was running a subagent to
	// implement an issue of this repo. claude itself was 235 to 305 MB, as one process: its subagents run inside it.
	//
	// That is one session on one machine, over its first 25 minutes. It ran no MCP server as a process of its own,
	// macOS wasn't measured, and neither was a session of many hours or one with several subagents at once, which may
	// hold more. So the amount set aside is over three times what was measured, to leave room for those.
	sessionMemory = 1 << 30
	// ImplementerMemory is the memory set aside for what one implementer runs. It is a starting point, not a measurement
	// of builds in general, which differ by repo: the commands the session above ran, one suite at a time, came to 686 MB
	// at most (this repo's Go and web tests among them; Docker containers aren't counted).
	ImplementerMemory = 1 << 30
	// memoryKept is the part of a worker's memory, one in this many, left to its system and file cache.
	memoryKept = 4
	// macMemoryKept is the same for the Mac: half, as the operator's own apps are open there too. A starting point, not a
	// measurement.
	macMemoryKept = 2
	// sessionImplementers is how many implementers a session is given, about, before there is another session.
	sessionImplementers = 3
)

// Suggest is the sessions at once and implementers at once suggested for a machine with these CPUs and this much memory
// in bytes (0: not known, so the CPUs decide alone): the most implementers working at once, over all its sessions, that
// is within one a CPU and whose memory fits. At the least, 1 session with 1 implementer.
func Suggest(cpus int, memory int64) Numbers { return suggest(cpus, memory, memoryKept) }

// SuggestMac is Suggest for the Mac, which keeps more of its memory free (macMemoryKept); nil when its CPUs or its memory
// couldn't be read (0).
func SuggestMac(cpus int, memory int64) *Numbers {
	if cpus <= 0 || memory <= 0 {
		return nil
	}
	n := suggest(cpus, memory, macMemoryKept)
	return &n
}

// suggest is Suggest with one part in kept of the memory left free.
func suggest(cpus int, memory int64, kept int64) Numbers {
	for total := cpus; total > 1; total-- {
		n := Split(total)
		if need := int64(n.Sessions)*sessionMemory + int64(n.Sessions*n.Implementers)*ImplementerMemory; memory <= 0 || need <= memory-memory/kept {
			return n
		}
	}
	return Split(1)
}

// Split is total implementers working at once as sessions at once and implementers at once, whose product stays within
// it: a session gets about sessionImplementers before there is another.
func Split(total int) Numbers {
	sessions := max(1, total/sessionImplementers)
	return Numbers{Sessions: sessions, Implementers: max(1, total/sessions)}
}

// SessionsMemory is the memory set aside for the sessions of a machine with total implementers working at once (Split).
func SessionsMemory(total int) int64 { return int64(Split(total).Sessions) * sessionMemory }

// Suggested are the numbers suggested for the machine the check found (Suggest); nil when it read no CPUs.
func (r Readiness) Suggested() *Numbers {
	if r.CPUs <= 0 {
		return nil
	}
	n := Suggest(r.CPUs, r.Memory)
	return &n
}

// SuggestedFrom says what Suggested is based on: "8 CPUs and 16 GB of memory".
func (r Readiness) SuggestedFrom() string { return BasedOn(r.CPUs, r.Memory) }

// BasedOn says what a suggestion for a machine with these CPUs and this memory is based on (SuggestedFrom).
func BasedOn(n int, memory int64) string {
	cpus := fmt.Sprintf("%d CPUs", n)
	if n == 1 {
		cpus = "1 CPU"
	}
	if memory <= 0 {
		return cpus + " alone, as its memory couldn't be read"
	}
	gb := float64(memory) / (1 << 30)
	switch {
	case gb >= 10:
		return fmt.Sprintf("%s and %.0f GB of memory", cpus, gb)
	case gb >= 1:
		return fmt.Sprintf("%s and %.1f GB of memory", cpus, gb)
	}
	return fmt.Sprintf("%s and %d MB of memory", cpus, memory>>20)
}

// SetSuggested gives the worker alias the numbers suggested for the machine its check r found, when it was added with
// none (config.Worker.SuggestNumbers); a check that read nothing leaves that to the next. added is the worker's Added from
// before the check, so one added under the alias meanwhile gets nothing of it.
func SetSuggested(cfg *config.Config, alias, added string, r Readiness) error {
	n := r.Suggested()
	if n == nil {
		return nil
	}
	return cfg.SetSuggested(alias, added, n.Sessions, n.Implementers)
}

// memoryProbe is the part of the check's script that prints the machine's total memory, and on Linux its container's own
// limit, in a cgroup v2 or v1. It reads files with the shell alone, as the rest of the check does.
const memoryProbe = `case "$(uname -s)" in
Darwin) echo "memory $(sysctl -n hw.memsize 2>/dev/null)" ;;
Linux)
	if [ -r /proc/meminfo ]; then
		while read -r k v _; do [ "$k" = MemTotal: ] && echo "memory-kb $v" && break; done </proc/meminfo
	fi
	for f in /sys/fs/cgroup/memory.max /sys/fs/cgroup/memory/memory.limit_in_bytes; do
		[ -r "$f" ] && read -r v <"$f" && echo "memory-limit $v"
	done ;;
esac
`

// readMemory takes in a line of memoryProbe's: the lowest figure is what the machine has. No limit is printed as a word,
// or in cgroup v1 as a number over any machine's memory.
func (r *Readiness) readMemory(key, val string) {
	n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
	if err != nil || n <= 0 {
		return
	}
	if key == "memory-kb" {
		n *= 1024
	}
	if key == "memory-limit" && n >= 1<<60 {
		return
	}
	if r.Memory == 0 || n < r.Memory {
		r.Memory = n
	}
}
