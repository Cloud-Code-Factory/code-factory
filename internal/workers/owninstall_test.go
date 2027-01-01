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
	t.Parallel()
	lacks := func(repo string, tools ...string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemRepoTools, Repos: []string{repo}, Tools: tools}
	}
	tmux := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"tmux"}}
	apt := workers.System{Manager: "apt", Runs: true, Sudo: true}
	node := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"claude"}}
	gh := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"gh", "tmux"}}
	noCurl, asksNoCurl := workers.System{Manager: "apt", Runs: true, Sudo: true, NoCurl: true}, workers.System{Manager: "apt", NoCurl: true}
	asks, root := workers.System{Manager: "apt"}, workers.System{Manager: "apt", Runs: true, Root: true}
	const aptInstall = "sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y "
	const claudeLoad = "claude: curl --proto '=https' -f#Lo claude-install.sh https://claude.ai/install.sh"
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
		"Go before what may use it": {apt, []workers.RepoTools{needing("acme/a", "gopls", "go install gopls", "go", "get go")}, []workers.Problem{lacks("acme/a", "gopls", "go")},
			[]want{{"go: get go", a, nil}, {"gopls: go install gopls", a, nil}}},
		"a Go too old before what may use it": {apt, []workers.RepoTools{needing("acme/a", "gopls", "go install gopls", "go", "get go")}, []workers.Problem{lacks("acme/a", "gopls"), {Kind: workers.ProblemRepoGo, Repos: a}},
			[]want{{"go: get go", a, nil}, {"gopls: go install gopls", a, nil}}},
		"gofmt, with different ones for Go": {apt, []workers.RepoTools{needing("acme/a", "go", "get go", "gofmt", ""), needing("acme/b", "go", "get go 2")}, []workers.Problem{lacks("acme/a", "go", "gofmt"), lacks("acme/b", "go")},
			[]want{{line: "you gofmt: "}, {"you go: ", nil, ab}}},
		"gofmt, with a sudo for Go that asks": {asks, []workers.RepoTools{needing("acme/a", "go", "sudo get go", "gofmt", "")}, []workers.Problem{lacks("acme/a", "go", "gofmt")},
			[]want{{line: "you gofmt: "}, {"you sudo go: sudo get go", a, nil}}},
		"curl, which downloads need": {noCurl, []workers.RepoTools{needing("acme/a", "just", "get just", "curl", "get curl")}, []workers.Problem{node, lacks("acme/a", "just", "curl")},
			[]want{{"curl: get curl", a, nil}, {line: claudeLoad}, {line: "claude: bash claude-install.sh"}, {"just: get just", a, nil}}},
		"curl, where packages are the operator's": {asksNoCurl, []workers.RepoTools{needing("acme/a", "curl", "get curl")}, []workers.Problem{node, lacks("acme/a", "curl")},
			[]want{{"curl: get curl", a, nil}, {line: claudeLoad}, {line: "claude: bash claude-install.sh"}}},
		"different ones for curl, which downloads need": {noCurl, []workers.RepoTools{needing("acme/a", "curl", "get curl"), needing("acme/b", "curl", "get curl 2")}, []workers.Problem{node, gh, lacks("acme/a", "curl"), lacks("acme/b", "curl")},
			[]want{{"you curl: ", nil, ab}, {line: "sudo tmux: sudo -n apt-get update"}, {line: "sudo tmux: " + aptInstall + "tmux"}}},
		"sudo": {apt, []workers.RepoTools{needing("acme/a", "just", "cd /tmp\nsudo apt-get install just")}, []workers.Problem{lacks("acme/a", "just")}, []want{{"sudo just: cd /tmp\nsudo apt-get install just", a, nil}}},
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
		if waits := name == "different ones for curl, which downloads need"; p != nil && p.NeedsCurl != waits {
			t.Errorf("%s: it waits for curl: %v", name, p.NeedsCurl)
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
	t.Parallel()
	r := workers.Readiness{OS: "linux", Arch: "amd64", Problems: []workers.Problem{{Kind: workers.ProblemRepoTools, Repos: []string{"acme/api"}, Tools: []string{"just"}}}}.
		On(workers.System{Manager: "apt", Runs: true, Sudo: true}).NeedsGo(needing("acme/api", "just", "get just")).WithDocker(workers.DockerMissing, "on-debian", "systemd")
	got := lines(workers.Setup{Last: &r}.DockerPlan())
	if len(got) < 3 || got[0] != "just: get just" || got[1] != "sudo docker: sudo -n apt-get update" {
		t.Errorf("the plan with Docker: %q", got)
	}
}

// Docker's repository is downloaded with curl: the operator's own command for that runs first, and where repos give different
// ones, Docker waits for it.
func TestDockerWithAnOwnCommandForCurl(t *testing.T) {
	t.Parallel()
	plan := func(needs ...workers.RepoTools) *workers.InstallPlan {
		r := workers.Readiness{OS: "linux", Arch: "amd64", Problems: []workers.Problem{{Kind: workers.ProblemRepoTools, Repos: []string{"acme/a"}, Tools: []string{"curl"}}}}.
			On(workers.System{Manager: "apt", Runs: true, Sudo: true, NoCurl: true}).NeedsGo(needs...).WithDocker(workers.DockerMissing, "on-debian", "systemd")
		return workers.Setup{Last: &r}.DockerPlan()
	}
	p := plan(needing("acme/a", "curl", "get curl"))
	if got := lines(p); p.NeedsCurl || got[0] != "curl: get curl" || got[1] != "sudo docker: sudo -n apt-get update" || strings.HasSuffix(got[2], " curl") {
		t.Errorf("with one: %q", got)
	}
	p = plan(needing("acme/a", "curl", "get curl"), needing("acme/b", "curl", "get curl 2"))
	if !p.NeedsCurl || p.ID != "" || len(p.Runs()) != 0 {
		t.Errorf("with different ones: %q", lines(p))
	}
}

// What an install's end says is still missing.
func TestToolsMissing(t *testing.T) {
	t.Parallel()
	r := workers.Readiness{Problems: []workers.Problem{{Kind: workers.ProblemTool, Tools: []string{"tmux", "make"}}, {Kind: workers.ProblemNode}, {Kind: workers.ProblemGitHubSignIn},
		{Kind: workers.ProblemRepoTools, Tools: []string{"make", "just"}}, {Kind: workers.ProblemRepoGo}}}
	if got := r.ToolsMissing(); !slices.Equal(got, []string{"tmux", "make", "node", "just", "go"}) {
		t.Errorf("got %q", got)
	}
}

// The plan's ID changes with an own command.
func TestAnOwnInstallCommandIsInThePlansID(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	cfg := &config.Config{Repos: []config.Repo{{Name: "acme/api", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: []string{"just"}, WorkerToolInstalls: map[string]string{"just": "get just"}}}}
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
