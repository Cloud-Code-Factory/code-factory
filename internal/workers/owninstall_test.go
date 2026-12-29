package workers_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// needing is a repo that lists tools, given as pairs of a name and its install command, "" for none.
func needing(repo string, tools ...string) workers.RepoTools {
	n := workers.RepoTools{Repo: repo, Installs: map[string]string{}}
	for i := 0; i < len(tools); i += 2 {
		n.Tools = append(n.Tools, tools[i])
		if tools[i+1] != "" {
			n.Installs[tools[i]] = tools[i+1]
		}
	}
	return n
}

// The operator's own install commands are planned for the tools that are missing, in place of the built-in ones, after
// what every worker needs and the packages and before Docker. Repos that give different ones have none run.
func TestOwnInstallCommandsInThePlan(t *testing.T) {
	lacks := func(repo string, tools ...string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemRepoTools, Repos: []string{repo}, Tools: tools}
	}
	tmux := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"tmux"}}
	apt := workers.System{Manager: "apt", Runs: true, Sudo: true}
	asks, root := workers.System{Manager: "apt"}, workers.System{Manager: "apt", Runs: true, Root: true}
	const aptInstall = "sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y "
	type want struct {
		line        string
		own, differ []string
	}
	a, b, ab := []string{"acme/a"}, []string{"acme/b"}, []string{"acme/a", "acme/b"}
	for name, c := range map[string]struct {
		on       workers.System
		needs    []workers.RepoTools
		problems []workers.Problem
		want     []want
	}{
		"a tool Code Factory doesn't know": {apt, []workers.RepoTools{needing("acme/a", "just", "get just", "cargo", "")}, []workers.Problem{lacks("acme/a", "just", "cargo")},
			[]want{{line: "you cargo: "}, {"just: get just", a, nil}}},
		"none for a tool that is there": {apt, []workers.RepoTools{needing("acme/a", "just", "get just")}, nil, nil},
		"in place of a package, and last": {apt, []workers.RepoTools{needing("acme/a", "jq", "get jq", "make", "")}, []workers.Problem{tmux, lacks("acme/a", "jq", "make")},
			[]want{{line: "sudo tmux: sudo -n apt-get update"}, {line: "sudo tmux: " + aptInstall + "tmux"}, {line: "sudo make: " + aptInstall + "make"}, {"jq: get jq", a, nil}}},
		"in place of Go":     {apt, []workers.RepoTools{needing("acme/a", "go", "get go", "gofmt", "")}, []workers.Problem{lacks("acme/a", "go", "gofmt")}, []want{{"go: get go", a, nil}}},
		"for a Go too old":   {apt, []workers.RepoTools{needing("acme/a", "go", "get go")}, []workers.Problem{{Kind: workers.ProblemRepoGo, Repos: a}}, []want{{"go: get go", a, nil}}},
		"one repo gives one": {apt, []workers.RepoTools{needing("acme/a", "just", ""), needing("acme/b", "just", "get just")}, []workers.Problem{lacks("acme/a", "just"), lacks("acme/b", "just")}, []want{{"just: get just", b, nil}}},
		"the same one twice": {apt, []workers.RepoTools{needing("acme/a", "just", "get just"), needing("acme/b", "just", "get just")}, []workers.Problem{lacks("acme/a", "just"), lacks("acme/b", "just")}, []want{{"just: get just", ab, nil}}},
		"one for two tools":  {apt, []workers.RepoTools{needing("acme/a", "cargo", "get rust"), needing("acme/b", "rustc", "get rust")}, []workers.Problem{lacks("acme/a", "cargo"), lacks("acme/b", "rustc")}, []want{{"cargo rustc: get rust", ab, nil}}},
		"different ones": {apt, []workers.RepoTools{needing("acme/a", "jq", "get jq"), needing("acme/b", "jq", "get jq 2"), needing("acme/c", "jq", "")}, []workers.Problem{lacks("acme/a", "jq"), lacks("acme/b", "jq"), lacks("acme/c", "jq")},
			[]want{{"you jq: ", nil, ab}}},
		"different ones for an old Go": {apt, []workers.RepoTools{needing("acme/a", "go", "get go"), needing("acme/b", "go", "get go 2")}, []workers.Problem{{Kind: workers.ProblemRepoGo, Repos: a}}, []want{{"you go: ", nil, ab}}},
		"sudo":                         {apt, []workers.RepoTools{needing("acme/a", "just", "cd /tmp\nsudo apt-get install just")}, []workers.Problem{lacks("acme/a", "just")}, []want{{"sudo just: cd /tmp\nsudo apt-get install just", a, nil}}},
		"sudo, with no package manager known": {workers.System{Sudo: true}, []workers.RepoTools{needing("acme/a", "just", "/usr/bin/sudo get just")}, []workers.Problem{lacks("acme/a", "just")},
			[]want{{"sudo just: /usr/bin/sudo get just", a, nil}}},
		"sudo with a password": {asks, []workers.RepoTools{needing("acme/a", "just", "sudo get just", "cargo", "get cargo")}, []workers.Problem{lacks("acme/a", "just", "cargo")},
			[]want{{"you sudo just: sudo get just", a, nil}, {"cargo: get cargo", a, nil}}},
		"sudo as root":       {root, []workers.RepoTools{needing("acme/a", "just", "sudo get just")}, []workers.Problem{lacks("acme/a", "just")}, []want{{"sudo just: sudo get just", a, nil}}},
		"sudo not as a word": {asks, []workers.RepoTools{needing("acme/a", "just", "get --no-sudo pseudo sudoku")}, []workers.Problem{lacks("acme/a", "just")}, []want{{"just: get --no-sudo pseudo sudoku", a, nil}}},
	} {
		r := workers.Readiness{OS: "linux", Arch: "amd64", Problems: c.problems}.On(c.on).NeedsGo(c.needs...)
		p := workers.Setup{Last: &r}.Plan()
		var got []want
		for i, l := range lines(p) {
			got = append(got, want{l, p.Commands[i].Own, p.Commands[i].Differ})
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		if p != nil && p.Go != nil {
			t.Errorf("%s: it says it installs Go %+v", name, p.Go)
		}
		if (workers.Setup{Last: &r, Remote: true}).Plan() != nil {
			t.Errorf("%s: a remote device has the plan", name)
		}
	}
}

