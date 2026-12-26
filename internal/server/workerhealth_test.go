package server_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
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
	want := []server.WorkerHealth{{Worker: "ready", Health: "ok"}, {Worker: "broken", Health: "problem"}, {Worker: "dozing", Health: "ok"},
		{Worker: "ill", Health: "problem"}, {Worker: "unseen", Health: "checking"}, {Worker: "fresh", Health: "setting-up"}}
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
