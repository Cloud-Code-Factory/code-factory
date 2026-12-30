package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func stepIn(t *testing.T, w server.WorkerView, name workers.StepName) workers.SetupStep {
	t.Helper()
	for _, s := range w.Setup {
		if s.Step == name {
			return s
		}
	}
	t.Fatalf("no %s step: %+v", name, w.Setup)
	return workers.SetupStep{}
}

// A worker added in the console is being set up: across a restart of code-factory it takes no job, by Auto or by hand,
// and no terminal, while its checklist's steps come from its readiness check, until Finish.
func TestAWorkerBeingSetUpTakesNothingUntilFinish(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Workers: []testharness.Worker{}, WorkerGhSignedOut: true, WorkerTokens: map[string]string{goodToken: "octocat"},
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers}}}})
	if code, b := s.Post("/api/workers", `{"alias":"cf-test","sessionsAtOnce":2}`); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, b)
	}
	now := func() server.WorkerView {
		t.Helper()
		var v server.Workers
		s.GetJSON("/api/workers", &v)
		if len(v.Workers) != 1 || len(v.Repos) != 1 || !slices.Equal(v.Repos[0].AutoRunsOn, []config.MachineKind{config.MyWorkers}) {
			t.Fatalf("the workers: %+v", v)
		}
		return v.Workers[0]
	}
	setAuto(t, s, true)
	for _, when := range []string{"once added", "after a restart"} {
		s.WaitFor("its check "+when, func() bool { return now().Readiness != nil })
		w := now()
		if !w.SettingUp || w.CanFinish || stepIn(t, w, workers.StepGitHub).State != workers.StepNeedsYou || stepIn(t, w, workers.StepTools).State != workers.StepDone {
			t.Errorf("%s: %+v", when, w)
		}
		if code, b := s.Post("/api/worker/finish", `{"alias":"cf-test"}`); code != http.StatusConflict || !strings.Contains(string(b), "isn't ready yet") {
			t.Errorf("finishing it %s: %d %s", when, code, b)
		}
		if when == "once added" {
			s.Restart()
		}
	}
	if code, b := s.Post("/api/worker/github/token", `{"alias":"cf-test","token":"`+goodToken+`"}`); code != http.StatusOK {
		t.Fatalf("GitHub sign-in: %d %s", code, b)
	}
	s.WaitFor("it to be ready", func() bool { return now().CanFinish })
	if ms := placementNow(t, s).Repos[0].Machines; ms[1].Pick || !ms[1].MenuDisabled || !strings.Contains(ms[1].Why, "it is being set up") ||
		ms[1].StartWhy != ms[1].Why || ms[1].TerminalWhy != ms[1].Why {
		t.Errorf("ready, but not finished: %+v", ms)
	}
	for path, body := range map[string]string{
		"/api/start":    `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`,
		"/api/terminal": `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`,
	} {
		if code, b := s.Post(path, body); code != http.StatusConflict || !strings.Contains(string(b), "being set up") {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
	if j := placementNow(t, s).Jobs; len(j) != 0 {
		t.Errorf("jobs started: %+v", j)
	}
	if code, b := s.Post("/api/worker/finish", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("finish: %d %s", code, b)
	}
	if w := now(); w.SettingUp || w.CanFinish || len(w.Setup) != 6 {
		t.Errorf("finished: %+v", w)
	}
	s.WaitFor("Auto to start a job there", func() bool { j := placementNow(t, s).Jobs; return len(j) > 0 && j[0].Worker == "cf-test" })
}

// A remote device sees each step's state, with no login or command, and can't finish a setup. A half-finished machine
// can be removed. Workers already in the config aren't being set up, and have the same steps.
func TestARemoteDeviceSeesASetupAndChangesNothing(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "old", "sessionsAtOnce": 1}]}`)
	rig.checker.results["box"] = workers.Readiness{Status: workers.NotReady, OS: "linux", Arch: "amd64", GitHubLogin: "octo",
		Problems: []workers.Problem{{Kind: workers.ProblemTool, Tools: []string{"tmux"}, Blocks: true}}}
	if resp := rig.do("POST", "/api/workers", `{"alias": "box", "sessionsAtOnce": 1}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("add: %d", resp.StatusCode)
	}
	view := func(remote bool) []server.WorkerView {
		t.Helper()
		resp := rig.do("GET", "/api/workers", "")
		if remote {
			resp = rig.remoteDo("GET", "/api/workers", "")
		}
		var v server.Workers
		if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || len(v.Workers) != 2 {
			t.Fatalf("%v %+v", err, v)
		}
		return v.Workers
	}
	here, there := view(false), view(true)
	if here[0].SettingUp || len(here[0].Setup) != 6 || !here[1].SettingUp {
		t.Errorf("the Mac's view: %+v", here)
	}
	mine, theirs := stepIn(t, here[1], workers.StepTools), stepIn(t, there[1], workers.StepTools)
	if mine.Plan == nil || theirs.Plan != nil || theirs.State != workers.StepNeedsYou || !theirs.Blocks || len(theirs.Problems) != 1 {
		t.Errorf("tools: here %+v, there %+v", mine, theirs)
	}
	if resp := rig.remoteDo("POST", "/api/worker/finish", `{"alias": "box"}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("finishing from a remote device: %d", resp.StatusCode)
	}
	if resp := rig.do("POST", "/api/worker/finish", `{"alias": "nobody"}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("finishing one that isn't there: %d", resp.StatusCode)
	}
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "box"}`); resp.StatusCode != http.StatusOK {
		t.Errorf("removing it half finished: %d", resp.StatusCode)
	}
}
