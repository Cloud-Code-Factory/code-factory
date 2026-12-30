package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Each machine in a repo's state says its kind: the Mac, my workers (a Fly Sprite of the operator's own is one) or cloud
// workers, by who runs it. No edit of a worker sets it.
func TestAReposMachinesSayTheirKind(t *testing.T) {
	rig := startWorkers(t, `{"repos": [{"name": "acme/widgets", "folder": "`+t.TempDir()+`", "autoRunsOn":["my-workers","mac"]}], "workers": [
		{"alias": "forge", "sessionsAtOnce": 1, "cloud": {"id": "w1", "host": "h.sprites.dev", "user": "u"}},
		{"alias": "mini", "sessionsAtOnce": 1},
		{"alias": "sprite", "sessionsAtOnce": 1}]}`)
	rig.checker.results["sprite"] = workers.Readiness{Status: workers.Ready, Sprite: true}
	rig.checker.Check(t.Context(), "sprite")
	rig.h.Sched = &scheduler.Scheduler{Cfg: rig.h.Jobs.Cfg, Store: rig.store,
		Placement: &placement.Checker{Cfg: rig.h.Jobs.Cfg, Store: rig.store, Readiness: rig.checker.Last}}
	kinds := func() []string {
		t.Helper()
		var v struct {
			Repos []struct {
				Machines []struct{ Worker, Kind string }
			}
		}
		if err := json.NewDecoder(rig.do("GET", "/api/state", "").Body).Decode(&v); err != nil || len(v.Repos) != 1 {
			t.Fatalf("GET /api/state: %v %+v", err, v)
		}
		var out []string
		for _, m := range v.Repos[0].Machines {
			out = append(out, m.Worker+"="+m.Kind)
		}
		return out
	}
	want := []string{"=mac", "forge=cloud-workers", "mini=my-workers", "sprite=my-workers"}
	if got := kinds(); !slices.Equal(got, want) {
		t.Errorf("kinds %q, want %q", got, want)
	}
	resp := rig.do("POST", "/api/worker", `{"alias":"mini","sessionsAtOnce":1,"kind":"cloud-workers"}`)
	if b, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "bad request") {
		t.Errorf("setting a worker's kind: %d %s", resp.StatusCode, b)
	}
	if got := kinds(); !slices.Equal(got, want) {
		t.Errorf("kinds after the edit %q, want %q", got, want)
	}
}
