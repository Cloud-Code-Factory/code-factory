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
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// macRig is a rig whose Manager tests this machine itself, as the Mac: over no connection, with a home of the test's own.
func macRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.onMac(t, r.Manager)
	return r
}

func (r *rig) onMac(t *testing.T, m *capacity.Manager) {
	r.on = capacity.Mac
	m.Cmd = func(ctx context.Context, worker, _ string, _ bool) *exec.Cmd {
		t.Errorf("the Mac's test ran something over a connection, on %q", worker)
		return exec.CommandContext(ctx, "false")
	}
	m.Read = func(context.Context, string) (resources.Reading, error) {
		t.Error("the Mac's memory was read as a worker's")
		return resources.Reading{}, errors.New("no")
	}
	m.Check = func(context.Context, string) (capacity.Machine, error) {
		t.Error("the Mac was checked as a worker")
		return capacity.Machine{}, errors.New("no")
	}
	m.Local = &capacity.Local{CPUs: 4, Env: append([]string{"HOME=" + r.home, "PATH=" + nodeOfAnyAge(t) + ":" + os.Getenv("PATH")}, r.env...),
		Memory: func(context.Context) (resources.Reading, error) { return (*r.memory.Load())() }}
}

// writeScript writes a script that can be run at once. A process forked while a file is open for writing holds it open
// until its own exec, and on Linux a script held so doesn't run ("text file busy"). The tests run in parallel, so another's
// fork could come at any time: syscall.ForkLock keeps every fork in this process out until the file is closed.
func writeScript(t *testing.T, path, script string) {
	t.Helper()
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte(script), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
}

// nodeOfAnyAge is a folder with this machine's node, saying it is new enough: these tests aren't about its version.
func nodeOfAnyAge(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeScript(t, filepath.Join(dir, "node"), "#!/bin/sh\n[ \"$1\" = --version ] && echo v99.0.0 && exit\nexec '"+node+"' \"$@\"\n")
	return dir
}

// The numbers tried on the Mac have its own suggestion among them, not the larger one a worker as big gets.
func TestTheNumbersOfCopiesTriedOnTheMac(t *testing.T) {
	t.Parallel()
	got := capacity.Copies(capacity.Machine{CPUs: 24, Memory: 64 * gb, Mac: true}) // 8 sessions of 3 by its CPUs
	if !slices.Equal(got, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 19, 24, 30, 36}) {
		t.Errorf("%v", got)
	}
	for cpus := 1; cpus < 100; cpus++ {
		for _, memory := range []int64{4, 16, 36, 128, 512} {
			n := workers.SuggestMac(cpus, memory*gb)
			if got := capacity.Copies(capacity.Machine{CPUs: cpus, Memory: memory * gb, Mac: true}); !slices.Contains(got, n.Sessions*n.Implementers) {
				t.Errorf("%d CPUs, %d GB: %v lacks the %+v suggested", cpus, memory, got, n)
			}
		}
	}
}

// The Mac's test stops once under 25% of its memory is available, where a worker's goes on to 15%.
func TestTheMacsTestLeavesMoreMemory(t *testing.T) {
	t.Parallel()
	r := macRig(t)
	// 16 GB less 1 GB for a session: 25% of it is 4 GB, so 11.1 GB in use is too much, and 10.9 GB isn't.
	r.reads(func() (resources.Reading, error) {
		if r.read("third") != "" {
			return reading(111*gb/10, 16*gb), nil
		}
		return reading(109*gb/10, 16*gb), nil
	})
	r.start(t, `[ "$COPY" -lt 3 ] || { echo $$ >~/third; sleep 300; }`)
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopMemory || len(st.Rounds) != 3 || passed(st) != 2 || st.Suggested == nil ||
		*st.Suggested != (workers.Numbers{Sessions: 1, Implementers: 2}) {
		t.Errorf("%+v", st)
	}
	r.gone(t, "third")
	if got := r.folders(); len(got) != 0 || r.isHeld() {
		t.Errorf("left on the Mac: %q; held %v", got, r.isHeld())
	}
}

