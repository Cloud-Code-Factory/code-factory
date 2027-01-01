package workers_test

import (
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A go.mod gives the Go release to download: its toolchain line when that is newer than its go line. Whatever isn't
// plainly a version is none.
func TestGoModVersion(t *testing.T) {
	t.Parallel()
	for mod, want := range map[string]string{
		"module acme\n\ngo 1.25.3\n":                      "1.25.3",
		"module acme\ngo 1.25 // the oldest we support\n": "1.25.0",
		"go 1.20\n":                            "1.20",
		"go 1.20.0\n":                          "1.20",
		"go 1.26rc1\r\n":                       "1.26rc1",
		"go 1.24.0\ntoolchain go1.25.3\n":      "1.25.3",
		"go 1.25.3\ntoolchain go1.24.1\n":      "1.25.3",
		"go 1.24.0\ntoolchain default\n":       "1.24.0",
		"go 1.24.0\ntoolchain go1.25.3-acme\n": "1.24.0",
		"require (\n\tgo 1.99.0\n\texample.com/x v1\n)\ngo 1.25.1\n": "1.25.1",
		"module acme\n":         "",
		"":                      "",
		"// go 1.25.3\n":        "",
		"go 1.25.3; rm -rf ~\n": "",
		"go 1.25.3;reboot\n":    "",
		"go $(reboot)\n":        "",
		"go 1.25.3/../../x\n":   "",
		"go 1.025\n":            "",
		"go 1.1000\n":           "",
		"go 2.0\n":              "",
		"go latest\n":           "",
	} {
		if got := workers.ParseGoMod(mod); got != want {
			t.Errorf("%q asks for %q, want %q", mod, got, want)
		}
	}
	dir := t.TempDir()
	if got := workers.GoModVersion(dir); got != "" {
		t.Errorf("with no go.mod: %q", got)
	}
	if err := os.Mkdir(filepath.Join(dir, "go.mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := workers.GoModVersion(dir); got != "" {
		t.Errorf("a go.mod that is a folder: %q", got)
	}
	ours := workers.GoModVersion("../..")
	if ours == "" || workers.GoRelease(workers.DefaultGo) != workers.DefaultGo || version.Compare("go"+workers.DefaultGo, "go"+ours) < 0 {
		t.Errorf("the Go installed when no version can be read is %s, and this repo's own go.mod asks for %q", workers.DefaultGo, ours)
	}
}

// Go is installed at the highest version the repos ask for, or at a known one when none can be read, and the plan says
// which. The repos' other tools are packages where Code Factory knows one, and the operator's, named with their repos,
// where it doesn't.
func TestInstallPlanForReposTools(t *testing.T) {
	t.Parallel()
	repo := func(name, golang string, tools ...string) workers.RepoTools {
		return workers.RepoTools{Repo: name, Go: golang, Tools: tools}
	}
	lacks := func(repo string, tools ...string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemRepoTools, Repos: []string{repo}, Tools: tools}
	}
	goFor := func(v, build, sum string) []string {
		n := "go" + v + "." + build
		return []string{
			"go: curl --proto '=https' -f#LO https://dl.google.com/go/" + n + ".tar.gz.sha256",
			"go: curl --proto '=https' -f#LO https://dl.google.com/go/" + n + ".tar.gz",
			`go: echo "$(cat ` + n + `.tar.gz.sha256)  ` + n + `.tar.gz" | ` + sum + " -c -",
			"go: mkdir -p ~/.local/bin ~/.local/" + n + " && tar -xzo -f " + n + ".tar.gz -C ~/.local/" + n + " --strip-components=1",
			"go: ln -sf ../" + n + "/bin/go ../" + n + "/bin/gofmt ~/.local/bin/",
		}
	}
	apt, dnf, brew := workers.System{Manager: "apt", Runs: true}, workers.System{Manager: "dnf", Runs: true}, workers.System{Manager: "brew", Runs: true}
	tmux := workers.Problem{Kind: workers.ProblemTool, Tools: []string{"tmux"}}
	node := workers.Problem{Kind: workers.ProblemNode, Need: "26.15.1"}
	const aptInstall = "sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y "
	some := []workers.Problem{lacks("acme/api", "make", "ninja", "cargo"), lacks("acme/web", "make", "g++", "terraform", "cargo")}
	for name, c := range map[string]struct {
		on       workers.System
		os, arch string
		needs    []workers.RepoTools
		problems []workers.Problem
		want     []string
		golang   *workers.InstallGo
	}{
		"the highest version": {apt, "linux", "arm64",
			[]workers.RepoTools{repo("acme/a", "1.24.0", "go"), repo("acme/b", "1.25.3", "go"), repo("acme/c", "", "go"), repo("acme/d", "1.25.3", "go"), repo("acme/e", "1.26.0", "make")},
			[]workers.Problem{lacks("acme/a", "go", "gofmt")}, goFor("1.25.3", "linux-arm64", "sha256sum"),
			&workers.InstallGo{Version: "1.25.3", Repos: []string{"acme/b", "acme/d"}, Unread: []string{"acme/c"}}},
		"no version": {brew, "darwin", "amd64", []workers.RepoTools{repo("acme/a", "", "go")}, []workers.Problem{lacks("acme/a", "go")},
			goFor(workers.DefaultGo, "darwin-amd64", "shasum -a 256"), &workers.InstallGo{Version: workers.DefaultGo, Unread: []string{"acme/a"}}},
		"a version that isn't one": {apt, "linux", "amd64", []workers.RepoTools{repo("acme/a", "1.25;reboot", "go")}, []workers.Problem{lacks("acme/a", "go")},
			goFor(workers.DefaultGo, "linux-amd64", "sha256sum"), &workers.InstallGo{Version: workers.DefaultGo, Unread: []string{"acme/a"}}},
		"older than any arm64 Mac's": {brew, "darwin", "arm64", []workers.RepoTools{repo("acme/a", "1.12", "go")}, []workers.Problem{lacks("acme/a", "go")},
			goFor("1.16", "darwin-arm64", "shasum -a 256"), &workers.InstallGo{Version: "1.16", Repos: []string{"acme/a"}}},
		"an old Go": {apt, "linux", "amd64", []workers.RepoTools{repo("acme/a", "1.25.3", "go")}, []workers.Problem{{Kind: workers.ProblemRepoGo}},
			goFor("1.25.3", "linux-amd64", "sha256sum"), &workers.InstallGo{Version: "1.25.3", Repos: []string{"acme/a"}}},
		"a Go that will do, without its gofmt": {apt, "linux", "arm64", []workers.RepoTools{repo("acme/a", "1.25.3", "go", "gofmt")}, []workers.Problem{lacks("acme/a", "gofmt", "make")},
			[]string{"sudo make: sudo -n apt-get update", "sudo make: " + aptInstall + "make", "gofmt: " + workers.LinkGofmt}, nil},
		"an old Go, without its gofmt": {apt, "linux", "amd64", []workers.RepoTools{repo("acme/a", "1.25.3", "go", "gofmt")}, []workers.Problem{{Kind: workers.ProblemRepoGo}, lacks("acme/a", "gofmt")},
			goFor("1.25.3", "linux-amd64", "sha256sum"), &workers.InstallGo{Version: "1.25.3", Repos: []string{"acme/a"}}},
		"a Go that will do": {apt, "linux", "amd64", []workers.RepoTools{repo("acme/a", "1.25.3", "go")}, nil, nil, nil},

		"apt": {apt, "linux", "amd64", nil, some, []string{"sudo make ninja g++: sudo -n apt-get update",
			"sudo make ninja g++: " + aptInstall + "make ninja-build g++", "you cargo: ", "you terraform: "}, nil},
		"dnf":  {dnf, "linux", "amd64", nil, some, []string{"sudo make ninja g++: sudo -n dnf install -y make ninja-build gcc-c++", "you cargo: ", "you terraform: "}, nil},
		"brew": {brew, "darwin", "arm64", nil, some, []string{"ninja: brew install ninja", "you make: ", "you cargo: ", "you g++: ", "you terraform: "}, nil},
		"macOS without Homebrew": {workers.System{}, "darwin", "arm64", nil, []workers.Problem{lacks("acme/a", "rg", "pkg-config")},
			[]string{"you rg pkg-config: brew install ripgrep pkgconf"}, nil},
		"another package manager": {workers.System{}, "linux", "amd64", nil, []workers.Problem{lacks("acme/a", "make", "jq")}, []string{"you make: ", "you jq: "}, nil},
		"sudo with a password": {workers.System{Manager: "apt"}, "linux", "amd64", nil, []workers.Problem{lacks("acme/a", "jq")},
			[]string{"you sudo jq: sudo apt-get update && sudo apt-get install -y jq"}, nil},
		"with other packages, last": {apt, "linux", "amd64", []workers.RepoTools{repo("acme/a", "1.25.3", "go")}, []workers.Problem{tmux, lacks("acme/a", "make", "go", "tmux")},
			append(append([]string{"sudo tmux: sudo -n apt-get update", "sudo tmux: " + aptInstall + "tmux"}, goFor("1.25.3", "linux-amd64", "sha256sum")...),
				"sudo make: "+aptInstall+"make"), &workers.InstallGo{Version: "1.25.3", Repos: []string{"acme/a"}}},
		"no curl": {workers.System{Manager: "dnf", NoCurl: true}, "linux", "amd64", []workers.RepoTools{repo("acme/a", "1.25.3", "go")},
			[]workers.Problem{node, lacks("acme/a", "go", "curl", "npm")}, []string{"you sudo curl: sudo dnf install -y curl"}, nil},
	} {
		lacksGo := slices.ContainsFunc(c.problems, func(p workers.Problem) bool { return slices.Contains(p.Tools, "go") })
		r := workers.Readiness{OS: c.os, Arch: c.arch, Problems: c.problems, Common: map[string]bool{"go": !lacksGo}}.On(c.on).NeedsGo(c.needs...)
		p := workers.Setup{Last: &r}.Plan()
		if got := lines(p); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		if p == nil {
			continue
		}
		if !reflect.DeepEqual(p.Go, c.golang) {
			t.Errorf("%s: its Go is %+v, want %+v", name, p.Go, c.golang)
		}
		for _, cmd := range p.Commands {
			if cmd.Tools[0] == "cargo" && !slices.Equal(cmd.Repos, []string{"acme/api", "acme/web"}) || cmd.Tools[0] == "terraform" && !slices.Equal(cmd.Repos, []string{"acme/web"}) {
				t.Errorf("%s: %s is for %q", name, cmd.Tools[0], cmd.Repos)
			}
		}
		if name == "no curl" && !p.NeedsCurl {
			t.Error("without curl the plan doesn't say Go waits for it")
		}
	}
}

// The check reads which Go is there. One older than a repo's go.mod asks for is a warning that keeps no job off the
// worker, and its plan installs the newer one; one that is new enough, or whose version can't be told, is left alone.
func TestTheGoAWorkerHas(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "curl", "exit 0")
	needs := []workers.RepoTools{{Repo: "acme/api", Tools: []string{"go"}, Go: "1.25.3"}, {Repo: "acme/web", Tools: []string{"go"}, Go: "1.22.0"}, {Repo: "acme/doc", Tools: []string{"go"}}}
	for says, old := range map[string]string{
		"go version go1.22.4 linux/amd64":                 "1.22.4",
		"go version go1.25.3 linux/amd64":                 "",
		"go version go1.26rc1 linux/amd64":                "",
		"go version go1.27.0-X:something linux/amd64":     "",
		"go version devel go1.28-0a1b2c3 Fri linux/amd64": "",
		"go version go1.24 linux/amd64":                   "1.24.0",
		"something else":                                  "",
	} {
		f.tool("box", "go", `[ "$GOTOOLCHAIN" = local ] && echo "`+says+`"`)
		r := f.ssh().Check(t.Context(), "box", accounts, needs...)
		plan := workers.Setup{Last: &r}.Plan()
		if r.Status != workers.Ready || len(r.Lacks([]string{"go"})) != 0 || r.HoldsBack(config.Repo{Name: "acme/api", WorkerTools: []string{"go"}}, workers.StartsJob) != "" {
			t.Errorf("%s: it holds jobs back: %+v", says, r)
		}
		if old == "" {
			if len(r.Problems) != 0 || plan != nil {
				t.Errorf("%s: %+v, plan %+v", says, r.Problems, plan)
			}
			continue
		}
		if len(r.Problems) != 1 || plan == nil || plan.Go == nil {
			t.Errorf("%s: %+v, plan %+v", says, r.Problems, plan)
			continue
		}
		p := r.Problems[0]
		if p.Kind != workers.ProblemRepoGo || p.Blocks || p.Found != old || p.Need != "1.25.3" || !slices.Equal(p.Repos, []string{"acme/api"}) || plan.Go.Version != "1.25.3" {
			t.Errorf("%s: %+v, plan %+v", says, p, plan.Go)
		}
	}
	f.remove("box", "go")
	r := f.ssh().Check(t.Context(), "box", accounts, needs...)
	if p := (workers.Setup{Last: &r}).Plan(); p == nil || p.Go == nil || p.Go.Version != "1.25.3" || len(p.Runs()) != 5 || strings.Contains(strings.Join(r.Warnings, " "), "go.mod") {
		t.Errorf("without Go: %+v, %q", p, r.Warnings)
	}
}

