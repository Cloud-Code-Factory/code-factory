package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// capacityRig is a server with one worker, box, that can take a capacity test, and counts the scripts sent there, none of
// which runs: a test begun there ends at once with an error.
func capacityRig(t *testing.T, worker string) (*workersRig, *atomic.Int32) {
	t.Helper()
	return capacityRigWith(t, `{"name": "acme/widgets", "folder": "`+t.TempDir()+`", "autoRunsOn":["my-workers","mac"]}`, worker)
}

// capacityRigWith is capacityRig with these repos.
func capacityRigWith(t *testing.T, repos, worker string) (*workersRig, *atomic.Int32) {
	t.Helper()
	rig := startWorkers(t, `{"repos": [`+repos+`], "workers": [`+worker+`]}`)
	rig.checker.results["box"] = workers.Readiness{Status: workers.Ready, OS: "linux", Arch: "amd64", CPUs: 4, Memory: 8 << 30}
	sent := &atomic.Int32{}
	rig.h.Capacity = &capacity.Manager{Dir: t.TempDir(), Hold: rig.h.Use(uses.CapacityTest), Worker: rig.h.Uses.Now, Check: rig.h.CapacityCheck, HeldFor: 50 * time.Millisecond, RetryEvery: 20 * time.Millisecond,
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
	testBox = `{"alias":"box"}`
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
		{"POST", "/api/machine/capacity", `{}`},
		{"GET", "/api/machine/capacity", ""},
		{"POST", "/api/machine/capacity/cancel", `{}`},
		{"POST", "/api/machine/capacity/dismiss", `{}`},
		{"POST", "/api/machine", `{"sessionsAtOnce":2}`},
		{"GET", "/api/setup/machine", ""},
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
		"no Node": {check: missing(workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Blocks: true}), code: 409,
			want: "box has no Node, which the test runs with: install it in the Tools step"},
		"an old Node": {check: missing(workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Found: "v20.0.0", Blocks: true}), code: 409,
			want: "too old for the test (v20.0.0, and it needs 26.15.1): update it in the Tools step"},
		"a broken Node": {check: missing(workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Broken: true, Blocks: true}), code: 409,
			want: "see the Tools step"},
		"no git": {check: missing(workers.Problem{Kind: workers.ProblemTool, Tools: []string{"git"}, Blocks: true}), code: 409,
			want: "has no git, which the test runs: install it in the Tools step"},
		"a repo":                    {body: `{"alias":"box","repo":"acme/widgets"}`, code: 400, want: "bad request"},
		"a command":                 {body: `{"alias":"box","command":"make"}`, code: 400, want: "bad request"},
		"a worker that isn't there": {body: `{"alias":"nobody"}`, code: 404, want: "no worker nobody"},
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
			if sent.Load() != 0 || rig.h.Uses.Testing("box") {
				t.Errorf("sent %d scripts, held %v", sent.Load(), rig.h.Uses.Testing("box"))
			}
		})
	}
}

// The test needs neither a repo on workers, a GitHub sign-in, gh, claude nor an account.
func TestAWorkerThatIsntReadyForJobsIsTested(t *testing.T) {
	rig, sent := capacityRigWith(t, "", box)
	rig.checker.results["box"] = workers.Readiness{Status: workers.NotReady, OS: "linux", Arch: "amd64", CPUs: 4, Memory: 8 << 30, Problems: []workers.Problem{
		{Kind: workers.ProblemTool, Tools: []string{"gh"}, Blocks: true}, {Kind: workers.ProblemTool, Tools: []string{"claude"}, Blocks: true},
		{Kind: workers.ProblemGitHubSignIn, Blocks: true}, {Kind: workers.ProblemSignIn}}}
	if resp := rig.do("POST", "/api/worker/capacity", testBox); resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, refusal(t, resp))
	}
	for deadline := time.Now().Add(10 * time.Second); sent.Load() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("nothing was run there")
		}
	}
}