func TestARoundThatWouldntFitOnTheMacIsntStarted(t *testing.T) {
	t.Parallel()
	r := macRig(t)
	// 6 of 16 GB in use: 1 copy of 4 GB beside a session's 1 leaves 5, over the 4 kept; 2 would leave 1.
	r.reads(func() (resources.Reading, error) { return reading(6*gb, 16*gb), nil })
	r.Work = shell("echo $COPY >>~/ran")
	r.Work.Memory = 4 * gb
	if _, err := r.Start(capacity.Mac); err != nil {
		t.Fatal(err)
	}
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopMemory || st.NotStarted != 2 || passed(st) != 1 || r.read("ran") != "1" {
		t.Errorf("%+v, ran %q", st, r.read("ran"))
	}
}

// The built-in workload itself, made small, runs here with the environment jobs get.
func TestTheBuiltInWorkloadRunsOnTheMac(t *testing.T) {
	t.Parallel()
	r := macRig(t)
	r.Work = workers.BuiltInWork()
	r.Work.Memory, r.Work.Units = 200<<20, 1
	if _, err := r.Start(capacity.Mac); err != nil {
		t.Fatal(err)
	}
	if st := r.wait(t, "a copy to pass", func(st workers.CapacityTest) bool { return ended(st) || passed(st) >= 1 }); passed(st) < 1 {
		t.Errorf("%+v", st)
	}
	r.Cancel(capacity.Mac)
	if got := r.folders(); len(got) != 0 {
		t.Errorf("left on the Mac: %q", got)
	}
}

// bystander is a process that isn't the test's, though it runs beside it and was started with its folder's name. It
// must outlive the test.
func bystander(t *testing.T) (alive func() bool) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "while :; do sleep 0.2; done", "code-factory/capacity")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-ended })
	return func() bool {
		select {
		case <-ended:
			return false
		default:
			return true
		}
	}
}

func (r *rig) stubbornRuns() bool {
	return !slices.ContainsFunc(stubbornPids, func(p string) bool { return r.read(p) == "" })
}

// However the Mac's test ends, nothing of it is left on the Mac, and nothing else is ended.
func TestTheMacsTestEndedLeavesNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		end  func(r *rig)
		want workers.CapacityStop
	}{
		"canceled": {func(r *rig) { r.Cancel(capacity.Mac) }, workers.StopCanceled},
		"quitting": {func(r *rig) { r.Close() }, workers.StopCanceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := macRig(t)
			alive := bystander(t)
			r.start(t, stubborn)
			r.wait(t, "its processes", func(workers.CapacityTest) bool { return r.stubbornRuns() })
			c.end(r)
			if st := r.State(capacity.Mac); st.Stopped != c.want || !ended(st) || st.Left != "" || st.Suggested != nil {
				t.Errorf("%+v", st)
			}
			for _, p := range stubbornPids {
				r.gone(t, p)
			}
			if got := r.folders(); len(got) != 0 || r.isHeld() || !alive() {
				t.Errorf("left on the Mac: %q; held %v; the other process runs %v", got, r.isHeld(), alive())
			}
		})
	}
}

// crashing is set in the process TestACrashLeavesNothingOnTheMac kills: the home and Code Factory's folder, as JSON.
const crashing = "CF_TEST_CAPACITY_CRASH"

// The other side of TestACrashLeavesNothingOnTheMac: a Code Factory that tests the Mac until it is killed.
func TestCrashHelper(t *testing.T) {
	var at [2]string
	if json.Unmarshal([]byte(os.Getenv(crashing)), &at) != nil {
		t.Skip("only for TestACrashLeavesNothingOnTheMac")
	}
	r := newRig(t)
	r.home = at[0]
	r.Manager = r.manager(t, at[1])
	r.onMac(t, r.Manager)
	r.start(t, stubborn)
	time.Sleep(time.Minute)
}

