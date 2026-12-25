package testworker

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// capacityTesting is a server whose only worker is w, with acme/widgets to test there.
type capacityTesting struct {
	*testharness.Server
	t *testing.T
	w Worker
}

func (s capacityTesting) start(command string) (int, string) {
	s.t.Helper()
	b, _ := json.Marshal(map[string]string{"alias": s.w.Alias, "repo": "acme/widgets", "command": command})
	code, out := s.Post("/api/worker/capacity", string(b))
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

func (s capacityTesting) nothingLeft() {
	s.t.Helper()
	waitFor(s.t, s.w, "[ -d ~/"+workers.CapacityDir+" ] && [ -z \"$(ls -A ~/"+workers.CapacityDir+")\" ] && echo gone", "gone")
	time.Sleep(time.Second) // the guard itself ends after the folder
	out, err := exec.Command("docker", "top", s.w.Container, "-eo", "pid,args").CombinedOutput()
	if err != nil {
		s.t.Fatalf("docker top: %v\n%s", err, out)
	}
	for _, l := range strings.Split(string(out), "\n") {
		if (strings.Contains(l, "cf-capacity-test-") || strings.Contains(l, "sleep 987") || strings.Contains(l, "tail -c 400M")) && !strings.Contains(l, "<defunct>") {
			s.t.Errorf("still running: %s", l)
		}
	}
}

func capacityDone(st workers.CapacityTest) bool { return st.Phase == workers.CapacityDone }

// On a worker with a memory limit, copies that each hold 400 MB stop before they fill it: 3 GB less the 1 GB of a session
// and the 15% kept has room for three of them. Nothing there was killed for want of memory, and nothing is left.
func TestACapacityTestStopsBeforeTheMemoryIsFull(t *testing.T) {
	w := Start(t, "--memory=3g", "--memory-swap=3g")
	// Not under the limit (a host with no memory cgroup, which makes docker leave the limit out) there is nothing to see.
	if out, err := w.Command("cat /sys/fs/cgroup/memory.max").Output(); err != nil || strings.TrimSpace(string(out)) != "3221225472" {
		t.Fatalf("the container has no memory limit: %q %v", out, err)
	}
	s := capacityTesting{serveOn(t, w), t, w}
	s.WaitFor("the worker's check", func() bool {
		code, _ := s.start("head -c 400M /dev/zero | tail -c 400M | { sleep 4; cat >/dev/null; }")
		return code == http.StatusOK
	})
	st := s.waitFor("the end", 5*time.Minute, capacityDone)
	last := len(st.Rounds)
	if st.Stopped != workers.StopMemory && st.Stopped != workers.StopPressure || last < 3 || last > 4 || st.Rounds[last-1].Passed ||
		!st.Rounds[last-2].Passed || st.Suggested == nil || *st.Suggested != workers.Split(last-1) {
		t.Errorf("%+v", st)
	}
	for _, r := range st.Rounds {
		if r.MemoryTotal != 3<<30 || r.Passed && (r.Seconds < 4 || r.MemoryUsed < int64(r.Copies)*350<<20) {
			t.Errorf("a round: %+v", r)
		}
	}
	if out, err := w.Command("grep '^oom_kill ' /sys/fs/cgroup/memory.events").Output(); err != nil || strings.TrimSpace(string(out)) != "oom_kill 0" {
		t.Errorf("killed for want of memory: %q %v", out, err)
	}
	s.nothingLeft()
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
		code, _ := s.start("(setsid sleep 987 &) ; trap '' TERM; echo $$ >~/pid; while :; do sleep 1; done")
		return code == http.StatusOK
	})
	waitFor(t, w, "[ -s ~/pid ] && pgrep -x sleep >/dev/null && echo up", "up")
	start := `{"repo":"acme/widgets","number":3,"worker":"` + w.Alias + `"}`
	if code, b := s.Post("/api/start", start); code != http.StatusConflict || !strings.Contains(string(b), "capacity test") {
		t.Errorf("a job while it runs: %d %s", code, b)
	}
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"`+w.Alias+`"}`); code != http.StatusConflict || !strings.Contains(string(b), "capacity test") {
		t.Errorf("a terminal while it runs: %d %s", code, b)
	}
	s.Kill()
	s.nothingLeft()
	s.Restart()
	s.WaitFor("a job to start there", func() bool {
		code, _ := s.Post("/api/start", start)
		return code == http.StatusOK
	})
	if code, b := s.start("true"); code != http.StatusConflict || !strings.Contains(b, "in use") {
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
		code, _ := s.start("[ -e ~/warm ] && sleep 987; touch ~/warm")
		return code == http.StatusOK
	})
	s.waitFor("the first copy", time.Minute, func(st workers.CapacityTest) bool { return len(st.Rounds) == 1 && st.Rounds[0].Seconds > 0.5 })
	code, b := s.Post("/api/worker/capacity/cancel", `{"alias":"`+w.Alias+`"}`)
	var v struct{ Test workers.CapacityTest }
	if err := json.Unmarshal(b, &v); err != nil || code != http.StatusOK || !capacityDone(v.Test) || v.Test.Stopped != workers.StopCanceled || v.Test.Suggested != nil {
		t.Fatalf("cancel: %d %s", code, b)
	}
	s.nothingLeft()
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"`+w.Alias+`"}`); code != http.StatusOK {
		t.Errorf("a job after it: %d %s", code, b)
	}
}
