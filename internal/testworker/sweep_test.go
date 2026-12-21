package testworker

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// A container whose test binary is gone is removed by Sweep; one whose binary still runs (this one) is kept.
func TestSweepRemovesOnlyOrphans(t *testing.T) {
	w := Start(t)
	run := func(pid string) string {
		t.Helper()
		out, err := exec.Command("docker", "run", "-d", "--rm", "--label", Label+"=1", "--label", PIDLabel+"="+pid,
			"--entrypoint", "sleep", Image, "600").CombinedOutput()
		if err != nil {
			t.Fatalf("docker run: %v\n%s", err, out)
		}
		id := strings.TrimSpace(string(out))
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })
		return id
	}
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	orphan := run(strconv.Itoa(dead.Process.Pid))
	unlabeled := run("")
	mine := run(strconv.Itoa(os.Getpid()))
	if err := exec.Command("docker", "pause", orphan).Run(); err != nil {
		t.Fatalf("docker pause: %v", err)
	}
	Sweep()
	exists := func(id string) bool {
		out, _ := exec.Command("docker", "ps", "-aq", "--no-trunc", "--filter", "id="+id).Output()
		return strings.TrimSpace(string(out)) != ""
	}
	if exists(orphan) {
		t.Error("Sweep kept a paused container whose test binary is gone")
	}
	if exists(unlabeled) {
		t.Error("Sweep kept a container with no test binary named")
	}
	if !exists(mine) || !exists(w.Container) {
		t.Error("Sweep removed a container of a test binary still running")
	}
}