// crash has a Code Factory of its own (TestCrashHelper) test the rig's Mac with stubborn, and kills it as it does, and its
// guard first when guardToo.
func (r *rig) crash(t *testing.T, guardToo bool) {
	t.Helper()
	at, _ := json.Marshal([2]string{r.home, r.Dir})
	crash := exec.Command(os.Args[0], "-test.run=^TestCrashHelper$")
	crash.Env = append(os.Environ(), crashing+"="+string(at))
	if err := crash.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = crash.Process.Kill() })
	for deadline := time.Now().Add(60 * time.Second); !r.stubbornRuns(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("its processes never started")
		}
	}
	if guardToo {
		guards, _ := filepath.Glob(filepath.Join(r.home, workers.CapacityDir, "*", "guard"))
		if len(guards) != 1 {
			t.Fatalf("guards: %q", guards)
		}
		if out, err := exec.Command("kill", "-KILL", strings.TrimSpace(string(must(os.ReadFile(guards[0]))))).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	if err := crash.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = crash.Wait()
}

// leaving is set in the test binary TestAKilledTestBinaryLeavesNoWorkload kills: the file it writes the rig's home to.
const leaving = "CF_TEST_CAPACITY_LEAVE"

// The other side of TestAKilledTestBinaryLeavesNoWorkload: a test between the crash and Recover.
func TestLeavingHelper(t *testing.T) {
	file := os.Getenv(leaving)
	if file == "" {
		t.Skip("only for TestAKilledTestBinaryLeavesNoWorkload")
	}
	r := macRig(t)
	r.crash(t, true)
	if err := os.WriteFile(file+".new", []byte(r.home), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file+".new", file); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Minute)
}

// A test binary killed when nothing of the product's is left to end a workload leaves none of it: its watcher does
// (testwatch), and not before.
func TestAKilledTestBinaryLeavesNoWorkload(t *testing.T) {
	t.Parallel()
	r := macRig(t) // whose watcher ends the helper, should this binary be killed itself
	file := filepath.Join(r.home, "home")
	dir, err := os.MkdirTemp("", "leaving")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // stubborn's folder that can't be written included
		_ = exec.Command("chmod", "-R", "u+w", dir).Run()
		_ = os.RemoveAll(dir)
	})
	helper := exec.Command(os.Args[0], "-test.run=^TestLeavingHelper$")
	helper.Env = append(os.Environ(), leaving+"="+file, "TMPDIR="+dir)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = helper.Process.Kill(); _ = helper.Wait() })
	for deadline := time.Now().Add(90 * time.Second); r.read("home") == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the helper never got there")
		}
	}
	pids := map[string]int{}
	for _, name := range stubbornPids {
		pids[name] = must(strconv.Atoi(strings.TrimSpace(string(must(os.ReadFile(filepath.Join(r.read("home"), name)))))))
	}
	left := func() (names []string) {
		for name, pid := range pids {
			if testwatch.Running(pid) {
				names = append(names, name)
			}
		}
		return names
	}
	time.Sleep(1500 * time.Millisecond) // for a watcher that would end them too early
	if got := left(); len(got) != len(pids) {
		t.Fatalf("while the test binary lives, only %q still run", got)
	}
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait()
	for deadline := time.Now().Add(10 * time.Second); len(left()) != 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still running 10 s after the test binary: %q", left())
		}
	}
}

