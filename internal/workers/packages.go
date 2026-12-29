package workers

import (
	"slices"
	"strings"
)

// The part of an install plan that goes through the worker's package manager: apt or dnf on Linux, as root, and Homebrew
// on macOS, never as root. A command that needs root runs with sudo -n, which fails rather than ask for a password. When
// it would ask, and with no package manager known here, the packages are the operator's to install.

// system is how packages can be installed on a worker: whether its user is root, as every check reads, and the rest as one
// that found a package missing does (systemProbe).
type system struct {
	manager string // apt, dnf or brew; "" none of them
	// runs says its commands can be run with nobody there to answer: sudo asks for no password, or Homebrew's folder is
	// the user's own.
	runs bool
	root bool // the user is root itself: no sudo
	sudo bool // sudo asks for no password; on macOS read only when an own install command uses it (sudoProbe)
}

// systemProbe prints how packages can be installed on the worker, one fact a line, for readSystem. It is its own script,
// run only when a package is missing: a sudo that is refused is logged on the worker, and may be mailed to its owner.
const systemProbe = `if [ "$(uname -s)" = Darwin ]; then
	if b=$(command -v brew); then echo "manager brew"; [ -w "${b%/*}" ] && echo runs; fi
else
	if command -v apt-get >/dev/null 2>&1; then echo "manager apt"; elif command -v dnf >/dev/null 2>&1; then echo "manager dnf"; fi
	sudo -n true </dev/null >/dev/null 2>&1 && echo runs
fi
exit 0
`

// sudoProbe prints whether sudo asks for no password, on macOS, where systemProbe doesn't try it. It goes before systemProbe,
// which exits.
const sudoProbe = "sudo -n true </dev/null >/dev/null 2>&1 && echo sudo\n"

// readSystem is what systemProbe and sudoProbe printed on a worker of this OS, whose user is root or not.
func readSystem(goos string, root bool, out []byte) system {
	s := system{root: root}
	for line := range strings.Lines(string(out)) {
		switch strings.TrimSpace(line) {
		case "runs":
			s.runs = true
			s.sudo = s.sudo || goos != "darwin"
		case "sudo":
			s.sudo = true
		case "manager apt", "manager dnf", "manager brew":
			s.manager = strings.TrimPrefix(strings.TrimSpace(line), "manager ")
		}
	}
	// Root needs no sudo, but Homebrew refuses to run as root.
	s.runs = s.manager != "" && (s.runs && !s.root || s.root && goos != "darwin")
	return s
}

// managerOf is the package manager systemProbe would name, of the commands a machine with this OS has.
func managerOf(goos string, has map[string]bool) string {
	switch {
	case goos == "darwin" && has["brew"]:
		return "brew"
	case goos == "linux" && has["apt-get"]:
		return "apt"
	case goos == "linux" && has["dnf"]:
		return "dnf"
	}
	return ""
}

// packageManager is how one package manager is told to do things.
type packageManager struct {
	root     bool              // it runs as root
	refresh  string            // reads anew which packages there are; "" it does so itself
	install  string            // installs the packages named after it, asking nothing
	byHand   string            // the same, for the operator
	packages map[string]string // what it calls a package that is no repo tool (commonPackages), where that isn't the name used here
	has      string            // succeeds when its repositories have the package named after it; needs no root
	// repository are the commands that add r, from its file in the install's folder; as is what runs one as root.
	repository func(r repository, as string) string
}

var packageManagers = map[string]packageManager{
	"apt": {root: true, refresh: "apt-get update", install: "env DEBIAN_FRONTEND=noninteractive apt-get install -y", byHand: "apt-get install -y",
		packages: map[string]string{"libatomic": "libatomic1"},
		has:      "apt-cache show %s >/dev/null 2>&1",
		repository: func(r repository, as string) string {
			key := "/etc/apt/keyrings/" + r.keyring
			if r.keyring == "" {
				key += fileOf(r.aptKey)
			}
			// One apt can't read, such as Docker's for a release it has no packages for yet, is taken out again: with it there
			// every later apt-get update on the machine fails.
			list := "/etc/apt/sources.list.d/" + r.name + ".list"
			return as + "install -D -m 644 " + fileOf(r.aptKey) + " " + key +
				` && echo "deb [arch=$(dpkg --print-architecture) signed-by=` + key + "] " + r.apt + `" | ` + as + "tee " + list +
				" && " + as + "apt-get update || { " + as + "rm -f " + list + "; false; }"
		}},
	"dnf": {root: true, install: "dnf install -y", byHand: "dnf install -y",
		has: "dnf -yq repoquery %s 2>/dev/null | grep -q .",
		repository: func(r repository, as string) string {
			// As for apt: one dnf can't read would fail every later dnf command, where a repository may not be skipped.
			file := "/etc/yum.repos.d/" + fileOf(r.dnf)
			return as + "install -m 644 " + fileOf(r.dnf) + " " + file + " && " + as + "dnf -yq makecache || { " + as + "rm -f " + file + "; false; }"
		}},
	"brew": {install: "brew install", byHand: "brew install"},
}

// called is what the package manager, named manager, calls the packages of names.
func (m packageManager) called(manager string, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		if out[i] = m.packages[n]; out[i] == "" {
			out[i] = commonPackages[n].of(manager)
		}
		if out[i] == "" {
			out[i] = n
		}
	}
	return out
}