// The worker is held before it is checked, and until its test is over. The test saves no numbers.
func TestAWorkerIsHeldThroughItsCapacityTest(t *testing.T) {
	rig, _ := capacityRig(t, box)
	checking := false
	rig.h.FirstRuns = &firstrun.Manager{}
	rig.checker.during = func(alias string) {
		checking = rig.h.Uses.Testing(alias)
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
	if rig.h.Uses.Testing("box") {
		t.Error("held once it is over")
	}
	if w := rig.view(t, false).Workers[0]; w.SessionsAtOnce != 2 || w.ImplementersAtOnce != 4 {
		t.Errorf("its numbers are now %+v", w)
	}
	if resp := rig.do("POST", "/api/worker/capacity/dismiss", `{"alias":"box"}`); resp.StatusCode != http.StatusOK || rig.h.Capacity.State("box").Phase != "" {
		t.Errorf("dismissed: %d %+v", resp.StatusCode, rig.h.Capacity.State("box"))
	}
}

// An SSH session the worker refuses is a lost connection, not a folder that couldn't be made there.
func TestACapacityTestWhoseSessionIsRefusedLostTheConnection(t *testing.T) {
	rig, _ := capacityRig(t, box)
	rig.h.Capacity.Cmd = func(ctx context.Context, _, _ string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", refusedSession)
	}
	if resp := rig.do("POST", "/api/worker/capacity", testBox); resp.StatusCode != http.StatusOK {
		t.Fatalf("start: %d %s", resp.StatusCode, refusal(t, resp))
	}
	for deadline := time.Now().Add(20 * time.Second); rig.h.Capacity.State("box").Phase != workers.CapacityDone; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("it never ended: %+v", rig.h.Capacity.State("box"))
		}
	}
	if v := rig.h.Capacity.State("box"); !strings.Contains(v.Error, "the connection to box was lost") || !strings.Contains(v.Error, "rate_limited") {
		t.Errorf("the error is %q", v.Error)
	}
}

