package workers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// The install plan: the commands that install what a worker's last check found missing, in order. The page shows it and
// asks for it by its ID, which is a hash of the plan itself: the plan is made again from a fresh check before anything
// runs (internal/install), and one with another ID means the machine changed since the operator read the commands.
// Nothing the worker said goes into a command: they are made from the OS, CPU and package manager Code Factory knows, the
// node version its plugin needs, the Go version in a repo's go.mod (goPattern), Code Factory's own names for a repo's
// tools (commonPackages) and for the distros Docker has packages for, and the operator's own commands, given on the Mac
// (owninstall.go): any other tool is only named, with no command.

// InstallDir is the folder on a worker, under its home, that an install's commands run in: empty when it starts, and
// gone when it ends.
const InstallDir = ".code-factory/install"

// download is curl fetching over HTTPS alone, redirects too, with a progress bar and failing on an HTTP error.
const download = "curl --proto '=https' -f#L"

// Plan is the install plan for what the last check found missing; nil when nothing is, and for a remote device. Docker
// is the operator's in it.
func (s Setup) Plan() *InstallPlan { return s.plan(false) }

// DockerPlan is Plan with the commands that install Docker, for an operator who chose that; nil when it isn't Code
// Factory's to install there.
func (s Setup) DockerPlan() *InstallPlan {
	if s.Last == nil || s.Cloud || !s.Last.system.installsDocker(s.Last.OS, s.Last.docker) {
		return nil
	}
	return s.plan(true)
}

