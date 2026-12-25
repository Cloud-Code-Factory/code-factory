package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// runJobs has three jobs run on mini, its memory at used of its total, as the scheduler's pass notes it.
func (rig *workersRig) runJobs(t *testing.T, used float64) {
	t.Helper()
	note := func() {
		t.Helper()
		cfg, err := config.Load(rig.path)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := cfg.Worker("mini")
		if err := workers.NoteMemory(rig.store, w, rig.store.Jobs(), used, false); err != nil {
			t.Fatal(err)
		}
	}
	note()
	for n := range 3 {
		j := cfstate.Job{ID: fmt.Sprint(time.Now().UnixNano(), n), Name: "job", Worker: "mini", Status: cfstate.Working, Started: time.Now().UTC()}
		if err := rig.store.Put(j); err != nil {
			t.Fatal(err)
		}
		note()
		j.Status = cfstate.Merged
		if err := rig.store.Put(j); err != nil {
			t.Fatal(err)
		}
	}
}

// After jobs have run on a worker its view suggests a change on the Mac's console, which nothing makes by itself:
// dismissed it is hidden, accepted it is an ordinary change, and it goes with the worker.
func TestAWorkersNumbersAreSuggestedAfterJobs(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1, "implementersAtOnce": 2}]}`)
	mini := func(remote bool) server.WorkerView {
		t.Helper()
		do := rig.do
		if remote {
			do = rig.remoteDo
		}
		var v server.Workers
		if err := json.NewDecoder(do("GET", "/api/workers", "").Body).Decode(&v); err != nil || len(v.Workers) != 1 {
			t.Fatalf("%+v, %v", v, err)
		}
		return v.Workers[0]
	}
	post := func(path, body string) {
		t.Helper()
		if resp := rig.do("POST", path, body); resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s %s: %d", path, body, resp.StatusCode)
		}
	}
	rig.runJobs(t, 0.555)
	got := mini(false)
	if got.AfterJobs == nil || *got.AfterJobs != (workers.JobSuggestion{Implementers: 3, Peak: 55}) || got.ImplementersAtOnce != 2 {
		t.Fatalf("%d implementers, suggested %+v; want still 2, and 3 suggested", got.ImplementersAtOnce, got.AfterJobs)
	}
	if v := mini(true); v.AfterJobs != nil {
		t.Errorf("a remote device is offered %+v", v.AfterJobs)
	}
	const dismiss = "/api/worker/suggestion/dismiss"
	if resp := rig.remoteDo("POST", dismiss, `{"alias": "mini", "implementers": 3}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("dismissed from a remote device: %d", resp.StatusCode)
	}
	if resp := rig.do("POST", dismiss, `{"alias": "nope", "implementers": 3}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("dismissed on no worker: %d", resp.StatusCode)
	}
	post(dismiss, `{"alias": "mini", "implementers": 3}`)
	if got := mini(false); got.AfterJobs != nil || got.ImplementersAtOnce != 2 {
		t.Errorf("dismissed: %d implementers, suggested %+v", got.ImplementersAtOnce, got.AfterJobs)
	}

	post("/api/worker", `{"alias": "mini", "sessionsAtOnce": 2}`)
	rig.runJobs(t, 0.4)
	if got := mini(false); got.AfterJobs == nil || got.AfterJobs.Implementers != 3 {
		t.Fatalf("after a change and three jobs: %+v", got.AfterJobs)
	}
	post("/api/worker", `{"alias": "mini", "implementersAtOnce": 3}`) // accepted
	if got := mini(false); got.AfterJobs != nil || got.ImplementersAtOnce != 3 || got.SessionsAtOnce != 2 {
		t.Errorf("accepted: %+v", got)
	}

	post("/api/worker/remove", `{"alias": "mini"}`)
	if m, ok := rig.store.WorkerMemory("mini"); ok {
		t.Errorf("kept once it was removed: %+v", m)
	}
}
