package server_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// checked is a fleet whose workers' last readiness checks are as given: a worker with none was never checked.
type checked struct {
	*fleet
	last map[string]workers.Readiness
}

func (c checked) Last(alias string) (workers.Readiness, bool) {
	r, ok := c.last[alias]
	return r, ok
}

// consoleState is the state as the Mac's console reads it.
func (w *wall) consoleState(t *testing.T) server.State {
	t.Helper()
	r := httptestRequest("GET", "/api/state", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	rec := serve(w.s, r)
	var st server.State
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("the state: %d %s (%v)", rec.Code, rec.Body, err)
	}
	return st
}

// The state has every worker's health, in the config's order and however many there are, and the summary says the same of
// each. Asking runs no readiness check and connects to no worker.
func TestTheStateHasEveryWorkersHealth(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "ready", "broken", "dozing", "ill", "unseen", "fresh")
	f.s.Jobs.Tmux = &tmux.Tmux{Bin: "false"} // the state lists its windows
	f.s.SampleWorkers(t.Context())           // so the summary knows which worker a display is on
	f.cfg.Workers[5].SettingUp = true
	f.s.Workers = checked{f, map[string]workers.Readiness{
		"ready":  {Status: workers.Ready},
		"broken": {Status: workers.NotReady},
		"dozing": {Status: workers.Asleep},
		"ill":    {Status: workers.Asleep, LastStatus: workers.NotReady},
		"fresh":  {Status: workers.Ready},
	}}
	before := f.runs
	want := []server.WorkerHealth{{Worker: "ready", Kind: "own", Health: "ok"}, {Worker: "broken", Kind: "own", Health: "problem"}, {Worker: "dozing", Kind: "own", Health: "ok"},
		{Worker: "ill", Kind: "own", Health: "problem"}, {Worker: "unseen", Kind: "own", Health: "checking"}, {Worker: "fresh", Kind: "own", Health: "setting-up"}}
	got := f.consoleState(t).WorkerHealth
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the workers' health: %+v, want %+v", got, want)
	}
	// The worker a display is on is always among the few the summary has room for.
	for _, w := range want {
		d, body := f.from(t, f.addrs[w.Worker]+":5000")
		var said string
		for _, v := range d.Workers {
			if v.Name == w.Worker {
				said = v.Health
			}
		}
		if said != w.Health {
			t.Errorf("the summary says %s is %q, the state %q: %s", w.Worker, said, w.Health, body)
		}
	}
	if f.runs != before {
		t.Errorf("%d connections to workers", f.runs-before)
	}
}

// Without workers the state says nothing of any.
func TestTheStateHasNoHealthWithoutWorkers(t *testing.T) {
	testharness.Parallel(t)
	w := startWallWith(t, &config.Config{})
	w.s.Jobs.Tmux = &tmux.Tmux{Bin: "false"}
	if st := w.consoleState(t); st.WorkerHealth != nil {
		t.Errorf("the workers' health: %+v", st.WorkerHealth)
	}
}

// The state says which workers are cloud ones, on a remote device as on the Mac, and the summary the kind of each worker
// and of each running job's: none for the Mac, or for a worker no longer in the config. A Fly Sprite the operator set up is their own.
func TestTheStateAndTheSummarySayEachWorkersKind(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "hosted", "mini", "sprite")
	f.s.Jobs.Tmux = &tmux.Tmux{Bin: "false"}
	f.cfg.Workers[0].Cloud = &config.CloudWorker{ID: "cw_secret", Host: "secret.dev", User: "secret"}
	f.s.Workers = checked{f, map[string]workers.Readiness{"sprite": {Status: workers.Ready, Sprite: true}}}
	kinds := map[string]string{"hosted": "cloud", "mini": "own", "sprite": "own"}
	check := func(who string, st server.State) {
		t.Helper()
		got := map[string]string{}
		for _, w := range st.WorkerHealth {
			got[w.Worker] = w.Kind
		}
		if !maps.Equal(got, kinds) {
			t.Errorf("the workers' kinds %s: %v, want %v", who, got, kinds)
		}
	}
	check("on the Mac", f.consoleState(t))
	rec := serve(f.lan, f.rm.request("GET", "/api/state"))
	var remote server.State
	if err := json.Unmarshal(rec.Body.Bytes(), &remote); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("the state on a tablet: %d %s (%v)", rec.Code, rec.Body, err)
	}
	check("on a tablet", remote)

	d, body := f.summary(t)
	got := map[string]string{}
	for _, w := range d.Workers {
		got[w.Name] = w.Kind
	}
	if !maps.Equal(got, kinds) {
		t.Errorf("the workers' kinds in the summary: %v, want %v: %s", got, kinds, body)
	}

	for worker, kind := range map[string]string{"hosted": "cloud", "mini": "own", "sprite": "own", "gone": "", "": ""} {
		id := "on-" + worker
		f.add(t, cfstate.Job{ID: id, Repo: "acme/widgets", Title: id, Worker: worker, Status: cfstate.Working, Started: time.Now()})
		d, body := f.summary(t)
		if len(d.Running) != 1 || d.Running[0].Worker != worker || d.Running[0].WorkerKind != kind {
			t.Errorf("a job on %q, want the kind %q: %s", worker, kind, body)
		}
		if strings.Contains(body, "secret") {
			t.Errorf("the summary says more of a cloud worker than its kind: %s", body)
		}
		if _, _, err := f.store.Update(id, func(j *cfstate.Job) bool { j.Status = cfstate.Merged; return true }); err != nil {
			t.Fatal(err)
		}
	}
}

// saysKind checks that a running server says worker is of this kind: in the state, and in the summary on its one running
// job there.
func saysKind(t *testing.T, s *testharness.Server, worker, kind string) {
	t.Helper()
	var st server.State
	s.GetJSON("/api/state", &st)
	if len(st.WorkerHealth) != 1 || st.WorkerHealth[0].Worker != worker || st.WorkerHealth[0].Kind != kind {
		t.Errorf("the state's workers: %+v, want %s to be %q", st.WorkerHealth, worker, kind)
	}
	var d server.Display
	s.GetJSON("/api/display", &d)
	var kinds []string
	for _, j := range d.Running {
		if j.Worker == worker {
			kinds = append(kinds, j.WorkerKind)
		}
	}
	if len(kinds) != 1 || kinds[0] != kind {
		t.Errorf("the summary's running jobs: %+v, want one on %s, of the kind %q", d.Running, worker, kind)
	}
}
