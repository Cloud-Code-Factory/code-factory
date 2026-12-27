package capacity_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const gb = int64(1) << 30

// rig is a Manager whose worker is this machine's /bin/sh with a home of the test's own, and whose memory is what the test
// says: 32 GB with 2 GB in use, unless it says otherwise.
type rig struct {
	*capacity.Manager
	on     string // the machine it tests: a worker, box, unless it says otherwise (macRig)
	home   string
	memory atomic.Pointer[func() (resources.Reading, error)]
	down   atomic.Bool // the worker doesn't answer
	sh     string      // its shell
	env    []string    // more of its environment
	posix  bool        // that shell runs the scripts' own shells too, as /bin/sh

	mu       sync.Mutex
	held     int // holds not released
	holds    int
	sent     []string
	commands []*exec.Cmd
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{on: "box", home: t.TempDir(), sh: "/bin/sh"}
	// What a test leaves when this test binary dies is ended then. TestCrashHelper has no watcher of its own: what is left
	// when it dies is for the product to remove, and for the watcher of the binary that started it.
	if os.Getenv(crashing) == "" {
		if err := testwatch.Folder(r.home); err != nil {
			t.Fatal(err)
		}
	}
	r.reads(func() (resources.Reading, error) { return reading(2*gb, 32*gb), nil })
	r.Manager = r.manager(t, t.TempDir())
	return r
}

// manager is a Manager for the rig's worker with its folder here, as after a restart when that is an earlier one's.
func (r *rig) manager(t *testing.T, dir string) *capacity.Manager {
	m := &capacity.Manager{
		Dir: dir, LookEvery: 50 * time.Millisecond, RetryEvery: 100 * time.Millisecond,
		Cmd: func(ctx context.Context, _, script string, _ bool) *exec.Cmd {
			if r.down.Load() {
				return exec.CommandContext(ctx, "/bin/sh", "-c", "echo no route >&2; exit 255")
			}
			if r.posix {
				script = strings.ReplaceAll(script, "/bin/sh -c", r.sh+" --posix -c")
			}
			cmd := exec.CommandContext(ctx, r.sh, "-c", script)
			cmd.Env = append([]string{"HOME=" + r.home, "PATH=" + os.Getenv("PATH"), "ANTHROPIC_API_KEY=secret"}, r.env...)
			r.mu.Lock()
			defer r.mu.Unlock()
			r.sent, r.commands = append(r.sent, script), append(r.commands, cmd)
			return cmd
		},
		Read: func(context.Context, string) (resources.Reading, error) { return (*r.memory.Load())() },
		Hold: func(string) (func(), error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.held++
			r.holds++
			return sync.OnceFunc(func() { r.mu.Lock(); defer r.mu.Unlock(); r.held-- }), nil
		},
		Check: func(context.Context, string) (capacity.Machine, error) {
			return capacity.Machine{CPUs: 4, Memory: 8 * gb}, nil
		},
	}
	t.Cleanup(m.Close)
	return m
}

func (r *rig) reads(f func() (resources.Reading, error)) { r.memory.Store(&f) }

func reading(used, total int64) resources.Reading {
	return resources.Reading{MemoryUsed: used, MemoryTotal: total, Pressure: resources.PressureNormal}
}

func (r *rig) isHeld() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.held > 0 }

// shell is a workload whose copies run command, in a folder of their own and with their number in $COPY, and hold as the
// built-in one's do. It takes no memory.
func shell(command string) workers.CapacityWork {
	quoted, _ := json.Marshal(command)
	return workers.CapacityWork{Script: `const fs = require("node:fs");
const [number, , , folder] = process.argv.slice(2);
fs.mkdirSync(folder);
const ran = require("node:child_process").spawnSync("/bin/sh", ["-c", ` + string(quoted) + `],
	{ cwd: folder, env: { ...process.env, COPY: number }, stdio: ["ignore", "inherit", "inherit"] });
if (ran.status !== 0) process.exit(ran.status ?? 1);
fs.writeSync(3, number + " 0\n");
process.stdin.on("end", () => process.exit(0)).resume();
`}
}

