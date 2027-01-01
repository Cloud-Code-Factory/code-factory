package workers_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

func planOf(goos, arch string, problems ...workers.Problem) *workers.InstallPlan {
	return planOn(workers.System{}, goos, arch, problems...)
}

func planOn(on workers.System, goos, arch string, problems ...workers.Problem) *workers.InstallPlan {
	r := workers.Readiness{Status: workers.NotReady, OS: goos, Arch: arch, Problems: problems}.On(on)
	return workers.Setup{Last: &r, Accounts: needed()}.Plan()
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
// needs and only once its checksum was right, and Claude Code are installed without root, and the packages with the machine's
// own package manager; the rest is the operator's.
func TestInstallPlan(t *testing.T) {
	t.Parallel()
	tool := func(name string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemTool, Tools: []string{name}}
	}
	node := workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Found: "v20.0.0"}
	broken := workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1", Broken: true}
	needs := func(tools ...string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemRepoTools, Tools: tools}
	}
	missing := []workers.Problem{tool("tmux"), tool("gh"), node, needs("cargo", "just"), needs("cargo"), tool("claude")}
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
	yours := []string{"you cargo: ", "you just: "}
	const (
		key     = "githubcli-archive-keyring.gpg"
		keyring = "/etc/apt/keyrings/" + key
		aptHas  = "apt-cache show gh >/dev/null 2>&1 || curl --proto '=https' -f#LO https://cli.github.com/packages/" + key
		dnfHas  = "dnf -yq repoquery gh 2>/dev/null | grep -q . || curl --proto '=https' -f#LO https://cli.github.com/packages/rpm/gh-cli.repo"
	)
	aptAdds := func(as string) string {
		return "[ ! -f " + key + " ] || { " + as + "install -D -m 644 " + key + " " + keyring +
			` && echo "deb [arch=$(dpkg --print-architecture) signed-by=` + keyring + `] https://cli.github.com/packages stable main" | ` +
			as + "tee /etc/apt/sources.list.d/github-cli.list && " + as + "apt-get update || { " + as + "rm -f /etc/apt/sources.list.d/github-cli.list; false; }; }"
	}
	const aptInstall = "env DEBIAN_FRONTEND=noninteractive apt-get install -y "
	apt := func(tools, packages string) []string {
		return []string{
			"sudo " + tools + ": sudo -n apt-get update",
			"sudo " + tools + ": sudo -n " + aptInstall + packages,
			"gh: " + aptHas,
			"sudo gh: " + aptAdds("sudo -n "),
			"sudo gh: sudo -n " + aptInstall + "gh",
		}
	}
	gh := []workers.Problem{tool("gh")}
	sudoApt, sudoDnf := workers.System{Manager: "apt", Runs: true}, workers.System{Manager: "dnf", Runs: true}
	brew := workers.System{Manager: "brew", Runs: true}
	with := func(s workers.System, curl, libatomic bool) workers.System {
		s.NoCurl, s.NoLibatomic = !curl, !libatomic
		return s
	}
	for name, c := range map[string]struct {
		on       workers.System
		os, arch string
		problems []workers.Problem
		want     []string
	}{
		"apt, amd64":            {sudoApt, "linux", "amd64", missing, join(apt("tmux", "tmux"), nodeFor("linux-x64", "sha256sum"), claude, yours)},
		"apt, arm64":            {with(sudoApt, true, false), "linux", "arm64", missing, join(apt("tmux libatomic", "tmux libatomic1"), nodeFor("linux-arm64", "sha256sum"), claude, yours)},
		"apt, arm64, libatomic": {sudoApt, "linux", "arm64", missing, join(apt("tmux", "tmux"), nodeFor("linux-arm64", "sha256sum"), claude, yours)},
		"apt, no curl":          {with(sudoApt, false, true), "linux", "amd64", missing, join(apt("tmux curl", "tmux curl"), nodeFor("linux-x64", "sha256sum"), claude, yours)},
		"apt, no curl, gh":      {with(sudoApt, false, true), "linux", "amd64", gh, apt("curl", "curl")},
		"apt, no curl, git": {with(sudoApt, false, true), "linux", "amd64", []workers.Problem{tool("git")},
			[]string{"sudo git: sudo -n apt-get update", "sudo git: sudo -n " + aptInstall + "git"}},
		"dnf": {with(sudoDnf, true, false), "linux", "arm64", append([]workers.Problem{broken}, missing[:2]...), []string{
			"sudo tmux libatomic: sudo -n dnf install -y tmux libatomic",
			"gh: " + dnfHas,
			"sudo gh: [ ! -f gh-cli.repo ] || { sudo -n install -m 644 gh-cli.repo /etc/yum.repos.d/gh-cli.repo && sudo -n dnf -yq makecache || { sudo -n rm -f /etc/yum.repos.d/gh-cli.repo; false; }; }",
			"sudo gh: sudo -n dnf install -y gh",
		}},
		"root": {workers.System{Manager: "apt", Runs: true, Root: true}, "linux", "amd64", gh, []string{
			"gh: apt-get update", "gh: " + aptHas, "gh: " + aptAdds(""), "gh: " + aptInstall + "gh",
		}},
		"sudo with a password": {workers.System{Manager: "apt"}, "linux", "amd64", missing, join([]string{
			"you sudo tmux: sudo apt-get update && sudo apt-get install -y tmux",
			`you sudo gh: (cd "$(mktemp -d)" && { ` + aptHas + "; } && { " + aptAdds("sudo ") + "; } && sudo apt-get install -y gh)",
		}, nodeFor("linux-x64", "sha256sum"), claude, yours)},
		"sudo with a password, no curl": {workers.System{Manager: "dnf", NoCurl: true}, "linux", "amd64", missing[2:3], []string{"you sudo curl: sudo dnf install -y curl"}},
		"neither apt nor dnf":           {workers.System{NoLibatomic: true}, "linux", "arm64", missing, join([]string{"you tmux gh libatomic: "}, nodeFor("linux-arm64", "sha256sum"), claude, yours)},
		"musl":                          {workers.System{NoLibatomic: true, Musl: true}, "linux", "arm64", []workers.Problem{node, tool("claude")}, join([]string{"you node: "}, claude)},
		"musl, no bash":                 {workers.System{Musl: true, NoBash: true}, "linux", "arm64", []workers.Problem{node, tool("claude")}, []string{"you node: ", "you claude: "}},
		"macOS on Intel":                {brew, "darwin", "amd64", missing, join([]string{"tmux gh: brew install tmux gh"}, nodeFor("darwin-x64", "shasum -a 256"), claude, yours)},
		"macOS":                         {brew, "darwin", "arm64", missing, join([]string{"tmux gh: brew install tmux gh"}, nodeFor("darwin-arm64", "shasum -a 256"), claude, yours)},
		"Homebrew is another user's":    {workers.System{Manager: "brew"}, "darwin", "arm64", gh, []string{"you gh: brew install gh"}},
		"macOS without Homebrew":        {workers.System{}, "darwin", "arm64", missing, join([]string{"you tmux gh: brew install tmux gh"}, nodeFor("darwin-arm64", "shasum -a 256"), claude, yours)},

		"only claude":                       {sudoApt, "linux", "amd64", []workers.Problem{tool("claude")}, claude},
		"node is there without its library": {workers.System{Manager: "apt", NoLibatomic: true}, "linux", "arm64", []workers.Problem{broken}, []string{"you sudo libatomic: sudo apt-get update && sudo apt-get install -y libatomic1"}},
		"node doesn't run":                  {sudoApt, "linux", "arm64", []workers.Problem{broken}, nodeFor("linux-arm64", "sha256sum")},
		"nothing missing":                   {sudoApt, "linux", "amd64", []workers.Problem{{Kind: workers.ProblemGitHubSignIn}}, nil},
		"an OS it doesn't run on":           {sudoApt, "", "amd64", missing, nil},
		"a CPU it doesn't run on":           {sudoApt, "linux", "", missing, nil},
	} {
		p := planOn(c.on, c.os, c.arch, c.problems...)
		if got := lines(p); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		if p != nil && (p.ID != "") != (len(p.Runs()) > 0) {
			t.Errorf("%s: its ID is %q with %d commands to run", name, p.ID, len(p.Runs()))
		}
		for _, r := range p.Runs() {
			if n := strings.Count(r.Command, "sudo "); n != strings.Count(r.Command, "sudo -n ") || (n > 0) != r.Sudo || n > 0 && c.os == "darwin" {
				t.Errorf("%s: its sudo: %+v", name, r)
			}
		}
	}
	remote := workers.Setup{Remote: true, Last: &workers.Readiness{OS: "linux", Arch: "amd64", Problems: missing}}
	if remote.Plan() != nil || remote.Steps()[2].Plan != nil {
		t.Error("a remote device was given commands")
	}
}

