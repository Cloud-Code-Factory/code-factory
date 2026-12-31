package server_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// slowToEnd is a Cmd whose commands run until told to end, and then only end once other's were told to as well, or after
// 5 seconds: one that met other leaves the file <me>.met in dir.
func slowToEnd(dir, me, other string) func(ctx context.Context, worker, script string, tty bool) *exec.Cmd {
	return func(ctx context.Context, _, script string, _ bool) *exec.Cmd {
		if script == workers.InstallEndScript(workers.InstallDir) {
			return exec.CommandContext(ctx, "true")
		}
		cmd := exec.CommandContext(ctx, "sh", "-c", `touch "$1.runs"; cat >/dev/null; touch "$1"; i=0
			while [ ! -e "$2" ] && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done
			[ ! -e "$2" ] || touch "$1.met"`, "sh", me, other)
		cmd.Dir = dir
		return cmd
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// Two things on the worker that are slow to end are told to end together, so a removal waits for the slowest, not for both
// in turn.
func TestARemovalEndsEverythingAtOnce(t *testing.T) {
	rig, _ := installs(t)
	plan := rig.shownPlan(t).ID
	dir := t.TempDir()
	there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	rig.h.Installs = &install.Manager{Use: rig.h.Use(uses.Install), Worker: rig.h.Uses.Now, Plan: rig.h.InstallPlan, Cmd: slowToEnd(dir, "install", "display")}
	rig.h.Displays = &install.Manager{Use: rig.h.Use(uses.Display), Worker: rig.h.Uses.Now, Plan: rig.h.InstallPlan, Cmd: slowToEnd(dir, "display", "install")}
	for _, m := range []*install.Manager{rig.h.Installs, rig.h.Displays} {
		if _, err := m.Start("box", plan, workers.InstallTools); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "both to run", func() bool { return there("install.runs") && there("display.runs") })
	if resp := rig.do("POST", "/api/worker/remove", testBox); resp.StatusCode != http.StatusOK {
		t.Fatalf("remove: %d %s", resp.StatusCode, refusal(t, resp))
	}
	if !there("install.met") || !there("display.met") {
		t.Errorf("told to end in turn: the install met the display %v, the display met the install %v", there("install.met"), there("display.met"))
	}
}

// A start that got past the first look at the config as its worker was removed is refused all the same, as one after it is:
// there is no such worker, and nothing was sent there.
func TestAStartDuringARemovalIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		kind  uses.Kind
		path  string
		body  func(plan string) string
		serve func(h *server.Server, use func(string) (func(), error), cmd func(context.Context, string, string, bool) *exec.Cmd)
	}{
		"an install": {uses.Install, "/api/worker/install", func(plan string) string { return `{"alias":"box","plan":"` + plan + `"}` },
			func(h *server.Server, use func(string) (func(), error), cmd func(context.Context, string, string, bool) *exec.Cmd) {
				h.Installs = &install.Manager{Use: use, Worker: h.Uses.Now, Plan: h.InstallPlan, Cmd: cmd}
			}},
		"a wall display": {uses.Display, "/api/worker/display", func(string) string { return `{"alias":"box","plan":"p","choice":"remove"}` },
			func(h *server.Server, use func(string) (func(), error), cmd func(context.Context, string, string, bool) *exec.Cmd) {
				h.Displays = h.NewDisplays(cmd)
				h.Displays.Use = use
				h.RunOnWorker = func(context.Context, string, string) ([]byte, error) { return nil, nil }
			}},
		"a capacity test": {uses.CapacityTest, "/api/worker/capacity", func(string) string { return testBox },
			func(h *server.Server, use func(string) (func(), error), cmd func(context.Context, string, string, bool) *exec.Cmd) {
				h.Capacity = &capacity.Manager{Dir: t.TempDir(), Hold: use, Worker: h.Uses.Now, Check: h.CapacityCheck, Cmd: cmd}
			}},
		"a sign-in to Claude": {uses.SignIn, "/api/login", func(string) string { return `{"worker":"box","configDir":"~/.claude"}` },
			func(h *server.Server, use func(string) (func(), error), cmd func(context.Context, string, string, bool) *exec.Cmd) {
				h.Logins = &login.Manager{Use: use, Worker: h.Uses.Now, Remote: func(ctx context.Context, worker, _ string) *exec.Cmd { return cmd(ctx, worker, "", false) }}
			}},
		"a sign-in to GitHub": {uses.SignIn, "/api/worker/github", func(string) string { return testBox },
			func(h *server.Server, use func(string) (func(), error), cmd func(context.Context, string, string, bool) *exec.Cmd) {
				h.GitHubLogins = &login.Manager{GitHub: true, Use: use, Worker: h.Uses.Now, Remote: func(ctx context.Context, worker, _ string) *exec.Cmd { return cmd(ctx, worker, "", false) }}
			}},
	} {
		for _, when := range []string{"before it has the worker", "once it has the worker"} {
			if when == "once it has the worker" && c.kind == uses.SignIn {
				continue // nothing comes in between there: it starts under the lock that a removal ends it with
			}
			rig := startWorkers(t, `{"repos": [{"name": "acme/widgets", "folder": "`+t.TempDir()+`", "autoRunsOn":["my-workers","mac"]}], "workers": [`+box+`]}`)
			rig.checker.results["box"] = lacks("claude")
			rig.checker.Check(t.Context(), "box")
			plan := rig.shownPlan(t).ID
			sent := 0
			remove := func() {
				if resp := rig.do("POST", "/api/worker/remove", testBox); resp.StatusCode != http.StatusOK {
					t.Errorf("%s: remove: %d %s", name, resp.StatusCode, refusal(t, resp))
				}
			}
			var removing sync.WaitGroup
			use := func(worker string) (func(), error) {
				if when == "before it has the worker" {
					// Only out of the config: what a removal then ends waits for this start's lock.
					removing.Go(remove)
					eventually(t, "it to be out of the config", func() bool { cfg, err := config.Load(rig.path); return err == nil && len(cfg.WorkerList()) == 0 })
					return rig.h.Use(c.kind)(worker)
				}
				end, err := rig.h.Use(c.kind)(worker)
				removing.Go(remove)
				eventually(t, "it to be out of the config", func() bool { cfg, err := config.Load(rig.path); return err == nil && len(cfg.WorkerList()) == 0 })
				return end, err
			}
			c.serve(rig.h, use, func(ctx context.Context, _, _ string, _ bool) *exec.Cmd {
				sent++
				return exec.CommandContext(ctx, "true")
			})
			resp := rig.do("POST", c.path, c.body(plan))
			if why := refusal(t, resp); resp.StatusCode != http.StatusNotFound || why != "there is no worker box" || sent != 0 {
				t.Errorf("%s, %s: %d %q, %d sent", name, when, resp.StatusCode, why, sent)
			}
			removing.Wait()
			if resp := rig.do("POST", c.path, c.body(plan)); resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s after it: %d", name, resp.StatusCode)
			}
		}
	}

	// A first-run terminal, whose worker is gone by the time it would open.
	rig, _ := capacityRig(t, box)
	rig.h.FirstRuns = &firstrun.Manager{Worker: func(alias string) (uses.Worker, error) {
		return uses.Worker{}, config.NotFound{Msg: "there is no worker " + alias}
	}}
	resp := rig.do("GET", "/api/term/first-run?worker=box&configDir=~/.claude", "")
	if why := refusal(t, resp); resp.StatusCode != http.StatusNotFound || why != "there is no worker box" || rig.h.Uses.Awake("box") {
		t.Errorf("a first-run terminal: %d %q", resp.StatusCode, why)
	}
}

