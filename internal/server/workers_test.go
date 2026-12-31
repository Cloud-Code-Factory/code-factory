package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// fakeChecker answers the readiness check from a table, and counts the checks.
type fakeChecker struct {
	mu      sync.Mutex
	results map[string]workers.Readiness
	last    map[string]workers.Readiness
	checks  []string
	tests   []string           // the checks that were Tests
	sprites map[string]bool    // Fly Sprites with no jobs: Last says Asleep, as the Monitor's does
	during  func(alias string) // runs while a check does; nil: nothing
}

func (f *fakeChecker) Check(_ context.Context, alias string) workers.Readiness {
	if f.during != nil {
		f.during(alias)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks = append(f.checks, alias)
	r, ok := f.results[alias]
	if !ok {
		r = workers.Readiness{Status: workers.Unreachable, Error: "ssh " + alias + ": Connection refused"}
	}
	if f.last == nil {
		f.last = map[string]workers.Readiness{}
	}
	f.last[alias] = r
	return r
}

func (f *fakeChecker) Test(ctx context.Context, alias string) workers.Readiness {
	f.mu.Lock()
	f.tests = append(f.tests, alias)
	f.mu.Unlock()
	return f.Check(ctx, alias)
}

func (f *fakeChecker) Last(alias string) (workers.Readiness, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.last[alias]
	if f.sprites[alias] {
		r.LastStatus, r.Status, ok = r.Status, workers.Asleep, true
	}
	return r, ok
}

func (f *fakeChecker) checked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.checks)
}

func (f *fakeChecker) Forget(alias string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.last, alias)
}

type workersRig struct {
	path    string
	local   string
	h       *server.Server
	checker *fakeChecker
	store   *cfstate.Store
	remote  *remote
}

func startWorkers(t *testing.T, body string) *workersRig {
	t.Helper()
	rig := &workersRig{local: strings.Repeat("a", 64), path: filepath.Join(t.TempDir(), "config.json")}
	if err := os.WriteFile(rig.path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	rig.store, err = cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	rig.checker = &fakeChecker{results: map[string]workers.Readiness{
		"mini": {Status: workers.Ready, OS: "darwin", Arch: "arm64", CPUs: 10, Memory: 16 << 30},
		"box":  {Status: workers.NotReady, Missing: []string{"tmux", "gh sign-in"}, CPUs: 4, Memory: 8 << 30},
	}}
	rig.h = server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.local)})
	rig.h.Uses = uses.New(window.InUseIn(rig.store), cfg.Worker)
	rig.h.Jobs = &jobs.Manager{Cfg: cfg, Store: rig.store, Uses: rig.h.Uses}
	rig.h.Workers = rig.checker
	rig.h.SSHAliases = func() []string { return []string{"box", "mini", "nas"} }
	// The same server behind the LAN listener's guard: a remote device.
	rig.remote = startRemote(t, true)
	rig.remote.server = rig.h
	rig.remote.lan = rig.h.RemoteHandler(rig.remote.guard)
	return rig
}

func (rig *workersRig) do(method, path, body string) *http.Response {
	r := httptestRequest(method, path, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+rig.local)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
		r.Body = ioNopCloser(body)
	}
	return serve(rig.h, r).Result()
}

func (rig *workersRig) remoteDo(method, path, body string) *http.Response {
	r := rig.remote.request(method, path)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
		r.Body = ioNopCloser(body)
	}
	return serve(rig.remote.lan, r).Result()
}

type workersView struct {
	CanEdit                   bool     `json:"canEdit"`
	MachineSessionsAtOnce     int      `json:"machineSessionsAtOnce"`
	MachineImplementersAtOnce int      `json:"machineImplementersAtOnce"`
	Aliases                   []string `json:"aliases"`
	Mac                       struct {
		OS   string   `json:"os"`
		Arch string   `json:"arch"`
		CPUs int      `json:"cpus"`
		Jobs []string `json:"jobs"`
	} `json:"mac"`
	Workers []struct {
		Alias              string             `json:"alias"`
		SessionsAtOnce     int                `json:"sessionsAtOnce"`
		ImplementersAtOnce int                `json:"implementersAtOnce"`
		Readiness          *workers.Readiness `json:"readiness"`
		Jobs               []string           `json:"jobs"`
	} `json:"workers"`
}

