package workers_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func planOf(goos, arch string, problems ...workers.Problem) *workers.InstallPlan {
	return workers.Setup{Last: &workers.Readiness{Status: workers.NotReady, OS: goos, Arch: arch, Problems: problems}, Accounts: needed()}.Plan()
}

// lines is a plan in lines: each command, after "you" when it is left to the operator and "sudo" when it runs as root.
func lines(p *workers.InstallPlan) []string {
	if p == nil {
		return nil
	}
	var out []string
	for _, c := range p.Commands {
		l := strings.Join(c.Tools, " ") + ": " + c.Command
		if c.Sudo {
			l = "sudo " + l
		}
		if c.ByOperator {
			l = "you " + l
		}
		out = append(out, l)
	}
	return out
}

// The plan has what is missing and nothing else, for each OS and CPU a worker may have: Node, at the version the plugin
// needs and only once its checksum was right, and Claude Code are installed, without root; the rest is the operator's.
func TestInstallPlan(t *testing.T) {
	tool := func(name string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemTool, Tools: []string{name}}
	}
	node := workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Found: "v20.0.0"}
	broken := workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Broken: true}
	needs := func(tools ...string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemRepoTools, Tools: tools}
	}
	missing := []workers.Problem{tool("tmux"), tool("gh"), node, needs("go", "make"), needs("go"), tool("claude")}
	nodeFor := func(build, sum string) []string {
		return []string{
			"node: curl --proto '=https' -f#LO https://nodejs.org/dist/v26.15.1/SHASUMS256.txt",
			"node: curl --proto '=https' -f#LO https://nodejs.org/dist/v26.15.1/node-v26.15.1-" + build + ".tar.gz",
			"node: grep ' node-v26.15.1-" + build + ".tar.gz$' SHASUMS256.txt | " + sum + " -c -",
			"node: mkdir -p ~/.local/bin && tar -xzo -f node-v26.15.1-" + build + ".tar.gz -C ~/.local",
			"node: ln -sf ../node-v26.15.1-" + build + "/bin/node ../node-v26.15.1-" + build + "/bin/npm ../node-v26.15.1-" + build + "/bin/npx ~/.local/bin/",
		}
	}
	claude := []string{"claude: curl --proto '=https' -f#Lo claude-install.sh https://claude.ai/install.sh", "claude: bash claude-install.sh"}
	join := func(parts ...[]string) (out []string) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	yours := []string{"you go make: "}
	for name, c := range map[string]struct {
		os, arch string
		problems []workers.Problem
		want     []string
	}{
		"linux/amd64":                       {"linux", "amd64", missing, join([]string{"you sudo tmux gh: sudo apt install tmux gh"}, nodeFor("linux-x64", "sha256sum"), claude, yours)},
		"linux/arm64":                       {"linux", "arm64", missing, join([]string{"you sudo tmux gh libatomic1: sudo apt install tmux gh libatomic1"}, nodeFor("linux-arm64", "sha256sum"), claude, yours)},
		"darwin/amd64":                      {"darwin", "amd64", missing, join([]string{"you tmux gh: brew install tmux gh"}, nodeFor("darwin-x64", "shasum -a 256"), claude, yours)},
		"darwin/arm64":                      {"darwin", "arm64", missing, join([]string{"you tmux gh: brew install tmux gh"}, nodeFor("darwin-arm64", "shasum -a 256"), claude, yours)},
		"only claude":                       {"linux", "amd64", []workers.Problem{tool("claude")}, claude},
		"node is there without its library": {"linux", "arm64", []workers.Problem{broken}, []string{"you sudo libatomic1: sudo apt install libatomic1"}},
		"node doesn't run":                  {"linux", "amd64", []workers.Problem{broken}, nodeFor("linux-x64", "sha256sum")},
		"nothing missing":                   {"linux", "amd64", []workers.Problem{{Kind: workers.ProblemGitHubSignIn}}, nil},
		"an OS it doesn't run on":           {"", "amd64", missing, nil},
		"a CPU it doesn't run on":           {"linux", "", missing, nil},
	} {
		p := planOf(c.os, c.arch, c.problems...)
		if got := lines(p); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		if p != nil && (p.ID != "") != (len(p.Runs()) > 0) {
			t.Errorf("%s: its ID is %q with %d commands to run", name, p.ID, len(p.Runs()))
		}
	}
	remote := workers.Setup{Remote: true, Last: &workers.Readiness{OS: "linux", Arch: "amd64", Problems: missing}}
	if remote.Plan() != nil || remote.Steps()[2].Plan != nil {
		t.Error("a remote device was given commands")
	}
}

// A plan's ID is the same for the same plan, and another once anything in it is.
func TestInstallPlanID(t *testing.T) {
	claude := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"claude"}}
	tmux := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"tmux"}}
	id := planOf("linux", "amd64", claude, tmux).ID
	if again := planOf("linux", "amd64", claude, tmux).ID; id == "" || again != id {
		t.Errorf("the same plan is %q, then %q", id, again)
	}
	for name, other := range map[string]string{"less missing": planOf("linux", "amd64", claude).ID, "another CPU": planOf("linux", "arm64", claude, tmux).ID} {
		if other == "" || other == id {
			t.Errorf("%s: %q", name, other)
		}
	}
}

// Without curl nothing can be downloaded: the operator installs it first, and the plan says that is why.
func TestInstallPlanWithoutCurl(t *testing.T) {
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.remove("box", "node")
	f.remove("box", "claude")
	plan := func() *workers.InstallPlan {
		r := f.ssh().Check(t.Context(), "box", nil)
		return workers.Setup{Last: &r}.Plan()
	}
	if p := plan(); !p.NeedsCurl || p.ID != "" || !reflect.DeepEqual(lines(p), []string{"you sudo curl: sudo apt install curl"}) {
		t.Errorf("without curl: %+v", p)
	}
	f.tool("box", "curl", "exit 0")
	if p := plan(); p.NeedsCurl || len(p.Runs()) != 7 {
		t.Errorf("with curl: %+v", p)
	}
}
