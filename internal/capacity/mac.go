package capacity

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/nodejs"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Mac is what stands in for a worker's alias when the machine tested is the Mac itself: a test there runs the same scripts in the same rounds, with the same guard and
// record, but as local commands (Local). Its processes don't end with code-factory's as a connection's do: the guard,
// which is in a process group of its own, sees its input end, and Recover cleans up when the guard was killed too.
const Mac = ""

// Local is how the Mac is tested.
type Local struct {
	// Env is what the workload runs with, a job's own environment (sessions.CleanEnv).
	Env []string
	// CPUs is how many it has.
	CPUs int
	// Memory reads its memory (resources.System.Machine).
	Memory func(ctx context.Context) (resources.Reading, error)

	mu   sync.Mutex
	node string // the node the last check found, which the workload runs on
}

const toolsLimit = 20 * time.Second // for Node and git to say their versions

// name is the worker as a message or the log names it.
func name(worker string) string {
	if worker == Mac {
		return "the Mac"
	}
	return worker
}

func couldntStart(worker string) string {
	if worker == Mac {
		return "it couldn't be started"
	}
	return "ssh couldn't be started"
}

// leastAvailable is the part of the worker's memory a test leaves available.
func leastAvailable(worker string) float64 {
	if worker == Mac {
		return MacLeastAvailable
	}
	return LeastAvailable
}

func (m *Manager) cmd(ctx context.Context, worker, script string) *exec.Cmd {
	if worker == Mac {
		return m.Local.cmd(ctx, script)
	}
	return m.Cmd(ctx, worker, script, false)
}

func (m *Manager) read(ctx context.Context, worker string) (resources.Reading, error) {
	if worker == Mac {
		return m.Local.Memory(ctx)
	}
	return m.Read(ctx, worker)
}

func (m *Manager) check(ctx context.Context, worker string) (Machine, error) {
	if worker == Mac {
		if m.Local == nil {
			return Machine{}, errors.New("this Code Factory doesn't test the Mac")
		}
		return m.Local.check(ctx)
	}
	return m.Check(ctx, worker)
}

func (l *Local) cmd(ctx context.Context, script string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
	cmd.Env = l.Env
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.node != "" {
		cmd.Env = append(slices.Clone(l.Env), "CODE_FACTORY_NODE="+l.node)
	}
	return cmd
}

// gitScript prints "git " and its version when git is there, or nothing after its name when it doesn't run: macOS has a
// git that only says to install the developer tools.
const gitScript = `command -v git >/dev/null 2>&1 || exit 0
v=$(git --version 2>/dev/null) || v=
echo "git $v"
`

// check says what the Mac has, or why it can't be tested: it lacks the Node or git the workload runs with, or its memory
// can't be read. The Node is found as a job's session finds the one for the plugin's scripts (nodejs.ForScripts).
func (l *Local) check(ctx context.Context) (Machine, error) {
	ctx, cancel := context.WithTimeout(ctx, toolsLimit)
	defer cancel()
	n := nodejs.ForScripts(ctx, l.Env, "")
	l.mu.Lock()
	l.node = n.Path
	l.mu.Unlock()
	look := l.cmd(ctx, gitScript)
	look.WaitDelay = time.Second // a tool that hangs outlives its shell, and would hold the output open
	out, err := look.Output()
	if err != nil {
		return Machine{}, errors.New("the Mac's git couldn't be looked for: " + err.Error())
	}
	git, hasGit := strings.CutPrefix(string(out), "git ")
	git = strings.TrimSpace(git)
	hasNode := n.Path != ""
	node, badNode := workers.NodeProblem(hasNode, n.Version)
	switch {
	case badNode && !hasNode && !hasGit:
		return Machine{}, errors.New("the Mac has no Node, which the test runs with, and no git: install Node " + node.Need + " or later, and git")
	case badNode && !hasNode:
		return Machine{}, errors.New("the Mac has no Node, which the test runs with: install Node " + node.Need + " or later")
	case badNode && node.Broken:
		return Machine{}, errors.New("the Node on the Mac doesn't run, and the test needs it: install Node " + node.Need + " or later")
	case badNode:
		return Machine{}, errors.New("the Node on the Mac is too old for the test (" + node.Found + ", and it needs " + node.Need + "): update it")
	case !hasGit:
		return Machine{}, errors.New("the Mac has no git, which the test runs: install it")
	case git == "":
		return Machine{}, errors.New("the git on the Mac doesn't run, and the test needs it: run xcode-select --install in a terminal")
	}
	r, err := l.Memory(ctx)
	if err == nil && r.MemoryTotal <= 0 {
		err = errors.New("it has no total")
	}
	if err != nil {
		return Machine{}, errors.New("the Mac's memory couldn't be read, and the test needs to: " + err.Error())
	}
	return Machine{CPUs: l.CPUs, Memory: r.MemoryTotal, Mac: true}, nil
}
