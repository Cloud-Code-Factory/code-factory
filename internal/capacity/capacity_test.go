package capacity_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const gb = int64(1) << 30

// rig is a Manager whose worker is this machine's /bin/sh with a home of the test's own, where gh clones a small repo of
// the test's, and whose memory is what the test says: 32 GB with 2 GB in use, unless it says otherwise.
type rig struct {
	*capacity.Manager
	home    string
	memory  atomic.Pointer[func() (resources.Reading, error)]
	down    atomic.Bool // the worker doesn't answer
	sh      string      // its shell
	noSetID bool        // it has no setsid, as macOS

	mu       sync.Mutex
	held     int // holds not released
	holds    int
	sent     []string
	commands []*exec.Cmd
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{home: t.TempDir(), sh: "/bin/sh"}
	bin, src := filepath.Join(r.home, "bin"), filepath.Join(r.home, "src")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	gh := "#!/bin/sh\n[ \"$1 $2 $3\" = 'repo clone acme/widgets' ] || { echo \"no repo $3\" >&2; exit 1; }\nexec git clone -q " + src + " \"$4\"\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/sh", "-c", `git init -q -b main "$0" && cd "$0" && echo one >file && git add . && git -c user.name=t -c user.email=t@example.com commit -q -m start`, src).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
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
			if r.noSetID {
				script = strings.ReplaceAll(script, "command -v setsid", "false")
				script = strings.ReplaceAll(script, "/bin/sh -c", r.sh+" --posix -c")
			}
			cmd := exec.CommandContext(ctx, r.sh, "-c", script)
			cmd.Env = []string{"HOME=" + r.home, "PATH=" + filepath.Join(r.home, "bin") + ":" + os.Getenv("PATH"), "ANTHROPIC_API_KEY=secret"}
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
		Check: func(context.Context, string, string) error { return nil },
	}
	t.Cleanup(m.Close)
	return m
}

func (r *rig) reads(f func() (resources.Reading, error)) { r.memory.Store(&f) }

func reading(used, total int64) resources.Reading {
	return resources.Reading{MemoryUsed: used, MemoryTotal: total, Pressure: resources.PressureNormal}
}

func (r *rig) isHeld() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.held > 0 }

func (r *rig) start(t *testing.T, command string) {
	t.Helper()
	if _, err := r.Start("box", "acme/widgets", command); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) wait(t *testing.T, what string, ok func(workers.CapacityTest) bool) workers.CapacityTest {
	t.Helper()
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		st := r.State("box")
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
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		st, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		if err != nil || strings.HasPrefix(strings.TrimSpace(string(st)), "Z") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s, pid %s, still runs", name, pid)
		}
	}
}

func passed(st workers.CapacityTest) int {
	n := 0
	for _, r := range st.Rounds {
		if r.Passed {
			n++
		}
	}
	return n
}

// The first run isn't counted, each copy has a clean clone of its own of the default branch, and the most copies tried
// are the suggestion when all of them pass.
func TestATestRunsMoreCopiesEachInAClone(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, `echo "$PWD|$(cat file)|$(git branch --show-current)|$(git status --porcelain)|$(git remote get-url origin)|$ANTHROPIC_API_KEY" >>~/ran; echo built >built; sleep 0.3`)
	if !r.isHeld() {
		t.Error("the worker isn't held while its test runs")
	}
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopMost || st.Error != "" || len(st.Rounds) != 10 || passed(st) != 10 || st.Suggested == nil ||
		*st.Suggested != (workers.Numbers{Sessions: 3, Implementers: 3}) {
		t.Fatalf("%+v", st)
	}
	for i, x := range st.Rounds {
		if x.Copies != i+1 || x.Seconds < 0.3 || x.MemoryUsed != 2*gb || x.MemoryTotal != 32*gb {
			t.Errorf("round %d: %+v", i+1, x)
		}
	}
	ran := strings.Split(r.read("ran"), "\n")
	if len(ran) != 1+55 {
		t.Errorf("it ran %d times, want once first and 55 more", len(ran))
	}
	for _, l := range ran {
		if !strings.HasSuffix(l, "|one|main||"+filepath.Join(r.home, "src")+"|") || !strings.Contains(l, "/copy-") {
			t.Fatalf("a copy ran in %s", l)
		}
	}
	last := map[string]bool{}
	for _, l := range ran[len(ran)-10:] {
		last[l] = true
	}
	if len(last) != 10 {
		t.Errorf("the last 10 copies ran in %d clones", len(last))
	}
	if got := r.folders(); len(got) != 0 || r.isHeld() {
		t.Errorf("left on the worker: %q; held %v", got, r.isHeld())
	}
}

// Each stop ends the copies that run and removes everything, and the last number that passed is what is suggested.
func TestATestStopsWhenTheWorkerCantKeepUp(t *testing.T) {
	t.Parallel()
	// hold keeps a copy running until the test is stopped, once n run together.
	const hold = `n=$(ls -d ../copy-* | grep -vc log); echo $$ >~/pid; [ "$n" -lt 3 ] || sleep 300`
	third := func(r *rig) bool { return len(r.State("box").Rounds) == 3 && r.State("box").Rounds[2].Seconds > 0 }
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
			r.gone(t, "pid")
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
	if st := r.wait(t, "the end", ended); st.Stopped != workers.StopMemory || st.Suggested != nil || r.has("ran") {
		t.Errorf("%+v, ran %v", st, r.has("ran"))
	}
}

func TestACommandThatFailsAloneSuggestsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(t, "echo \"it's broken\"; echo here >&2; exit 3")
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopFailed || st.ExitCode != 3 || st.Output != "it's broken\nhere\n" || len(st.Rounds) != 0 || st.Suggested != nil {
		t.Errorf("%+v", st)
	}
}

func TestACommandThatFailsOnlyWithMoreCopiesSaysSo(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	// Not mkdir: Ubuntu 26.04's says it made a folder that another mkdir made at the same moment.
	r.start(t, `(set -C; : >~/port) 2>/dev/null || { echo address already in use; exit 1; }; sleep 0.5; rm ~/port`)
	st := r.wait(t, "the end", ended)
	if st.Stopped != workers.StopFailed || st.Output != "address already in use\n" || len(st.Rounds) != 2 || passed(st) != 1 ||
		st.Suggested == nil || *st.Suggested != (workers.Numbers{Sessions: 1, Implementers: 1}) {
		t.Errorf("%+v", st)
	}
}

// stubborn starts processes of every kind a cleanup may miss: one that ignores a polite kill, one in a session of its own
// whose parent is gone, and one with none of the command's environment. Each writes its pid. macOS has no setsid command.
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
				if again, err := r.Start("box", "acme/other", "true"); err != nil || again.Repo != "acme/widgets" {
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
			if got := r.folders(); len(got) != 1 || filepath.Base(got[0]) != "mine" || !r.has("src/file") {
				t.Errorf("on the worker: %q", got)
			}
			if bystander.ProcessState != nil || exec.Command("kill", "-0", strconv.Itoa(bystander.Process.Pid)).Run() != nil {
				t.Error("a process that isn't the test's was ended")
			}
			if r.isHeld() {
				t.Error("the worker is still held")
			}
			if _, err := r.Start("box", "acme/widgets", "true"); name == "shutting down" && !errors.Is(err, capacity.ErrClosed) {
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
	guard := strings.Replace(workers.CapacityGuardScript("quiet1", 1800), "-lt 300 ]", "-lt 5 ]", 1)
	if guard == workers.CapacityGuardScript("quiet1", 1800) {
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
	if err := os.MkdirAll(filepath.Join(dead, "repo"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dead, "guard"), []byte("999999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A link in its place is never followed.
	if err := os.Symlink(filepath.Join(r.home, "src"), filepath.Join(r.home, workers.CapacityDir, "link1")); err != nil {
		t.Fatal(err)
	}
	other := r.Cmd(context.Background(), "box", workers.CapacityGuardScript("alive1", 1800), false)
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

// The command is only ever the script's input, and works whatever is in it; the repo's name is one quoted word.
func TestTheCommandIsNeverPartOfAShellLine(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	odd := `printf '%s\n' "it's" '$(touch ~/a)' > ~/odd # ; "
exit 7`
	r.start(t, odd)
	if st := r.wait(t, "the end", ended); st.ExitCode != 7 || st.Command != odd {
		t.Errorf("%+v", st)
	}
	if got := r.read("odd"); got != "it's\n$(touch ~/a)" || r.has("a") {
		t.Errorf("it printed %q", got)
	}
	for _, s := range r.sent {
		if strings.Contains(s, "touch ~/a") {
			t.Errorf("the command is in a script:\n%s", s)
		}
	}
	if _, err := r.Start("box", "x'; touch ~/b; '", "true"); err != nil {
		t.Fatal(err)
	}
	if st := r.wait(t, "the end", ended); st.Stopped != workers.StopError || !strings.Contains(st.Error, "no repo x'; touch ~/b; '") || r.has("b") {
		t.Errorf("%+v", st)
	}
}

// A worker that has jobs, or that can't take the test, runs nothing and isn't kept from jobs.
func TestATestRefusedRunsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	no := errors.New("no")
	r.Check = func(context.Context, string, string) error {
		if !r.isHeld() {
			t.Error("checked before it was held")
		}
		return no
	}
	if _, err := r.Start("box", "acme/widgets", "true"); !errors.Is(err, no) || r.isHeld() {
		t.Errorf("%v, held %v", err, r.isHeld())
	}
	r.Hold = func(string) (func(), error) { return nil, no }
	if _, err := r.Start("box", "acme/widgets", "true"); !errors.Is(err, no) || len(r.sent) != 0 || r.State("box").Phase != "" {
		t.Errorf("%v, sent %q", err, r.sent)
	}
}

// The scripts work in shells with no setsid too, as on macOS, whose /bin/sh is bash.
func TestATestEndsWithoutSetsid(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	r := newRig(t)
	r.sh, r.noSetID = bash, true
	r.start(t, "echo $$ >~/pid; sleep 300 & echo $! >~/child; wait")
	r.wait(t, "its processes", func(workers.CapacityTest) bool { return r.read("child") != "" })
	if st := r.Cancel("box"); st.Stopped != workers.StopCanceled || len(r.folders()) != 0 {
		t.Errorf("%+v, left %q", st, r.folders())
	}
	r.gone(t, "pid")
	r.gone(t, "child")
}