// Docker's commands come after the operator's own, and still read the package lists when no package before them did.
func TestDockerComesAfterOwnInstallCommands(t *testing.T) {
	r := workers.Readiness{OS: "linux", Arch: "amd64", Problems: []workers.Problem{{Kind: workers.ProblemRepoTools, Repos: []string{"acme/api"}, Tools: []string{"just"}}}}.
		On(workers.System{Manager: "apt", Runs: true, Sudo: true}).NeedsGo(needing("acme/api", "just", "get just")).WithDocker(workers.DockerMissing, "on-debian", "systemd")
	got := lines(workers.Setup{Last: &r}.DockerPlan())
	if len(got) < 3 || got[0] != "just: get just" || got[1] != "sudo docker: sudo -n apt-get update" {
		t.Errorf("the plan with Docker: %q", got)
	}
}

// The plan's ID changes with an own command.
func TestAnOwnInstallCommandIsInThePlansID(t *testing.T) {
	id := func(command string) string {
		r := workers.Readiness{OS: "linux", Arch: "amd64", Problems: []workers.Problem{{Kind: workers.ProblemRepoTools, Repos: []string{"acme/a"}, Tools: []string{"just"}}}}.
			NeedsGo(needing("acme/a", "just", command))
		return workers.Setup{Last: &r}.Plan().ID
	}
	if one, two := id("get just"), id("get just 2"); one == "" || one == two || one != id("get just") {
		t.Errorf("IDs %q and %q", one, two)
	}
}

// The check asks whether sudo needs a password when an own command for a missing tool uses it, on macOS too, and not
// otherwise: a refused sudo is logged on the machine.
func TestTheCheckTriesSudoForAnOwnInstallCommand(t *testing.T) {
	f := newFakeSSH(t)
	for alias, system := range map[string]string{"linux": "Linux", "mac": "Darwin"} {
		f.worker(alias, system, "x86_64", 4)
		f.tool(alias, "curl", "exit 0")
		tried := filepath.Join(t.TempDir(), "sudo-tried")
		plan := func(command, sudo string) (*workers.InstallCommand, bool) {
			t.Helper()
			_ = os.Remove(tried)
			f.tool(alias, "sudo", "echo tried >>'"+tried+"'; "+sudo)
			r := f.ssh().Check(t.Context(), alias, accounts, needing("acme/api", "no-such-tool-295", command))
			p := workers.Setup{Last: &r}.Plan()
			if p == nil || len(p.Commands) != 1 {
				t.Fatalf("%s: the plan is %+v", alias, p)
			}
			_, err := os.Stat(tried)
			return &p.Commands[0], err == nil
		}
		if c, asked := plan("sudo get it", "exit 0"); c.ByOperator || !c.Sudo || !asked {
			t.Errorf("%s, sudo that asks nothing: %+v, tried %v", alias, c, asked)
		}
		if c, _ := plan("sudo get it", "exit 1"); !c.ByOperator || !c.Sudo || c.Command != "sudo get it" {
			t.Errorf("%s, sudo that asks for a password: %+v", alias, c)
		}
		if c, asked := plan("get it", "exit 0"); c.ByOperator || c.Sudo || asked {
			t.Errorf("%s, no sudo: %+v, tried %v", alias, c, asked)
		}
	}
}

// A repo's install commands reach the check, and a changed one makes the last check stale.
func TestToolsOfHaveTheInstallCommands(t *testing.T) {
	cfg := &config.Config{Repos: []config.Repo{{Name: "acme/api", WhereJobsRun: config.WorkersFirst, WorkerTools: []string{"just"}, WorkerToolInstalls: map[string]string{"just": "get just"}}}}
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Tools: func() []workers.RepoTools { return workers.ToolsOf(cfg, nil) }}
	r := m.Check(t.Context(), "box")
	if p := (workers.Setup{Last: &r}).Plan(); !slices.ContainsFunc(p.Runs(), func(c workers.InstallCommand) bool { return strings.Contains(c.Command, "get just") }) {
		t.Errorf("the plan: %+v", p)
	}
	if m.Stale("box") {
		t.Error("stale right after its check")
	}
	cfg.Repos[0].WorkerToolInstalls = map[string]string{"just": "get just 2"}
	if !m.Stale("box") {
		t.Error("not stale once the command changed")
	}
}