// Only repos that may run on workers count, each with the Go of its checkout's go.mod as it is now.
func TestToolsOfReadTheGoVersion(t *testing.T) {
	t.Parallel()
	folder := func(mod string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	cfg := &config.Config{Repos: []config.Repo{
		{Name: "acme/api", Folder: folder("go 1.25.3\n"), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: []string{"make", "go"}},
		{Name: "acme/web", Folder: folder("go 1.26.0\n"), AutoRunsOn: []config.MachineKind{config.MyWorkers}, WorkerTools: []string{"make"}},
		{Name: "acme/mac", Folder: folder("go 1.27.0\n"), NeverUseWorkers: true, WorkerTools: []string{"go", "cargo"}},
	}}
	want := []workers.RepoTools{{Repo: "acme/api", Tools: []string{"make", "go"}, Go: "1.25.3"}, {Repo: "acme/web", Tools: []string{"make"}}}
	if got := workers.ToolsOf(cfg, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("ToolsOf = %+v, want %+v", got, want)
	}
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Tools: func() []workers.RepoTools { return workers.ToolsOf(cfg, nil) }}
	m.Check(t.Context(), "box")
	if m.Stale("box") {
		t.Error("stale right after its check")
	}
	if err := os.WriteFile(filepath.Join(cfg.Repos[0].Folder, "go.mod"), []byte("go 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !m.Stale("box") {
		t.Error("not stale once a go.mod asks for another Go")
	}
}

// The command runs on the worker as it is: it links the gofmt beside a go that is itself only a link, and fails, leaving
// nothing, when that Go has none.
func TestLinkingGofmt(t *testing.T) {
	dir := t.TempDir()
	root, home := filepath.Join(dir, "go"), filepath.Join(dir, "home")
	bin := filepath.Join(dir, "bin")
	for _, d := range []string{filepath.Join(root, "bin"), home, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "bin", "go"), []byte("#!/bin/sh\n[ \"$*\" = 'env GOROOT' ] && echo '"+root+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "bin", "go"), filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".local", "bin", "gofmt")
	run := func() error {
		cmd := exec.Command("/bin/sh", "-c", workers.LinkGofmt)
		cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":/usr/bin:/bin"}
		return cmd.Run()
	}
	if err := run(); err == nil {
		t.Error("passed with no gofmt to link")
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("left a link to nothing")
	}
	gofmt := filepath.Join(root, "bin", "gofmt")
	if err := os.WriteFile(gofmt, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != gofmt {
		t.Errorf("gofmt links to %q (%v), want %q", got, err, gofmt)
	}
}
