package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// capacityRig is a server with one worker, box, that can take a capacity test, and counts the scripts sent there, none of
// which runs: a test begun there ends at once with an error.
func capacityRig(t *testing.T, worker string) (*workersRig, *atomic.Int32) {
	t.Helper()
	rig := startWorkers(t, `{"repos": [{"name": "acme/widgets", "folder": "`+t.TempDir()+`", "whereJobsRun": "workers-first"},
		{"name": "acme/macs", "folder": "`+t.TempDir()+`"}], "workers": [`+worker+`]}`)
	rig.checker.results["box"] = workers.Readiness{Status: workers.Ready, OS: "linux", Arch: "amd64", CPUs: 4, Memory: 8 << 30}
	sent := &atomic.Int32{}
	rig.h.Capacity = &capacity.Manager{Dir: t.TempDir(), Hold: rig.h.Jobs.HoldWorker, Check: rig.h.CapacityCheck, HeldFor: 50 * time.Millisecond, RetryEvery: 20 * time.Millisecond,
		Read: func(context.Context, string) (resources.Reading, error) {
			return resources.Reading{MemoryTotal: 32 << 30}, nil
		},
		Cmd: func(ctx context.Context, _, _ string, _ bool) *exec.Cmd {
			sent.Add(1)
			return exec.CommandContext(ctx, "sh", "-c", "echo no route >&2; exit 255")
		}}
	t.Cleanup(rig.h.Capacity.Close)
	return rig, sent
}

const (
	box     = `{"alias": "box", "sessionsAtOnce": 2, "implementersAtOnce": 4}`
	testBox = `{"alias":"box","repo":"acme/widgets","command":"make test"}`
)

func refusal(t *testing.T, resp *http.Response) string {
	t.Helper()
	var v struct{ Error string }
	_ = json.NewDecoder(resp.Body).Decode(&v)
	return v.Error
}

// Only the Mac's console tests a worker, or sees a test.
func TestARemoteDeviceTestsNoCapacity(t *testing.T) {
	rig, sent := capacityRig(t, box)
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/worker/capacity", testBox},
		{"GET", "/api/worker/capacity?alias=box", ""},
		{"POST", "/api/worker/capacity/cancel", `{"alias":"box"}`},
		{"POST", "/api/worker/capacity/dismiss", `{"alias":"box"}`},
	} {
		if resp := rig.remoteDo(c.method, c.path, c.body); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: %d, want 403", c.method, c.path, resp.StatusCode)
		}
	}
	if sent.Load() != 0 {
		t.Error("something was sent to the worker")
	}
}

