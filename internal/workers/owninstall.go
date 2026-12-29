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
			out[t] = ownInstall{command, append(own.repos, n.Repo)}
		}
	}
	return out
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

// ownTools are the repos' tools the check found missing, or for Go too old, that the operator gave a command for.
func (r *Readiness) ownTools() []repoTool {
	tools := r.repoTools()
	for _, p := range r.Problems {
		if p.Kind == ProblemRepoGo {
			tools = append(tools, repoTool{"go", p.Repos})
		}
	}
	return slices.DeleteFunc(tools, func(t repoTool) bool { return !r.ownInstalled(t.name) })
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
			sudo := sudoWord.MatchString(own.command)
			i, out = len(out), append(out, InstallCommand{Command: own.command, Sudo: sudo, ByOperator: sudo && !r.system.root && !r.system.sudo})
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