// A plan's ID is the same for the same plan, and another once anything in it is.
func TestInstallPlanID(t *testing.T) {
	t.Parallel()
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

// Which package manager a machine has, and whether it can be used there with nobody to answer, is asked only when
// something it would install is missing. Without curl nothing can be downloaded: when the operator has to install it, that
// comes first, and the plan says why.
func TestInstallPlanFollowsTheMachine(t *testing.T) {
	t.Parallel()
	const nopasswd, password = `[ "$1" = -n ] && echo "$*" >>~/sudo && [ "$2" = true ]`, `echo "$*" >>~/sudo; exit 1`
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "curl", "exit 0")
	f.tool("box", "sudo", nopasswd)
	f.tool("box", "dnf", "exit 0")
	plan := func() *workers.InstallPlan {
		r := f.ssh().Check(t.Context(), "box", nil)
		return workers.Setup{Last: &r}.Plan()
	}
	first := func(want string) {
		t.Helper()
		if got := lines(plan()); len(got) == 0 || got[0] != want {
			t.Errorf("the plan is %q, want first %q", got, want)
		}
	}
	f.remove("box", "node")
	f.remove("box", "claude")
	if p := plan(); p.NeedsCurl || len(p.Runs()) != 7 {
		t.Errorf("Node and Claude Code: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "box", "home", "sudo")); err == nil {
		t.Error("sudo was tried on a machine that lacks no package")
	}
	f.remove("box", "curl")
	first("sudo curl: sudo -n dnf install -y curl")
	f.tool("box", "apt-get", "exit 0")
	first("sudo curl: sudo -n apt-get update")
	f.tool("box", "sudo", password)
	if p := plan(); !p.NeedsCurl || p.ID != "" || !reflect.DeepEqual(lines(p), []string{"you sudo curl: sudo apt-get update && sudo apt-get install -y curl"}) {
		t.Errorf("without curl, and sudo asks for a password: %+v", p)
	}
	f.tool("box", "id", "echo 0")
	if p := plan(); !p.Root || len(p.Runs()) != 9 || p.Runs()[0].Command != "apt-get update" {
		t.Errorf("as root: %+v", p)
	}
	// Known too when no package is missing, and the package manager isn't asked about.
	f.tool("box", "curl", "exit 0")
	if p := plan(); !p.Root || len(p.Runs()) != 7 {
		t.Errorf("Node and Claude Code as root: %+v", p)
	}
	f.tool("box", "node", "echo v"+plugin.NodeMinimum())
	if p := plan(); !p.Root || len(p.Runs()) != 2 {
		t.Errorf("Claude Code as root: %+v", p)
	}
	b, _ := os.ReadFile(filepath.Join(f.dir, "box", "home", "sudo"))
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "-n true" {
			t.Errorf("the check ran sudo %s", l)
		}
	}

	f.worker("mini", "Darwin", "arm64", 4)
	f.tool("mini", "sudo", nopasswd)
	f.remove("mini", "tmux")
	mini := func() []string {
		r := f.ssh().Check(t.Context(), "mini", nil)
		return lines(workers.Setup{Last: &r}.Plan())
	}
	if got := mini(); !reflect.DeepEqual(got, []string{"you tmux: brew install tmux"}) {
		t.Errorf("a Mac without Homebrew: %q", got)
	}
	f.tool("mini", "brew", "exit 0")
	if got := mini(); !reflect.DeepEqual(got, []string{"tmux: brew install tmux"}) {
		t.Errorf("a Mac with Homebrew: %q", got)
	}
	bin := filepath.Join(f.dir, "mini", "home", ".local", "bin")
	if err := os.Chmod(bin, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bin, 0o755) })
	if got := mini(); os.Getuid() != 0 && !reflect.DeepEqual(got, []string{"you tmux: brew install tmux"}) {
		t.Errorf("a Mac whose Homebrew is another user's: %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "mini", "home", "sudo")); err == nil {
		t.Error("sudo was tried on a Mac")
	}
}
