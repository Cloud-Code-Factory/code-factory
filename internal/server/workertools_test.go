package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The commands a repo's jobs need on a worker are saved from its settings, each a command's name; once the worker is looked
// at for them, a tool it lacks keeps the repo's jobs off it, and its machine says which.
func TestARepoToolTheWorkerLacksKeepsItsJobsOff(t *testing.T) {
	testharness.Parallel(t)
	s := placed(t, 2, testharness.Repo{AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}})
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
	var st struct {
		Repos []struct{ ToolChecks workers.ToolChecks }
	}
	s.GetJSON("/api/state", &st)
	if got := st.Repos[0].ToolChecks; !slices.Equal(got.Tools["no-such-tool-224"].NeedsCommand, []string{"cf-test"}) || got.Tools["sh"].NeedsCommand != nil || !slices.Contains(got.Have, "sh") {
		t.Errorf("not only no-such-tool-224 needs an install command: %+v", got)
	}
	code, b = s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
	if code == http.StatusOK || !strings.Contains(string(b), "no-such-tool-224") {
		t.Fatalf("start by hand on the worker: %d %s", code, b)
	}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","workerTools":[]}`); code != http.StatusOK || !strings.Contains(string(b), `"workerTools":[]`) {
		t.Fatalf("clearing the tools: %d %s", code, b)
	}
}

// An install command is saved from the Mac for a command on the list and no other, and the workers are looked at again when
// one changes, so the plan shown has it.
func TestARepoToolsInstallCommand(t *testing.T) {
	rig := startWorkers(t, `{"repos": [{"name": "acme/web", "autoRunsOn":["my-workers","mac"], "workerTools": ["just"]}], "workers": [{"alias": "box", "sessionsAtOnce": 1}]}`)
	post := func(body string) (int, string) {
		t.Helper()
		resp := rig.do("POST", "/api/repo", body)
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	for body, want := range map[string]string{
		`{"name": "acme/web", "workerToolInstalls": {"cargo": "get cargo"}}`:                              `"cargo" has an install command and isn't among`,
		`{"name": "acme/web", "workerTools": ["docker"], "workerToolInstalls": {"docker": "get docker"}}`: "docker can't have an install command",
	} {
		if code, b := post(body); code != http.StatusBadRequest || !strings.Contains(jsonText(t, b), want) {
			t.Errorf("%s: %d %s", body, code, b)
		}
	}
	for i, command := range []string{"get just", "get just 2"} {
		if code, b := post(`{"name": "acme/web", "workerToolInstalls": {"just": "` + command + `"}}`); code != http.StatusOK || !strings.Contains(b, `"workerToolInstalls":{"just":"`+command+`"}`) {
			t.Fatalf("saving %s: %d %s", command, code, b)
		}
		for deadline := time.Now().Add(20 * time.Second); len(slices.DeleteFunc(rig.checker.checked(), func(a string) bool { return a != "box" })) != i+1; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("after %s, the worker was checked: %q", command, rig.checker.checked())
			}
		}
	}
}

// jsonText is the error a refusal's body has.
func jsonText(t *testing.T, body string) string {
	t.Helper()
	var v struct{ Error string }
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v.Error
}