// repository is a publisher's own package repository, for apt and for dnf.
type repository struct {
	name   string // of its file in apt's sources
	aptKey string // the URL of the key its packages are signed with
	// keyring is the key's file name in apt's keyrings, where the URL's own won't do: apt reads a key as text only from
	// an .asc file.
	keyring string
	apt     string // its address, suite and component, as apt's sources have them: in double quotes in a shell command
	dnf     string // the URL of its .repo file, which names its key
	guide   string // the publisher's own install guide
}

// ghRepository is GitHub CLI's, with the file names its own guide gives. packageRepositories are the packages not every
// distro has, each with the repository added for one that doesn't.
var (
	ghRepository = repository{name: "github-cli", aptKey: "https://cli.github.com/packages/githubcli-archive-keyring.gpg",
		apt: "https://cli.github.com/packages stable main", dnf: "https://cli.github.com/packages/rpm/gh-cli.repo",
		guide: "https://github.com/cli/cli/blob/trunk/docs/install_linux.md"}
	packageRepositories = map[string]repository{"gh": ghRepository}
)

func fileOf(url string) string { return url[strings.LastIndexByte(url, '/')+1:] }

// addsRepository says whether installing one of names may first download a repository's key or file.
func (s system) addsRepository(names []string) bool {
	return packageManagers[s.manager].repository != nil && slices.ContainsFunc(names, func(n string) bool { _, ok := packageRepositories[n]; return ok })
}

// installPackages are the commands that install these on a worker with this OS, those with a repository of their own
// last. The operator's are one command for what the distro has, and one for each of the others. refreshed says the plan
// has read anew already which packages there are.
func (s system) installPackages(goos string, names []string, refreshed bool) []InstallCommand {
	m, known := packageManagers[s.manager]
	if !known {
		c := InstallCommand{Tools: names, ByOperator: true}
		if goos == "darwin" {
			c.Command, c.Guide = "brew install "+strings.Join(packageManagers["brew"].called("brew", names), " "), "https://brew.sh"
		}
		return []InstallCommand{c}
	}
	var plain, own []string
	for _, n := range names {
		if _, ok := packageRepositories[n]; ok && m.repository != nil {
			own = append(own, n)
		} else {
			plain = append(plain, n)
		}
	}
	var out []InstallCommand
	refresh := m.refresh != "" && !refreshed
	add := func(names []string, r *repository) {
		out = append(out, s.packages(m, names, r, refresh)...)
		refresh = false
	}
	if len(plain) > 0 {
		add(plain, nil)
	}
	for _, n := range own {
		r := packageRepositories[n]
		add([]string{n}, &r)
	}
	return out
}

// packages are the commands that install names, from the repository r when it is given and the distro's own have no
// package of the first one's name. The operator's are one command to copy.
func (s system) packages(m packageManager, names []string, r *repository, refresh bool) []InstallCommand {
	out := s.packageCommands(m, names, r, refresh)
	if s.runs {
		return out
	}
	c := oneCommand(out, r != nil)
	if r != nil {
		c.Guide = r.guide
	}
	return []InstallCommand{c}
}

// as is what goes before a command that runs as root: nothing when it is root's anyway, and for a command Code Factory
// runs, a sudo that can't ask.
func (s system) as() string {
	switch {
	case s.root:
		return ""
	case s.runs:
		return "sudo -n "
	}
	return "sudo "
}

// packageCommands are packages' commands, one by one. Whether the distro's own repositories have a package is only known
// once their lists are read, so there are commands for both: r's key or file is downloaded only if it is needed, and what
// adds r does nothing without that file.
func (s system) packageCommands(m packageManager, names []string, r *repository, refresh bool) []InstallCommand {
	as, install := "", m.install
	if m.root {
		as = s.as()
	}
	if !s.runs {
		install = m.byHand
	}
	called := m.called(s.manager, names)
	var out []InstallCommand
	add := func(root bool, command string) {
		out = append(out, InstallCommand{Tools: names, Command: command, Sudo: root && as != ""})
	}
	if refresh {
		add(m.root, as+m.refresh)
	}
	if r != nil {
		url := r.aptKey
		if s.manager == "dnf" {
			url = r.dnf
		}
		add(false, strings.Replace(m.has, "%s", called[0], 1)+" || "+download+"O "+url)
		add(m.root, "[ ! -f "+fileOf(url)+" ] || { "+m.repository(*r, as)+"; }")
	}
	add(m.root, as+install+" "+strings.Join(called, " "))
	return out
}

// oneCommand is cmds, all for the same tools, as one for the operator to copy; inFolder: in a new folder of its own, for
// what they download.
func oneCommand(cmds []InstallCommand, inFolder bool) InstallCommand {
	one := InstallCommand{Tools: cmds[0].Tools, ByOperator: true}
	parts := make([]string, len(cmds))
	for i, c := range cmds {
		if parts[i] = c.Command; strings.Contains(c.Command, " || ") || strings.Contains(c.Command, "; ") {
			parts[i] = "{ " + c.Command + "; }"
		}
		one.Sudo = one.Sudo || c.Sudo
	}
	if one.Command = strings.Join(parts, " && "); inFolder {
		one.Command = `(cd "$(mktemp -d)" && ` + one.Command + ")"
	}
	return one
}
