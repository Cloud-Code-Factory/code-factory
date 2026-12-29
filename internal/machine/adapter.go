package machine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// adapter is Machine's inner seam: what a machine can do. It has exactly two adapters, the Mac (mac) and a worker
// (worker), and the contract test runs the same cases against both.
type adapter interface {
	// run runs script with /bin/sh on the machine, with stdin as its input, as one round trip, and returns what it
	// printed. A script that fails is an error with its exit status and what it said on stderr; a machine that
	// doesn't answer is ErrUnreachable.
	run(ctx context.Context, script string, stdin io.Reader) ([]byte, error)
	// read reads a bounded part of each file asked for, in one round trip (read): the Mac reads its files natively,
	// with no shell.
	read(ctx context.Context, parts []part) ([]got, error)
	// folders are the machine's folders, absolute.
	folders(ctx context.Context) (Folders, error)
	// own is code-factory's own folder on the machine, as an sh expression.
	own() string
	// repo describes the repo on the machine.
	repo(r config.Repo) repoPrep
	// fetch fetches origin's default branch, and branch ("" none), into the repo's checkout before a worktree is made
	// there, on a machine whose repoPrep doesn't. An error is a fetch that failed or hit its time limit: without a
	// branch the worktree is still made, from what was last fetched.
	fetch(ctx context.Context, repo repoPrep, branch string) error
	// name is the machine's name in a message, and on is " on <it>" for a worker, nothing for the Mac.
	name() string
	on() string
	// tmux is the machine's tmux, with its server, as sh words to put arguments after.
	tmux() string
	// remote says whether the machine is reached over a connection that may drop without a word, so a step on it
	// gets a deadline.
	remote() bool
	// spooled says how hooks are delivered: appended to a spool file the Mac collects (Collect), or, when false,
	// posted to the hook listener by the job's token.
	spooled() bool
	// due says whether to try the machine now: false while it is known to be down and not yet due another try.
	due() bool
	// answered notes that the machine answered, though a run on it ended in ErrUnreachable: its deadline passed
	// during a step that had already got through (End's worktree removal).
	answered()
	// gate is the gate before a start (Begin), and what it found that the start needs.
	gate(ctx context.Context, w What) (gated, error)
	// starting asks for the machine for a start (uses.Uses.Begin), and returns what gives it back.
	starting(kind uses.Kind) (done func(), err error)
	// open opens s's window (Start.Open).
	open(ctx context.Context, s *Start, o Opening) (Opened, error)
}

// Folders are a machine's folders.
type Folders struct {
	Own string // code-factory's own folder
}

// repoPrep is a repo on a machine, as sh: where its checkout is (an expression), what to run before a worktree is
// made there (lines, with $d the checkout), and which commit to branch from (lines that set $base, with $d the
// checkout, and $left to leftOutMark when the checkout's own commits were left out of it).
//
// fetchBranch is what to run, with $d the checkout, to fetch origin's $branch into its remote-tracking ref, on a machine
// whose fetch doesn't.
//
// folder is the checkout as this machine knows it, absolute or under the machine's home: what the machine says of the
// checkout is held to it.
type repoPrep struct {
	checkout, prepare, base, fetchBranch string
	folder                               string
}

// mac is the Mac: sh runs here, the repo is the operator's checkout or its own clone (ownClone), and the base is origin's default branch, or the
// checkout's HEAD when that is the default branch and has all of origin's (macBase).
type mac struct {
	dir  string
	home string     // the home folder of the environment windows start from; "" this process's
	tm   *tmux.Tmux // nil: tmux on PATH, its default server
	env  []string   // the environment windows start from
	// claude is the claude binary, self this binary, plugin code-factory's plugin, and hookBase where hooks post.
	claude, self, plugin, hookBase string
	fetchLimit                     time.Duration // how long a fetch may take (tests set it); 0: defaultFetchLimit
	cloneLimit                     time.Duration // how long its own clone may take (tests set it); 0: defaultCloneLimit
	uses                           *uses.Uses
}

func (mac) run(ctx context.Context, script string, stdin io.Reader) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("%v %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func (m mac) folders(context.Context) (Folders, error) {
	own, err := filepath.Abs(m.dir)
	return Folders{Own: own}, err
}

func (m mac) own() string {
	if own, err := filepath.Abs(m.dir); err == nil {
		return quote(own)
	}
	return quote(m.dir)
}

func (m mac) repo(r config.Repo) repoPrep {
	folder := filepath.Clean(r.MacFolder(m.home))
	return repoPrep{checkout: quote(folder), folder: folder, base: macBase}
}

func (mac) name() string  { return "this Mac" }
func (mac) on() string    { return "" }
func (mac) remote() bool  { return false }
func (mac) spooled() bool { return false }
func (mac) due() bool     { return true }
func (mac) answered()     {}