// Every kind of use says how to end what it has on a worker.
func TestEveryKindOfUseSaysHowToEnd(t *testing.T) {
	if left := (&server.Server{}).Ends().Missing(); len(left) > 0 {
		t.Errorf("the kinds %v don't", left)
	}
}

// A worker added again under the alias while the old one's install still ends has nothing of it, and keeps its own.
func TestAWorkerAddedAgainHasNothingOfTheOldOnes(t *testing.T) {
	rig, _ := installs(t)
	plan := rig.shownPlan(t).ID
	dir := t.TempDir()
	there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	rig.h.Installs = &install.Manager{Use: rig.h.Use(uses.Install), Worker: rig.h.Uses.Now, Plan: rig.h.InstallPlan, Cmd: slowToEnd(dir, "install", "let-go")}
	t.Cleanup(rig.h.Installs.Close)
	body := `{"alias":"box","plan":"` + plan + `"}`
	if resp := rig.do("POST", "/api/worker/install", body); resp.StatusCode != http.StatusOK {
		t.Fatalf("install: %d %s", resp.StatusCode, refusal(t, resp))
	}
	eventually(t, "it to run", func() bool { return there("install.runs") })
	removed := make(chan int)
	go func() { removed <- rig.do("POST", "/api/worker/remove", testBox).StatusCode }()
	eventually(t, "it to be told to end", func() bool { return there("install") })
	if resp := rig.do("POST", "/api/workers", box); resp.StatusCode != http.StatusOK {
		t.Fatalf("add: %d %s", resp.StatusCode, refusal(t, resp))
	}
	if st := rig.h.Installs.State("box"); st.Phase != "" || rig.h.Uses.Awake("box") {
		t.Errorf("the new worker has the install %+v, in use %v", st, rig.h.Uses.Awake("box"))
	}
	if err := os.Remove(filepath.Join(dir, "install.runs")); err != nil {
		t.Fatal(err)
	}
	if resp := rig.do("POST", "/api/worker/install", body); resp.StatusCode != http.StatusOK {
		t.Fatalf("install on the new one: %d %s", resp.StatusCode, refusal(t, resp))
	}
	eventually(t, "its own to run", func() bool { return there("install.runs") })
	if err := os.WriteFile(filepath.Join(dir, "let-go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := <-removed; code != http.StatusOK {
		t.Errorf("remove: %d", code)
	}
	if st := rig.h.Installs.State("box"); st.Phase != workers.InstallRunning || !rig.h.Uses.Awake("box") {
		t.Errorf("once the old one's ended, the new one's install is %+v, in use %v", st, rig.h.Uses.Awake("box"))
	}
	if _, ok := rig.h.Workers.Last("box"); !ok {
		t.Error("the new worker's check was forgotten")
	}
}

// A removal goes in order: out of the config, what runs there ended, its connection closed, its entry in the ssh config
// gone.
func TestTheOrderOfARemoval(t *testing.T) {
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "box", "sessionsAtOnce": 1, "address": {"host": "192.168.1.9", "user": "me", "hostKey": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"}}]}`)
	rig.checker.results["box"] = lacks("claude")
	rig.checker.Check(t.Context(), "box")
	plan := rig.shownPlan(t).ID
	dir := t.TempDir()
	there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	rig.h.Installs = &install.Manager{Use: rig.h.Use(uses.Install), Worker: rig.h.Uses.Now, Plan: rig.h.InstallPlan, Cmd: slowToEnd(dir, "install", "install")}
	var steps []string
	rig.h.CloseWorker = func(_ context.Context, alias string) {
		cfg, err := config.Load(rig.path)
		if err != nil || len(cfg.WorkerList()) != 0 || !there("install.met") {
			t.Errorf("closed with the config %v (%v), the install ended %v", cfg.WorkerList(), err, there("install.met"))
		}
		steps = append(steps, "close "+alias)
	}
	rig.h.WriteSSHConfig = func() error { steps = append(steps, "ssh config"); return nil }
	if _, err := rig.h.Installs.Start("box", plan, workers.InstallTools); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it to run", func() bool { return there("install.runs") })
	if resp := rig.do("POST", "/api/worker/remove", testBox); resp.StatusCode != http.StatusOK {
		t.Fatalf("remove: %d %s", resp.StatusCode, refusal(t, resp))
	}
	if !slices.Equal(steps, []string{"close box", "ssh config"}) {
		t.Errorf("after it: %q", steps)
	}
}

// The alias is another worker's by the time what ran on the old one has ended: the new one's connection isn't closed.
func TestARemovalLeavesTheConnectionOfAWorkerAddedAgain(t *testing.T) {
	rig := startWorkers(t, `{"repos": [], "workers": [{"alias": "box", "sessionsAtOnce": 1, "address": {"host": "192.168.1.9", "user": "me", "hostKey": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"}}]}`)
	rig.checker.results["box"] = lacks("claude")
	rig.checker.Check(t.Context(), "box")
	plan := rig.shownPlan(t).ID
	dir := t.TempDir()
	there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	rig.h.Installs = &install.Manager{Use: rig.h.Use(uses.Install), Worker: rig.h.Uses.Now, Plan: rig.h.InstallPlan, Cmd: slowToEnd(dir, "install", "let-go")}
	rig.h.CloseWorker = func(_ context.Context, alias string) { t.Errorf("closed the connection to the new %s", alias) }
	rig.h.WriteSSHConfig = func() error { return nil }
	if _, err := rig.h.Installs.Start("box", plan, workers.InstallTools); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it to run", func() bool { return there("install.runs") })
	removed := make(chan int)
	go func() { removed <- rig.do("POST", "/api/worker/remove", testBox).StatusCode }()
	eventually(t, "it to be told to end", func() bool { return there("install") })
	if resp := rig.do("POST", "/api/workers", box); resp.StatusCode != http.StatusOK {
		t.Fatalf("add: %d %s", resp.StatusCode, refusal(t, resp))
	}
	if err := os.WriteFile(filepath.Join(dir, "let-go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := <-removed; code != http.StatusOK {
		t.Errorf("remove: %d", code)
	}
}

// The real server: a job or a terminal whose worker the CLI removes as it starts (the console refuses to) is refused, and leaves nothing running there,
// no claim and no failed job.
func TestAWorkerRemovedAsAJobOrATerminalStartsThere(t *testing.T) {
	testharness.Parallel(t)
	for name, c := range map[string]struct {
		path, body string
		before     func(call []string) bool // an earlier gh call, from which on gh is slow
		reached    func(call []string) bool // the gh call it is removed at
	}{
		"a job, as it is claimed": {"/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`,
			func(c []string) bool { return len(c) > 1 && c[0] == "repo" && c[1] == "clone" },
			func(c []string) bool { return len(c) > 1 && c[0] == "issue" && c[1] == "edit" }},
		"a terminal, as its repo is cloned": {"/api/terminal", `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`, nil,
			func(c []string) bool { return len(c) > 1 && c[0] == "repo" && c[1] == "clone" }},
	} {
		t.Run(name, func(t *testing.T) {
			testharness.Parallel(t)
			s, _ := onWorker(t, testharness.Options{GhDelay: 500 * time.Millisecond})
			workerChecked(t, s)
			slow := func() { s.SetGhDelay(3 * time.Second) } // longer than the server takes to read the config again
			if c.before == nil {
				slow()
			}
			type answer struct {
				code int
				body string
			}
			started := make(chan answer)
			go func() { code, b := s.Post(c.path, c.body); started <- answer{code, string(b)} }()
			if c.before != nil {
				s.WaitFor("the start to nearly get there", func() bool { return slices.ContainsFunc(s.Calls(), c.before) })
				slow()
			}
			s.WaitFor("the start to get there", func() bool { return slices.ContainsFunc(s.Calls(), c.reached) })
			if code, out := s.Workers("remove", "cf-test"); code != 0 {
				t.Fatalf("remove: %d %s", code, out)
			}
			a := <-started
			ws, err := s.WorkerTmux.Windows(context.Background(), "code-factory")
			if err == nil && slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.Name != "home" }) {
				t.Errorf("windows left there: %+v", ws)
			}
			if a.code != http.StatusConflict || !strings.Contains(a.body, `no worker named \"cf-test\" in the config`) {
				t.Errorf("the start: %d %s", a.code, a.body)
			}
			var st struct {
				Jobs      []workerJob `json:"jobs"`
				Terminals []struct{}  `json:"terminals"`
			}
			s.StateNow(&st)
			if runs := s.ClaudeRuns(); len(runs) != 0 {
				t.Errorf("a session opened there all the same: %+v", runs)
			}
			if len(st.Jobs) != 0 || len(st.Terminals) != 0 {
				t.Errorf("left %+v, %d terminals", st.Jobs, len(st.Terminals))
			}
			claims := 0
			for _, w := range ghWrites(s) {
				if flagValue(w, "--add-label") != "" {
					claims++
				}
				if flagValue(w, "--remove-label") != "" {
					claims--
				}
			}
			if claims != 0 {
				t.Errorf("the claim stays: %q", ghWrites(s))
			}
		})
	}
}
