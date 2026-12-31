package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// installs is a rig whose worker box lacks claude, and records what an install would send there: nothing is installed.
func installs(t *testing.T) (*workersRig, func() []string) {
	t.Helper()
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "box", "sessionsAtOnce": 1}]}`)
	rig.checker.results["box"] = lacks("claude")
	rig.checker.Check(t.Context(), "box")
	var mu sync.Mutex
	var sent []string
	rig.h.Installs = &install.Manager{Use: rig.h.Use(uses.Install), Worker: rig.h.Uses.Now, Plan: rig.h.InstallPlan, OnEnded: func(worker string) { rig.checker.Check(context.Background(), worker) },
		Cmd: func(ctx context.Context, _, script string, _ bool) *exec.Cmd {
			mu.Lock()
			defer mu.Unlock()
			sent = append(sent, script)
			return exec.CommandContext(ctx, "true")
		}}
	t.Cleanup(rig.h.Installs.Close)
	return rig, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(sent)
	}
}

func lacks(tools ...string) workers.Readiness {
	r := workers.Readiness{Status: workers.NotReady, OS: "linux", Arch: "amd64"}
	for _, tool := range tools {
		r.Problems = append(r.Problems, workers.Problem{Kind: workers.ProblemTool, Tools: []string{tool}, Blocks: true})
	}
	return r
}

// shownPlan is the plan the Mac's console shows for the only worker.
func (rig *workersRig) shownPlan(t *testing.T) *workers.InstallPlan {
	t.Helper()
	var v server.Workers
	if err := json.NewDecoder(rig.do("GET", "/api/workers", "").Body).Decode(&v); err != nil || len(v.Workers) != 1 {
		t.Fatalf("%v %+v", err, v)
	}
	return stepIn(t, v.Workers[0], workers.StepTools).Plan
}

// An install runs the commands of the plan the server made, whatever else the page sends, and the worker is checked
// before and after.
func TestAnInstallRunsTheServersPlanOnly(t *testing.T) {
	rig, sent := installs(t)
	plan := rig.shownPlan(t)
	if plan == nil || plan.ID == "" || len(sent()) != 0 {
		t.Fatalf("the plan is %+v, sent %q", plan, sent())
	}
	checks := len(rig.checker.checked())
	resp := rig.do("POST", "/api/worker/install", `{"alias":"box","plan":"`+plan.ID+`"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("install: %d", resp.StatusCode)
	}
	var v struct{ Install workers.Install }
	for deadline := time.Now().Add(20 * time.Second); v.Install.Phase != workers.InstallDone; time.Sleep(20 * time.Millisecond) {
		if err := json.NewDecoder(rig.do("GET", "/api/worker/install?alias=box", "").Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the install never ended: %+v", v.Install)
		}
	}
	if len(v.Install.Runs) != 2 || v.Install.Runs[1].Command != "bash claude-install.sh" {
		t.Errorf("the install: %+v", v.Install)
	}
	if n := len(rig.checker.checked()) - checks; n != 2 {
		t.Errorf("%d checks, want one before and one after", n)
	}
	ran := len(sent())
	for name, body := range map[string]string{
		"a command in place of a plan": `{"alias":"box","plan":"touch /tmp/x"}`,
		"a command and no plan":        `{"alias":"box","command":"touch /tmp/x","commands":[{"command":"touch /tmp/x"}]}`,
		"a worker that isn't there":    `{"alias":"nobody","plan":"` + plan.ID + `"}`,
	} {
		if resp := rig.do("POST", "/api/worker/install", body); resp.StatusCode < 400 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if got := sent(); len(got) != ran || strings.Contains(strings.Join(got, ""), "/tmp/x") {
		t.Errorf("sent to the worker: %q", got[ran:])
	}
}

