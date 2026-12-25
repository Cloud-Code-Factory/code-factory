package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The commands a repo's jobs need on a worker are saved from its settings, each a command's name; once the worker is looked
// at for them, a tool it lacks keeps the repo's jobs off it, and its machine says which.
func TestARepoToolTheWorkerLacksKeepsItsJobsOff(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 2, testharness.Repo{WhereJobsRun: config.WorkersFirst})
	workerChecked(t, s)
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","workerTools":["go; rm -rf ~"]}`); code != http.StatusBadRequest {
		t.Fatalf("a tool that isn't a command's name: %d %s", code, b)
	}
	code, b := s.Post("/api/repo", `{"name":"acme/widgets","workerTools":["sh"," no-such-tool-224 ","sh"]}`)
	if code != http.StatusOK || !strings.Contains(string(b), `"workerTools":["sh","no-such-tool-224"]`) {
		t.Fatalf("saving the tools: %d %s", code, b)
	}
	s.WaitFor("the worker's machine to say it lacks the tool", func() bool {
		st := placementNow(t, s)
		return len(st.Repos[0].Machines) == 2 && strings.Contains(st.Repos[0].Machines[1].Why, "no-such-tool-224") &&
			!strings.Contains(st.Repos[0].Machines[1].Why, "sh,")
	})
	code, b = s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	if code == http.StatusOK || !strings.Contains(string(b), "no-such-tool-224") {
		t.Fatalf("start by hand on the worker: %d %s", code, b)
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","workerTools":[]}`); code != http.StatusOK || !strings.Contains(string(b), `"workerTools":[]`) {
		t.Fatalf("clearing the tools: %d %s", code, b)
	}
}