func (s Setup) plan(docker bool) *InstallPlan {
	chosen := docker
	if s.Remote || s.Last == nil || s.Last.OS == "" || s.Last.Arch == "" {
		return nil
	}
	var system []string
	node, claude, oldGo, dockerFor := (*Problem)(nil), false, false, []string(nil)
	for _, p := range s.Last.Problems {
		switch p.Kind {
		case ProblemNode:
			node = &p
		case ProblemRepoGo:
			oldGo = true
		case ProblemRepoDocker:
			dockerFor = p.Repos
		case ProblemTool:
			for _, t := range p.Tools {
				if t == "claude" {
					claude = true
				} else {
					system = append(system, t)
				}
			}
		}
	}
	repo := s.Last.repoTools()
	own := s.Last.ownTools()
	golang, ownGo := s.Last.goNeed, slices.ContainsFunc(own, func(t repoTool) bool { return t.name == "go" })
	if ownGo || !oldGo && !slices.ContainsFunc(repo, func(t repoTool) bool { return t.name == "go" }) {
		golang = nil
	}
	goByHand := ownGo && s.Last.leftToOperator("go")
	// hasGo: a Go that will do is there, so a gofmt that is missing is linked from it, for gofmtRepos.
	hasGo := !ownGo && !oldGo && (s.Last.Tools["go"] || s.Last.Common["go"])
	var gofmtRepos []string
	// What another part of the plan installs: the tools every worker needs, which a repo may list too, and what comes with
	// Node and Go. installOwn sees to those with a command of the operator's own.
	repo = slices.DeleteFunc(repo, func(t repoTool) bool {
		if s.Last.ownInstalled(t.name) {
			return true
		}
		switch t.name {
		case "tmux", "git", "gh", "claude", "node":
			return true
		case "npm", "npx":
			return node != nil
		case "go", "gofmt":
			if t.name == "gofmt" && hasGo {
				gofmtRepos = t.repos
				return true
			}
			return golang != nil || ownGo && !goByHand
		}
		return false
	})
	plan := &InstallPlan{Root: s.Last.system.root}
	nodeByHand := node != nil && s.Last.musl
	if nodeByHand {
		node = nil // nodejs.org's build would be linked first on the PATH and never run
	}
	claudeByHand := claude && s.Last.noBash
	if claudeByHand {
		claude = false // its installer is a bash script
	}
	if node != nil && s.Last.noLibatomic {
		system = append(system, "libatomic")
		if node.Broken {
			node = nil // the build is there: only the library is missing
		}
	}
	isCurl := func(t repoTool) bool { return t.name == "curl" }
	ownCurl := slices.ContainsFunc(own, isCurl)
	curlByHand := ownCurl && s.Last.leftToOperator("curl")
	if s.Last.noCurl && (node != nil || claude || golang != nil || s.Last.system.addsRepository(system)) {
		byHand := !s.Last.system.runs
		if ownCurl {
			// The operator's own command for it comes first then, with the other tools it is for.
			var first []repoTool
			first, own = s.Last.sameCommand(own, "curl")
			plan.Commands = append(plan.Commands, s.Last.installOwn(first)...)
			if byHand = curlByHand; byHand && s.Last.system.runs && s.Last.system.addsRepository(system) {
				system = slices.DeleteFunc(system, func(t string) bool { _, ok := packageRepositories[t]; return ok })
				plan.NeedsCurl = true
			}
		} else {
			system = append(system, "curl")
		}
		if byHand {
			// The operator installs it, and the downloads are planned once it is there.
			plan.NeedsCurl, node, claude, golang = plan.NeedsCurl || node != nil || claude || golang != nil, nil, false, nil
		}
		repo = slices.DeleteFunc(repo, isCurl) // nor is it installed twice
	}
	if len(system) > 0 {
		plan.Commands = append(plan.Commands, s.Last.system.installPackages(s.Last.OS, system, false)...)
	}
	if node != nil {
		plan.Commands = append(plan.Commands, installNode(node.Need, s.Last.OS, s.Last.Arch)...)
	}
	if nodeByHand {
		plan.Commands = append(plan.Commands, InstallCommand{Tools: []string{"node"}, ByOperator: true, Guide: "https://nodejs.org/en/download"})
	}
	if claude {
		for _, c := range []string{download + "o claude-install.sh https://claude.ai/install.sh", "bash claude-install.sh"} {
			plan.Commands = append(plan.Commands, InstallCommand{Tools: []string{"claude"}, Command: c})
		}
	}
	if claudeByHand {
		plan.Commands = append(plan.Commands, InstallCommand{Tools: []string{"claude"}, ByOperator: true, Guide: "https://code.claude.com/docs/en/setup"})
	}
	if golang != nil {
		plan.Go = golang
		plan.Commands = append(plan.Commands, installGo(golang.Version, s.Last.OS, s.Last.Arch)...)
	}
	// Last: a distro may lack one of these packages, which holds back nothing else then.
	tools := s.Last.system.installRepoTools(s.Last.OS, repo, len(system) > 0)
	plan.Commands = append(plan.Commands, tools...)
	// After all that is known to work: an own command that fails holds back only what is after it.
	plan.Commands = append(plan.Commands, s.Last.installOwn(own)...)
	if len(dockerFor) > 0 {
		var cmds []InstallCommand
		noCurl := s.Last.noCurl && !slices.Contains(system, "curl") && !ownCurl
		if docker && curlByHand && s.Last.OS == "linux" {
			docker, plan.NeedsCurl = false, true // its repository is downloaded
		}
		if docker {
			refreshed := len(system) > 0 || slices.ContainsFunc(tools, func(c InstallCommand) bool { return !c.ByOperator })
			cmds = s.Last.system.installDocker(s.Last.OS, s.Last.docker, refreshed, noCurl)
		} else {
			cmds = []InstallCommand{s.Last.system.dockerByHand(s.Last.OS, s.Last.docker, noCurl, s.Cloud)}
		}
		for i := range cmds {
			cmds[i].Tools, cmds[i].Repos = []string{"docker"}, dockerFor
		}
		plan.Commands = append(plan.Commands, cmds...)
	}
	// After everything else: a Go with no gofmt of its own fails it, and that holds back nothing then.
	if gofmtRepos != nil {
		plan.Commands = append(plan.Commands, InstallCommand{Tools: []string{"gofmt"}, Repos: gofmtRepos, Command: linkGofmt})
	}
	if len(plan.Commands) == 0 {
		return nil
	}
	if len(plan.Runs()) > 0 {
		b, _ := json.Marshal([]any{s.Last.OS, s.Last.Arch, plan.Commands, chosen})
		sum := sha256.Sum256(b)
		plan.ID = hex.EncodeToString(sum[:16])
	}
	return plan
}

// Runs are the plan's commands that Code Factory runs, in order: all but those left to the operator.
func (p *InstallPlan) Runs() []InstallCommand {
	if p == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(p.Commands), func(c InstallCommand) bool { return c.ByOperator })
}

// lacksPackages says whether what the check found missing may take the package manager to install.
func (r *Readiness) lacksPackages() bool {
	for _, p := range r.Problems {
		switch p.Kind {
		case ProblemNode:
			if r.noCurl || r.noLibatomic {
				return true
			}
		case ProblemTool:
			if r.noCurl || !slices.Equal(p.Tools, []string{"claude"}) {
				return true
			}
		case ProblemRepoGo:
			if r.noCurl && !r.ownInstalled("go") {
				return true
			}
		case ProblemRepoDocker:
			if p.Docker == DockerMissing {
				return true
			}
		case ProblemRepoTools:
			if slices.ContainsFunc(p.Tools, func(t string) bool {
				_, ok := commonPackages[t]
				return (ok || t == "go" && r.noCurl) && !r.ownInstalled(t)
			}) {
				return true
			}
		}
	}
	return false
}