// An SSH session the worker refuses is a lost connection, not a command of the plan's that failed.
func TestAnInstallWhoseSessionIsRefusedLostTheConnection(t *testing.T) {
	rig, _ := installs(t)
	rig.h.Installs.Cmd = func(ctx context.Context, _, _ string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", refusedSession)
	}
	plan := rig.shownPlan(t)
	if resp := rig.do("POST", "/api/worker/install", `{"alias":"box","plan":"`+plan.ID+`"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("install: %d", resp.StatusCode)
	}
	var v struct{ Install workers.Install }
	for deadline := time.Now().Add(20 * time.Second); v.Install.Error == ""; time.Sleep(20 * time.Millisecond) {
		if err := json.NewDecoder(rig.do("GET", "/api/worker/install?alias=box", "").Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the install never failed: %+v", v.Install)
		}
	}
	if !strings.Contains(v.Install.Error, "the connection to box was lost") || !strings.Contains(v.Install.Error, "rate_limited") {
		t.Errorf("the error is %q", v.Install.Error)
	}
}

// refusedSession is an ssh whose session the worker refused.
const refusedSession = "echo 'SSH session rejected: rate_limited' >&2; exit 1"

// The machine is checked again before anything runs: a plan it no longer needs, or one that can't be checked, is refused,
// and the page then has the plan for it as it is.
func TestAnInstallRefusesAPlanTheMachineChangedUnder(t *testing.T) {
	rig, sent := installs(t)
	was := rig.shownPlan(t).ID
	refused := func(name, want string, now workers.Readiness) {
		t.Helper()
		rig.checker.mu.Lock()
		rig.checker.results["box"] = now
		rig.checker.mu.Unlock()
		resp := rig.do("POST", "/api/worker/install", `{"alias":"box","plan":"`+was+`"}`)
		var v struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&v)
		if resp.StatusCode != http.StatusConflict || !strings.Contains(v.Error, want) {
			t.Errorf("%s: %d %q", name, resp.StatusCode, v.Error)
		}
	}
	refused("less is missing", "nothing was run", workers.Readiness{Status: workers.Ready, OS: "linux", Arch: "amd64"})
	refused("another CPU", "nothing was run", func() workers.Readiness { r := lacks("claude"); r.Arch = "arm64"; return r }())
	refused("it can't be reached", "can't be reached: no route", workers.Readiness{Status: workers.Unreachable, Error: "no route"})
	refused("more is missing", "nothing was run", lacks("tmux", "claude"))
	if now := rig.shownPlan(t); now == nil || now.ID == was || now.ID == "" {
		t.Errorf("the plan shown now is %+v", now)
	}
	if len(sent()) != 0 {
		t.Errorf("sent to the worker: %q", sent())
	}
}

// Only the Mac's console installs on a worker, or sees an install.
func TestARemoteDeviceInstallsNothing(t *testing.T) {
	rig, sent := installs(t)
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/worker/install", `{"alias":"box","plan":"` + rig.shownPlan(t).ID + `"}`},
		{"GET", "/api/worker/install?alias=box", ""},
		{"POST", "/api/worker/install/cancel", `{"alias":"box"}`},
	} {
		if resp := rig.remoteDo(c.method, c.path, c.body); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: %d, want 403", c.method, c.path, resp.StatusCode)
		}
	}
	if len(sent()) != 0 {
		t.Errorf("sent to the worker: %q", sent())
	}
}

// A Sprite stopped at its spend limit is named as that, by an install and a capacity test alike.
func TestAnInstallAndACapacityTestOnASpriteAtItsSpendLimit(t *testing.T) {
	stopped := func(ctx context.Context, _, _ string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "echo 'SSH exec failed: This Sprite reached its spend limit of $2.00, so it is stopped.' >&2; exit 1")
	}
	const want = "box is stopped at its spend limit. Fly says: This Sprite reached its spend limit of $2.00, so it is stopped."
	rig, _ := installs(t)
	rig.h.Installs.Cmd = stopped
	plan := rig.shownPlan(t)
	if resp := rig.do("POST", "/api/worker/install", `{"alias":"box","plan":"`+plan.ID+`"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("install: %d", resp.StatusCode)
	}
	var v struct{ Install workers.Install }
	for deadline := time.Now().Add(20 * time.Second); v.Install.Error == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := json.NewDecoder(rig.do("GET", "/api/worker/install?alias=box", "").Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
	}
	if v.Install.Error != want {
		t.Errorf("the install's error is %q", v.Install.Error)
	}

	rig, _ = capacityRig(t, box)
	rig.h.Capacity.Cmd = stopped
	if resp := rig.do("POST", "/api/worker/capacity", testBox); resp.StatusCode != http.StatusOK {
		t.Fatalf("capacity test: %d %s", resp.StatusCode, refusal(t, resp))
	}
	for deadline := time.Now().Add(20 * time.Second); rig.h.Capacity.State("box").Phase != workers.CapacityDone && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if got := rig.h.Capacity.State("box").Error; got != want {
		t.Errorf("the capacity test's error is %q", got)
	}
}
