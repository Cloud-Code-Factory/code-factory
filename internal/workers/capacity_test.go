package workers_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const gib = 1 << 30

// The two numbers are suggested as a pair that fits both the machine's CPUs and its memory.
func TestSuggestedNumbersFitTheMachine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		machine                string
		cpus                   int
		memory                 float64 // GiB
		sessions, implementers int
	}{
		{"nothing known", 0, 0, 1, 1},
		{"1 CPU, 1 GB", 1, 0.9, 1, 1},
		{"2 CPUs, 4 GB", 2, 3.8, 1, 1},
		{"2 CPUs, 64 GB", 2, 62.7, 1, 2},
		{"a Raspberry Pi 5: 4 CPUs, 8 GB", 4, 7.87, 1, 4},
		{"a small Mac: 8 CPUs, 8 GB", 8, 8, 1, 5},
		{"8 CPUs, 16 GB", 8, 15.6, 2, 4},
		{"a Mac mini: 10 CPUs, 16 GB", 10, 16, 3, 3},
		{"10 CPUs, 32 GB", 10, 32, 3, 3},
		{"16 CPUs, 64 GB", 16, 62.7, 5, 3},
		{"64 CPUs, 256 GB", 64, 251, 21, 3},
		{"64 CPUs in a container of 8 GB", 64, 8, 1, 5},
		{"64 CPUs in a container of 512 MB", 64, 0.5, 1, 1},
		{"8 CPUs, memory not read", 8, 0, 2, 4},
	} {
		if got, want := workers.Suggest(c.cpus, int64(c.memory*gib)), (workers.Numbers{Sessions: c.sessions, Implementers: c.implementers}); got != want {
			t.Errorf("%s: %+v, want %+v", c.machine, got, want)
		}
	}
}

// What works at once is split so that a session gets about 3 implementers before there is another session.
func TestSplit(t *testing.T) {
	t.Parallel()
	for total, want := range map[int]workers.Numbers{0: {1, 1}, 1: {1, 1}, 2: {1, 2}, 3: {1, 3}, 4: {1, 4}, 5: {1, 5}, 6: {2, 3}, 7: {2, 3}, 8: {2, 4}, 9: {3, 3}, 10: {3, 3}} {
		if got := workers.Split(total); got != want {
			t.Errorf("%d at once: %+v, want %+v", total, got, want)
		}
	}
}

// The check reads the machine's total memory: a Mac's, a Linux machine's, and a container's own limit where it has one
// that is lower, under cgroup v2 or v1.
func TestTheCheckReadsTheMachinesMemory(t *testing.T) {
	t.Parallel()
	const meminfo = "MemTotal:        8251584 kB\nMemFree:         1165952 kB\n"
	const v2, v1 = "sys/fs/cgroup/memory.max", "sys/fs/cgroup/memory/memory.limit_in_bytes"
	for name, c := range map[string]struct {
		os    string
		files map[string]string
		want  int64
	}{
		"a Mac":                        {"Darwin", nil, 16 * gib},
		"Linux":                        {"Linux", map[string]string{"proc/meminfo": meminfo}, 8251584 * 1024},
		"a container with a limit":     {"Linux", map[string]string{"proc/meminfo": meminfo, v2: "2147483648\n"}, 2 * gib},
		"a container without one":      {"Linux", map[string]string{"proc/meminfo": meminfo, v2: "max\n"}, 8251584 * 1024},
		"a limit over the machine's":   {"Linux", map[string]string{"proc/meminfo": meminfo, v2: "68719476736\n"}, 8251584 * 1024},
		"cgroup v1 with a limit":       {"Linux", map[string]string{"proc/meminfo": meminfo, v1: "1073741824\n"}, gib},
		"cgroup v1 without one":        {"Linux", map[string]string{"proc/meminfo": meminfo, v1: "9223372036854771712\n"}, 8251584 * 1024},
		"a limit alone":                {"Linux", map[string]string{v2: "2147483648\n"}, 2 * gib},
		"a machine that doesn't say":   {"Linux", map[string]string{"proc/other": ""}, 0},
		"a Mac's files aren't Linux's": {"Darwin", map[string]string{"proc/meminfo": meminfo}, 16 * gib},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeSSH(t)
			f.worker("box", c.os, "arm64", 4)
			f.tool("box", "sysctl", fmt.Sprintf(`[ "$*" = "-n hw.memsize" ] && echo %d`, int64(16*gib)))
			f.file("box", "root/proc/none", "")
			for file, body := range c.files {
				f.file("box", filepath.Join("root", file), body)
			}
			if r := f.ssh().Check(context.Background(), "box", accounts); r.Status != workers.Ready || r.Memory != c.want {
				t.Errorf("%s, memory %d, want %d", r.Status, r.Memory, c.want)
			}
		})
	}
}