// start starts a test whose copies run command.
func (r *rig) start(t *testing.T, command string) {
	t.Helper()
	r.Work = shell(command)
	if _, err := r.Start(r.on); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) wait(t *testing.T, what string, ok func(workers.CapacityTest) bool) workers.CapacityTest {
	t.Helper()
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		st := r.State(r.on)
		if ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", what, st)
		}
	}
}

func ended(st workers.CapacityTest) bool { return st.Phase == workers.CapacityDone }

func (r *rig) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(r.home, name))
	return strings.TrimSpace(string(b))
}

func (r *rig) has(name string) bool {
	_, err := os.Lstat(filepath.Join(r.home, name))
	return err == nil
}

func (r *rig) folders() []string {
	all, _ := filepath.Glob(filepath.Join(r.home, workers.CapacityDir, "*"))
	return all
}

// gone waits for the process whose pid is in the home's file name to be.
func (r *rig) gone(t *testing.T, name string) {
	t.Helper()
	pid := r.read(name)
	if pid == "" {
		t.Fatalf("no pid in %s", name)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		st, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		if err != nil || strings.HasPrefix(strings.TrimSpace(string(st)), "Z") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s, pid %s, still runs", name, pid)
		}
	}
}

// passed is the most copies that passed at once.
func passed(st workers.CapacityTest) int {
	n := 0
	for _, r := range st.Rounds {
		if r.Passed {
			n = r.Copies
		}
	}
	return n
}

func TestTheNumbersOfCopiesTried(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		machine capacity.Machine
		want    []int
	}{
		"4 CPUs, 8 GB":                   {capacity.Machine{CPUs: 4, Memory: 8 * gb}, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
		"8 CPUs, 16 GB":                  {capacity.Machine{CPUs: 8, Memory: 16 * gb}, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12}},
		"16 CPUs, 64 GB, suggested 15":   {capacity.Machine{CPUs: 16, Memory: 64 * gb}, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 19, 24}},
		"64 CPUs, 256 GB, suggested 63":  {capacity.Machine{CPUs: 64, Memory: 256 * gb}, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 19, 24, 30, 37, 46, 57, 63, 71, 89, 96}},
		"unknown CPUs":                   {capacity.Machine{Memory: 64 * gb}, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
		"17 CPUs, memory not known: odd": {capacity.Machine{CPUs: 17}, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 19, 24, 26}},
	} {
		if got := capacity.Copies(c.machine); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	for cpus := range 200 {
		for _, memory := range []int64{0, 2 * gb, 16 * gb, 128 * gb, 1024 * gb} {
			n := workers.Suggest(cpus, memory)
			got := capacity.Copies(capacity.Machine{CPUs: cpus, Memory: memory})
			if !slices.Contains(got, n.Sessions*n.Implementers) || got[0] != 1 || got[len(got)-1] < 10 {
				t.Errorf("%d CPUs, %d GB: %v lacks the %+v suggested", cpus, memory/gb, got, n)
			}
		}
	}
}

// The memory is read as every copy of a round holds its own, and a read that fails then is tried again: the round doesn't
// pass unseen.
func TestARoundPassesOnlyOnceItsMemoryWasRead(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.LookEvery = time.Hour // so a round is read as it starts and as its copies are done
	var reads atomic.Int32
	r.reads(func() (resources.Reading, error) {
		switch reads.Add(1) { // the first is before the round
		case 1, 2:
			return reading(2*gb, 32*gb), nil
		case 3:
			return resources.Reading{}, errors.New("timed out")
		}
		return reading(31*gb, 32*gb), nil
	})
	r.start(t, "sleep 0.5")
	if st := r.wait(t, "the end", ended); st.Stopped != workers.StopMemory || len(st.Rounds) != 1 || passed(st) != 0 || st.Suggested != nil {
		t.Errorf("%+v", st)
	}
}

