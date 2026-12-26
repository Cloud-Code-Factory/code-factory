package resources

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// What the worker's script prints on a macOS worker (16 KiB pages).
const darwinOut = `os Darwin
level 4
memsize 34359738368
ncpu 8
cpupct 200.0
vm Mach Virtual Memory Statistics: (page size of 16384 bytes)
vm Pages free:                                    35228.
vm Pages wired down:                             100000.
vm Pages purgeable:                               10000.
vm "Translation faults":                    15915589664.
vm Anonymous pages:                              500000.
vm Pages occupied by compressor:                 200000.
ps
  100     1   0:02.00    4096
  200   100   1:35.00  102400
`

// On a Linux host (no container limit): /proc's figures and pressure.
const linuxOut = `os Linux
cpu  8000 100 2000 70000 500 0 400 0 0 0
MemTotal:       16000000 kB
MemAvailable:   12000000 kB
psi some avg10=0.00 avg60=0.00 avg300=0.00 total=0
psi full avg10=0.00 avg60=0.00 avg300=0.00 total=0
ps
    1     0 00:00:01  1000
   10     1 1-02:00:00  2048
`

func TestAMacOSWorkersReading(t *testing.T) {
	r, ps, err := ParseRemote(darwinOut)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pressure != PressureCritical {
		t.Errorf("pressure %q, want critical (level 4)", r.Pressure)
	}
	if r.MemoryTotal != 32<<30 {
		t.Errorf("total %d", r.MemoryTotal)
	}
	// (500000 anonymous - 10000 purgeable + 100000 wired + 200000 compressor) pages of 16 KiB.
	if want := int64(790000 * 16384); r.MemoryUsed != want {
		t.Errorf("used %d, want %d", r.MemoryUsed, want)
	}
	if r.CPU == nil || *r.CPU != 25 {
		t.Errorf("CPU %v, want 25%% (200%% over 8 cores)", r.CPU)
	}
	if len(ps) != 2 || ps[1] != (Proc{PID: 200, PPID: 100, CPUTime: 95, RSS: 102400 * 1024}) {
		t.Errorf("listing %+v", ps)
	}
}

func TestALinuxWorkersReading(t *testing.T) {
	r, ps, err := ParseRemote(linuxOut)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pressure != PressureNormal {
		t.Errorf("pressure %q, want normal", r.Pressure)
	}
	if r.MemoryTotal != 16000000*1024 || r.MemoryUsed != 4000000*1024 {
		t.Errorf("memory %d of %d", r.MemoryUsed, r.MemoryTotal)
	}
	// busy: user+nice+system+irq = 8000+100+2000+400; total adds idle and iowait.
	if r.Ticks != (Ticks{Busy: 10500, Total: 81000}) {
		t.Errorf("ticks %+v", r.Ticks)
	}
	if len(ps) != 2 || ps[1].CPUTime != 86400+7200 || ps[1].RSS != 2048*1024 {
		t.Errorf("listing %+v", ps)
	}
}

