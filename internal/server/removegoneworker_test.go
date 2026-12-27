package server_test

import (
	"errors"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A worker that is gone for good is removed although a job was stopped on it: only live jobs, open terminals and those
// starting keep it. What was still to end there is forgotten with it.

// stoppedWhileAway starts a job on the worker, and stops it once the worker can't be reached.
func stoppedWhileAway(t *testing.T, s *testharness.Server) workerJob {
	t.Helper()
	j := startOnWorker(t, s)
	s.WorkerDown(true)
	s.WaitFor("the job to show its worker unreachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	return j
}

// staysOnTheWorker checks that a few passes of the spool watch end nothing: the window is still there.
func staysOnTheWorker(t *testing.T, s *testharness.Server, window string) {
	t.Helper()
	time.Sleep(4 * time.Second)
	if !slices.Contains(windowNames(t, s, true), window) {
		t.Errorf("the window %s of the removed worker's job was ended", window)
	}
}

func TestRemoveAGoneWorkerAJobWasStoppedOn(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WorkerDown(true)
	s.WaitFor("the job to show its worker unreachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	// Live, it holds its worker, which can't be reached.
	if code, b := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusConflict || !strings.Contains(string(b), j.Name) {
		t.Fatalf("remove with a live job: %d %s", code, b)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if code, b := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("remove with only a stopped job: %d %s", code, b)
	}
	if now := workerJobNow(t, s, j.ID); now.Status != "stopped" {
		t.Errorf("the job after the removal: %+v", now)
	}
	// Added again under its alias, with a window of the same id and name there: it isn't the new worker's to end.
	s.WorkerDown(false)
	if code, b := s.Post("/api/workers", `{"alias":"cf-test","sessionsAtOnce":2}`); code != http.StatusOK {
		t.Fatalf("adding it again: %d %s", code, b)
	}
	staysOnTheWorker(t, s, j.Name)
}

// A job that is starting on a worker holds it, before it is in the Jobs list.
func TestAWorkerAJobIsStartingOnIsntRemoved(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{GhDelay: time.Second, Refresh: time.Hour})
	s.WaitFor("the first pass", func() bool {
		var st struct {
			QueuesReadAt string `json:"queuesReadAt"`
		}
		s.GetJSON("/api/state", &st)
		return st.QueuesReadAt != ""
	})
	started := make(chan int, 1)
	go func() {
		code, _ := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
		started <- code
	}()
	s.WaitFor("the start to claim the spec", func() bool { return len(ghWrites(s)) > 0 })
	if code, b := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusConflict || !strings.Contains(string(b), "one is starting") {
		t.Errorf("remove while a job starts: %d %s", code, b)
	}
	if code := <-started; code != http.StatusOK {
		t.Errorf("start: %d", code)
	}
}

func TestTheCLIRemovesAGoneWorkerAJobWasStoppedOn(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := stoppedWhileAway(t, s)
	if code, out := s.Workers("remove", "cf-test"); code != 0 {
		t.Fatalf("remove: %d %s", code, out)
	}
	// Added again before Code Factory may have noticed the removal.
	if code, out := s.Workers("add", "cf-test", "-sessions", "2"); !strings.Contains(out, "cf-test") {
		t.Fatalf("adding it again: %d %s", code, out)
	}
	s.WorkerDown(false)
	staysOnTheWorker(t, s, j.Name)
	if now := workerJobNow(t, s, j.ID); now.Status != "stopped" {
		t.Errorf("the job after the removal: %+v", now)
	}
}

// A worker that isn't removed has the stopped job's window ended once it is back, also after a restart in between.
func TestAStoppedJobsWindowIsEndedAfterARestart(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := stoppedWhileAway(t, s)
	s.Restart()
	if !slices.Contains(windowNames(t, s, true), j.Name) {
		t.Fatal("the window went while the worker couldn't be reached")
	}
	s.WorkerDown(false)
	s.WaitFor("the window on the worker to be ended", func() bool { return !slices.Contains(windowNames(t, s, true), j.Name) })
}

// A cloud worker is out of the config while it is deleted at Code Factory Cloud: when that fails it is put back, with what
// is still to end there, as it was never removed.
func TestACloudWorkerPutBackKeepsWhatIsStillToEnd(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" })
	if err := rig.store.Put(cfstate.Job{ID: "j1", Repo: "acme/app", Name: "acme-app-7", Status: cfstate.Stopped, Worker: "forge", KillOnReach: "@4"}); err != nil {
		t.Fatal(err)
	}
	fail := true
	rig.fake.OnDeleteWorker(func(string) error {
		rig.h.EndOn("forge") // as the watch of the config does, on finding it gone
		if fail {
			return errors.New("the control plane is having a moment")
		}
		return nil
	})
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode == http.StatusOK {
		t.Fatal("removed though the delete failed")
	}
	rig.h.EndOn("forge")
	if j, _ := rig.store.Job("j1"); j.KillOnReach != "@4" {
		t.Errorf("put back with nothing left to end: %+v", j)
	}
	fail = false
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if j, ok := rig.store.Job("j1"); !ok || j.KillOnReach != "" || j.Status != cfstate.Stopped {
		t.Errorf("after the removal: %+v", j)
	}
}

// One added before the config kept when is put back as no newer than the jobs that ran on it.
func TestACloudWorkerPutBackWithoutItsDateKeepsWhatIsStillToEnd(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" })
	b, err := os.ReadFile(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.path, regexp.MustCompile(`"added": *"[^"]*"`).ReplaceAll(b, []byte(`"added": ""`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.h.Jobs.Cfg.ReloadWorkers(); err != nil {
		t.Fatal(err)
	}
	if w, ok := rig.h.Jobs.Cfg.Worker("forge"); !ok || w.Added != "" {
		t.Fatalf("the worker should have no date: %+v", w)
	}
	if err := rig.store.Put(cfstate.Job{ID: "j1", Repo: "acme/app", Name: "acme-app-7", Status: cfstate.Stopped, Worker: "forge", KillOnReach: "@4", Started: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	rig.fake.OnDeleteWorker(func(string) error { return errors.New("the control plane is having a moment") })
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode == http.StatusOK {
		t.Fatal("removed though the delete failed")
	}
	rig.h.Jobs.ForgetLeft()
	if j, _ := rig.store.Job("j1"); j.KillOnReach != "@4" {
		t.Errorf("put back with nothing left to end: %+v", j)
	}
}