// Each copy works in a folder of its own, and the most copies tried are the suggestion when all of them pass.
func TestATestRunsMoreAndMoreCopies(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, `echo "$(ls | wc -l | tr -d ' ')|$PWD|$ANTHROPIC_API_KEY" >>~/ran; echo built >built; sleep 0.3`)
	if !r.isHeld() {
		t.Error("the worker isn't held while its test runs")
	}
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopMost || st.Error != "" || len(st.Rounds) != 10 || passed(st) != 10 || st.NotStarted != 0 ||
		st.Suggested == nil || *st.Suggested != (workers.Numbers{Sessions: 3, Implementers: 3}) {
		t.Fatalf("%+v", st)
	}
	for i, x := range st.Rounds {
		if x.Copies != i+1 || x.Seconds < 0.3 || x.MemoryUsed != 2*gb || x.MemoryTotal != 32*gb {
			t.Errorf("round %d: %+v", i+1, x)
		}
	}
	ran := strings.Split(r.read("ran"), "\n")
	if len(ran) != 55 {
		t.Errorf("%d copies ran, want 55", len(ran))
	}
	for _, l := range ran {
		if !strings.HasPrefix(l, "0|") || !strings.HasSuffix(l, "|") || !strings.Contains(l, "/copy-") {
			t.Fatalf("a copy ran in %s", l)
		}
	}
	last := map[string]bool{}
	for _, l := range ran[len(ran)-10:] {
		last[l] = true
	}
	if len(last) != 10 {
		t.Errorf("the last 10 copies ran in %d folders", len(last))
	}
	if got := r.folders(); len(got) != 0 || r.isHeld() {
		t.Errorf("left on the worker: %q; held %v", got, r.isHeld())
	}
}

// A copy that has done its work holds its memory until the others have too.
func TestTheCopiesOfARoundOverlap(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, `echo $PPID >pid; [ "$COPY" = 1 ] || { sleep 0.5; kill -0 "$(cat ../copy-1/pid)" || { echo the first is gone; exit 1; }; }`)
	st := r.wait(t, "two copies", func(st workers.CapacityTest) bool { return ended(st) || passed(st) >= 2 })
	if ended(st) {
		t.Errorf("%+v", st)
	}
	r.Cancel("box")
}

// What a round's copies will take is looked at once, before any starts, and not again on top of what they then use.
func TestARoundThatWouldntFitIsntStarted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	// 2 of 16 GB in use, and 3 more for each copy that runs. 3 copies leave 4 GB beside the session's 1, over the 2.4 GB kept;
	// 4 would leave 1.
	r.reads(func() (resources.Reading, error) {
		used := 2 * gb
		if st := r.State("box"); len(st.Rounds) > 0 && !st.Rounds[len(st.Rounds)-1].Passed {
			used += 3 * gb * int64(len(st.Rounds))
		}
		return reading(used, 16*gb), nil
	})
	r.Work = shell("echo $COPY >>~/ran; sleep 0.2")
	r.Work.Memory = 3 * gb
	if _, err := r.Start("box"); err != nil {
		t.Fatal(err)
	}
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopMemory || st.NotStarted != 4 || len(st.Rounds) != 3 || passed(st) != 3 || st.Suggested == nil ||
		*st.Suggested != (workers.Numbers{Sessions: 1, Implementers: 3}) || st.Rounds[2].MemoryUsed != 11*gb {
		t.Errorf("%+v", st)
	}
	if ran := strings.Fields(r.read("ran")); len(ran) != 6 || slices.Contains(ran, "4") {
		t.Errorf("the copies that ran: %q", ran)
	}
}