// macCapacity makes the rig's server one that can test the machine these tests run on, as the Mac, with 8 CPUs and 16 GB: a
// copy only waits, so a test begun there goes on until it is canceled.
func macCapacity(t *testing.T, rig *workersRig) (home string) {
	t.Helper()
	home = t.TempDir()
	if err := testwatch.Folder(home); err != nil { // what is tested there has none of this binary's environment
		t.Fatal(err)
	}
	bin := t.TempDir()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\n[ \"$1\" = --version ] && echo v99.0.0 && exit\nexec '" + node + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	rig.h.Capacity.Work = workers.CapacityWork{Script: "setInterval(() => {}, 1000)", Memory: 1 << 20, Units: 1}
	rig.h.Capacity.Local = &capacity.Local{CPUs: 8, Env: []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH")},
		Memory: func(context.Context) (resources.Reading, error) {
			return resources.Reading{MemoryUsed: 4 << 30, MemoryTotal: 16 << 30, Pressure: resources.PressureNormal}, nil
		}}
	return home
}

// While the Mac is tested no terminal opens on it and the state says so; workers are not held. Canceled, it takes them
// again, nothing of the test is left there, and its numbers are as they were.
func TestTheMacsCapacityTest(t *testing.T) {
	rig, sent := capacityRig(t, box)
	home := macCapacity(t, rig)
	rig.h.Jobs.Tmux = &tmux.Tmux{Bin: "false"} // the state lists its windows
	testing := func() bool {
		var st struct{ MacTesting bool }
		if err := json.NewDecoder(rig.do("GET", "/api/state", "").Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st.MacTesting
	}
	if testing() {
		t.Error("testing before it began")
	}
	if resp := rig.do("POST", "/api/machine/capacity", `{}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("start: %d %s", resp.StatusCode, refusal(t, resp))
	}
	if !testing() || rig.h.Uses.Testing("box") {
		t.Errorf("testing %v, box held %v", testing(), rig.h.Uses.Testing("box"))
	}
	for _, kind := range []string{"shell", "claude"} {
		resp := rig.do("POST", "/api/terminal", `{"repo":"acme/widgets","kind":"`+kind+`"}`)
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "the Mac can't take it now: it is running a capacity test") {
			t.Errorf("a %s terminal: %d %s", kind, resp.StatusCode, b)
		}
	}
	if resp := rig.do("POST", "/api/worker/capacity/cancel", `{"alias":""}`); resp.StatusCode != http.StatusNotFound || !testing() {
		t.Errorf("a worker's cancel that names none: %d, testing %v", resp.StatusCode, testing())
	}
	var v struct{ Test workers.CapacityTest }
	if err := json.NewDecoder(rig.do("POST", "/api/machine/capacity/cancel", `{}`).Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v.Test.Stopped != workers.StopCanceled || v.Test.Left != "" || testing() || sent.Load() != 0 {
		t.Errorf("canceled: %+v, testing %v, %d scripts sent to workers", v.Test, testing(), sent.Load())
	}
	if left, _ := filepath.Glob(filepath.Join(home, workers.CapacityDir, "*")); len(left) != 0 {
		t.Errorf("left on the Mac: %q", left)
	}
	if w := rig.view(t, false); w.MachineSessionsAtOnce != 0 || w.MachineImplementersAtOnce != 5 {
		t.Errorf("its numbers are now %+v", w)
	}
}

// The Mac isn't tested with a job or a terminal on it, and the refusal names them; those on a worker don't count.
func TestTheMacInUseIsntTested(t *testing.T) {
	for name, c := range map[string]struct {
		job      *cfstate.Job
		terminal *cfstate.Terminal
		want     string
	}{
		"a job":             {job: &cfstate.Job{ID: "a", Name: "gears", Repo: "acme/widgets", Numbers: []int{3}, Status: cfstate.Working}, want: "tested now: gears"},
		"a terminal":        {terminal: &cfstate.Terminal{ID: "b", Name: "widgets-shell-1", Repo: "acme/widgets", Kind: cfstate.TermShell}, want: "tested now: terminal widgets-shell-1"},
		"a job on a worker": {job: &cfstate.Job{ID: "a", Name: "gears", Repo: "acme/widgets", Numbers: []int{3}, Worker: "box", Status: cfstate.Working}},
	} {
		t.Run(name, func(t *testing.T) {
			rig, _ := capacityRig(t, box)
			macCapacity(t, rig)
			if c.job != nil {
				if err := rig.store.Put(*c.job); err != nil {
					t.Fatal(err)
				}
			}
			if c.terminal != nil {
				if err := rig.store.PutTerminal(*c.terminal); err != nil {
					t.Fatal(err)
				}
			}
			resp := rig.do("POST", "/api/machine/capacity", `{}`)
			b, _ := io.ReadAll(resp.Body)
			if c.want == "" {
				if resp.StatusCode != http.StatusOK {
					t.Errorf("%d %s", resp.StatusCode, b)
				}
				return
			}
			if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "the Mac is in use") || !strings.Contains(string(b), c.want) || rig.h.Uses.Testing("") {
				t.Errorf("%d %s", resp.StatusCode, b)
			}
			if name == "a job" {
				refusals.Check(t, "macCapacityTestInUse", resp.StatusCode, b)
			}
		})
	}
}

// The Mac's suggestion is worked out from its CPUs and memory, for its own console; none when its memory can't be read.
func TestTheMacsSuggestion(t *testing.T) {
	rig, _ := capacityRig(t, box)
	macCapacity(t, rig)
	type suggestion struct {
		Suggested     *workers.Numbers
		SuggestedFrom string
	}
	var v struct{ Mac suggestion }
	read := func(get func(method, path, body string) *http.Response) suggestion {
		t.Helper()
		v.Mac = suggestion{}
		if err := json.NewDecoder(get("GET", "/api/workers", "").Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v.Mac
	}
	if got := read(rig.do); got.Suggested == nil || *got.Suggested != (workers.Numbers{Sessions: 2, Implementers: 3}) || got.SuggestedFrom != "8 CPUs and 16 GB of memory" {
		t.Errorf("%+v", got)
	}
	if got := read(rig.remoteDo); got.Suggested != nil || got.SuggestedFrom != "" {
		t.Errorf("to a remote device: %+v", got)
	}
	rig.h.Capacity.Local.Memory = func(context.Context) (resources.Reading, error) { return resources.Reading{}, errors.New("no") }
	if got := read(rig.do); got.Suggested != nil || got.SuggestedFrom != "" {
		t.Errorf("with its memory unread: %+v", got)
	}
}

// The real binary: the wizard is told what suits the Mac, a Mac whose memory can't be read (any other system's) is refused
// with nothing run, and a restart removes the folder and the process an interrupted test of the Mac left, and forgets it.
func TestTheRunningAppRecoversATestOfTheMac(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: checkout(t, "git@github.com:acme/widgets.git")}}})
	var m struct {
		Suggested     *workers.Numbers
		SuggestedFrom string
	}
	s.GetJSON("/api/setup/machine", &m)
	if onMac := runtime.GOOS == "darwin"; (m.Suggested != nil) != onMac || (m.SuggestedFrom != "") != onMac {
		t.Errorf("suggested for the Mac: %+v", m)
	}
	if runtime.GOOS != "darwin" { // there it would run the whole workload
		if code, out := s.Post("/api/machine/capacity", "{}"); code != http.StatusConflict {
			t.Errorf("a test with no memory reading: %d %s", code, out)
		}
	}

	s.Kill()
	const id = "left1"
	folder := filepath.Join(s.Home, workers.CapacityDir, id)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(s.Dir, "capacity-tests.json")
	if err := os.WriteFile(record, []byte(`{"":["`+id+`"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	left := exec.Command("sleep", "300")
	left.Dir = folder
	if err := left.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = left.Wait(); close(ended) }()
	t.Cleanup(func() { _ = left.Process.Kill() })

	s.Restart()
	s.WaitFor("the test's folder and record to go", func() bool {
		_, err := os.Stat(folder)
		b, _ := os.ReadFile(record)
		return os.IsNotExist(err) && !strings.Contains(string(b), id)
	})
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the test's process still runs")
	}
}
