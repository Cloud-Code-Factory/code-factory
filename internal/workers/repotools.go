package workers

import (
	"go/version"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The part of an install plan for the repos' own tools (RepoTools): Go, at the version their go.mod files ask for, and
// the common packages below. Both a repo's go.mod and its list are input: no version but one goPattern matches goes into
// a command, and no name but one listed here does. Any other name is left to the operator, never guessed at.

// commonPackage is the package that has a command, by package manager; "" where none does, as the package's command has
// another name there or the system has its own.
type commonPackage struct{ apt, dnf, brew string }

// commonPackages are the repo tools Code Factory knows how to install, by command, beside Go. Homebrew's make and gcc
// install as gmake and gcc-<version>: a Mac's come with Apple's command line tools, which only the operator can install.
var commonPackages = map[string]commonPackage{
	"cmake":      {"cmake", "cmake", "cmake"},
	"curl":       {"curl", "curl", "curl"},
	"g++":        {"g++", "gcc-c++", ""},
	"gcc":        {"gcc", "gcc", ""},
	"git-lfs":    {"git-lfs", "git-lfs", "git-lfs"},
	"jq":         {"jq", "jq", "jq"},
	"make":       {"make", "make", ""},
	"ninja":      {"ninja-build", "ninja-build", "ninja"},
	"pip3":       {"python3-pip", "python3-pip", "python3"},
	"pkg-config": {"pkg-config", "pkgconf-pkg-config", "pkgconf"},
	"psql":       {"postgresql-client", "postgresql", ""},
	"python3":    {"python3", "python3", "python3"},
	"rg":         {"ripgrep", "ripgrep", "ripgrep"},
	"rsync":      {"rsync", "rsync", "rsync"},
	"shellcheck": {"shellcheck", "ShellCheck", "shellcheck"},
	"sqlite3":    {"sqlite3", "sqlite", ""},
	"tree":       {"tree", "tree", "tree"},
	"unzip":      {"unzip", "unzip", ""},
	"wget":       {"wget", "wget", "wget"},
	"xz":         {"xz-utils", "xz", "xz"},
	"zip":        {"zip", "zip", ""},
	"zstd":       {"zstd", "zstd", "zstd"},
}

// of is the package's name for a package manager; "" when it has none.
func (p commonPackage) of(manager string) string {
	switch manager {
	case "apt":
		return p.apt
	case "dnf":
		return p.dnf
	case "brew":
		return p.brew
	}
	return ""
}

const (
	// defaultGo is the Go installed when no repo that needs it has a version that can be read: a test keeps it at least
	// this repo's own.
	defaultGo = "1.27.5"
	// oldestGo is the oldest Go installed, for a go.mod that asks for less: the first with a build for every OS and CPU a
	// worker may have. A newer Go builds what an older one did.
	oldestGo = "1.16"
	// goDownloads has Go's builds, each beside a file with its SHA-256: where go.dev/dl sends a download.
	goDownloads = "https://dl.google.com/go/"
)

// goPattern is all a Go version may be: 1.25, 1.25.3 or 1.26rc1.
var (
	goPattern = regexp.MustCompile(`^1\.(0|[1-9][0-9]{0,2})(\.(0|[1-9][0-9]{0,2})|(rc|beta)[1-9][0-9]?)?$`)
	goFound   = regexp.MustCompile(`(?:^| )go(1\.[0-9]{1,3}(?:\.[0-9]{1,3}|(?:rc|beta)[0-9]{1,2})?)`)
)

// goRelease is the release v names, as Go's downloads do: since 1.21 the first of a line is 1.21.0, and before it 1.20.
// "" when v isn't a version.
func goRelease(v string) string {
	m := goPattern.FindStringSubmatch(v)
	if m == nil {
		return ""
	}
	switch minor, _ := strconv.Atoi(m[1]); {
	case minor >= 21 && m[2] == "":
		return v + ".0"
	case minor < 21 && m[2] == ".0":
		return strings.TrimSuffix(v, ".0")
	}
	return v
}

func goOlder(a, b string) bool { return version.Compare("go"+a, "go"+b) < 0 }

// goModVersion is the Go release the go.mod in folder asks for: its go line, or its toolchain line when that is newer.
// "" when there is none that can be read.
func goModVersion(folder string) string {
	path := filepath.Join(folder, "go.mod")
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return ""
	}
	return parseGoMod(string(b))
}

// parseGoMod is the Go release the go.mod with this text asks for; "" when none.
func parseGoMod(mod string) string {
	asked, toolchain, block := "", "", false
	for line := range strings.Lines(mod) {
		line, _, _ = strings.Cut(line, "//")
		words := strings.Fields(line)
		switch {
		case len(words) == 0:
		case block:
			block = words[0] != ")"
		case words[len(words)-1] == "(":
			block = true
		case len(words) == 2 && words[0] == "go":
			asked = goRelease(words[1])
		case len(words) == 2 && words[0] == "toolchain":
			if v, ok := strings.CutPrefix(words[1], "go"); ok {
				toolchain = goRelease(v)
			}
		}
	}
	if asked == "" || toolchain != "" && goOlder(asked, toolchain) {
		return toolchain
	}
	return asked
}

