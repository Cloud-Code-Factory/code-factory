package workers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// The install plan: the commands that install what a worker's last check found missing, in order. The page shows it and
// asks for it by its ID, which is a hash of the plan itself: the plan is made again from a fresh check before anything
// runs (internal/install), and one with another ID means the machine changed since the operator read the commands.
// Nothing the worker said goes into a command: they are made from the OS and CPU Code Factory knows, the node version
// its plugin needs, and the repos' own tools (ValidToolName).

// InstallDir is the folder on a worker, under its home, that an install's commands run in: empty when it starts, and
// gone when it ends.
const InstallDir = ".code-factory/install"

// download is curl fetching over HTTPS alone, redirects too, with a progress bar and failing on an HTTP error.
const download = "curl --proto '=https' -f#L"

// Plan is the install plan for what the last check found missing; nil when nothing is, and for a remote device.
func (s Setup) Plan() *InstallPlan {
	if s.Remote || s.Last == nil || s.Last.OS == "" || s.Last.Arch == "" {
		return nil
	}
	var system, repo []string
	node, claude := (*Problem)(nil), false
	for _, p := range s.Last.Problems {
		switch p.Kind {
		case ProblemNode:
			node = &p
		case ProblemRepoTools:
			for _, t := range p.Tools {
				if !slices.Contains(repo, t) {
					repo = append(repo, t)
				}
			}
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
	plan := &InstallPlan{}
	if node != nil && s.Last.OS == "linux" && s.Last.Arch == "arm64" {
		system = append(system, "libatomic1") // Node's arm64 build needs it
		if node.Broken {
			node = nil // the build is there: only the library is missing
		}
	}
	if (node != nil || claude) && s.Last.noCurl {
		// The downloads need it: they are planned once it is there.
		system = append(system, "curl")
		plan.NeedsCurl, node, claude = true, nil, false
	}
	if len(system) > 0 {
		plan.Commands = append(plan.Commands, systemPackages(s.Last.OS, system))
	}
	if node != nil {
		plan.Commands = append(plan.Commands, installNode(node.Need, s.Last.OS, s.Last.Arch)...)
	}
	if claude {
		for _, c := range []string{download + "o claude-install.sh https://claude.ai/install.sh", "bash claude-install.sh"} {
			plan.Commands = append(plan.Commands, InstallCommand{Tools: []string{"claude"}, Command: c})
		}
	}
	if len(repo) > 0 {
		plan.Commands = append(plan.Commands, InstallCommand{Tools: repo, ByOperator: true})
	}
	if len(plan.Commands) == 0 {
		return nil
	}
	if len(plan.Runs()) > 0 {
		b, _ := json.Marshal([]any{s.Last.OS, s.Last.Arch, plan.Commands})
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

// systemPackages is the command, left to the operator, that installs these with the OS's package manager.
func systemPackages(goos string, names []string) InstallCommand {
	c := InstallCommand{Tools: names, ByOperator: true}
	if goos == "darwin" {
		c.Command, c.Guide = "brew install "+strings.Join(names, " "), "https://brew.sh"
		return c
	}
	c.Command, c.Sudo = "sudo apt install "+strings.Join(names, " "), true
	if slices.Contains(names, "gh") {
		c.Guide = "https://github.com/cli/cli#installation" // not every distro has a gh package
	}
	return c
}

// installNode are the commands that put this version of Node under ~/.local, in a folder of its own that ~/.local/bin
// links to. The links, and so the node a job finds, come last: a download that isn't what nodejs.org's own checksums say
// stops before anything is unpacked.
func installNode(version, goos, arch string) []InstallCommand {
	cpu := arch
	if arch == "amd64" {
		cpu = "x64"
	}
	sum := "sha256sum"
	if goos == "darwin" {
		sum = "shasum -a 256"
	}
	site, name := "https://nodejs.org/dist/v"+version+"/", "node-v"+version+"-"+goos+"-"+cpu
	var out []InstallCommand
	for _, c := range []string{
		download + "O " + site + "SHASUMS256.txt",
		download + "O " + site + name + ".tar.gz",
		"grep ' " + name + ".tar.gz$' SHASUMS256.txt | " + sum + " -c -",
		"mkdir -p ~/.local/bin && tar -xzo -f " + name + ".tar.gz -C ~/.local",
		"ln -sf ../" + name + "/bin/node ../" + name + "/bin/npm ../" + name + "/bin/npx ~/.local/bin/",
	} {
		out = append(out, InstallCommand{Tools: []string{"node"}, Command: c})
	}
	return out
}

// InstallStartScript makes InstallDir, empty, for an install about to start.
func InstallStartScript() string {
	return `d="$HOME/` + InstallDir + `"; rm -rf "$d" && umask 077 && mkdir -p "$d"` + "\n"
}

// InstallEndScript removes InstallDir.
func InstallEndScript() string { return `rm -rf "$HOME/` + InstallDir + `"` + "\n" }

// InstallScript runs one command of an install in InstallDir on the worker, over its connection with no terminal (Cmd):
// the command's output, both kinds, is the script's, and so is its exit code, but for 255, which is ssh's own and comes
// out as 1. The command reads nothing. It runs in a process group of its own, and once the script's own input ends
// (Cancel, or a connection that dropped) the whole group is ended, politely and then not.
func InstallScript(command string) string {
	return `cd "$HOME/` + InstallDir + `" || exit 1
c=` + shellQuote(command) + `
exec 3<&0 2>&1
if command -v setsid >/dev/null 2>&1; then
	setsid /bin/sh -c "$c" </dev/null 3<&- &
else
	set -m
	/bin/sh -c "$c" </dev/null 3<&- &
fi
pid=$!
(while IFS= read -r l <&3; do :; done; kill -s TERM -- "-$pid"; sleep 2; kill -s KILL -- "-$pid") >/dev/null 2>&1 &
watch=$!
wait "$pid"
rc=$?
exec 3<&-
kill -s KILL -- "-$pid" 2>/dev/null
kill "$watch" 2>/dev/null
[ "$rc" -ne 255 ] || rc=1
exit "$rc"
`
}
