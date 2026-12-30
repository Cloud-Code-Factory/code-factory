package testwatch

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestSweepFoldersRemovesOnlyDeadRuns(t *testing.T) {
	dir := t.TempDir()
	folder := func(name string) string {
		t.Helper()
		d := filepath.Join(dir, "cft."+name)
		if err := os.MkdirAll(filepath.Join(d, "TestSomething", "001"), 0o700); err != nil {
			t.Fatal(err)
		}
		return d
	}
	// run is a run's shell, which ends when stop is called.
	run := func() (pid int, stop func()) {
		t.Helper()
		cmd := exec.Command("sleep", "600")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stop = func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
		t.Cleanup(stop)
		return cmd.Process.Pid, stop
	}
	recorded := func(name string, pid int) string {
		t.Helper()
		d := folder(name)
		if err := Record(d, pid); err != nil {
			t.Fatal(err)
		}
		return d
	}
	written := func(name, record string) string {
		t.Helper()
		d := folder(name)
		if err := os.WriteFile(filepath.Join(d, recordFile), []byte(record), 0o600); err != nil {
			t.Fatal(err)
		}
		return d
	}

	live, _ := run()
	ended, stop := run()
	dead := recorded("dead", ended)
	// Its shell is gone, but its go test, which has the folder as its TMPDIR, isn't: this binary stands for it, as
	// macOS doesn't show sleep's environment.
	orphaned := recorded("orphaned", ended)
	orphan := exec.Command(os.Args[0], "-test.run=^TestWaits$")
	orphan.Env = append(os.Environ(), "TMPDIR="+orphaned, waits+"=1")
	in, err := orphan.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = orphan.Wait() })
	// Start can return before the system shows the new program's environment: on Linux it reads as empty at first.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		all, err := processes(true)
		if err == nil && slices.ContainsFunc(all, func(p process) bool {
			return p.pid == orphan.Process.Pid && p.has("TMPDIR="+orphaned)
		}) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the live test, %d, wasn't seen with its TMPDIR in 10 s (error %v)", orphan.Process.Pid, err)
		}
	}
	stop()

	here, err := place()
	if err != nil {
		t.Fatal(err)
	}
	keep := map[string]string{
		"a live run":                      recorded("live", live),
		"no record":                       folder("none"),
		"a record cut short":              written("short", strconv.Itoa(ended)),
		"a record that isn't one":         written("odd", "what is this\n"),
		"a record with its end missing":   written("cut", strconv.Itoa(live)+" 12 "+here),
		"a run in a container":            written("elsewhere", strconv.Itoa(ended)+" 12 pid:[1]\n"),
		"a dead shell with a live test":   orphaned,
		"a folder that isn't a run's own": filepath.Join(dir, "other"),
	}
	if err := os.Mkdir(filepath.Join(dir, "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	reused := written("reused", strconv.Itoa(live)+" 12 "+here+"\n")

	if err := SweepFolders(filepath.Join(dir, "cft.*")); err != nil {
		t.Fatal(err)
	}
	for what, d := range map[string]string{"a dead run": dead, "a dead run whose pid is another process's now": reused} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("%s: the folder was kept (%v)", what, err)
		}
	}
	for what, d := range keep {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s: the folder was removed", what)
		}
	}
}

// A folder that can't be removed whole keeps its record, so a later sweep removes it.
func TestSweepFoldersTriesAgain(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can remove anything")
	}
	d := filepath.Join(t.TempDir(), "cft.dead")
	stuck := filepath.Join(d, "stuck")
	if err := os.MkdirAll(filepath.Join(stuck, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	here, err := place()
	if err != nil {
		t.Fatal(err)
	}
	// This process's pid, with a start that isn't its own: the run it names is gone.
	if err := os.WriteFile(filepath.Join(d, recordFile), []byte(strconv.Itoa(os.Getpid())+" 12 "+here+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	if err := SweepFolders(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, recordFile)); err != nil {
		t.Fatalf("the folder lost its record: %v", err)
	}
	if err := os.Chmod(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SweepFolders(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d); !os.IsNotExist(err) {
		t.Errorf("the folder was kept (%v)", err)
	}
}

const waits = "CF_TESTWATCH_WAITS"

// TestWaits isn't a test: it is a process of a run's, which ends when its stdin does.
func TestWaits(t *testing.T) {
	if os.Getenv(waits) == "" {
		t.Skip("run by TestSweepFoldersRemovesOnlyDeadRuns")
	}
	_, _ = os.Stdin.Read(make([]byte, 1))
}