// sha256Sum is the command that checks SHA-256 sums on a worker with this OS.
func sha256Sum(goos string) string {
	if goos == "darwin" {
		return "shasum -a 256"
	}
	return "sha256sum"
}

// installNode are the commands that put this version of Node under ~/.local, in a folder of its own that ~/.local/bin
// links to. The links, and so the node a job finds, come last: a download that isn't what nodejs.org's own checksums say
// stops before anything is unpacked.
func installNode(version, goos, arch string) []InstallCommand {
	cpu := arch
	if arch == "amd64" {
		cpu = "x64"
	}
	site, name := "https://nodejs.org/dist/v"+version+"/", "node-v"+version+"-"+goos+"-"+cpu
	var out []InstallCommand
	for _, c := range []string{
		download + "O " + site + "SHASUMS256.txt",
		download + "O " + site + name + ".tar.gz",
		"grep ' " + name + ".tar.gz$' SHASUMS256.txt | " + sha256Sum(goos) + " -c -",
		"mkdir -p ~/.local/bin && tar -xzo -f " + name + ".tar.gz -C ~/.local",
		"ln -sf ../" + name + "/bin/node ../" + name + "/bin/npm ../" + name + "/bin/npx ~/.local/bin/",
	} {
		out = append(out, InstallCommand{Tools: []string{"node"}, Command: c})
	}
	return out
}

// InstallStartScript makes folder, InstallDir or another under the home, empty, for an install about to start.
func InstallStartScript(folder string) string {
	return `d="$HOME/` + folder + `"; rm -rf "$d" && umask 077 && mkdir -p "$d"` + "\n"
}

// InstallEndScript removes folder.
func InstallEndScript(folder string) string { return `rm -rf "$HOME/` + folder + `"` + "\n" }

// InstallScript runs one command of an install in folder on the worker, over its connection with no terminal (Cmd):
// the command's output, both kinds, is the script's, and so is its exit code, but for 255, which is ssh's own and comes
// out as 1. The command reads nothing, but for one that takes the display
// token: that is the first line of the script's input, and goes from a shell's own variable to the command's input, so it is
// never in an argument, which other users of the machine can read. The command runs in a process group of its own, and once the script's own input ends
// (Cancel, or a connection that dropped) the whole group is ended, politely and then, 2 seconds later, not. What runs as
// root there only root can end: for a command that uses sudo, sudo does that too.
// Job control, which gives it that group where there is no setsid (macOS), is on only as it starts: left on, bash would add
// a line such as "[1]- Done" to its output.
func InstallScript(folder string, c InstallCommand) string {
	end := `kill -s "$1" -- "-$pid"`
	if c.Sudo {
		end = `sudo -n /bin/sh -c 'kill -s "$1" -- "-$2"' sh "$1" "$pid" || ` + end
	}
	read, feed, from := "", "", " </dev/null"
	if c.DisplayToken {
		read, feed, from = "IFS= read -r secret && [ -n \"$secret\" ] || exit 1\n", `printf '%s\n' "$secret" | `, ""
	}
	return read + `cd "$HOME/` + folder + `" || exit 1
c=` + shellQuote(c.Command) + `
end() { ` + end + `; }
exec 3<&0 2>&1
if command -v setsid >/dev/null 2>&1; then
	` + feed + `setsid /bin/sh -c "$c"` + from + ` 3<&- &
else
	set -m
	` + feed + `/bin/sh -c "$c"` + from + ` 3<&- &
	set +m
fi
pid=$!
(
	while IFS= read -r l <&3; do :; done
	: >.ending
	end TERM
	n=0
	while [ "$n" -lt 20 ] && end 0; do sleep 0.1; n=$((n + 1)); done
	end KILL
) </dev/null >/dev/null 2>&1 &
watch=$!
wait "$pid"
rc=$?
exec 3<&-
if [ -e .ending ]; then
	wait "$watch"
	exit 1
fi
kill -s KILL -- "-$pid" 2>/dev/null
kill "$watch" 2>/dev/null
[ "$rc" -ne 255 ] || rc=1
exit "$rc"
`
}