// The built-in workload passes on a worker whose git has no identity, and on one whose settings would fail its commits and
// whose Node options would fail Node.
func TestTheBuiltInWorkloadIgnoresTheWorkersSettings(t *testing.T) {
	t.Parallel()
	for name, hostile := range map[string]bool{"no identity": false, "signing, hooks and templates": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			if hostile {
				hooks := filepath.Join(r.home, "template", "hooks")
				if err := os.MkdirAll(hooks, 0o700); err != nil {
					t.Fatal(err)
				}
				for _, hook := range []string{"pre-commit", "commit-msg", "post-checkout"} {
					if err := os.WriteFile(filepath.Join(hooks, hook), []byte("#!/bin/sh\ntouch ~/hooked "+r.home+"/hooked\nexit 1\n"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				settings := "[commit]\n\tgpgSign = true\n[gpg]\n\tprogram = false\n[core]\n\thooksPath = " + hooks +
					"\n[init]\n\ttemplateDir = " + filepath.Dir(hooks) + "\n"
				if err := os.WriteFile(filepath.Join(r.home, ".gitconfig"), []byte(settings), 0o600); err != nil {
					t.Fatal(err)
				}
				r.env = []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=commit.gpgSign", "GIT_CONFIG_VALUE_0=true",
					"GIT_TEMPLATE_DIR=" + filepath.Dir(hooks), "GIT_DIR=" + r.home, "NODE_OPTIONS=--require=/nowhere.js"}
			}
			r.Work = workers.BuiltInWork()
			r.Work.Memory, r.Work.Units = 160<<20, 1
			if _, err := r.Start("box"); err != nil {
				t.Fatal(err)
			}
			if st := r.wait(t, "a copy to pass", func(st workers.CapacityTest) bool { return ended(st) || passed(st) >= 1 }); passed(st) < 1 {
				t.Errorf("%+v", st)
			}
			r.Cancel("box")
			if got := r.folders(); len(got) != 0 || r.has("hooked") {
				t.Errorf("left on the worker: %q; a hook ran: %v", got, r.has("hooked"))
			}
		})
	}
}

// A test out of time suggests from what passed until then.
func TestATestOutOfTimeSuggestsWhatPassed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.Timeout = 9 * time.Second
	r.start(t, "sleep 5")
	if st := r.wait(t, "the end", ended); st.Stopped != workers.StopTime || passed(st) != 1 || len(st.Rounds) != 2 || st.Suggested == nil ||
		*st.Suggested != (workers.Numbers{Sessions: 1, Implementers: 1}) {
		t.Errorf("%+v", st)
	}
}

// Each stop ends the copies that run and removes everything, and the last number that passed is what is suggested.
func TestATestStopsWhenTheWorkerCantKeepUp(t *testing.T) {
	t.Parallel()
	// hold keeps a copy running until the test is stopped, once n run together.
	const hold = `[ "$COPY" -lt 3 ] || { echo $$ >~/third; sleep 300; }`
	third := func(r *rig) bool { return r.read("third") != "" }
	for name, c := range map[string]struct {
		command string
		memory  func(r *rig) resources.Reading
		want    workers.CapacityStop
	}{
		// 16 GB less 1 GB for a session: 15% of it is 2.4 GB, so 12.7 GB in use is too much, and 12.5 GB isn't.
		"memory": {hold, func(r *rig) resources.Reading {
			if third(r) {
				return reading(127*gb/10, 16*gb)
			}
			return reading(125*gb/10, 16*gb)
		}, workers.StopMemory},
		"pressure": {hold, func(r *rig) resources.Reading {
			x := reading(gb, 16*gb)
			if third(r) {
				x.Pressure = resources.PressureWarn
			}
			return x
		}, workers.StopPressure},
		"slow": {hold, func(*rig) resources.Reading { return reading(gb, 16*gb) }, workers.StopSlow},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.reads(func() (resources.Reading, error) { return c.memory(r), nil })
			r.start(t, c.command)
			st := r.wait(t, "the end", ended)
			if st.Stopped != c.want || len(st.Rounds) != 3 || passed(st) != 2 || st.Suggested == nil || *st.Suggested != (workers.Numbers{Sessions: 1, Implementers: 2}) {
				t.Errorf("%+v", st)
			}
			r.gone(t, "third")
			if got := r.folders(); len(got) != 0 || r.isHeld() {
				t.Errorf("left on the worker: %q; held %v", got, r.isHeld())
			}
		})
	}
}

// A machine that has too little memory for a copy isn't given one, and nothing is suggested.
func TestATestStartsNoCopyWithoutTheMemory(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.reads(func() (resources.Reading, error) { return reading(gb, 2*gb), nil }) // the other is a session's
	r.start(t, "touch ~/ran")
	if st := r.wait(t, "the end", ended); st.Stopped != workers.StopMemory || st.Suggested != nil || st.NotStarted != 1 || len(st.Rounds) != 0 || r.has("ran") {
		t.Errorf("%+v, ran %v", st, r.has("ran"))
	}
}