// tmux is the Mac's tmux server, never the one a TMUX inherited from a terminal names: code-factory's tmux runs with
// the jobs' clean environment (tmux.Tmux.Env), which has none.
func (m mac) tmux() string {
	if m.tm == nil {
		return "TMUX= tmux"
	}
	return "TMUX= " + tmuxWords(m.tm.Bin, m.tm.Socket)
}

// tmuxWords is tmux bin on server socket ("" the default) as sh words.
func tmuxWords(bin, socket string) string {
	if bin == "" {
		bin = "tmux"
	}
	if socket == "" {
		return quote(bin)
	}
	return quote(bin) + " -L " + quote(socket)
}

// worker is a worker, reached over its shared SSH connection (ADR 0007). Its folders are under its home, the repo is
// a clone there, made on first use and fetched otherwise, and the base is the clone's default branch.
type worker struct {
	ssh    *workers.SSH
	reach  *workers.Reach
	alias  string
	is     uses.Worker // which worker the alias was when it was asked for
	socket string      // its tmux server (tmux -L); "" the default
	// macHome is the Mac's home folder ("": this process's): where an account's folder and own status line are read.
	macHome string
	plugin  string                                    // code-factory's plugin on the Mac, copied over
	bin     func(goos, goarch string) (string, error) // code-factory's binary for the worker (nil: workerbin.Path)
	uses    *uses.Uses
}

// errNoWorkers is a worker asked for in a code-factory with no way to reach one.
var errNoWorkers = errors.New("this Code Factory can't reach workers")

// run runs script over SSH and notes whether the worker answered (workers.Reach).
func (w worker) run(ctx context.Context, script string, stdin io.Reader) ([]byte, error) {
	if w.ssh == nil {
		return nil, errNoWorkers
	}
	out, err := w.ssh.RunWith(ctx, w.alias, script, stdin)
	w.note(ctx, err)
	if workers.IsUnreachable(err) {
		return out, fmt.Errorf("worker %s %w: %w", w.alias, ErrUnreachable, err)
	}
	return out, err
}

// note notes what a command run with ctx found of whether the worker answers (workers.Reach). One given up here, as a
// start is once its worker is removed, says nothing of it, and one to a worker removed since nothing of its alias.
func (w worker) note(ctx context.Context, err error) {
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	w.uses.Keep(w.is, func() { w.reach.Note(w.alias, err) })
}

func (w worker) folders(ctx context.Context) (Folders, error) {
	out, err := w.run(ctx, `printf '%s' "$HOME"`, nil)
	if err != nil {
		return Folders{}, err
	}
	home := strings.TrimSpace(string(out))
	if !strings.HasPrefix(home, "/") {
		return Folders{}, fmt.Errorf("worker %s has no home folder (HOME is %q)", w.alias, home)
	}
	return Folders{Own: home + "/.code-factory"}, nil
}

func (worker) own() string { return `"$HOME"/.code-factory` }

// repo is the clone at ~/code-factory/<owner>/<repo>: gh repo clone, with the worker's gh sign-in, the first time,
// and a fetch otherwise, which never touches the clone's working tree or checked-out branch. A clone that fails ends
// with cloneFailedMark on stderr, after what gh and git said (cloneFailed).
func (worker) repo(r config.Repo) repoPrep {
	folder := config.CloneFolder(r.Name)
	return repoPrep{
		checkout: `"$HOME"/` + quote(folder),
		folder:   folder,
		prepare: fmt.Sprintf(`if [ -d "$d/.git" ]; then
	git -C "$d" fetch -q origin >&2
else
	mkdir -p "$(dirname "$d")"
	gh repo clone %s "$d" -- -q >&2 || { echo %s >&2; exit 1; }
fi
`, quote(r.Name), quote(cloneFailedMark)),
		base: `base=$(git -C "$d" rev-parse -q --verify refs/remotes/origin/HEAD || git -C "$d" rev-parse HEAD)
`,
		// Named, so a branch origin hasn't got any more fails: prepare's fetch keeps the ref it had.
		fetchBranch: `git -C "$d" fetch -q --no-tags --refmap= origin "+refs/heads/$branch:refs/remotes/origin/$branch" >&2
`,
	}
}

// fetch does nothing: the clone's preparation (repo) fetches, and its fetchBranch, in the worktree's own round trip.
func (worker) fetch(context.Context, repoPrep, string) error { return nil }

func (w worker) name() string { return w.alias }
func (w worker) on() string   { return " on " + w.alias }
func (worker) remote() bool   { return true }
func (worker) spooled() bool  { return true }
func (w worker) due() bool    { return w.reach.Due(w.alias) }
func (w worker) answered()    { w.note(context.Background(), nil) }
func (w worker) tmux() string { return tmuxWords("tmux", w.socket) }
