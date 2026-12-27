package testharness

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
)

func TestMain(m *testing.M) { Main(m) }

// victimEnv names the folder of a test binary these tests start and end (TestVictim).
const victimEnv = "CF_VICTIM"

// stubborn is a program in a pane that ignores being asked to end, as a claude that outlives its pane does.
const stubborn = `trap '' HUP TERM; while :; do sleep 1; done`

// A test binary that is gone leaves no console, tmux server or pane program, however it went and whether or not its
// folder is still there. Another binary's go on.
func TestNothingOutlivesItsTestBinary(t *testing.T) {
	t.Parallel()
	testenv.RequireTmux(t) // this binary's own watcher too, which ends the victims if this one is killed
	bystander := startVictim(t, 0)
	ways := []struct {
		name string
		end  func(t *testing.T, v *victim)
	}{
		{"SIGKILL", func(t *testing.T, v *victim) { v.signal(t, v.cmd.Process.Pid, syscall.SIGKILL) }},
		{"SIGKILL, and its folder removed", func(t *testing.T, v *victim) {
			v.signal(t, v.cmd.Process.Pid, syscall.SIGKILL)
			_ = v.cmd.Wait()
			// A console still running can write as its folder is removed.
			for i := 0; os.RemoveAll(v.dir) != nil && i < 100; i++ {
				time.Sleep(10 * time.Millisecond)
			}
		}},
		{"SIGTERM", func(t *testing.T, v *victim) { v.signal(t, v.cmd.Process.Pid, syscall.SIGTERM) }},
		{"SIGHUP", func(t *testing.T, v *victim) { v.signal(t, v.cmd.Process.Pid, syscall.SIGHUP) }},
		// A Ctrl-C goes to the terminal's whole foreground process group.
		{"Ctrl-C", func(t *testing.T, v *victim) { v.signal(t, -v.cmd.Process.Pid, syscall.SIGINT) }},
	}
	t.Run("ways", func(t *testing.T) {
		for _, way := range ways {
			t.Run(way.name, func(t *testing.T) {
				t.Parallel()
				v := startVictim(t, 0)
				way.end(t, v)
				v.leavesNothing(t)
			})
		}
		t.Run("timeout", func(t *testing.T) {
			t.Parallel()
			startVictim(t, 10*time.Second).leavesNothing(t)
		})
	})
	for what, pid := range bystander.pids {
		if !testwatch.Running(pid) {
			t.Errorf("another test binary's %s was ended", what)
		}
	}
	bystander.signal(t, bystander.cmd.Process.Pid, syscall.SIGKILL)
	bystander.leavesNothing(t)
}

// victim is a test binary of its own with a console, tmux servers and programs in them.
type victim struct {
	cmd  *exec.Cmd
	dir  string
	pids map[string]int
}

// startVictim starts a victim, with a go test timeout unless that is 0, and waits until all it starts is running. One
// that timed out before that is started again with a longer timeout.
func startVictim(t *testing.T, timeout time.Duration) *victim {
	t.Helper()
	bin := build(t)
	for {
		dir, err := os.MkdirTemp("", "v") // short, as a tmux socket goes in it
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		// Its binaries are this one's, by a link: it may remove its own.
		if err := os.Symlink(bin, filepath.Join(dir, "bin")); err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(filepath.Join(dir, "out"))
		if err != nil {
			t.Fatal(err)
		}
		v := &victim{dir: dir, cmd: exec.Command(os.Args[0], "-test.run=^TestVictim$", "-test.timeout="+timeout.String())}
		v.cmd.Env = append(os.Environ(), victimEnv+"="+dir, "TMPDIR="+dir, "TMUX_TMPDIR="+dir)
		v.cmd.Stdout, v.cmd.Stderr = out, out
		v.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		err = v.cmd.Start()
		_ = out.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = v.cmd.Process.Kill(); _ = v.cmd.Wait() })
		ready := filepath.Join(dir, "pids.json")
		for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline) && testwatch.Running(v.cmd.Process.Pid); time.Sleep(50 * time.Millisecond) {
			if b, err := os.ReadFile(ready); err == nil {
				if err := json.Unmarshal(b, &v.pids); err != nil {
					t.Fatal(err)
				}
				return v
			}
		}
		if timeout == 0 || timeout > time.Minute {
			b, _ := os.ReadFile(filepath.Join(dir, "out"))
			t.Fatalf("the victim never started everything:\n%s", b)
		}
		timeout *= 3
	}
}

func (v *victim) signal(t *testing.T, pid int, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(pid, sig); err != nil {
		t.Fatal(err)
	}
}

// leavesNothing waits for the victim to end, and fails if anything of it still runs 10 s later.
func (v *victim) leavesNothing(t *testing.T) {
	t.Helper()
	_ = v.cmd.Wait()
	var left []string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		left = nil
		for what, pid := range v.pids {
			if testwatch.Running(pid) {
				left = append(left, fmt.Sprintf("%s (%d)", what, pid))
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still running 10 s after the test binary: %s", strings.Join(left, ", "))
		}
	}
}

// TestVictim isn't a test: it is the test binary TestNothingOutlivesItsTestBinary ends.
func TestVictim(t *testing.T) {
	dir := os.Getenv(victimEnv)
	if dir == "" {
		t.Skip("run by TestNothingOutlivesItsTestBinary")
	}
	// Ignored in what ran the tests (nohup, a shell's background job), these are ignored here too, and wouldn't end it.
	for _, sig := range []os.Signal{syscall.SIGHUP, syscall.SIGINT} {
		if signal.Ignored(sig) {
			c := make(chan os.Signal, 1)
			signal.Notify(c, sig)
			go func() { <-c; os.Exit(2) }()
		}
	}
	buildOnce.Do(func() { binDir = filepath.Join(dir, "bin") })
	s := Start(t, Options{FakeWorker: true})
	first := s.cmd.Process.Pid
	s.Restart()
	pids := map[string]int{"watcher": testwatch.Pid(), "console": s.cmd.Process.Pid}
	if pids["console"] == first {
		t.Fatal("the console wasn't started again")
	}
	for name, sock := range map[string]string{"tmux server": s.Tmux.Socket, "worker's tmux server": s.WorkerTmux.Socket} {
		out, err := exec.Command("tmux", "-L", sock, "-f", "/dev/null", "new-session", "-d", "-P", "-F", "#{pid} #{pane_pid}", stubborn).Output()
		if err != nil {
			t.Fatal(err)
		}
		f := strings.Fields(string(out))
		if len(f) != 2 {
			t.Fatalf("tmux said %q", out)
		}
		for i, what := range []string{name, name + "'s pane"} {
			if pids[what], err = strconv.Atoi(f[i]); err != nil {
				t.Fatal(err)
			}
		}
	}
	b, err := json.Marshal(pids)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "pids.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, "pids.json")); err != nil {
		t.Fatal(err)
	}
	select {}
}