// A worker whose numbers were left to the suggestion gets the pair from the first check that reads its CPUs, once: one
// whose numbers the operator set keeps them.
func TestSuggestedNumbersAreSetOnce(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{Workers: []config.Worker{
		{Alias: "new", SessionsAtOnce: 1, ImplementersAtOnce: 1, SuggestNumbers: true}, {Alias: "old", SessionsAtOnce: 4},
	}}
	numbers := func(alias string) workers.Numbers {
		w, _ := cfg.Worker(alias)
		return workers.Numbers{Sessions: w.SessionsAtOnce, Implementers: w.Implementers()}
	}
	check := func(r workers.Readiness, want, old workers.Numbers) {
		t.Helper()
		for _, alias := range []string{"new", "old", "gone"} {
			if err := workers.SetSuggested(cfg, alias, "", r); err != nil {
				t.Fatal(err)
			}
		}
		if got := numbers("new"); got != want {
			t.Errorf("new: %+v, want %+v", got, want)
		}
		if got := numbers("old"); got != old {
			t.Errorf("old: %+v, want %+v", got, old)
		}
	}
	old := workers.Numbers{Sessions: 4, Implementers: 5}
	check(workers.Readiness{Status: workers.Unreachable}, workers.Numbers{Sessions: 1, Implementers: 1}, old)
	check(workers.Readiness{Status: workers.NotReady, CPUs: 8, Memory: 16 * gib}, workers.Numbers{Sessions: 2, Implementers: 4}, old)
	check(workers.Readiness{Status: workers.Ready, CPUs: 64, Memory: 256 * gib}, workers.Numbers{Sessions: 2, Implementers: 4}, old)
}

// The Mac keeps half of its memory for the apps the operator has open, where a worker keeps a quarter.
func TestSuggestedNumbersLeaveTheMacRoomForApps(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		machine string
		cpus    int
		memory  int64 // GiB
		want    *workers.Numbers
	}{
		{"8 CPUs, 16 GB", 8, 16, &workers.Numbers{Sessions: 2, Implementers: 3}},
		{"a small Mac: 8 CPUs, 8 GB", 8, 8, &workers.Numbers{Sessions: 1, Implementers: 3}},
		{"the least a Mac has: 2 CPUs, 4 GB", 2, 4, &workers.Numbers{Sessions: 1, Implementers: 1}},
		{"less than a session and an implementer take", 4, 2, &workers.Numbers{Sessions: 1, Implementers: 1}},
		{"12 CPUs, 64 GB: one implementer a CPU", 12, 64, &workers.Numbers{Sessions: 4, Implementers: 3}},
		{"memory not read", 8, 0, nil},
		{"CPUs not read", 0, 16, nil},
		{"nothing read", 0, 0, nil},
	} {
		got := workers.SuggestMac(c.cpus, c.memory*gib)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.machine, got, c.want)
		}
	}
	if got := workers.Suggest(8, 16*gib); got != (workers.Numbers{Sessions: 2, Implementers: 4}) {
		t.Errorf("a worker as big: %+v", got)
	}
}
