package testwatch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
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
	stop()

	keep := map[string]string{
		"a live run":                      recorded("live", live),
		"no record":                       folder("none"),
		"a record cut short":              written("short", strconv.Itoa(ended)),
		"a record that isn't one":         written("odd", "what is this\n"),
		"a dead shell with a live test":   orphaned,
		"a folder that isn't a run's own": filepath.Join(dir, "other"),
	}
	if err := os.Mkdir(filepath.Join(dir, "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	reused := written("reused", strconv.Itoa(live)+" long ago\n")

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

const waits = "CF_TESTWATCH_WAITS"

// TestWaits isn't a test: it is a process of a run's, which ends when its stdin does.
func TestWaits(t *testing.T) {
	if os.Getenv(waits) == "" {
		t.Skip("run by TestSweepFoldersRemovesOnlyDeadRuns")
	}
	_, _ = os.Stdin.Read(make([]byte, 1))
}