// What the API refuses, whatever the page offers: nothing is run there, and the worker isn't kept from jobs.
func TestTheCapacityTestsTheAPIRefuses(t *testing.T) {
	ready := workers.Readiness{Status: workers.Ready, OS: "linux", Arch: "amd64"}
	missing := func(p workers.Problem) *workers.Readiness {
		return &workers.Readiness{Status: workers.NotReady, Problems: []workers.Problem{p}}
	}
	sprite := ready
	sprite.Sprite = true
	for name, c := range map[string]struct {
		worker, body string
		check        *workers.Readiness
		job          bool
		code         int
		want         string
	}{
		"a cloud worker": {worker: `{"alias": "box", "sessionsAtOnce": 1, "cloud": {"id": "w1", "host": "h.sprites.dev", "user": "u"}}`, code: 409, want: "billed by use"},
		"a Fly Sprite":   {check: &sprite, code: 409, want: "billed by use"},
		"with jobs":      {job: true, code: 409, want: "in use, so its capacity can't be tested now: gears"},
		"unreachable":    {check: &workers.Readiness{Status: workers.Unreachable, Error: "no route"}, code: 409, want: "can't be reached: no route"},
		"no GitHub sign-in": {check: missing(workers.Problem{Kind: workers.ProblemGitHubSignIn, Blocks: true}), code: 409,
			want: "isn't signed in to GitHub"},
		"no gh":                     {check: missing(workers.Problem{Kind: workers.ProblemTool, Tools: []string{"gh"}, Blocks: true}), code: 409, want: "lacks gh"},
		"no command":                {body: `{"alias":"box","repo":"acme/widgets","command":"  "}`, code: 400, want: "give the command"},
		"a long command":            {body: `{"alias":"box","repo":"acme/widgets","command":"` + strings.Repeat("x", 5000) + `"}`, code: 400, want: "too long"},
		"a repo that isn't there":   {body: `{"alias":"box","repo":"acme/other","command":"make"}`, code: 400, want: "no repo acme/other"},
		"a repo off workers":        {body: `{"alias":"box","repo":"acme/macs","command":"make"}`, code: 400, want: "may not run on workers"},
		"a worker that isn't there": {body: `{"alias":"nobody","repo":"acme/widgets","command":"make"}`, code: 404, want: "no worker nobody"},
	} {
		t.Run(name, func(t *testing.T) {
			worker, body := box, testBox
			if c.worker != "" {
				worker = c.worker
			}
			if c.body != "" {
				body = c.body
			}
			rig, sent := capacityRig(t, worker)
			if c.check != nil {
				rig.checker.results["box"] = *c.check
			}
			if c.job {
				if err := rig.store.Put(cfstate.Job{ID: "a", Name: "gears", Repo: "acme/widgets", Numbers: []int{3}, Worker: "box", Status: cfstate.Working}); err != nil {
					t.Fatal(err)
				}
			}
			resp := rig.do("POST", "/api/worker/capacity", body)
			b, _ := io.ReadAll(resp.Body)
			if c.job {
				refusals.Check(t, "capacityTestInUse", resp.StatusCode, b)
			}
			resp.Body = io.NopCloser(bytes.NewReader(b))
			if why := refusal(t, resp); resp.StatusCode != c.code || !strings.Contains(why, c.want) {
				t.Errorf("%d %q", resp.StatusCode, why)
			}
			if sent.Load() != 0 || rig.h.Jobs.WorkerHeld("box") {
				t.Errorf("sent %d scripts, held %v", sent.Load(), rig.h.Jobs.WorkerHeld("box"))
			}
		})
	}
}

// The worker is held before it is checked, and until its test is over. The test saves no numbers.
func TestAWorkerIsHeldThroughItsCapacityTest(t *testing.T) {
	rig, _ := capacityRig(t, box)
	checking := false
	rig.h.FirstRuns = &firstrun.Manager{}
	rig.checker.during = func(alias string) {
		checking = rig.h.Jobs.WorkerHeld(alias)
		resp := rig.do("GET", "/api/term/first-run?worker=box&configDir=~/.claude", "")
		if why := refusal(t, resp); resp.StatusCode != http.StatusConflict || !strings.Contains(why, "capacity test") {
			t.Errorf("a first-run terminal during the test: %d %q", resp.StatusCode, why)
		}
	}
	if resp := rig.do("POST", "/api/worker/capacity", testBox); resp.StatusCode != http.StatusOK {
		t.Fatalf("start: %d %s", resp.StatusCode, refusal(t, resp))
	}
	if !checking {
		t.Error("the worker was checked before it was held")
	}
	var v struct{ Test workers.CapacityTest }
	for deadline := time.Now().Add(20 * time.Second); v.Test.Phase != workers.CapacityDone; time.Sleep(20 * time.Millisecond) {
		if err := json.NewDecoder(rig.do("GET", "/api/worker/capacity?alias=box", "").Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("it never ended: %+v", v.Test)
		}
	}
	if v.Test.Stopped != workers.StopError || !strings.Contains(v.Test.Error, "the connection to box was lost: no route") || v.Test.Left == "" || v.Test.Suggested != nil {
		t.Errorf("a worker whose connection is lost: %+v", v.Test)
	}
	if rig.h.Jobs.WorkerHeld("box") {
		t.Error("held once it is over")
	}
	if w := rig.view(t, false).Workers[0]; w.SessionsAtOnce != 2 || w.ImplementersAtOnce != 4 {
		t.Errorf("its numbers are now %+v", w)
	}
	if resp := rig.do("POST", "/api/worker/capacity/dismiss", `{"alias":"box"}`); resp.StatusCode != http.StatusOK || rig.h.Capacity.State("box").Phase != "" {
		t.Errorf("dismissed: %d %+v", resp.StatusCode, rig.h.Capacity.State("box"))
	}
}