func TestAWorkloadThatFailsAloneSuggestsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, "echo \"it's broken\"; echo here >&2; exit 3")
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopFailed || st.ExitCode != 3 || st.Output != "it's broken\nhere\n" || len(st.Rounds) != 1 || st.Suggested != nil {
		t.Errorf("%+v", st)
	}
}

func TestAWorkloadThatFailsOnlyWithMoreCopiesSuggestsWhatPassed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, `[ "$COPY" -lt 2 ] || { echo no space left on device; exit 1; }; sleep 0.5`)
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopFailed || st.Output != "no space left on device\n" || len(st.Rounds) != 2 || passed(st) != 1 ||
		st.Suggested == nil || *st.Suggested != (workers.Numbers{Sessions: 1, Implementers: 1}) {
		t.Errorf("%+v", st)
	}
}

// stubborn starts processes of every kind a cleanup may miss: one that ignores a polite kill, one in a session of its own
// whose parent is gone, and one with none of the workload's environment. Each writes its pid. macOS has no setsid command.
const stubborn = `session() {
	if command -v setsid >/dev/null 2>&1; then setsid "$@"; else perl -MPOSIX -e 'POSIX::setsid() > 0 or die; exec @ARGV' "$@"; fi
}
mkdir locked && touch locked/file && chmod 500 locked
sh -c 'trap "" TERM; echo $$ >~/ignores; while :; do sleep 1; done' &
(session sh -c 'echo $$ >~/daemon; exec sleep 300' &)
env -i HOME="$HOME" PATH="$PATH" sh -c 'echo $$ >~/clean; exec sleep 300' &
wait`

var stubbornPids = []string{"ignores", "daemon", "clean"}

// However a test ends, all it started and made on the worker is gone, nothing else is, and the worker takes jobs again.
func TestATestEndedLeavesNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		end  func(r *rig)
		want workers.CapacityStop
	}{
		"canceled":    {func(r *rig) { r.Cancel("box") }, workers.StopCanceled},
		"out of time": {func(*rig) {}, workers.StopTime},
		"the connection dropped": {func(r *rig) {
			r.mu.Lock()
			defer r.mu.Unlock()
			_ = r.commands[0].Process.Kill() // the guard's, with all it had there
		}, workers.StopError},
		"the worker removed": {func(r *rig) { r.EndOn("box") }, ""},
		"shutting down":      {func(r *rig) { r.Close() }, workers.StopCanceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			others := filepath.Join(r.home, workers.CapacityDir)
			if err := os.MkdirAll(others, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(others, "mine"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if name == "out of time" {
				r.Timeout = 3 * time.Second
			}
			bystander := exec.Command("sleep", "300")
			if err := bystander.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = bystander.Process.Kill(); _ = bystander.Wait() }()
			r.start(t, stubborn+"\ntouch ~/after")
			r.wait(t, "its processes", func(workers.CapacityTest) bool {
				return r.read("ignores") != "" && r.read("daemon") != "" && r.read("clean") != ""
			})
			if name == "canceled" {
				// One at a time: a second start is the one under way.
				if again, err := r.Start("box"); err != nil || again.Phase != workers.CapacityRunning || len(again.Rounds) != 1 {
					t.Errorf("a second start: %+v %v", again, err)
				}
			}
			c.end(r)
			st := r.wait(t, "the end", func(st workers.CapacityTest) bool { return ended(st) || st.Phase == "" })
			if st.Stopped != c.want || st.Suggested != nil || st.Left != "" || r.has("after") {
				t.Errorf("%+v, after ran: %v", st, r.has("after"))
			}
			if name == "the worker removed" { // which waits only a little: the worker may still be cleaning up
				for deadline := time.Now().Add(30 * time.Second); (r.isHeld() || len(r.folders()) != 1) && time.Now().Before(deadline); {
					time.Sleep(20 * time.Millisecond)
				}
			}
			for _, p := range stubbornPids {
				r.gone(t, p)
			}
			if got := r.folders(); len(got) != 1 || filepath.Base(got[0]) != "mine" || !r.has(workers.CapacityDir+"/mine") {
				t.Errorf("on the worker: %q", got)
			}
			if bystander.ProcessState != nil || exec.Command("kill", "-0", strconv.Itoa(bystander.Process.Pid)).Run() != nil {
				t.Error("a process that isn't the test's was ended")
			}
			if r.isHeld() {
				t.Error("the worker is still held")
			}
			if _, err := r.Start("box"); name == "shutting down" && !errors.Is(err, capacity.ErrClosed) {
				t.Errorf("after Close: %v", err)
			}
		})
	}
}