// In a container with a memory limit, the container's own cgroup is read: its limit is the total, and memory filled
// to under 5% available is critical, though PSI shows no stall.
func TestALinuxContainerNearItsLimitIsCritical(t *testing.T) {
	out := `os Linux
cpu  8000 0 2000 70000 0 0 0 0 0 0
MemTotal:       16000000 kB
MemAvailable:   12000000 kB
cgmax 268435456
cgcurrent 259153920
cginactive 0
psi some avg10=0.00 avg60=0.00 avg300=0.00 total=0
psi full avg10=0.00 avg60=0.00 avg300=0.00 total=0
`
	r, _, err := ParseRemote(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.MemoryTotal != 268435456 || r.MemoryUsed != 259153920 {
		t.Errorf("memory %d of %d, want the container's", r.MemoryUsed, r.MemoryTotal)
	}
	if r.Pressure != PressureCritical {
		t.Errorf("pressure %q, want critical", r.Pressure)
	}
}

func TestLinuxPressureThresholds(t *testing.T) {
	for _, c := range []struct {
		psi   []string
		avail float64
		want  string
	}{
		{[]string{"some avg10=0.00 avg60=0.00", "full avg10=0.00"}, 0.5, PressureNormal},
		{[]string{"some avg10=12.50 avg60=3.00", "full avg10=2.00"}, 0.5, PressureWarn},
		{[]string{"some avg10=40.00", "full avg10=10.00"}, 0.5, PressureCritical},
		{nil, 0.5, PressureNormal},    // no PSI: available memory alone
		{nil, 0.08, PressureWarn},     // under 10%
		{nil, 0.04, PressureCritical}, // under 5%
	} {
		if got := linuxPressure(c.psi, c.avail); got != c.want {
			t.Errorf("linuxPressure(%q, %v) = %q, want %q", c.psi, c.avail, got, c.want)
		}
	}
}

func TestAWorkerOnAnotherOSHasNoReading(t *testing.T) {
	if _, _, err := ParseRemote("os FreeBSD\n"); err == nil {
		t.Error("read figures from FreeBSD")
	}
}

// A worker's sampler reads its figures and its listing in one run, and its CPU figure comes from its ticks on Linux
// (one reading after the first) or from the reading itself on macOS (at once).
func TestRemotesSampleEachWorkerInOneRun(t *testing.T) {
	runs := map[string]int{}
	outs := map[string][]string{
		"mac": {darwinOut},
		"lin": {linuxOut, `os Linux
cpu  8500 100 2500 71000 500 0 400 0 0 0
MemTotal:       16000000 kB
MemAvailable:   12000000 kB
ps
   10     1 1-02:00:00  2048
`},
	}
	rs := &Remotes{Run: func(_ context.Context, alias, script string) ([]byte, error) {
		out := outs[alias][min(runs[alias], len(outs[alias])-1)]
		runs[alias]++
		return []byte(out), nil
	}}
	m, use := rs.Sample(context.Background(), "mac", map[string]int{"job:a": 200})
	if m == nil || m.CPUPercent == nil || *m.CPUPercent != 25 || m.Level != LevelCritical {
		t.Fatalf("mac machine %+v", m)
	}
	if u, ok := use["job:a"]; !ok || u.Memory != 102400*1024 {
		t.Errorf("mac job use %+v", use)
	}
	if runs["mac"] != 1 {
		t.Errorf("%d runs on mac, want 1", runs["mac"])
	}
	if m, _ := rs.Sample(context.Background(), "lin", nil); m == nil || m.CPUPercent != nil {
		t.Fatalf("lin's first reading %+v, want no CPU yet", m)
	}
	m, _ = rs.Sample(context.Background(), "lin", nil)
	// 1000 busy ticks of 2000.
	if m == nil || m.CPUPercent == nil || math.Abs(*m.CPUPercent-50) > 1e-9 {
		t.Fatalf("lin's second reading %+v", m)
	}
	if p, err := rs.Pressure(context.Background(), "mac"); err != nil || p.Pressure != PressureCritical {
		t.Errorf("mac's pressure %q, %v", p.Pressure, err)
	}
}

// A Linux container with a memory limit but no memory.pressure (an older kernel, or PSI off) still has a reading:
// the script doesn't fail, and the available-memory rule gives the pressure.
func TestALinuxContainerWithoutPressureFallsBackToAvailableMemory(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/uname", "#!/bin/sh\necho Linux\n")
	write("proc/stat", "cpu  100 0 100 800 0 0 0 0 0 0\n")
	write("proc/meminfo", "MemTotal: 16000000 kB\nMemAvailable: 8000000 kB\n")
	write("cg/memory.max", "1073741824\n")
	write("cg/memory.current", "1063741824\n")
	write("cg/memory.stat", "inactive_file 0\n")
	script := strings.NewReplacer("/sys/fs/cgroup", filepath.Join(root, "cg"), "/proc/", filepath.Join(root, "proc")+"/").
		Replace(pressureScript)
	run := func(ctx context.Context, script string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
		return cmd.Output()
	}
	p, err := RemotePressure(context.Background(), func(ctx context.Context, _ string) ([]byte, error) { return run(ctx, script) })
	if err != nil {
		t.Fatalf("pressure: %v", err)
	}
	if p.Pressure != PressureCritical {
		t.Errorf("pressure %q with 1%% of the limit available, want critical", p.Pressure)
	}
	if p.MemoryTotal != 1073741824 || p.MemoryUsed != 1063741824 {
		t.Errorf("%d of %d bytes used, want the container's", p.MemoryUsed, p.MemoryTotal)
	}
}

// An idle Fly Sprite (8 GB plan, kernel without PSI, no cgroup limit): its virtio balloon holds most of the memory,
// which /proc/meminfo leaves out of MemAvailable, though the guest takes it back on demand.
const spriteMemory = `os Linux
cpu  100 0 100 800 0 0 0 0 0 0
MemTotal:        7800000 kB
MemAvailable:     700000 kB
`

// balloonLines are the script's balloon lines for a balloon of kb kibibytes in 4 KiB pages.
func balloonLines(kb int64) string {
	return "balloon " + strconv.FormatInt(kb/4, 10) + "\npagesize 4096\n"
}

func TestABalloonsMemoryCountsAsAvailable(t *testing.T) {
	r, _, err := ParseRemote(spriteMemory + balloonLines(6800000))
	if err != nil {
		t.Fatal(err)
	}
	if r.MemoryTotal != 7800000*1024 {
		t.Errorf("total %d, want MemTotal", r.MemoryTotal)
	}
	if want := int64(300000 * 1024); r.MemoryUsed != want {
		t.Errorf("used %d, want %d (total less MemAvailable and the balloon)", r.MemoryUsed, want)
	}
	if r.Pressure != PressureNormal {
		t.Errorf("pressure %q, want normal", r.Pressure)
	}
}

func TestWithoutABalloonAvailableMemoryIsMemAvailable(t *testing.T) {
	r, _, err := ParseRemote(spriteMemory)
	if err != nil {
		t.Fatal(err)
	}
	if r.MemoryUsed != 7100000*1024 || r.Pressure != PressureWarn {
		t.Errorf("used %d, pressure %q, want 7100000 KiB and warn (9%% available)", r.MemoryUsed, r.Pressure)
	}
}

func TestABalloonNeverMakesUsedNegative(t *testing.T) {
	r, _, err := ParseRemote(spriteMemory + balloonLines(9000000))
	if err != nil {
		t.Fatal(err)
	}
	if r.MemoryUsed != 0 || r.MemoryTotal != 7800000*1024 || r.Pressure != PressureNormal {
		t.Errorf("memory %d of %d, pressure %q, want 0 used of MemTotal and normal", r.MemoryUsed, r.MemoryTotal, r.Pressure)
	}
}

func TestAContainerWithALimitIgnoresTheBalloon(t *testing.T) {
	out := `os Linux
MemTotal:       16000000 kB
MemAvailable:   12000000 kB
cgmax 268435456
cgcurrent 259153920
cginactive 0
` + balloonLines(6800000)
	r, _, err := ParseRemote(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.MemoryTotal != 268435456 || r.MemoryUsed != 259153920 || r.Pressure != PressureCritical {
		t.Errorf("memory %d of %d, pressure %q, want the container's own and critical", r.MemoryUsed, r.MemoryTotal, r.Pressure)
	}
}

func TestPSIStallIsCriticalWhateverTheBalloon(t *testing.T) {
	out := spriteMemory + balloonLines(6800000) + "psi some avg10=40.00\npsi full avg10=12.00\n"
	r, _, err := ParseRemote(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pressure != PressureCritical {
		t.Errorf("pressure %q, want critical (full avg10 12%%)", r.Pressure)
	}
}

// The script reads the balloon's size from /proc/vmstat on a VM whose balloon deflates on OOM (feature bit 2), and a
// machine without the counters (or without /proc/vmstat) still has a reading. A balloon that doesn't deflate on OOM
// is out of MemTotal already, so it isn't added.
func TestTheScriptReadsTheBalloonFromVmstat(t *testing.T) {
	for _, c := range []struct {
		name, vmstat, features string
		want                   string
	}{
		{"balloon", "nr_free_pages 1000\nballoon_inflate 2000000\nballoon_deflate 300000\nballoon_migrate 7\n", "0010000000\n", PressureNormal},
		{"balloon without deflate on OOM", "nr_free_pages 1000\nballoon_inflate 2000000\nballoon_deflate 300000\n", "1100000000\n", PressureWarn},
		{"no balloon counters", "nr_free_pages 1000\n", "0010000000\n", PressureWarn},
		{"no vmstat", "", "", PressureWarn},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				p := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write("bin/uname", "#!/bin/sh\necho Linux\n")
			write("proc/stat", "cpu  100 0 100 800 0 0 0 0 0 0\n")
			write("proc/meminfo", "MemTotal: 7800000 kB\nMemAvailable: 700000 kB\n")
			if c.vmstat != "" {
				write("proc/vmstat", c.vmstat)
			}
			if c.features != "" {
				write("virtio/drivers/virtio_balloon/virtio0/features", c.features)
			}
			script := strings.NewReplacer("/sys/fs/cgroup", filepath.Join(root, "cg"), "/sys/bus/virtio", filepath.Join(root, "virtio"),
				"/proc/", filepath.Join(root, "proc")+"/").Replace(pressureScript)
			cmd := exec.Command("/bin/sh", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			r, _, err := ParseRemote(string(out))
			if err != nil {
				t.Fatal(err)
			}
			if r.Pressure != c.want {
				t.Errorf("pressure %q, want %q; script printed:\n%s", r.Pressure, c.want, out)
			}
		})
	}
}

// A worker's addresses come with its figures, in the same run, IPv4-mapped ones as IPv4 and no loopback ones; a failed
// run, or a forgotten worker, has none.
func TestAWorkersAddressesComeWithItsFigures(t *testing.T) {
	out, runs := strings.Replace(linuxOut, "\nps\n", `
addr 192.168.1.30
addr ::ffff:10.0.0.9
addr fd00::30
addr fe80::1:2%en0
addr 127.0.0.1
addr ::1
addr nonsense
ps
`, 1), 0
	var fail error
	rs := &Remotes{Run: func(context.Context, string, string) ([]byte, error) { runs++; return []byte(out), fail }}
	if got := rs.Addresses("pi"); got != nil {
		t.Errorf("before any run: %v", got)
	}
	rs.Sample(context.Background(), "pi", nil)
	var got []string
	for _, a := range rs.Addresses("pi") {
		got = append(got, a.String())
	}
	if want := "192.168.1.30 10.0.0.9 fd00::30 fe80::1:2"; strings.Join(got, " ") != want || runs != 1 {
		t.Errorf("addresses %q in %d runs, want %q in one", got, runs, want)
	}
	fail = os.ErrDeadlineExceeded
	rs.Sample(context.Background(), "pi", nil)
	if got := rs.Addresses("pi"); got != nil {
		t.Errorf("after a failed run: %v", got)
	}
	fail = nil
	rs.Sample(context.Background(), "pi", nil)
	rs.Forget("pi")
	if got := rs.Addresses("pi"); got != nil {
		t.Errorf("once forgotten: %v", got)
	}
}

// The script prints the addresses of the machine it runs on, macOS's ifconfig and a Linux without hostname -I included.
func TestTheScriptPrintsTheAddresses(t *testing.T) {
	for name, c := range map[string]struct {
		tools map[string]string
		want  string
	}{
		"Linux": {map[string]string{"uname": "echo Linux", "hostname": `[ "$1" = -I ] && echo "192.168.1.30 fd00::30 "`}, "addr 192.168.1.30\naddr fd00::30\n"},
		"Linux without hostname -I": {map[string]string{"uname": "echo Linux", "hostname": "exit 1",
			"ip": `printf '%s\n' '1: lo    inet 127.0.0.1/8 scope host lo' '2: eth0    inet 192.168.1.30/24 brd 192.168.1.255 scope global eth0'`}, "addr 192.168.1.30\n"},
		"macOS": {map[string]string{"uname": "echo Darwin",
			"ifconfig": `printf '%s\n' 'lo0: flags=8049<UP> mtu 16384' '	inet 127.0.0.1 netmask 0xff000000' '	inet6 fe80::1%lo0 prefixlen 64 scopeid 0x1' 'en0: flags=8863<UP> mtu 1500' '	ether 00:00:00:00:00:00' '	inet6 fe80::1:2%en0 prefixlen 64 secured' '	inet 192.168.1.40 netmask 0xffffff00 broadcast 192.168.1.255'`},
			"addr fe80::1:2%en0\naddr 192.168.1.40\n"},
	} {
		dir := t.TempDir()
		for tool, body := range c.tools {
			if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", "-c", readScript)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(name, err)
		}
		head, _, _ := strings.Cut(string(out), "\nps\n")
		var got string
		for l := range strings.Lines(head + "\n") {
			if strings.HasPrefix(l, "addr ") {
				got += l
			}
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
