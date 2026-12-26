package capacity

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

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
	return cmd
}

// toolsScript prints a line for each of node and git that is there, and then its version, or nothing after its name when
// it doesn't run: macOS has a git that only says to install the developer tools.
const toolsScript = `for t in node git; do
	command -v "$t" >/dev/null 2>&1 || continue
	v=$("$t" --version 2>/dev/null) || v=
	echo "$t $v"
done
`

// check says what the Mac has, or why it can't be tested: it lacks the Node or git the workload runs with, or its memory
// can't be read.
func (l *Local) check(ctx context.Context) (Machine, error) {
	ctx, cancel := context.WithTimeout(ctx, toolsLimit)
	defer cancel()
	look := l.cmd(ctx, toolsScript)
	look.WaitDelay = time.Second // a tool that hangs outlives its shell, and would hold the output open
	out, err := look.Output()
	if err != nil {
		return Machine{}, errors.New("the Mac's Node and git couldn't be looked for: " + err.Error())
	}
	found := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if tool, version, ok := strings.Cut(line, " "); ok && (tool == "node" || tool == "git") {
			found[tool] = strings.TrimSpace(version)
		}
	}
	version, hasNode := found["node"]
	git, hasGit := found["git"]
	node, badNode := workers.NodeProblem(hasNode, version)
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
