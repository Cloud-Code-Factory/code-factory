package testworker

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// capacityTesting is a server whose only worker is w.
type capacityTesting struct {
	*testharness.Server
	t *testing.T
	w Worker
}

func (s capacityTesting) start() (int, string) {
	s.t.Helper()
	code, out := s.Post("/api/worker/capacity", `{"alias":"`+s.w.Alias+`"}`)
	return code, string(out)
}

func (s capacityTesting) waitFor(what string, limit time.Duration, ok func(workers.CapacityTest) bool) workers.CapacityTest {
	s.t.Helper()
	for deadline := time.Now().Add(limit); ; time.Sleep(100 * time.Millisecond) {
		var v struct{ Test workers.CapacityTest }
		s.GetJSON("/api/worker/capacity?alias="+s.w.Alias, &v)
		if ok(v.Test) {
			return v.Test
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("waiting for %s: %+v", what, v.Test)
		}
	}
}

// nothingLeft waits until no folder of a test is on w, and checks that none of its processes is.
func nothingLeft(t *testing.T, w Worker) {
	t.Helper()
	waitFor(t, w, "[ -d ~/"+workers.CapacityDir+" ] && [ -z \"$(ls -A ~/"+workers.CapacityDir+")\" ] && echo gone", "gone")
	time.Sleep(time.Second) // the guard itself ends after the folder
	out, err := exec.Command("docker", "top", w.Container, "-eo", "pid,args").CombinedOutput()
	if err != nil {
		t.Fatalf("docker top: %v\n%s", err, out)
	}
	for _, l := range strings.Split(string(out), "\n") {
		if (strings.Contains(l, "cf-capacity-test-") || strings.Contains(l, "work.cjs")) && !strings.Contains(l, "<defunct>") {
			t.Errorf("still running: %s", l)
		}
	}
}

func capacityDone(st workers.CapacityTest) bool { return st.Phase == workers.CapacityDone }