func (rig *workersRig) view(t *testing.T, remote bool) workersView {
	t.Helper()
	resp := rig.do("GET", "/api/workers", "")
	if remote {
		resp = rig.remoteDo("GET", "/api/workers", "")
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workers: %d", resp.StatusCode)
	}
	var v workersView
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// From the Mac's console a worker is added (its readiness checked at once), tested, changed and removed, and
// the config file follows.
func TestWorkerAddTestChangeRemove(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": []}`)
	v := rig.view(t, false)
	if !v.CanEdit || len(v.Workers) != 0 || strings.Join(v.Aliases, ",") != "box,mini,nas" {
		t.Fatalf("before: %+v", v)
	}
	resp := rig.do("POST", "/api/workers", `{"alias": "mini", "sessionsAtOnce": 5}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add: %d", resp.StatusCode)
	}
	v = rig.view(t, false)
	if len(v.Workers) != 1 || v.Workers[0].Alias != "mini" || v.Workers[0].SessionsAtOnce != 5 ||
		v.Workers[0].Readiness == nil || v.Workers[0].Readiness.Status != workers.Ready {
		t.Fatalf("after add: %+v", v)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 1 {
		t.Errorf("the file: %+v", cfg.WorkerList())
	}
	resp = rig.do("POST", "/api/worker/check", `{"alias": "mini"}`)
	if resp.StatusCode != http.StatusOK || len(rig.checker.checks) != 2 {
		t.Errorf("test: %d, checks %v", resp.StatusCode, rig.checker.checks)
	}
	if !slices.Equal(rig.checker.tests, []string{"mini", "mini"}) {
		t.Errorf("add and Test read the connection's algorithms: %v, want both", rig.checker.tests)
	}
	if resp := rig.do("POST", "/api/worker", `{"alias": "mini", "sessionsAtOnce": 3}`); resp.StatusCode != http.StatusOK {
		t.Errorf("change: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); v.Workers[0].SessionsAtOnce != 3 {
		t.Errorf("after change: %+v", v)
	}
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "mini"}`); resp.StatusCode != http.StatusOK {
		t.Errorf("remove: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); len(v.Workers) != 0 {
		t.Errorf("after remove: %+v", v)
	}
	if _, ok := rig.checker.Last("mini"); ok {
		t.Error("the removed worker's check is kept")
	}
}

// A worker added with neither number gets both from its machine, and its Capacity step says what is suggested; the
// operator's own change stays, whatever a later check finds, and so do an existing worker's numbers and the Mac's.
func TestAWorkersNumbersAreSuggested(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "nas", "sessionsAtOnce": 4}]}`)
	rig.checker.results["nas"] = workers.Readiness{Status: workers.Ready, CPUs: 2, Memory: 4 << 30}
	numbers := func(alias string) (got workers.Numbers, suggested *workers.Numbers) {
		t.Helper()
		var v server.Workers
		if err := json.NewDecoder(rig.do("GET", "/api/workers", "").Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
		if v.MachineSessionsAtOnce != 0 || v.MachineImplementersAtOnce != 5 {
			t.Errorf("the Mac's numbers: %d, %d", v.MachineSessionsAtOnce, v.MachineImplementersAtOnce)
		}
		i := slices.IndexFunc(v.Workers, func(w server.WorkerView) bool { return w.Alias == alias })
		w := v.Workers[i]
		return workers.Numbers{Sessions: w.SessionsAtOnce, Implementers: w.ImplementersAtOnce}, w.Setup[len(w.Setup)-1].Suggested
	}
	post := func(path, body string) {
		t.Helper()
		if resp := rig.do("POST", path, body); resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s %s: %d", path, body, resp.StatusCode)
		}
	}
	want := func(alias string, own workers.Numbers, suggested *workers.Numbers) {
		t.Helper()
		if got, s := numbers(alias); got != own || (s == nil) != (suggested == nil) || s != nil && *s != *suggested {
			t.Errorf("%s: %+v, suggested %+v; want %+v and %+v", alias, got, s, own, suggested)
		}
	}
	fits := workers.Numbers{Sessions: 1, Implementers: 4}
	post("/api/workers", `{"alias": "box"}`)
	want("box", fits, &fits)
	own := workers.Numbers{Sessions: 2, Implementers: 1}
	post("/api/worker", `{"alias": "box", "sessionsAtOnce": 2, "implementersAtOnce": 1}`)
	post("/api/worker/check", `{"alias": "box"}`)
	want("box", own, &fits)
	post("/api/worker/check", `{"alias": "nas"}`)
	want("nas", workers.Numbers{Sessions: 4, Implementers: 5}, &workers.Numbers{Sessions: 1, Implementers: 2})

	// Not reached when it was added: the least, until a check reads it.
	post("/api/workers", `{"alias": "late"}`)
	want("late", workers.Numbers{Sessions: 1, Implementers: 1}, nil)
	rig.checker.mu.Lock()
	rig.checker.results["late"] = rig.checker.results["mini"]
	rig.checker.mu.Unlock()
	post("/api/worker/check", `{"alias": "late"}`)
	want("late", workers.Numbers{Sessions: 3, Implementers: 3}, &workers.Numbers{Sessions: 3, Implementers: 3})
}

// A check before adding a worker that isn't ready still shows every missing item, and an unreachable one says so.
func TestWorkerCheckBeforeAdding(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": []}`)
	resp := rig.do("POST", "/api/worker/check", `{"alias": "box"}`)
	var r workers.Readiness
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if resp.StatusCode != http.StatusOK || r.Status != workers.NotReady || len(r.Missing) != 2 {
		t.Errorf("box: %d %+v", resp.StatusCode, r)
	}
	resp = rig.do("POST", "/api/worker/check", `{"alias": "down"}`)
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if r.Status != workers.Unreachable || !strings.Contains(r.Error, "refused") {
		t.Errorf("down: %+v", r)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 0 {
		t.Errorf("a check added a worker: %+v", cfg.WorkerList())
	}
}