// What a code-factory that died left is removed by the next one, once the worker answers. The worker is kept from jobs
// meanwhile, for a while.
func TestARestartRemovesWhatAnInterruptedTestLeft(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, stubborn)
	r.wait(t, "its processes", func(workers.CapacityTest) bool {
		return r.read("ignores") != "" && r.read("daemon") != "" && r.read("clean") != ""
	})
	r.down.Store(true) // from here on the first one reaches nothing, as if it were dead
	r.mu.Lock()
	_ = r.commands[0].Process.Kill()
	r.mu.Unlock()

	next := r.manager(t, r.Dir)
	next.HeldFor = 300 * time.Millisecond
	was := r.holds
	next.Recover(func(string) bool { return true })
	if r.holds != was+1 {
		t.Error("the worker wasn't held")
	}
	time.Sleep(400 * time.Millisecond)
	if len(r.folders()) != 1 {
		t.Fatalf("before it answers: %q", r.folders())
	}
	r.down.Store(false)
	remembered := func() bool {
		b, err := os.ReadFile(filepath.Join(r.Dir, "capacity-tests.json"))
		return err != nil || string(b) != "{}"
	}
	for deadline := time.Now().Add(20 * time.Second); remembered(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still remembered, with %q there", r.folders())
		}
	}
	if got := r.folders(); len(got) != 0 {
		t.Errorf("forgotten and still there: %q", got)
	}
	for _, p := range stubbornPids {
		r.gone(t, p)
	}
	next.Close()
	// Nothing is left to remember.
	sent := len(r.sent)
	r.manager(t, r.Dir).Recover(func(string) bool { t.Error("a test is still remembered"); return true })
	if len(r.sent) != sent {
		t.Error("the worker was reached for nothing")
	}
}

// The guard on the worker ends the test when it hears nothing from the Mac, with nobody asking it to.
func TestTheGuardEndsATestTheMacWentQuietOn(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	guard := strings.Replace(workers.CapacityGuardScript("quiet1", 600), "-lt 300 ]", "-lt 5 ]", 1)
	if guard == workers.CapacityGuardScript("quiet1", 600) {
		t.Fatal("the guard's silence isn't where this test looks for it")
	}
	cmd := r.Cmd(context.Background(), "box", guard, false)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	out, err := cmd.Output()
	if err != nil || string(out) != "here\nready\nclean\n" || len(r.folders()) != 0 {
		t.Errorf("%v %q, left %q", err, out, r.folders())
	}
}

