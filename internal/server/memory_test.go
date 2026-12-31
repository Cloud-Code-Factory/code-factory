package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

type memoryState struct {
	Paused   bool `json:"paused"`
	AutoHeld bool `json:"autoHeld"`
	Repos    []struct {
		Name   string  `json:"name"`
		Pauses []pause `json:"pauses"`
	} `json:"repos"`
}

func memoryNow(t *testing.T, h http.Handler) memoryState {
	t.Helper()
	var st memoryState
	stateInto(t, h, &st)
	return st
}

// stateInto decodes the state h serves into v.
func stateInto(t *testing.T, h http.Handler, v any) {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.RemoteAddr = "127.0.0.1:50000"
	r.Host = "127.0.0.1:7390"
	r.Header.Set("Authorization", "Bearer "+logToken)
	w := serve(h, r)
	if w.Code != http.StatusOK {
		t.Fatalf("state: %d %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatal(err)
	}
}

// The state the console polls says whether a memory pause is on. It is machine-wide: no repo gets a pause for it.
// (In process, with neither tmux nor gh to be found: the state's windows and queue read fail, as they may.)
// Serial: it sets PATH (t.Setenv), which a parallel test can't.
func TestTheStateSaysWhetherAMemoryPauseIsOn(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	h, store := inProcess(t)
	h.(*server.Server).Jobs.Tmux = &tmux.Tmux{Bin: "tmux", Socket: "code-factory-memory-test"}
	if _, err := store.UpdateAuto("acme/widgets", func(a *cfstate.Auto) bool { a.On = true; return true }); err != nil {
		t.Fatal(err)
	}
	if st := memoryNow(t, h); st.AutoHeld {
		t.Errorf("a memory pause before any: %+v", st)
	}

	if err := store.SetMachinesHeld(true); err != nil {
		t.Fatal(err)
	}
	st := memoryNow(t, h)
	if !st.AutoHeld || st.Paused {
		t.Errorf("with every machine held back: autoHeld %t, paused %t; want Auto held back and no global Pause", st.AutoHeld, st.Paused)
	}
	r := st.Repos[0]
	if len(r.Pauses) != 0 {
		t.Errorf("a pause on the repo for memory: %+v", r.Pauses)
	}

	if err := store.SetMachinesHeld(false); err != nil {
		t.Fatal(err)
	}
	if st := memoryNow(t, h); st.AutoHeld {
		t.Error("the memory pause is still on in the state after it lifted")
	}
}

// Under any pause (the repo's own, the global one, or every machine held back) a repo with Auto on finishes with its
// running job, from the typical job length (60m), on its card and in the total, though its queue can't be read. With no
// job running, the unread queue leaves it not estimated.
// Serial: it sets PATH (t.Setenv), which a parallel test can't.
func TestAPausedReposRunningJobsFinishUnderEveryPause(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for name, pause := range map[string]func(*cfstate.Store) error{
		"its own pause": func(s *cfstate.Store) error {
			_, err := s.UpdateAuto("acme/widgets", func(a *cfstate.Auto) bool {
				a.Pauses = []cfstate.Pause{{Kind: "usage-cap"}}
				return true
			})
			return err
		},
		"the global Pause":        func(s *cfstate.Store) error { return s.SetPaused(true) },
		"every machine held back": func(s *cfstate.Store) error { return s.SetMachinesHeld(true) },
	} {
		h, store := inProcess(t)
		h.(*server.Server).Jobs.Tmux = &tmux.Tmux{Bin: "tmux", Socket: "code-factory-estimate-test"}
		now := time.Now().UTC()
		merged := cfstate.Job{ID: "a", Name: "a", Repo: "acme/widgets", Kind: "spec", Numbers: []int{3}, Status: cfstate.Merged, Started: now.Add(-3 * time.Hour), Since: now.Add(-2 * time.Hour)}
		running := cfstate.Job{ID: "b", Name: "b", Repo: "acme/widgets", Kind: "spec", Numbers: []int{5}, Status: cfstate.Working, Started: now.Add(-20 * time.Minute), Since: now.Add(-20 * time.Minute)}
		if err := store.Put(merged); err != nil {
			t.Fatal(err)
		}
		if _, err := store.UpdateAuto("acme/widgets", func(a *cfstate.Auto) bool { a.On = true; return true }); err != nil {
			t.Fatal(err)
		}
		if err := pause(store); err != nil {
			t.Fatal(err)
		}
		var st estimateState
		stateInto(t, h, &st)
		if g := st.Estimate; st.Repos[0].Estimate != nil || g == nil || g.NotEstimated != 1 || g.Finish != "" {
			t.Errorf("%s, no job running: %+v, total %+v", name, st.Repos[0].Estimate, g)
		}
		if err := store.Put(running); err != nil {
			t.Fatal(err)
		}
		st = estimateState{}
		stateInto(t, h, &st)
		e, g := st.Repos[0].Estimate, st.Estimate
		if e == nil || !e.PausedRunning || g == nil || g.PausedRunning != 1 || g.Paused != 0 || g.Finish != e.Finish {
			t.Errorf("%s: %+v, total %+v", name, e, g)
			continue
		}
		finish, err := time.Parse(time.RFC3339, e.Finish)
		if want := now.Add(40 * time.Minute); err != nil || finish.Sub(want).Abs() > 2*time.Second {
			t.Errorf("%s: finish %s (%v), want %v", name, e.Finish, err, want)
		}
	}
}