// On a worker with a memory limit, copies of the built-in workload, with all their memory and less to do, stop before they
// fill it: 4 GB less the 1 GB of a session and the 15% kept has room for two of 1 GB. The third isn't started, nothing
// there was killed for want of memory, and nothing is left. The Manager is the test's own, as a server runs the whole
// workload only.
func TestACapacityTestStopsBeforeTheMemoryIsFull(t *testing.T) {
	w := Start(t, "--memory=4g", "--memory-swap=4g")
	// Not under the limit (a host with no memory cgroup, which makes docker leave the limit out) there is nothing to see.
	if out, err := w.Command("cat /sys/fs/cgroup/memory.max").Output(); err != nil || strings.TrimSpace(string(out)) != "4294967296" {
		t.Fatalf("the container has no memory limit: %q %v", out, err)
	}
	ssh := workers.SSH{Config: w.Config, ControlDir: t.TempDir()}
	remotes := &resources.Remotes{Run: ssh.Run}
	work := workers.BuiltInWork()
	work.Units = 6
	m := &capacity.Manager{Cmd: ssh.Cmd, Read: remotes.Pressure, Dir: t.TempDir(), Work: work,
		Hold: func(string) (func(), error) { return func() {}, nil },
		Check: func(ctx context.Context, alias string) (capacity.Machine, error) {
			rd := ssh.Check(ctx, alias, nil)
			return capacity.Machine{CPUs: rd.CPUs, Memory: rd.Memory}, nil
		}}
	defer m.Close()
	if _, err := m.Start(w.Alias); err != nil {
		t.Fatal(err)
	}
	st := m.State(w.Alias)
	for deadline := time.Now().Add(3 * time.Minute); !capacityDone(st); st = m.State(w.Alias) {
		if time.Now().After(deadline) {
			t.Fatalf("it never ended: %+v", st)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if st.Stopped != workers.StopMemory || st.NotStarted != 3 || len(st.Rounds) != 2 || !st.Rounds[1].Passed || st.Suggested == nil || *st.Suggested != workers.Split(2) {
		t.Errorf("%+v", st)
	}
	for _, r := range st.Rounds {
		if r.MemoryTotal != 4<<30 || r.MemoryUsed < int64(r.Copies)*850<<20 || r.MemoryUsed > int64(r.Copies)<<30+200<<20 {
			t.Errorf("a round: %+v", r)
		}
	}
	if out, err := w.Command("grep '^oom_kill ' /sys/fs/cgroup/memory.events").Output(); err != nil || strings.TrimSpace(string(out)) != "oom_kill 0" {
		t.Errorf("killed for want of memory: %q %v", out, err)
	}
	nothingLeft(t, w)
}

// roomy makes the worker read as a machine with plenty of memory, whatever the Docker host has free.
func roomy(t *testing.T, w Worker) {
	t.Helper()
	cmd := w.Command("mkdir -p ~/.local/bin && cat >~/.local/bin/grep && chmod 755 ~/.local/bin/grep")
	cmd.Stdin = strings.NewReader("#!/bin/sh\ncase \"$*\" in *' /proc/meminfo') printf 'MemTotal: 33554432 kB\\nMemAvailable: 30000000 kB\\n' ;; *) exec /usr/bin/grep \"$@\" ;; esac\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// While a test runs its worker takes no job and no terminal. When code-factory dies, the worker ends the test by itself, and
// it takes jobs again after a restart; with one, it takes no test.
func TestACapacityTestAndJobsKeepOffEachOther(t *testing.T) {
	w := Start(t)
	roomy(t, w)
	s := capacityTesting{serveOn(t, w), t, w}
	s.WaitFor("the worker's check", func() bool {
		code, _ := s.start()
		return code == http.StatusOK
	})
	waitFor(t, w, "pgrep -f '[w]ork.cjs' >/dev/null && echo up", "up")
	start := `{"repo":"acme/widgets","number":3,"worker":"` + w.Alias + `"}`
	if code, b := s.Post("/api/start", start); code != http.StatusConflict || !strings.Contains(string(b), "capacity test") {
		t.Errorf("a job while it runs: %d %s", code, b)
	}
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"`+w.Alias+`"}`); code != http.StatusConflict || !strings.Contains(string(b), "capacity test") {
		t.Errorf("a terminal while it runs: %d %s", code, b)
	}
	s.Kill()
	nothingLeft(t, w)
	s.Restart()
	s.WaitFor("a job to start there", func() bool {
		code, _ := s.Post("/api/start", start)
		return code == http.StatusOK
	})
	if code, b := s.start(); code != http.StatusConflict || !strings.Contains(b, "in use") {
		t.Errorf("a test with a job there: %d %s", code, b)
	}
	if b, err := exec.Command("cat", filepath.Join(s.Dir, "capacity-tests.json")).Output(); err != nil || strings.TrimSpace(string(b)) != "{}" {
		t.Errorf("still remembered: %s %v", b, err)
	}
}

// Canceled, a test is gone from the worker by the time the answer comes, and the worker takes jobs again.
func TestACanceledCapacityTestLeavesTheWorkerAsItWas(t *testing.T) {
	w := Start(t)
	roomy(t, w)
	s := capacityTesting{serveOn(t, w), t, w}
	s.WaitFor("the worker's check", func() bool {
		code, _ := s.start()
		return code == http.StatusOK
	})
	s.waitFor("the first copy", time.Minute, func(st workers.CapacityTest) bool { return len(st.Rounds) == 1 && st.Rounds[0].Seconds > 0.5 })
	code, b := s.Post("/api/worker/capacity/cancel", `{"alias":"`+w.Alias+`"}`)
	var v struct{ Test workers.CapacityTest }
	if err := json.Unmarshal(b, &v); err != nil || code != http.StatusOK || !capacityDone(v.Test) || v.Test.Stopped != workers.StopCanceled || v.Test.Suggested != nil {
		t.Fatalf("cancel: %d %s", code, b)
	}
	nothingLeft(t, w)
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"`+w.Alias+`"}`); code != http.StatusOK {
		t.Errorf("a job after it: %d %s", code, b)
	}
}
