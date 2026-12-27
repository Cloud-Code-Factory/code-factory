package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// A capacity test is refused beside what it excludes, in words that say what is there and when to try again.
func TestACapacityTestIsRefusedBesideAnotherUse(t *testing.T) {
	const starting = "a job or a terminal is starting on worker box, or an earlier capacity test is being cleaned up there: try again in a moment"
	for kind, want := range map[uses.Kind]string{
		uses.Job:          starting,
		uses.Terminal:     starting,
		uses.CapacityTest: starting,
		uses.Install:      "an install is under way on box: test it once that has ended",
		uses.Display:      "its wall display is being set up or removed: test it once that has ended",
		uses.FirstRun:     "a first-run terminal is open on box: test it once that is closed",
	} {
		rig, sent := capacityRig(t, box)
		end, err := rig.h.Uses.Begin("box", kind)
		if err != nil {
			t.Fatal(err)
		}
		resp := rig.do("POST", "/api/worker/capacity", testBox)
		if why := refusal(t, resp); resp.StatusCode != http.StatusConflict || why != want || sent.Load() != 0 {
			t.Errorf("%d %q, want 409 %q", resp.StatusCode, why, want)
		}
		if rig.h.Capacity.State("box").Phase != "" {
			t.Errorf("a refused test is left: %+v", rig.h.Capacity.State("box"))
		}
		end()
		if rig.h.Uses.Awake("box") {
			t.Error("the refused test left the worker in use")
		}
	}
}

// Beside a capacity test, an install, a wall display's setup and a first-run terminal are refused, with nothing run.
func TestNothingSetsUpAWorkerBesideACapacityTest(t *testing.T) {
	test := func(u *uses.Uses, worker string) (end func()) {
		t.Helper()
		end, err := u.Begin(worker, uses.CapacityTest)
		if err != nil {
			t.Fatal(err)
		}
		return end
	}
	rig, sent := installs(t)
	install := `{"alias":"box","plan":"` + rig.shownPlan(t).ID + `"}`
	end := test(rig.h.Uses, "box")
	resp := rig.do("POST", "/api/worker/install", install)
	if why := refusal(t, resp); resp.StatusCode != http.StatusConflict || why != "a capacity test is running on box: install once it has ended" {
		t.Errorf("an install: %d %q", resp.StatusCode, why)
	}
	if len(sent()) != 0 || rig.h.Installs.State("box").Phase != "" {
		t.Errorf("a refused install sent %q and is %+v", sent(), rig.h.Installs.State("box"))
	}
	end()
	if resp := rig.do("POST", "/api/worker/install", install); resp.StatusCode != http.StatusOK {
		t.Errorf("an install once the test has ended: %d %q", resp.StatusCode, refusal(t, resp))
	}

	d := startDisplays(t, lanOn)
	test(d.h.Uses, "pi")
	if code, body := d.call(t, "/api/worker/display", `{"alias":"pi","plan":"any","choice":"remove"}`, nil); code != http.StatusConflict ||
		!strings.Contains(body, "a capacity test is running on pi: try again once it has ended") || len(d.scripts()) != 0 {
		t.Errorf("a wall display: %d %s, sent %q", code, body, d.scripts())
	}

	rig, _ = capacityRig(t, box)
	rig.h.FirstRuns = &firstrun.Manager{}
	test(rig.h.Uses, "box")
	resp = rig.do("GET", "/api/term/first-run?worker=box&configDir=~/.claude", "")
	if why := refusal(t, resp); resp.StatusCode != http.StatusConflict || why != "a capacity test is running on the worker: open this once it has ended" {
		t.Errorf("a first-run terminal: %d %q", resp.StatusCode, why)
	}
}

// The real server: an open first-run terminal keeps a capacity test off the worker.
func TestAnOpenFirstRunTerminalKeepsACapacityTestOff(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	f := openFirstRun(t, s, workDir(t, s))
	f.shows("Choose the text style")
	code, b := s.Post("/api/worker/capacity", `{"alias":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "a first-run terminal is open on cf-test: test it once that is closed") {
		t.Errorf("a capacity test beside it: %d %s", code, b)
	}
	f.types("1")
	f.ends()
}
