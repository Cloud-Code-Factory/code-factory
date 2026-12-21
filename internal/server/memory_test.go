package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

type memoryState struct {
	Paused       bool `json:"paused"`
	MemoryPaused bool `json:"memoryPaused"`
	Repos        []struct {
		Name   string  `json:"name"`
		Pauses []pause `json:"pauses"`
	} `json:"repos"`
}

func memoryNow(t *testing.T, h http.Handler) memoryState {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.RemoteAddr = "127.0.0.1:50000"
	r.Host = "127.0.0.1:7390"
	r.Header.Set("Authorization", "Bearer "+logToken)
	w := serve(h, r)
	if w.Code != http.StatusOK {
		t.Fatalf("state: %d %s", w.Code, w.Body)
	}
	var st memoryState
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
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
	if st := memoryNow(t, h); st.MemoryPaused {
		t.Errorf("a memory pause before any: %+v", st)
	}

	if err := store.SetMemoryPaused(true); err != nil {
		t.Fatal(err)
	}
	st := memoryNow(t, h)
	if !st.MemoryPaused || st.Paused {
		t.Errorf("under a memory pause: memoryPaused %t, paused %t; want a memory pause and no global Pause", st.MemoryPaused, st.Paused)
	}
	r := st.Repos[0]
	if len(r.Pauses) != 0 {
		t.Errorf("a pause on the repo for memory: %+v", r.Pauses)
	}

	if err := store.SetMemoryPaused(false); err != nil {
		t.Fatal(err)
	}
	if st := memoryNow(t, h); st.MemoryPaused {
		t.Error("the memory pause is still on in the state after it lifted")
	}
}