// A remote console sees the workers but can't add, test, change or remove one, nor set the Mac's sessions at
// once, and isn't offered the aliases from the Mac's ssh config.
func TestRemoteConsoleCantEditWorkers(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}]}`)
	v := rig.view(t, true)
	if v.CanEdit || len(v.Workers) != 1 || len(v.Aliases) != 0 {
		t.Errorf("remote view: %+v", v)
	}
	for path, body := range map[string]string{
		"/api/workers":       `{"alias": "box", "sessionsAtOnce": 1}`,
		"/api/worker":        `{"alias": "mini", "sessionsAtOnce": 9}`,
		"/api/worker/remove": `{"alias": "mini"}`,
		"/api/worker/check":  `{"alias": "mini"}`,
		"/api/machine":       `{"sessionsAtOnce": 4}`,
	} {
		if resp := rig.remoteDo("POST", path, body); resp.StatusCode != http.StatusForbidden {
			t.Errorf("remote POST %s: %d", path, resp.StatusCode)
		}
	}
	cfg, _ := config.Load(rig.path)
	if w := cfg.WorkerList(); len(w) != 1 || w[0].SessionsAtOnce != 2 || cfg.MachineSessionsAtOnce() != 0 {
		t.Errorf("the file changed: %+v %d", w, cfg.MachineSessionsAtOnce())
	}
	if len(rig.checker.checks) != 0 {
		t.Errorf("a remote device ran checks: %v", rig.checker.checks)
	}
}

// Removing a worker that still has jobs is refused, naming them; its jobs show beside it.
func TestRemoveWorkerWithJobsIsRefused(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "busy", "sessionsAtOnce": 2}]}`)
	for _, j := range []cfstate.Job{
		{ID: "1", Repo: "o/r", Name: "o-r-12", Status: cfstate.Working, Worker: "busy"},
		{ID: "2", Repo: "o/r", Name: "o-r-13", Status: cfstate.Merged, Worker: "busy"},
		{ID: "3", Repo: "o/r", Name: "o-r-14", Status: cfstate.Working},
	} {
		if err := rig.store.Put(j); err != nil {
			t.Fatal(err)
		}
	}
	if v := rig.view(t, false); strings.Join(v.Workers[0].Jobs, ",") != "o-r-12" {
		t.Errorf("busy's jobs: %+v", v.Workers[0].Jobs)
	}
	// The Mac's line has its own live job, with its OS and CPU, on a remote device too.
	for _, remote := range []bool{false, true} {
		if m := rig.view(t, remote).Mac; strings.Join(m.Jobs, ",") != "o-r-14" || m.OS != runtime.GOOS || m.Arch != runtime.GOARCH || m.CPUs < 1 {
			t.Errorf("the Mac (remote %v): %+v", remote, m)
		}
	}
	resp := rig.do("POST", "/api/worker/remove", `{"alias": "busy"}`)
	var e struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(e.Error, "o-r-12") || strings.Contains(e.Error, "o-r-13") {
		t.Errorf("remove: %d %q", resp.StatusCode, e.Error)
	}
	refusals.Check(t, "workerRemoveWithJobs", resp.StatusCode, errorBody(t, e.Error))
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 1 {
		t.Error("removed anyway")
	}
}