// A test whose guard died with its worker is removed when the next one starts; one that still runs, another Mac's, isn't.
func TestATestRemovesWhatADeadOneLeftAndNotALiveOnes(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	dead := filepath.Join(r.home, workers.CapacityDir, "dead1")
	if err := os.MkdirAll(filepath.Join(dead, "copy-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dead, "guard"), []byte("999999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A link in its place is never followed.
	if err := os.MkdirAll(filepath.Join(r.home, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.home, "src", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(r.home, "src"), filepath.Join(r.home, workers.CapacityDir, "link1")); err != nil {
		t.Fatal(err)
	}
	other := r.Cmd(context.Background(), "box", workers.CapacityGuardScript("alive1", 600), false)
	stdin, _ := other.StdinPipe()
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); !r.has(workers.CapacityDir + "/alive1/guard"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the other guard never started")
		}
	}
	r.start(t, "exit 1")
	r.wait(t, "the end", ended)
	if r.has(workers.CapacityDir+"/dead1") || !r.has(workers.CapacityDir+"/alive1") || !r.has("src/file") {
		t.Errorf("on the worker: %q", r.folders())
	}
	_ = stdin.Close()
	_ = other.Wait()
}

// Removing what a dead test left may take longer than the worker has to answer.
func TestASlowCleanupOfADeadTestIsNotAWorkerThatDoesntAnswer(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.GuardStart = time.Second
	dead := filepath.Join(r.home, workers.CapacityDir, "dead1")
	if err := os.MkdirAll(dead, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dead, "guard"), []byte("999999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Its process ignores being asked to end, so it takes 2 seconds.
	left := exec.Command("/bin/sh", "-c", "trap '' TERM; while :; do sleep 0.1; done", "cf-capacity-test-dead1")
	if err := left.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = left.Wait() }()
	defer func() { _ = left.Process.Kill() }()
	r.start(t, "exit 1")
	if st := r.wait(t, "the end", ended); st.Stopped != workers.StopFailed || r.has(workers.CapacityDir+"/dead1") {
		t.Errorf("%+v, left %q", st, r.folders())
	}
}

// A worker removed while it doesn't answer isn't waited for long, and its guard still removes the test.
func TestRemovingAWorkerThatDoesntAnswerIsntHeldUp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, "touch ~/runs; sleep 300")
	r.wait(t, "its command", func(workers.CapacityTest) bool { return r.has("runs") })
	r.mu.Lock()
	guard := r.commands[0].Process
	r.mu.Unlock()
	if err := guard.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	r.EndOn("box")
	took := time.Since(began)
	if err := guard.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	if took > 15*time.Second || r.State("box").Phase != "" {
		t.Errorf("it took %s: %+v", took, r.State("box"))
	}
	for deadline := time.Now().Add(20 * time.Second); len(r.folders()) > 0 || r.isHeld(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("left %q, held %v", r.folders(), r.isHeld())
		}
	}
}

// A worker added again under the alias has nothing of the old one's test, and ending that leaves its own running, and
// remembered for a restart.
func TestAWorkerAddedAgainKeepsItsOwnTest(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	var added atomic.Value
	added.Store("first")
	r.Worker = func(alias string) (uses.Worker, error) {
		return uses.Worker{Alias: alias, Added: added.Load().(string)}, nil
	}
	r.start(t, "touch ~/old; sleep 300")
	r.wait(t, "its command", func(workers.CapacityTest) bool { return r.has("old") })
	added.Store("second")
	if st := r.State("box"); st.Phase != "" {
		t.Errorf("the new worker has the old one's test: %+v", st)
	}
	r.start(t, "touch ~/new; sleep 300")
	r.wait(t, "the new one's command", func(workers.CapacityTest) bool { return r.has("new") })
	r.EndOn("box")
	if st := r.State("box"); st.Phase != workers.CapacityRunning {
		t.Errorf("the new worker's test was ended: %+v", st)
	}
	b, err := os.ReadFile(filepath.Join(r.Dir, "capacity-tests.json"))
	var kept map[string][]string
	if err == nil {
		err = json.Unmarshal(b, &kept)
	}
	if err != nil || len(kept["box"]) != 1 {
		t.Errorf("remembered %s: %v", b, err)
	}
}

// A worker that has jobs, or that can't take the test, runs nothing and isn't kept from jobs.
func TestATestRefusedRunsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	no := errors.New("no")
	r.Check = func(context.Context, string) (capacity.Machine, error) {
		if !r.isHeld() {
			t.Error("checked before it was held")
		}
		return capacity.Machine{}, no
	}
	if _, err := r.Start("box"); !errors.Is(err, no) || r.isHeld() {
		t.Errorf("%v, held %v", err, r.isHeld())
	}
	r.Hold = func(string) (func(), error) { return nil, no }
	if _, err := r.Start("box"); !errors.Is(err, no) || len(r.sent) != 0 || r.State("box").Phase != "" {
		t.Errorf("%v, sent %q", err, r.sent)
	}
}

// The scripts work in bash too, which macOS's /bin/sh is.
func TestATestEndsInBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	r := newRig(t)
	r.sh, r.posix = bash, true
	r.start(t, "echo $$ >~/pid; sleep 300 & echo $! >~/child; wait")
	r.wait(t, "its processes", func(workers.CapacityTest) bool { return r.read("child") != "" })
	if st := r.Cancel("box"); st.Stopped != workers.StopCanceled || len(r.folders()) != 0 {
		t.Errorf("%+v, left %q", st, r.folders())
	}
	r.gone(t, "pid")
	r.gone(t, "child")
}
