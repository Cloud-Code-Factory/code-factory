package scheduler

import (
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A worker that lacks one of the commands a repo's jobs need takes none of that repo's jobs, and says which tool;
// other repos' jobs still go there.
func TestAutoSkipsAWorkerLackingARepoTool(t *testing.T) {
	api, web := repo("acme/api", 2, true), repo("acme/web", 2, true)
	api.WorkerTools = []string{"go", "make"}
	w := newPlaceWorld(t, []config.Repo{api, web}, []config.Worker{{Alias: "cf-linux", SessionsAtOnce: 8}}, 0)
	w.ready["cf-linux"] = workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false, "make": true}}
	w.pass()
	want := []string{"acme/api#1@", "acme/api#2@", "acme/web#1@cf-linux", "acme/web#2@cf-linux"}
	if !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
	for _, m := range w.s.Machines(api) {
		if m.Worker == "cf-linux" && (!strings.Contains(m.Why, "go") || strings.Contains(m.Why, "make")) {
			t.Errorf("cf-linux for acme/api: why %q, want it to name go, and only go", m.Why)
		}
		// It names the setting by its label, which reads as a check, not an install.
		if m.Worker == "cf-linux" && !strings.Contains(m.Why, `(its "Commands its jobs need on a worker" setting)`) {
			t.Errorf("cf-linux for acme/api: why %q, want it to name the setting %q", m.Why, "Commands its jobs need on a worker")
		}
	}
}

// A repo with no tools listed is placed as before, whatever tools the worker lacks for others.
func TestAnEmptyToolsListChangesNothing(t *testing.T) {
	w := newPlaceWorld(t, []config.Repo{repo("acme/web", 2, true)}, []config.Worker{{Alias: "cf-linux", SessionsAtOnce: 8}}, 0)
	w.ready["cf-linux"] = workers.Readiness{Status: workers.Ready, Tools: map[string]bool{"go": false}}
	w.pass()
	if want := []string{"acme/web#1@cf-linux", "acme/web#2@cf-linux"}; !slices.Equal(w.started, want) {
		t.Errorf("started %v, want %v", w.started, want)
	}
}