// The Mac's sessions at once is set and cleared from its console; a bad worker is refused.
func TestMachineSessionsAndBadWorkers(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": []}`)
	if resp := rig.do("POST", "/api/machine", `{"sessionsAtOnce": 4}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("set: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); v.MachineSessionsAtOnce != 4 {
		t.Errorf("view: %+v", v)
	}
	if resp := rig.do("POST", "/api/machine", `{"sessionsAtOnce": -2}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("-2: %d", resp.StatusCode)
	}
	for _, body := range []string{`{"alias": "-oProxyCommand=x", "sessionsAtOnce": 1}`, `{"alias": "mini", "sessionsAtOnce": 0}`} {
		if resp := rig.do("POST", "/api/workers", body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", body, resp.StatusCode)
		}
	}
	if resp := rig.do("POST", "/api/worker/check", `{"alias": "-oProxyCommand=x"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("checking a bad alias: %d", resp.StatusCode)
	}
	if len(rig.checker.checks) != 0 {
		t.Errorf("checks ran: %v", rig.checker.checks)
	}
}

// A remote device sees whether each account is signed in on a worker, and that a login differs, but never a login's
// email or organization, nor a command to run on the Mac: the page shows those only there. A warning about anything else reaches it
// as it is.
func TestRemoteConsoleSeesNoWorkerLogins(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}]}`)
	rig.checker.last = map[string]workers.Readiness{"mini": {
		Status: workers.Ready, OS: "linux",
		Accounts: []workers.AccountCheck{
			{Name: "", Dir: "~/.claude", SignedIn: true, Login: "a@x.com"},
			{Name: "work", Dir: "~/.claude-work", SignedIn: true, Login: "b@y.com (Y)", Differs: "c@z.com (Z)",
				SignIn: "ssh -t mini 'claude auth login'", Setup: "ssh -t mini claude"},
		},
		Warnings: []string{"the work account is signed in as b@y.com (Y) on mini but c@z.com (Z) on the Mac: its jobs there run, and count usage, as b@y.com (Y)",
			"something else to know"},
		Problems: []workers.Problem{{Kind: workers.ProblemOtherLogin, Text: "b@y.com (Y) but c@z.com (Z)", Account: "work",
			Login: &workers.Login{Email: "b@y.com"}, MacLogin: &workers.Login{Email: "c@z.com"}}},
	}}
	local := rig.view(t, false).Workers[0].Readiness
	if local.Accounts[1].Login != "b@y.com (Y)" || local.Accounts[1].Differs != "c@z.com (Z)" || len(local.Warnings) != 2 ||
		local.Accounts[1].SignIn == "" || local.Problems[0].Login.Email != "b@y.com" || local.Problems[0].MacLogin.Email != "c@z.com" {
		t.Errorf("the Mac's view: %+v", local)
	}
	rd := rig.view(t, true).Workers[0].Readiness
	body, _ := json.Marshal(rd)
	for _, secret := range []string{"a@x.com", "b@y.com", "c@z.com", "ssh -t"} {
		if strings.Contains(string(body), secret) {
			t.Errorf("a remote device saw %s: %s", secret, body)
		}
	}
	if !rd.Accounts[0].SignedIn || rd.Accounts[1].Differs == "" || len(rd.Warnings) != 2 || !strings.Contains(rd.Warnings[0], "work account") ||
		len(rd.Problems) != 1 || rd.Problems[0].Account != "work" ||
		rd.Warnings[1] != "something else to know" {
		t.Errorf("remote view lost what it may show: %s", body)
	}
	if again := rig.view(t, false).Workers[0].Readiness; again.Accounts[0].Login != "a@x.com" {
		t.Errorf("the remote view changed the shared readiness: %+v", again)
	}
}

