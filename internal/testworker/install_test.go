package testworker

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// installing is a server whose only worker is w, a bare one.
type installing struct {
	*testharness.Server
	t *testing.T
	w Worker
}

func installOn(t *testing.T, w Worker) installing {
	t.Helper()
	s := testharness.Start(t, testharness.Options{SSHConfig: w.Config, LinuxBuild: w.Arch, Workers: []testharness.Worker{{Alias: w.Alias, SessionsAtOnce: 1}},
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), WhereJobsRun: config.WorkersFirst}}})
	return installing{s, t, w}
}

// tools is the worker's tools step as the page has it, once a check looked at the machine.
func (s installing) tools() workers.SetupStep {
	s.t.Helper()
	var v server.Workers
	s.WaitFor("the worker's check", func() bool {
		s.GetJSON("/api/workers", &v)
		return len(v.Workers) == 1 && v.Workers[0].Readiness != nil
	})
	i := slices.IndexFunc(v.Workers[0].Setup, func(x workers.SetupStep) bool { return x.Step == workers.StepTools })
	return v.Workers[0].Setup[i]
}

func (s installing) lacks(kind workers.ProblemKind, tool string) bool {
	s.t.Helper()
	return slices.ContainsFunc(s.tools().Problems, func(p workers.Problem) bool {
		return p.Kind == kind && (tool == "" || slices.Contains(p.Tools, tool))
	})
}

func (s installing) start() (int, string) {
	s.t.Helper()
	plan := s.tools().Plan
	if plan == nil || plan.ID == "" {
		s.t.Fatalf("no plan to run: %+v", plan)
	}
	code, b := s.Post("/api/worker/install", `{"alias":"`+s.w.Alias+`","plan":"`+plan.ID+`"}`)
	return code, string(b)
}

func (s installing) run() {
	s.t.Helper()
	if code, b := s.start(); code != http.StatusOK {
		s.t.Fatalf("install: %d %s", code, b)
	}
}

func (s installing) waitFor(what string, ok func(workers.Install) bool) workers.Install {
	s.t.Helper()
	var v struct{ Install workers.Install }
	s.WaitFor(what, func() bool {
		s.GetJSON("/api/worker/install?alias="+s.w.Alias, &v)
		return ok(v.Install) || v.Install.Phase == workers.InstallFailed || v.Install.Phase == workers.InstallDone
	})
	if !ok(v.Install) {
		s.t.Fatalf("waiting for %s: %+v", what, v.Install)
	}
	return v.Install
}

func phase(p workers.InstallPhase) func(workers.Install) bool {
	return func(st workers.Install) bool { return st.Phase == p }
}

