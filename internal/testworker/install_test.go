package testworker

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

func installOn(t *testing.T, w Worker, more ...testharness.Repo) installing {
	t.Helper()
	s := testharness.Start(t, testharness.Options{SSHConfig: w.Config, LinuxBuild: w.Arch, Workers: []testharness.Worker{{Alias: w.Alias, SessionsAtOnce: 1}},
		Repos: append([]testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}}, more...)})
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

func ended(st workers.Install) bool {
	return st.Phase == workers.InstallDone || st.Phase == workers.InstallFailed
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
	return asRoot(s.t, s.w, script)
}

func asRoot(t *testing.T, w Worker, script string) string {
	t.Helper()
	out, err := exec.Command("docker", "exec", w.Container, "sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

// processes are the commands running on the machine, read from outside it: the check after an install among them, whose
// script names the tools it looks for.
func (s installing) processes() string {
	s.t.Helper()
	out, err := exec.Command("docker", "top", s.w.Container, "-eo", "pid,args").CombinedOutput()
	if err != nil {
		s.t.Fatalf("docker top: %v\n%s", err, out)
	}
	return string(out)
}

const left = "ls -A ~/.local ~/.local/bin ~/.code-factory/install 2>/dev/null; exit 0"

// On a machine with no tools whose sudo asks for a password, Node and Claude Code are installed on a click, over real SSH
// and with the commands that were shown, and what needs root stays the operator's. A plan from before the machine changed is refused.
func TestInstallingOnABareMachine(t *testing.T) {
	s := installOn(t, StartBare(t))
	step := s.tools()
	if step.Plan == nil || !step.Plan.Commands[0].ByOperator || !step.Plan.Commands[0].Sudo || !strings.HasPrefix(step.Plan.Commands[0].Command, "sudo apt-get update && sudo apt-get install -y tmux git") {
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
	if plan := s.tools().Plan; plan == nil || plan.ID != "" || len(plan.Commands) != 2 {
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
		if !strings.Contains(s.processes(), "curl --proto") {
			t.Fatalf("no download runs:\n%s", s.processes())
		}
	}
	gone := func() {
		t.Helper()
		s.WaitFor("the download to be gone", func() bool { return !strings.Contains(s.processes(), "curl --proto") })
	}
	hang()
	if code, b := s.Post("/api/worker/install/cancel", `{"alias":"`+s.w.Alias+`"}`); code != http.StatusOK {
		t.Fatalf("cancel: %d %s", code, b)
	}
	if ps := s.processes(); strings.Contains(ps, "curl --proto") {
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

// Where sudo asks for no password, one install puts everything there: the packages as root through apt, gh from its own
// repository as the distro has none, and Node and Claude Code still as the user.
func TestInstallingSystemPackages(t *testing.T) {
	s := installOn(t, StartBare(t, Passwordless))
	plan := s.tools().Plan
	for _, c := range plan.Commands {
		if c.ByOperator || c.Sudo != strings.Contains(c.Command, "sudo -n ") {
			t.Errorf("planned: %+v", c)
		}
	}
	if s.root("ls /etc/apt/sources.list.d") != "" {
		t.Error("something was installed with no click")
	}
	s.run()
	if st := s.waitFor("the install", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}
	step := s.tools()
	if len(step.Problems) != 0 || step.Plan != nil {
		t.Errorf("after the install: %+v", step)
	}
	if got := s.sh("dpkg-query -W -f '${Package} ${Version}\n' tmux git gh; stat -c %U ~/.local/bin/node ~/.local/bin/claude"); got != "gh 2.99\ngit 1:2.47\ntmux 3.5\ncf\ncf" {
		t.Errorf("on the machine: %s", got)
	}
}

// A distro with a gh package of its own gets no other repository.
func TestInstallingTheDistrosGh(t *testing.T) {
	w := StartBare(t, Passwordless)
	asRoot(t, w, "echo 'deb [trusted=yes] file:/usr/local/lib/code-factory-stub/packages/distro-gh ./' >>/etc/apt/sources.list")
	s := installOn(t, w)
	s.run()
	if st := s.waitFor("the install", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}
	if got := s.sh("dpkg-query -W -f '${Version}\n' gh; ls /etc/apt/sources.list.d /etc/apt/keyrings"); got != "2.46-distro\n/etc/apt/keyrings:\n\n/etc/apt/sources.list.d:" {
		t.Errorf("on the machine: %s", got)
	}
}

// With neither apt nor dnf the packages are named and left to the operator, sudo or not, and the rest is installed.
func TestInstallingWithAnotherPackageManager(t *testing.T) {
	w := StartBare(t, Passwordless)
	asRoot(t, w, "rm /usr/bin/apt-get")
	s := installOn(t, w)
	first := s.tools().Plan.Commands[0]
	if !first.ByOperator || first.Command != "" || first.Sudo || !slices.Equal(first.Tools[:3], []string{"tmux", "git", "gh"}) {
		t.Errorf("planned first: %+v", first)
	}
	s.run()
	if st := s.waitFor("the install", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}
	if s.lacks(workers.ProblemNode, "") || s.lacks(workers.ProblemTool, "claude") || !s.lacks(workers.ProblemTool, "gh") {
		t.Errorf("after the install: %+v", s.tools().Problems)
	}
}

// Canceling ends what runs as root on the machine too, and the next install carries on from there.
func TestACanceledInstallEndsWhatRunsAsRoot(t *testing.T) {
	s := installOn(t, StartBare(t, Passwordless))
	s.root("touch /run/fakedownloads/hang-gh")
	s.run()
	s.waitFor("gh's package lists", func(st workers.Install) bool {
		return slices.ContainsFunc(st.Runs, func(r workers.InstallRun) bool {
			return r.State == workers.RunRunning && strings.Contains(r.Command, "github-cli.list")
		}) && strings.Contains(s.processes(), "apt/methods/http")
	})
	if code, b := s.Post("/api/worker/install/cancel", `{"alias":"`+s.w.Alias+`"}`); code != http.StatusOK {
		t.Fatalf("cancel: %d %s", code, b)
	}
	if ps := s.processes(); strings.Contains(ps, "apt/methods") || strings.Contains(ps, "apt-get update") {
		t.Errorf("canceled, and still running:\n%s", ps)
	}
	s.waitFor("its end", phase(workers.InstallFailed))
	s.root("rm /run/fakedownloads/hang-gh")
	s.run()
	if st := s.waitFor("the second install", ended); st.Phase != workers.InstallDone || len(s.tools().Problems) != 0 {
		t.Errorf("the second install: %+v, then %+v", st, s.tools().Problems)
	}
}

// goRepo is a repo whose go.mod says mod, and whose jobs need tools on a worker.
func goRepo(t *testing.T, name string, where []config.MachineKind, mod string, tools ...string) testharness.Repo {
	t.Helper()
	r := testharness.Repo{Name: name, Folder: testharness.GitRepo(t), AutoRunsOn: where, WorkerTools: tools}
	if err := os.WriteFile(filepath.Join(r.Folder, "go.mod"), []byte("module "+name+"\n\n"+mod+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

// The repos' own tools are installed with the rest: Go at the highest version a repo on workers asks for, make as the
// distro's package, and one Code Factory doesn't know is left to the operator. A Go build that isn't what its checksum says
// installs nothing.
func TestInstallingTheReposTools(t *testing.T) {
	s := installOn(t, StartBare(t, Passwordless),
		goRepo(t, "acme/api", []config.MachineKind{config.MyWorkers, config.TheMac}, "go 1.25.3", "go", "make", "cargo"),
		goRepo(t, "acme/cli", []config.MachineKind{config.MyWorkers}, "go 1.24", "go"),
		goRepo(t, "acme/mac", []config.MachineKind{config.TheMac}, "go 1.26.0", "go", "jq"))
	s.root("touch /run/fakedownloads/tamper-go")
	s.run()
	if st := s.waitFor("the install to fail", phase(workers.InstallFailed)); !strings.Contains(st.Error, "sha256sum") {
		t.Errorf("a Go that isn't what its checksum says: %+v", st)
	}
	if got := s.sh("ls -d ~/.local/go* ~/.local/bin/go 2>/dev/null; exit 0"); got != "" {
		t.Errorf("on the machine: %s", got)
	}
	s.root("rm /run/fakedownloads/tamper-go")
	plan := s.tools().Plan
	if plan.Go == nil || plan.Go.Version != "1.25.3" || !slices.Equal(plan.Go.Repos, []string{"acme/api"}) || len(plan.Runs()) != 7 {
		t.Fatalf("the plan: %+v, %+v", plan, plan.Go)
	}
	s.run()
	if st := s.waitFor("the install", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}
	if got := s.sh("~/.local/bin/go version; stat -c %U ~/.local/go1.25.3.linux-*/bin/gofmt; dpkg-query -W -f '${Version}\n' make"); got != "go version go1.25.3 linux/"+s.w.Arch+"\ncf\n4.4" {
		t.Errorf("on the machine: %s", got)
	}
	left := s.tools().Plan
	if left == nil || left.ID != "" || len(left.Commands) != 1 || left.Go != nil {
		t.Fatalf("left: %+v", left)
	}
	if c := left.Commands[0]; !c.ByOperator || c.Command != "" || !slices.Equal(c.Tools, []string{"cargo"}) || !slices.Equal(c.Repos, []string{"acme/api"}) {
		t.Errorf("left to the operator: %+v", c)
	}
}

// Once Go is installed, a job of the repo that needs it starts on the worker, which was refused before, and its session
// finds it.
func TestAJobFindsTheGoThatWasInstalled(t *testing.T) {
	w := StartWithoutGo(t)
	s := installing{serveOnWith(t, w, testharness.Options{SSHConfig: w.Config}), t, w}
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","workerTools":["go"]}`); code != http.StatusOK {
		t.Fatalf("saving the tools: %d %s", code, b)
	}
	s.WaitFor("the worker to lack go", func() bool { return s.lacks(workers.ProblemRepoTools, "go") })
	job := `{"repo":"acme/widgets","number":3,"worker":"` + w.Alias + `"}`
	if code, b := s.Post("/api/start", job); code == http.StatusOK || !strings.Contains(string(b), "it lacks go") {
		t.Fatalf("a job on a worker without go: %d %s", code, b)
	}
	step := s.tools()
	plan := step.Plan
	if plan == nil {
		var v json.RawMessage // the worker as the page has it: its last readiness, and its whole tools step
		s.GetJSON("/api/workers", &v)
		t.Fatalf("no plan for a repo with no go.mod: the tools step was %+v; the workers now are %s", step, v)
	}
	if plan.Go == nil || !slices.Equal(plan.Go.Unread, []string{"acme/widgets"}) || len(plan.Go.Repos) != 0 {
		t.Fatalf("the plan for a repo with no go.mod: %+v", plan)
	}
	s.run()
	if st := s.waitFor("the install", ended); st.Phase != workers.InstallDone || len(s.tools().Problems) != 0 {
		t.Fatalf("the install: %+v, then %+v", st, s.tools().Problems)
	}
	code, b := s.Post("/api/start", job)
	var out struct{ Job startedJob }
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		t.Fatalf("a job once go is there: %d %s", code, b)
	}
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+out.Job.Name, "fake claude: session "+out.Job.SessionID)
	got := s.sh(`p=$(pgrep -f 'code-factory-stub/[f]akeclaude.*` + out.Job.SessionID + `' | head -1)
PATH=$(tr '\0' '\n' <"/proc/$p/environ" | sed -n 's/^PATH=//p'); export PATH; go version`)
	if got != "go version go"+plan.Go.Version+" linux/"+w.Arch {
		t.Errorf("in the session: %s", got)
	}
}

// The operator's own install command for a tool Code Factory doesn't know runs on a click, over real SSH, and the repo's jobs
// then start on the worker. The plan of the command before it is refused, and one that leaves no tool behind changes nothing.
func TestInstallingWithTheOperatorsOwnCommand(t *testing.T) {
	w := StartWithoutGo(t)
	s := installing{serveOnWith(t, w, testharness.Options{SSHConfig: w.Config}), t, w}
	const tool = "own-tool-295"
	job := `{"repo":"acme/widgets","number":3,"worker":"` + w.Alias + `"}`
	save := func(command string) *workers.InstallPlan {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"name": "acme/widgets", "workerTools": []string{tool}, "workerToolInstalls": map[string]string{tool: command}})
		if code, out := s.Post("/api/repo", string(b)); code != http.StatusOK {
			t.Fatalf("saving the command: %d %s", code, out)
		}
		var plan *workers.InstallPlan
		s.WaitFor("the plan with "+command, func() bool {
			plan = s.tools().Plan
			return plan != nil && len(plan.Commands) == 1 && plan.Commands[0].Command == command
		})
		if c := plan.Commands[0]; c.ByOperator || c.Sudo || !slices.Equal(c.Own, []string{"acme/widgets"}) || !slices.Equal(c.Tools, []string{tool}) {
			t.Fatalf("the plan: %+v", c)
		}
		return plan
	}
	was := save("echo nothing installed")
	s.run()
	if st := s.waitFor("the command that installs nothing", ended); st.Phase != workers.InstallDone || st.Runs[0].Output != "nothing installed\n" || !slices.Contains(st.Missing, tool) || !s.lacks(workers.ProblemRepoTools, tool) {
		t.Errorf("a command that leaves no tool: %+v, then %+v", st, s.tools().Problems)
	}
	if code, b := s.Post("/api/start", job); code == http.StatusOK || !strings.Contains(string(b), "it lacks "+tool) {
		t.Fatalf("a job on a worker without the tool: %d %s", code, b)
	}
	save("mkdir -p ~/.local/bin\nprintf '#!/bin/sh\\n' >~/.local/bin/" + tool + " && chmod +x ~/.local/bin/" + tool)
	if code, b := s.Post("/api/worker/install", `{"alias":"`+w.Alias+`","plan":"`+was.ID+`"}`); code != http.StatusConflict || !strings.Contains(string(b), "nothing was run") {
		t.Errorf("the plan of the command before: %d %s", code, b)
	}
	s.run()
	if st := s.waitFor("the install", ended); st.Phase != workers.InstallDone || len(s.tools().Problems) != 0 || s.tools().Plan != nil {
		t.Fatalf("the install: %+v, then %+v", st, s.tools())
	}
	if code, b := s.Post("/api/start", job); code != http.StatusOK {
		t.Fatalf("a job once the tool is there: %d %s", code, b)
	}
}

// Docker is installed only by a call that carries the operator's choice, with the plan that was shown for it: the engine from
// Docker's own signed repository, and a daemon of the user's own that any session finds with nothing set. The user is in no
// new group. Once it is there it is left alone, whatever becomes of its daemon. What the commands ask of systemd is noted
// (packaging/worker/stub-systemd.sh), and the packages are stand-ins, which start root's daemon as the real ones do.
func TestInstallingDocker(t *testing.T) {
	w := StartBare(t, Passwordless)
	s := installOn(t, w, testharness.Repo{Name: "acme/images", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: []string{"docker"}})
	post := func(plan string, docker bool) (int, string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"alias": w.Alias, "plan": plan, "docker": docker})
		code, out := s.Post("/api/worker/install", string(b))
		return code, string(out)
	}
	step := s.tools()
	if step.Plan == nil || step.DockerPlan == nil || step.Plan.ID == step.DockerPlan.ID {
		t.Fatalf("the plans: %+v, %+v", step.Plan, step.DockerPlan)
	}
	for _, c := range step.Plan.Runs() {
		if slices.Contains(c.Tools, "docker") || strings.Contains(c.Command, "docker") {
			t.Errorf("Docker is in the plan nobody chose it for: %+v", c)
		}
	}
	if code, b := post(step.DockerPlan.ID, false); code != http.StatusConflict {
		t.Errorf("the plan with Docker, without the choice: %d %s", code, b)
	}
	if code, b := post(step.Plan.ID, true); code != http.StatusConflict {
		t.Errorf("the choice with a plan that hasn't Docker: %d %s", code, b)
	}
	s.run()
	if st := s.waitFor("the other tools", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}
	if got := s.sh("command -v docker; ls /etc/apt/keyrings; cat /var/log/stand-ins"); got != "githubcli-archive-keyring.gpg" {
		t.Errorf("installed without the choice: %s", got)
	}

	step = s.tools()
	if !s.lacks(workers.ProblemRepoDocker, "docker") || step.Plan.ID != "" || step.DockerPlan == nil {
		t.Fatalf("before Docker: %+v", step)
	}
	if code, b := post(step.DockerPlan.ID, true); code != http.StatusOK {
		t.Fatalf("install: %d %s", code, b)
	}
	if st := s.waitFor("Docker", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}
	if step = s.tools(); len(step.Problems) != 0 || step.Plan != nil || step.DockerPlan != nil {
		t.Errorf("after the install: %+v", step)
	}
	if got := s.sh("env -i HOME=$HOME PATH=/usr/bin:/bin docker version && id -nG; dpkg-query -W -f '${Version}\n' docker-ce docker-buildx-plugin uidmap"); got != "cf\n0.39\n5:29\n4.17" {
		t.Errorf("on the machine: %s", got)
	}
	if got := s.sh("cat /var/log/stand-ins"); got != `root: systemctl mask docker.service docker.socket containerd.service
root: modprobe -a nf_tables ip_tables
root: loginctl enable-linger cf
cf: systemctl --user daemon-reload
cf: systemctl --user start dbus.socket
cf: systemctl --user show-environment` {
		t.Errorf("asked of systemd:\n%s", got)
	}

	// Nor does an update of the packages start the daemon that runs as root.
	if got := s.root("apt-get install -y --reinstall docker-ce containerd.io >/dev/null 2>&1 || echo failed; grep -c ' start ' /var/log/stand-ins"); got != "1" {
		t.Errorf("after an update: %s\n%s", got, s.sh("cat /var/log/stand-ins"))
	}

	// Its daemon goes: the command alone isn't enough, and the Docker there is the operator's to mend.
	s.sh(`rm "/run/user/$(id -u)/docker.sock"`)
	if code, b := s.Post("/api/worker/check", `{"alias":"`+w.Alias+`"}`); code != http.StatusOK {
		t.Fatalf("check: %d %s", code, b)
	}
	step = s.tools()
	if len(step.Problems) != 1 || step.Problems[0].Docker != workers.DockerStopped || step.DockerPlan != nil || step.Plan == nil || step.Plan.ID != "" ||
		!strings.HasPrefix(step.Plan.Commands[0].Command, "dockerd-rootless-setuptool.sh install") {
		t.Errorf("with its daemon gone: %+v, %+v", step, step.Plan)
	}
}

// An install of Docker cut off at any point leaves no daemon that runs as root, and none that starts with the machine. Cut
// off before the packages are in, it is offered again and works; after, the operator's step carries on without root's.
func TestAnInstallOfDockerThatIsCutOff(t *testing.T) {
	w := StartBare(t, Passwordless)
	s := installOn(t, w, testharness.Repo{Name: "acme/images", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: []string{"docker"}})
	check := func() workers.SetupStep {
		t.Helper()
		if code, b := s.Post("/api/worker/check", `{"alias":"`+w.Alias+`"}`); code != http.StatusOK {
			t.Fatalf("check: %d %s", code, b)
		}
		return s.tools()
	}
	fail := func(plan *workers.InstallPlan) {
		t.Helper()
		if plan == nil {
			t.Fatal("Docker isn't offered")
		}
		if code, b := s.Post("/api/worker/install", `{"alias":"`+w.Alias+`","plan":"`+plan.ID+`","docker":true}`); code != http.StatusOK {
			t.Fatalf("install: %d %s", code, b)
		}
		st := s.waitFor("the install to fail", phase(workers.InstallFailed))
		if !strings.Contains(st.Error, " docker-ce ") {
			t.Fatalf("it failed elsewhere: %+v", st)
		}
		if got := s.sh("grep ' start ' /var/log/stand-ins; for u in docker.service docker.socket containerd.service; do systemctl is-enabled $u; done; exit 0"); got != "masked\nmasked\nmasked" {
			t.Errorf("root's daemon: %s", got)
		}
	}
	// A unit of the operator's own is part of a Docker: it isn't replaced.
	s.root("mkdir -p /etc/systemd/system && echo '[Service]' >/etc/systemd/system/docker.service")
	if step := check(); step.DockerPlan != nil {
		t.Errorf("offered over a docker.service of the operator's: %+v", step.DockerPlan)
	}
	s.root("rm /etc/systemd/system/docker.service")
	if check(); s.tools().Plan.ID == "" {
		t.Fatal("no other tools to install")
	}
	s.run()
	if st := s.waitFor("the other tools", ended); st.Phase != workers.InstallDone {
		t.Fatalf("the install: %+v", st)
	}

	first := s.tools().DockerPlan
	s.root(`echo 'DPkg::Pre-Invoke {"false";};' >/etc/apt/apt.conf.d/99cut`)
	fail(first)
	if got := s.sh("command -v dockerd || echo none"); got != "none" {
		t.Fatalf("the packages are in: %s", got)
	}
	again := s.tools().DockerPlan
	if again == nil || again.ID != first.ID {
		t.Fatalf("offered next: %+v", again)
	}
	s.root(`echo 'DPkg::Post-Invoke {"false";};' >/etc/apt/apt.conf.d/99cut`)
	fail(again)
	if got := s.sh("command -v dockerd"); got != "/usr/bin/dockerd" {
		t.Fatalf("the packages aren't in: %s", got)
	}
	step := s.tools()
	if step.DockerPlan != nil || step.Plan == nil || !strings.HasPrefix(step.Plan.Commands[0].Command, "dockerd-rootless-setuptool.sh install") {
		t.Errorf("once the packages are in: %+v, %+v", step.Plan, step.DockerPlan)
	}
}