// Each worker and the Mac have an implementers at once: 5 until set, kept when a change leaves it out,
// and refused outside 1 to 10, saying so.
func TestImplementersAtOnce(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": []}`)
	if resp := rig.do("POST", "/api/workers", `{"alias": "mini", "sessionsAtOnce": 2}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("add: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); v.Workers[0].ImplementersAtOnce != 5 || v.MachineImplementersAtOnce != 5 {
		t.Errorf("defaults: %+v", v)
	}
	if resp := rig.do("POST", "/api/worker", `{"alias": "mini", "sessionsAtOnce": 2, "implementersAtOnce": 3}`); resp.StatusCode != http.StatusOK {
		t.Errorf("change: %d", resp.StatusCode)
	}
	if resp := rig.do("POST", "/api/worker", `{"alias": "mini", "sessionsAtOnce": 4}`); resp.StatusCode != http.StatusOK {
		t.Errorf("change without it: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); v.Workers[0].ImplementersAtOnce != 3 || v.Workers[0].SessionsAtOnce != 4 {
		t.Errorf("after changes: %+v", v.Workers[0])
	}
	if resp := rig.do("POST", "/api/machine", `{"sessionsAtOnce": 0, "implementersAtOnce": 8}`); resp.StatusCode != http.StatusOK {
		t.Errorf("the Mac: %d", resp.StatusCode)
	}
	if resp := rig.do("POST", "/api/machine", `{"sessionsAtOnce": 2}`); resp.StatusCode != http.StatusOK {
		t.Errorf("the Mac without it: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); v.MachineImplementersAtOnce != 8 || v.MachineSessionsAtOnce != 2 {
		t.Errorf("the Mac after: %+v", v)
	}
	// Settings sends only the number that was changed: sessions at once left out keeps it.
	if resp := rig.do("POST", "/api/machine", `{"implementersAtOnce": 6}`); resp.StatusCode != http.StatusOK {
		t.Errorf("the Mac's implementers alone: %d", resp.StatusCode)
	}
	if v := rig.view(t, false); v.MachineImplementersAtOnce != 6 || v.MachineSessionsAtOnce != 2 {
		t.Errorf("the Mac after its implementers alone: %+v", v)
	}
	for path, body := range map[string]string{
		"/api/worker":  `{"alias": "mini", "sessionsAtOnce": 2, "implementersAtOnce": 11}`,
		"/api/workers": `{"alias": "box", "sessionsAtOnce": 2, "implementersAtOnce": -1}`,
		"/api/machine": `{"sessionsAtOnce": 2, "implementersAtOnce": 11}`,
	} {
		resp := rig.do("POST", path, body)
		var msg struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&msg)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(msg.Error, "implementers at once") || !strings.Contains(msg.Error, "1 to 10") {
			t.Errorf("%s %s: %d %q", path, body, resp.StatusCode, msg.Error)
		}
		if path == "/api/worker" {
			refusals.Check(t, "workerImplementersOutOfRange", resp.StatusCode, errorBody(t, msg.Error))
		}
	}
	if cfg, _ := config.Load(rig.path); cfg.ImplementersOn("mini") != 3 || cfg.ImplementersOn("") != 6 {
		t.Errorf("the file: mini %d, the Mac %d", cfg.ImplementersOn("mini"), cfg.ImplementersOn(""))
	}
}

// Removing a worker that still has open blank terminals is refused, naming them. One closed while the worker
// couldn't be reached (a window there still to kill) doesn't hold it: the worker may never come back, so it is
// removed, and the record goes with it.
func TestRemoveWorkerWithTerminalsIsRefused(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}]}`)
	for _, term := range []cfstate.Terminal{
		{ID: "t1", Repo: "o/r", Kind: cfstate.TermShell, Name: "shell-1", Worker: "mini"},
		{ID: "t2", Repo: "o/r", Kind: cfstate.TermClaude, Name: "claude-2", Worker: "mini", KillOnReach: "@4"},
		{ID: "t9", Repo: "o/r", Kind: cfstate.TermShell, Name: "shell-9"},
	} {
		if err := rig.store.PutTerminal(term); err != nil {
			t.Fatal(err)
		}
	}
	remove := func() (int, string) {
		resp := rig.do("POST", "/api/worker/remove", `{"alias": "mini"}`)
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return resp.StatusCode, e.Error
	}
	code, msg := remove()
	if code != http.StatusConflict || !strings.Contains(msg, "terminal shell-1") || strings.Contains(msg, "claude-2") || strings.Contains(msg, "shell-9") {
		t.Errorf("remove with an open terminal: %d %q", code, msg)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 1 {
		t.Error("removed anyway with an open terminal")
	}
	if _, err := rig.store.RemoveTerminal("t1"); err != nil {
		t.Fatal(err)
	}
	if code, msg := remove(); code != http.StatusOK {
		t.Fatalf("remove with only a closed terminal: %d %q", code, msg)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 0 {
		t.Error("not removed")
	}
	var ids []string
	for _, x := range rig.store.Terminals() {
		ids = append(ids, x.ID)
	}
	if !slices.Equal(ids, []string{"t9"}) {
		t.Errorf("terminals after the removal: %q", ids)
	}
}

// A job that ended while its worker couldn't be reached (a window there still to kill) doesn't hold the worker, however it
// ended: it is removed, and the job stays listed as it was, with nothing left to end.
func TestRemoveWorkerWithOnlyEndedJobs(t *testing.T) {
	testharness.Parallel(t)
	for _, status := range []cfstate.Status{cfstate.Stopped, cfstate.Failed, cfstate.Merged} {
		rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}, {"alias": "box", "sessionsAtOnce": 2}]}`)
		ended := cfstate.Job{ID: "1", Repo: "o/r", Name: "o-r-12", Status: status, Worker: "mini", PR: 7, PRURL: "https://x/7",
			Note: "worktree kept", KillOnReach: "@4"}
		other := cfstate.Job{ID: "2", Repo: "o/r", Name: "o-r-13", Status: status, Worker: "box", KillOnReach: "@5"}
		for _, j := range []cfstate.Job{ended, other} {
			if err := rig.store.Put(j); err != nil {
				t.Fatal(err)
			}
		}
		if v := rig.view(t, false); len(v.Workers[0].Jobs) != 0 {
			t.Errorf("%s: mini's jobs: %q", status, v.Workers[0].Jobs)
		}
		if resp := rig.do("POST", "/api/worker/remove", `{"alias": "mini"}`); resp.StatusCode != http.StatusOK {
			t.Errorf("%s: remove: %d", status, resp.StatusCode)
			continue
		}
		ended.KillOnReach = ""
		if got, _ := rig.store.Job("1"); !reflect.DeepEqual(got, ended) {
			t.Errorf("%s: the job after the removal: %+v, want %+v", status, got, ended)
		}
		if got, _ := rig.store.Job("2"); got.KillOnReach != "@5" {
			t.Errorf("%s: the other worker's job: %+v", status, got)
		}
	}
}

// Saving a repo's tools looks at the workers for them at once, but an asleep Fly Sprite, one never checked
// included, is left to sleep, as the Monitor's periodic check leaves it. The Sprite is listed first: the checks run in
// the list's order, so once the other worker is checked, the Sprite's would have come.
func TestSavingARepoToolsLeavesAnAsleepSpriteAsleep(t *testing.T) {
	testharness.Parallel(t)
	rig := startWorkers(t, `{"repos": [{"name": "acme/widgets", "folder": "/tmp", "autoRunsOn":["my-workers","mac"]}],
		"workers": [{"alias": "sprite", "sessionsAtOnce": 2}, {"alias": "mini", "sessionsAtOnce": 2}]}`)
	rig.checker.sprites = map[string]bool{"sprite": true}
	if resp := rig.do("POST", "/api/repo", `{"name": "acme/widgets", "workerTools": ["go"]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("saving the tools: %d", resp.StatusCode)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(rig.checker.checked(), "mini") {
		if time.Now().After(deadline) {
			t.Fatal("the awake worker wasn't checked for the new tools")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if checks := rig.checker.checked(); slices.Contains(checks, "sprite") {
		t.Errorf("the never-checked asleep Sprite was checked (woken): %v", checks)
	}
}

// A worker removed while a changed repo's tools are looked for on the workers before it isn't checked after: that would
// keep a result for a worker already forgotten.
func TestAWorkerRemovedDuringTheToolsChecksIsntChecked(t *testing.T) {
	rig := startWorkers(t, `{"repos": [{"name": "acme/widgets", "folder": "/w", "autoRunsOn":["my-workers","mac"]}],
		"workers": [{"alias": "mini", "sessionsAtOnce": 1}, {"alias": "box", "sessionsAtOnce": 1}, {"alias": "nas", "sessionsAtOnce": 1}]}`)
	rig.checker.during = func(alias string) {
		if alias != "mini" {
			return
		}
		if resp := rig.do("POST", "/api/worker/remove", `{"alias": "box"}`); resp.StatusCode != http.StatusOK {
			t.Errorf("remove: %d", resp.StatusCode)
		}
	}
	if resp := rig.do("POST", "/api/repo", `{"name": "acme/widgets", "workerTools": ["go"]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("edit: %d", resp.StatusCode)
	}
	for end := time.Now().Add(10 * time.Second); !slices.Contains(rig.checker.checked(), "nas"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("checks %v, want nas's", rig.checker.checked())
		}
	}
	if got := rig.checker.checked(); !slices.Equal(got, []string{"mini", "nas"}) {
		t.Errorf("checks %v, want mini and nas", got)
	}
}