// goOf is the Go that will do for every one of needs that lists go: the highest version asked for, or, when none could be
// read, defaultGo. nil when none lists it.
func goOf(needs []RepoTools) *InstallGo {
	var g InstallGo
	listed := false
	for _, n := range needs {
		if !slices.Contains(n.Tools, "go") {
			continue
		}
		listed = true
		v := goRelease(n.Go)
		switch {
		case v == "":
			g.Unread = append(g.Unread, n.Repo)
		case g.Version == "" || goOlder(g.Version, v):
			g.Version, g.Repos = v, []string{n.Repo}
		case g.Version == v:
			g.Repos = append(g.Repos, n.Repo)
		}
	}
	switch {
	case !listed:
		return nil
	case g.Version == "":
		g.Version = defaultGo
	case goOlder(g.Version, oldestGo):
		g.Version = oldestGo
	}
	return &g
}

// readGo notes which Go the repos need, and warns when the one there, which said is, is older than some ask for. One
// whose version can't be told is left alone. It holds no job back: since 1.21 Go fetches the version a go.mod asks for
// itself, unless it is set not to.
func (r *Readiness) readGo(alias, is string, needs []RepoTools) {
	r.goNeed = goOf(needs)
	m := goFound.FindStringSubmatch(is)
	if r.goNeed == nil || m == nil || !r.Tools["go"] {
		return
	}
	found := goRelease(m[1])
	if found == "" {
		return
	}
	var repos []string
	for _, n := range needs {
		if v := goRelease(n.Go); v != "" && slices.Contains(n.Tools, "go") && goOlder(found, v) {
			repos = append(repos, n.Repo)
		}
	}
	if len(repos) > 0 {
		need := r.goNeed.Version
		r.add(Problem{Kind: ProblemRepoGo, Repos: repos, Need: need, Found: found,
			Text: "Go on " + alias + " is " + found + ", and the go.mod of " + strings.Join(repos, ", ") + " asks for " + need + ": builds there may fail"})
	}
}

// installGo are the commands that put this Go under ~/.local, as installNode does Node.
func installGo(release, goos, arch string) []InstallCommand {
	name := "go" + release + "." + goos + "-" + arch
	tar := name + ".tar.gz"
	var out []InstallCommand
	for _, c := range []string{
		download + "O " + goDownloads + tar + ".sha256",
		download + "O " + goDownloads + tar,
		`echo "$(cat ` + tar + `.sha256)  ` + tar + `" | ` + sha256Sum(goos) + " -c -",
		"mkdir -p ~/.local/bin ~/.local/" + name + " && tar -xzo -f " + tar + " -C ~/.local/" + name + " --strip-components=1",
		"ln -sf ../" + name + "/bin/go ../" + name + "/bin/gofmt ~/.local/bin/",
	} {
		out = append(out, InstallCommand{Tools: []string{"go"}, Command: c})
	}
	return out
}

// linkGofmt puts the gofmt of the Go that is there beside the other tools: every Go comes with one, but where it was
// unpacked by hand often only its go was linked onto the PATH. ls says which file isn't there, should it have none.
const linkGofmt = `f="$(GOTOOLCHAIN=local go env GOROOT)/bin/gofmt" && ls "$f" && mkdir -p ~/.local/bin && ln -sf "$f" ~/.local/bin/gofmt`

// repoTool is a command repos need that isn't there.
type repoTool struct {
	name  string
	repos []string
}

// repoTools are the repos' tools r found missing, each once, in the order found.
func (r *Readiness) repoTools() []repoTool {
	var out []repoTool
	for _, p := range r.Problems {
		if p.Kind != ProblemRepoTools {
			continue
		}
		for _, t := range p.Tools {
			i := slices.IndexFunc(out, func(o repoTool) bool { return o.name == t })
			if i < 0 {
				i, out = len(out), append(out, repoTool{name: t})
			}
			for _, repo := range p.Repos {
				if !slices.Contains(out[i].repos, repo) {
					out[i].repos = append(out[i].repos, repo)
				}
			}
		}
	}
	return out
}

// ToolsMissing are the tools r found missing, or for Node and Go too old: what an install may have been for.
func (r *Readiness) ToolsMissing() []string {
	var out []string
	for _, p := range r.Problems {
		switch p.Kind {
		case ProblemTool, ProblemRepoTools:
			out = union(out, p.Tools)
		case ProblemNode:
			out = union(out, []string{"node"})
		case ProblemRepoGo:
			out = union(out, []string{"go"})
		}
	}
	return out
}

// installRepoTools are the commands for tools, none of which another part of the plan installs: the packages of those in
// commonPackages, as one, and one with no command, the operator's, for each other. refreshed says the plan has read
// anew already which packages there are.
func (s system) installRepoTools(goos string, tools []repoTool, refreshed bool) []InstallCommand {
	manager := s.manager
	if manager == "" && goos == "darwin" {
		manager = "brew" // shown to the operator, with where to get it
	}
	var known, repos []string
	var out []InstallCommand
	for _, t := range tools {
		if commonPackages[t.name].of(manager) == "" {
			out = append(out, InstallCommand{Tools: []string{t.name}, Repos: t.repos, ByOperator: true})
			continue
		}
		known = append(known, t.name)
		for _, r := range t.repos {
			if !slices.Contains(repos, r) {
				repos = append(repos, r)
			}
		}
	}
	if len(known) == 0 {
		return out
	}
	cmds := s.installPackages(goos, known, refreshed)
	for i := range cmds {
		cmds[i].Repos = repos
	}
	return append(cmds, out...)
}