// A crash of Code Factory ends no local process by itself, as a lost connection would on a worker: the test's guard hears
// that its input ended and removes the test, and the next start of Code Factory does when the guard died too.
func TestACrashLeavesNothingOnTheMac(t *testing.T) {
	t.Parallel()
	for name, guardToo := range map[string]bool{"the guard lives on": false, "the guard dies too": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := macRig(t)
			alive := bystander(t)
			r.crash(t, guardToo)
			if guardToo && len(r.folders()) != 1 {
				t.Fatalf("before the restart: %q", r.folders())
			}

			released := make(chan string, 1)
			r.OnReleased = func(worker string) { released <- worker }
			r.Recover(func(worker string) bool { return worker == capacity.Mac })
			if !r.isHeld() {
				t.Error("jobs could start on the Mac while the test was being removed")
			}
			select {
			case worker := <-released:
				if worker != capacity.Mac {
					t.Errorf("released %q", worker)
				}
			case <-time.After(60 * time.Second):
				t.Fatal("not released within 60 s")
			}
			for _, p := range stubbornPids {
				r.gone(t, p)
			}
			if got := r.folders(); len(got) != 0 || r.isHeld() || !alive() {
				t.Errorf("left on the Mac: %q; held %v; the other process runs %v", got, r.isHeld(), alive())
			}
			if b, _ := os.ReadFile(filepath.Join(r.Dir, "capacity-tests.json")); string(b) != "{}" {
				t.Errorf("still remembered: %s", b)
			}
		})
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A Mac that lacks what the workload runs with is refused, saying which, with nothing run and nothing held.
func TestTheMacIsRefusedWithoutNodeOrGit(t *testing.T) {
	t.Parallel()
	const node, git = "echo v99.0.0", "echo git version 2.50.1"
	for name, c := range map[string]struct {
		node, git string // what each does; "" it isn't there
		memory    error
		want      string
	}{
		"no Node":        {"", git, nil, "the Mac has no Node, which the test runs with"},
		"an old Node":    {"echo v18.1.0", git, nil, "the Node on the Mac is too old for the test (v18.1.0, and it needs "},
		"a broken Node":  {"exit 1", git, nil, "the Node on the Mac doesn't run, and the test needs it"},
		"no git":         {node, "", nil, "the Mac has no git, which the test runs"},
		"Apple's stub":   {node, "echo no developer tools were found >&2; exit 1", nil, "the git on the Mac doesn't run, and the test needs it"},
		"neither":        {"", "", nil, "the Mac has no Node, which the test runs with, and no git"},
		"its memory":     {node, git, errors.New("host statistics failed"), "the Mac's memory couldn't be read, and the test needs to: host statistics failed"},
		"all it needs":   {node, git, nil, ""},
		"chatty startup": {"echo warning >&2; " + node, git, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := macRig(t)
			bin := t.TempDir()
			for tool, does := range map[string]string{"node": c.node, "git": c.git} {
				if does == "" {
					continue
				}
				writeScript(t, filepath.Join(bin, tool), "#!/bin/sh\n"+does+"\n")
			}
			r.Local.Env = []string{"HOME=" + r.home, "PATH=" + bin, "HOMEBREW_PREFIX=" + filepath.Join(r.home, "brew")}
			if c.memory != nil {
				r.reads(func() (resources.Reading, error) { return resources.Reading{}, c.memory })
			}
			_, err := r.Start(capacity.Mac)
			if c.want == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				r.Cancel(capacity.Mac)
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v, want %q", err, c.want)
			}
			if r.isHeld() || r.State(capacity.Mac).Phase != "" || len(r.folders()) != 0 {
				t.Errorf("held %v, %+v, %q", r.isHeld(), r.State(capacity.Mac), r.folders())
			}
		})
	}
}

// With an nvm default too old for it, the test runs on a new enough Node installed in nvm.
func TestTheMacsTestRunsOnANewerNodeThanTheDefault(t *testing.T) {
	t.Parallel()
	r := macRig(t)
	nvm := filepath.Join(r.home, ".nvm", "versions", "node")
	if err := os.MkdirAll(filepath.Join(nvm, "v99.0.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(nodeOfAnyAge(t), filepath.Join(nvm, "v99.0.0", "bin")); err != nil {
		t.Fatal(err)
	}
	old, bin := filepath.Join(nvm, "v25.2.0", "bin"), t.TempDir()
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	writeScript(t, filepath.Join(old, "node"), "#!/bin/sh\n[ \"$1\" = --version ] && echo v25.2.0 && exit\ntouch ~/ran-on-the-old\nexit 1\n")
	if err := os.Symlink(must(exec.LookPath("git")), filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	// This machine's own folders without its node: a test that finds that one proves nothing.
	r.Local.Env = []string{"HOME=" + r.home, "PATH=" + old + ":" + bin + ":/usr/bin:/bin", "HOMEBREW_PREFIX=" + filepath.Join(r.home, "brew")}
	r.Work = workers.BuiltInWork()
	r.Work.Memory, r.Work.Units = 200<<20, 1
	if _, err := r.Start(capacity.Mac); err != nil {
		t.Fatal(err)
	}
	if st := r.wait(t, "a copy to pass", func(st workers.CapacityTest) bool { return ended(st) || passed(st) >= 1 }); passed(st) < 1 {
		t.Errorf("%+v", st)
	}
	if r.read("ran-on-the-old") != "" {
		t.Error("the workload ran on the old Node")
	}
	r.Cancel(capacity.Mac)
}