func (s installing) sh(script string) string {
	s.t.Helper()
	out, err := s.w.Command(script).CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

// root runs script on the machine as root, as its owner would: a way to change what its download sites do.
func (s installing) root(script string) string {
	s.t.Helper()
	out, err := exec.Command("docker", "exec", s.w.Container, "sh", "-c", script).CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return string(out)
}

// processes are the commands running on the machine, read from outside it.
func (s installing) processes() string {
	s.t.Helper()
	out, err := exec.Command("docker", "top", s.w.Container, "-eo", "pid,args").CombinedOutput()
	if err != nil {
		s.t.Fatalf("docker top: %v\n%s", err, out)
	}
	return string(out)
}

const left = "ls -A ~/.local ~/.local/bin ~/.code-factory/install 2>/dev/null; exit 0"

// On a machine with no tools, Node and Claude Code are installed on a click, over real SSH and with the commands that
// were shown, and what needs root stays the operator's. A plan from before the machine changed is refused.
func TestInstallingOnABareMachine(t *testing.T) {
	s := installOn(t, StartBare(t))
	step := s.tools()
	if step.Plan == nil || !step.Plan.Commands[0].ByOperator || !step.Plan.Commands[0].Sudo || !strings.HasPrefix(step.Plan.Commands[0].Command, "sudo apt install tmux git gh") {
		t.Fatalf("the plan: %+v", step.Plan)
	}
	if got := s.sh(left); got != "" {
		t.Fatalf("installed with no click: %s", got)
	}
	s.run()
	st := s.waitFor("the install", phase(workers.InstallDone))
	if len(st.Runs) != len(step.Plan.Runs()) || !strings.Contains(st.Runs[2].Output, "OK") || !strings.Contains(st.Runs[6].Output, "Installation complete!") {
		t.Errorf("the install: %+v", st)
	}
	// Checked again: both are there, and what needs root is still missing.
	if s.lacks(workers.ProblemNode, "") || s.lacks(workers.ProblemTool, "claude") || !s.lacks(workers.ProblemTool, "tmux") {
		t.Errorf("after the install: %+v", s.tools().Problems)
	}
	if got := s.sh("~/.local/bin/node --version; stat -c %U ~/.local/node-v*/bin/node; ls -d ~/.code-factory/install 2>/dev/null || echo gone"); got != "v"+plugin.NodeMinimum()+"\ncf\ngone" {
		t.Errorf("on the machine: %s", got)
	}
	if plan := s.tools().Plan; plan == nil || plan.ID != "" || len(plan.Commands) != 1 {
		t.Errorf("the plan left: %+v", plan)
	}

	// Claude Code goes missing, and the page has the plan for that when Node goes too: only a fresh check knows.
	s.sh("mv ~/.local/bin/claude ~/claude")
	check := func() {
		t.Helper()
		if code, b := s.Post("/api/worker/check", `{"alias":"`+s.w.Alias+`"}`); code != http.StatusOK {
			t.Fatalf("check: %d %s", code, b)
		}
	}
	check()
	if n := len(s.tools().Plan.Runs()); n != 2 {
		t.Errorf("%d commands to run, want Claude Code's 2", n)
	}
	s.sh("mv ~/.local/bin/node ~/node")
	if code, b := s.start(); code != http.StatusConflict || !strings.Contains(b, "nothing was run") {
		t.Errorf("a plan the machine changed under: %d %s", code, b)
	}
	if got := s.sh("ls ~/.local/bin"); got != "npm\nnpx" {
		t.Errorf("something was installed: %s", got)
	}
}

// A Node build that isn't what its publisher's checksums say installs nothing, and says so; tried again with the real
// one, only what is still missing is planned.
func TestAWrongChecksumInstallsNothing(t *testing.T) {
	s := installOn(t, StartBare(t))
	s.root("touch /run/fakedownloads/tamper")
	s.run()
	st := s.waitFor("the install to fail", phase(workers.InstallFailed))
	if st.Runs[2].State != workers.RunFailed || !strings.Contains(st.Runs[2].Output, "FAILED") || !strings.Contains(st.Error, "sha256sum") || st.Runs[3].State != workers.RunWaiting {
		t.Errorf("the install: %+v", st)
	}
	if got := s.sh(left); got != "" {
		t.Errorf("on the machine: %s", got)
	}
	s.root("rm /run/fakedownloads/tamper; touch /run/fakedownloads/no-claude")
	s.run()
	if st = s.waitFor("Claude Code's download to fail", phase(workers.InstallFailed)); !strings.Contains(st.Error, "claude.ai/install.sh") || !strings.Contains(st.Runs[5].Output, "404") {
		t.Errorf("the second install: %+v", st)
	}
	if runs := s.tools().Plan.Runs(); len(runs) != 2 || s.lacks(workers.ProblemNode, "") {
		t.Errorf("planned next: %+v", runs)
	}
	s.root("rm /run/fakedownloads/no-claude")
	s.run()
	if st = s.waitFor("the third install", phase(workers.InstallDone)); len(st.Runs) != 2 || s.lacks(workers.ProblemTool, "claude") {
		t.Errorf("the third install: %+v", st)
	}
}

// A download that hangs is canceled on the machine too, and so is one whose code-factory goes away.
func TestACanceledInstallEndsOnTheMachine(t *testing.T) {
	s := installOn(t, StartBare(t))
	s.root("touch /run/fakedownloads/hang")
	hang := func() {
		t.Helper()
		s.run()
		s.waitFor("the hanging download", func(st workers.Install) bool {
			return len(st.Runs) > 1 && st.Runs[1].State == workers.RunRunning && st.Runs[1].Output != ""
		})
		if !strings.Contains(s.processes(), "curl") {
			t.Fatalf("no download runs:\n%s", s.processes())
		}
	}
	gone := func() {
		t.Helper()
		s.WaitFor("the download to be gone", func() bool { return !strings.Contains(s.processes(), "curl") })
	}
	hang()
	if code, b := s.Post("/api/worker/install/cancel", `{"alias":"`+s.w.Alias+`"}`); code != http.StatusOK {
		t.Fatalf("cancel: %d %s", code, b)
	}
	if ps := s.processes(); strings.Contains(ps, "curl") {
		t.Errorf("canceled, and still running:\n%s", ps)
	}
	if st := s.waitFor("its end", phase(workers.InstallFailed)); st.Error != "the install was canceled" || st.Runs[1].State != workers.RunFailed {
		t.Errorf("canceled: %+v", st)
	}
	if got := s.sh(left); got != "" {
		t.Errorf("left on the machine: %s", got)
	}
	hang()
	s.Restart()
	gone()
	var v struct{ Install workers.Install }
	s.GetJSON("/api/worker/install?alias="+s.w.Alias, &v)
	if b, _ := json.Marshal(v.Install); v.Install.Phase != "" {
		t.Errorf("after a restart: %s", b)
	}
}
