package workers

import (
	"regexp"
	"slices"
)

// The part of an install plan for the operator's own install commands (config.Repo.WorkerToolInstalls), given on the Mac in
// a repo's settings. Each goes in as it was written. It wins over the built-in one, for a common package and for Go, and
// where repos give different ones for a tool nothing is run for it, the built-in one included.

// ownInstall is the operator's own install command for a tool.
type ownInstall struct {
	command string   // "" when repos give different ones
	repos   []string // those that give one
	given   []string // what each of repos gives
}

// installsOf are the install commands needs give, by tool.
func installsOf(needs []RepoTools) map[string]ownInstall {
	out := map[string]ownInstall{}
	for _, n := range needs {
		for _, t := range toolsOf([]RepoTools{n}) {
			command := n.Installs[t]
			if command == "" {
				continue
			}
			own, given := out[t]
			if given && own.command != command {
				command = ""
			}
			out[t] = ownInstall{command, append(own.repos, n.Repo), append(own.given, n.Installs[t])}
		}
	}
	return out
}

// without says what the plan would have for the tool if repo gave no command: the one the other repos give, or, where they
// give different ones, none, and those repos.
func (o ownInstall) without(repo string) (command string, differ []string) {
	var repos []string
	same := true
	for i, r := range o.repos {
		if r == repo {
			continue
		}
		same = same && (command == "" || o.given[i] == command)
		command, repos = o.given[i], append(repos, r)
	}
	if !same {
		return "", repos
	}
	return command, nil
}

// ownInstalled says whether the operator gave a command for the tool, or different ones.
func (r *Readiness) ownInstalled(tool string) bool { _, ok := r.installs[tool]; return ok }

// sudoWord is sudo as a word of a command, its path too. A sudo in a script the command downloads isn't looked for.
var sudoWord = regexp.MustCompile(`(^|[^\w-])sudo($|[^\w-])`)

// lacksOwnSudo says whether an own command for something the check found missing uses sudo, so that it matters whether sudo
// would ask for a password.
func (r *Readiness) lacksOwnSudo() bool {
	return !r.system.root && slices.ContainsFunc(r.ownTools(), func(t repoTool) bool { return sudoWord.MatchString(r.installs[t.name].command) })
}

// leftToOperator says whether tool, which has an own command or different ones, is the operator's to install: repos give
// different ones, or sudo would ask for a password.
func (r *Readiness) leftToOperator(tool string) bool {
	command := r.installs[tool].command
	return command == "" || sudoWord.MatchString(command) && !r.system.root && !r.system.sudo
}

// sameCommand splits tools, which ownTools has, into tool with those that have the same command, and the rest.
func (r *Readiness) sameCommand(tools []repoTool, tool string) (same, rest []repoTool) {
	command := r.installs[tool].command
	for _, t := range tools {
		if t.name == tool || command != "" && r.installs[t.name].command == command {
			same = append(same, t)
		} else {
			rest = append(rest, t)
		}
	}
	return same, rest
}

// ownTools are the repos' tools the check found missing, or for Go too old, that the operator gave a command for. Go is
// first: another's command may use it (go install).
func (r *Readiness) ownTools() []repoTool {
	tools := r.repoTools()
	for _, p := range r.Problems {
		if p.Kind == ProblemRepoGo {
			tools = append(tools, repoTool{"go", p.Repos})
		}
	}
	tools = slices.DeleteFunc(tools, func(t repoTool) bool { return !r.ownInstalled(t.name) })
	slices.SortStableFunc(tools, func(a, b repoTool) int {
		switch {
		case a.name == "go" && b.name != "go":
			return -1
		case b.name == "go" && a.name != "go":
			return 1
		}
		return 0
	})
	return tools
}

// installOwn are the commands for tools, which ownTools has: one for all the tools that have the same, and one with no
// command, the operator's, for each that repos give different ones for. One whose sudo would ask for a password is the
// operator's too.
func (r *Readiness) installOwn(tools []repoTool) []InstallCommand {
	var out []InstallCommand
	for _, t := range tools {
		own := r.installs[t.name]
		if own.command == "" {
			out = append(out, InstallCommand{Tools: []string{t.name}, Repos: t.repos, Differ: own.repos, ByOperator: true})
			continue
		}
		i := slices.IndexFunc(out, func(c InstallCommand) bool { return c.Command == own.command })
		if i < 0 {
			i, out = len(out), append(out, InstallCommand{Command: own.command, Sudo: sudoWord.MatchString(own.command), ByOperator: r.leftToOperator(t.name)})
		}
		c := &out[i]
		c.Tools = append(c.Tools, t.name)
		c.Repos, c.Own = union(c.Repos, t.repos), union(c.Own, own.repos)
	}
	return out
}

// union is a, with what of b it lacks after it; a is left as it is.
func union(a, b []string) []string {
	a = slices.Clone(a)
	for _, s := range b {
		if !slices.Contains(a, s) {
			a = append(a, s)
		}
	}
	return a
}
