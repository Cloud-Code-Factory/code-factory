package machine

// The Node of a Claude session on the Mac: a job's own commands run on the version its repo's .nvmrc asks for, and
// code-factory's scripts on one new enough for them (internal/nodejs). A worker's session has the first on its PATH for
// both, as its readiness check asks.

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/nodejs"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
)

const (
	// scriptsNodeVar is the node the plugin's scripts run on (its needs-node.sh), found as the session opens: the first
	// new enough, or with none the first there, for the NEEDS NODE line to name.
	scriptsNodeVar = "CODE_FACTORY_NODE"
	// repoNodeVar is the folder of the node, npm and npx a repo's .nvmrc asks for, which the plugin's repo-node.sh puts
	// first on PATH.
	repoNodeVar = "CODE_FACTORY_REPO_NODE"
	// bashEnvVar names a file Claude Code's Bash tool sources before each command, after what it keeps of the user's own
	// shell startup files. PATH alone isn't enough: a startup file can define node as a function that loads nvm's
	// default, and when Claude Code can't read them it runs each command in a login shell, which sets PATH again.
	bashEnvVar = "CLAUDE_ENV_FILE"
)

// withNode is a Claude session's environment env with its Nodes set, the claude to run, and what to know about the
// repo's Node ("" nothing). Only a job's session, in dir, reads the repo's .nvmrc.
func (m mac) withNode(ctx context.Context, env []string, kind Kind, dir string) (_ []string, claude, notice string) {
	claude = m.claude
	env = without(env, scriptsNodeVar, repoNodeVar)
	if n := nodejs.ForScripts(ctx, env, dir); n.Path != "" {
		env = append(env, scriptsNodeVar+"="+n.Path)
	}
	if kind != Job {
		return env, claude, ""
	}
	bin, notice := nodejs.ForRepo(dir, env)
	if bin == "" {
		return env, claude, notice
	}
	// The claude the operator has, not another one installed beside the repo's Node.
	if p, err := sessions.LookPath(claude, env); err == nil {
		claude = p
	}
	// What claude starts without the Bash tool (hooks, MCP servers) gets the repo's Node by PATH. A claude that is itself
	// a script for Node keeps the default one, as it may not run on the repo's.
	if !nodeScript(claude) {
		path := ""
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "PATH="); ok {
				path = v
			}
		}
		env = append(without(env, "PATH"), "PATH="+bin+string(filepath.ListSeparator)+path)
	}
	return append(env, repoNodeVar+"="+bin, bashEnvVar+"="+filepath.Join(m.plugin, "scripts", "repo-node.sh")), claude, ""
}

// nodeScript says whether the program at p is a script that node runs.
func nodeScript(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	line, _ := bufio.NewReader(io.LimitReader(f, 256)).ReadString('\n')
	return strings.HasPrefix(line, "#!") && strings.Contains(line, "node")
}

// without is env without the variables names.
func without(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, k)
	})
}
