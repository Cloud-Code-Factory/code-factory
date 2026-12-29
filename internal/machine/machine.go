// Package machine is Machine (ADR 0010): the steps of a window's life on a machine, the Mac or a worker, each written
// once as a POSIX sh script that runs on either through one inner seam (adapter). A machine supplies only what truly
// differs: how it is reached, its folders, its repo (the operator's checkout, or a clone (ownclone.go has the Mac's), and how each is fetched), and whether it
// can be reached. Callers ask a machine for a step and never ask which machine it is.
//
// The steps move here one per change. So far: the worktree (Start.Worktree, or on a branch of origin's Start.BranchWorktree), the repo's checkout a shell works in
// (Start.Checkout), the end of a window (End), the branch a worktree has checked out (Branch), a session's
// transcript (Transcript), what a machine's spools have gained with its usage files and its tmux server (Collect),
// the gate before a start (Begin), and the opening of its window through the launcher (Start.Open).
package machine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Machines gives the machine a job or a blank terminal names.
type Machines struct {
	// Dir is code-factory's own folder on the Mac, and Home the home folder of the environment its windows start from
	// ("": this process's).
	Dir, Home string
	// Env is the environment the Mac's windows start from (cleaned of the forbidden variables), Claude the claude
	// binary there, and Self this binary: every window runs `Self launch <file>`.
	Env          []string
	Claude, Self string
	// PluginDir is code-factory's plugin, and HookBase where the Mac's jobs' hooks post (HookBase/hook/<job id>).
	PluginDir, HookBase string
	// SSH reaches the workers (ADR 0007), and Reach records whether each answers; a nil SSH reaches none.
	SSH   *workers.SSH
	Reach *workers.Reach
	// WorkerBin finds code-factory's binary for a worker's OS and CPU (nil: workerbin.Path).
	WorkerBin func(goos, goarch string) (string, error)
	// Uses is asked for the machine before each start; nil: every start gets it.
	Uses *uses.Uses
	// Tmux is the Mac's tmux server, and WorkerSocket the one (tmux -L) the windows are on on a worker.
	Tmux         *tmux.Tmux
	WorkerSocket string
}

// For is the machine a job or a blank terminal names by its worker's alias: no worker ("") is the Mac. There is always a machine to ask.
func (ms Machines) For(alias string) Machine {
	if alias == "" {
		return Machine{a: mac{dir: ms.Dir, home: ms.Home, tm: ms.Tmux, env: ms.Env, claude: ms.Claude, self: ms.Self,
			plugin: ms.PluginDir, hookBase: ms.HookBase, uses: ms.Uses}}
	}
	reach := ms.Reach
	is, err := ms.Uses.Now(alias)
	if err != nil {
		reach = nil // removed: what a last command there finds isn't said of one added again under the alias
	}
	return Machine{a: worker{ssh: ms.SSH, reach: reach, alias: alias, is: is, socket: ms.WorkerSocket, macHome: ms.Home,
		plugin: ms.PluginDir, bin: ms.WorkerBin, uses: ms.Uses}}
}

// Machine is the Mac or a worker.
type Machine struct{ a adapter }

// Start is a start that passed its gate (Begin): what it makes exists only on it.
type Start struct {
	m     Machine
	what  What
	repo  repoPrep
	gated gated
	done  func()
	// grantEnv, once a job's or blank terminal's grant is placed (UseGrant), has its repo work and its window reach GitHub through it.
	grantEnv []string
}

// Worktree is a window's worktree: its path, its branch, the name it settled on, and the commit its branch started at.
// Notice is what to know about that commit (StaleBase, LeftOut, or both); "" when there is nothing. HadBranch: the local
// branch was there before the worktree (BranchWorktree), so it isn't the worktree's to delete (Ending.KeepBranch).
// InUse is the other worktree that has the branch asked for checked out, when this one is on a branch of its own for that
// (WorktreeAtBranch).
type Worktree struct {
	Path, Branch, Name, Base string
	Notice                   string
	HadBranch                bool
	InUse                    string
}

// The notices about a worktree's base.
const (
	StaleBase = "Couldn't fetch origin, so this started from what was last fetched: its base may be out of date."
	LeftOut   = "The checkout's default branch has diverged from origin's, so this started from origin's: the checkout's local commits were left out."
)

// leftOutMark is the line Worktree's script prints last when the checkout's local commits were left out of the base.
const leftOutMark = "left-out"

// Branches is the prefix of every branch code-factory makes for a window.
const Branches = "code-factory/"

// Worktree makes a worktree for the window named name, after a fetch and the machine's own preparation of the repo, on a new
// branch code-factory/<name> from the machine's base: <checkout>/.claude/worktrees/<name>. When either is taken (an
// earlier one's, kept), the name gets -2, -3 and so on. On a worker it is one round trip, and an answer that is any
// other worktree than that is an error. A fetch that fails on the Mac is only a notice, which is logged.
func (s *Start) Worktree(ctx context.Context, name string) (Worktree, error) {
	var notices []string
	if err := s.m.a.fetch(ctx, s.repo, ""); err != nil {
		slog.Warn("couldn't fetch origin before making a worktree", "repo", s.what.Repo.Name, "name", name, "error", err)
		notices = append(notices, StaleBase)
	}
	script := s.prepare() + fmt.Sprintf(`left=
%sprefix=%s
taken() { [ -e "$wt" ] || git -C "$d" rev-parse -q --verify "refs/heads/$prefix$name" >/dev/null; }
%sgit -C "$d" worktree add -q -b "$prefix$name" "$wt" "$base" >&2
printf '%%s\n%%s\n%%s\n%%s\n' "$wt" "$name" "$base" "$left"
`, s.repo.base, quote(Branches), freeName)
	out, err := s.m.a.run(ctx, "set -- "+quote(name)+"\n"+script, nil)
	if err != nil {
		return Worktree{}, s.failed("the worktree", err)
	}
	f := strings.Split(strings.TrimSpace(string(out)), "\n")
	left := len(f) == 4 && f[3] == leftOutMark
	if (len(f) != 3 && !left) || !s.asked(name, f) {
		return Worktree{}, fmt.Errorf("the worktree%s isn't the one asked for (%s): the machine said %q", s.m.a.on(), name, out)
	}
	if left {
		notices = append(notices, LeftOut)
	}
	wt := Worktree{Path: path.Clean(f[0]), Name: f[1], Branch: Branches + f[1], Base: f[2], Notice: strings.Join(notices, " ")}
	if wt.Notice != "" {
		slog.Info("a notice about a worktree's base", "repo", s.what.Repo.Name, "name", wt.Name, "base", wt.Base, "notice", wt.Notice)
	}
	return wt, nil
}

// freeName is the sh lines that settle on a worktree's name for $1, setting $name and its folder $wt: the first of it,
// it-2, it-3 and so on that taken, a function of the script's, doesn't turn down.
const freeName = `n=1
while :; do
	name=$1
	[ "$n" -gt 1 ] && name="$name-$n"
	wt="$d/.claude/worktrees/$name"
	taken || break
	n=$((n+1))
	if [ "$n" -ge 100 ]; then echo "no free worktree name for $1" >&2; exit 1; fi
done
`

// asked is whether f, the folder, name and commit a script says it made a worktree with, are ones asked for as name.
func (s *Start) asked(name string, f []string) bool {
	return settledOn(name, f[1]) && commitID.MatchString(f[2]) && path.Clean(f[0]) == path.Join(s.folder(), ".claude", "worktrees", f[1])
}

// Checkout is the repo's checkout, prepared: the operator's folder or the repo's own clone on the Mac, and on a worker the clone, made on
// first use and fetched otherwise (the Mac's isn't fetched). Its working tree and checked-out branch are left as they are.
func (s *Start) Checkout(ctx context.Context) (string, error) {
	out, err := s.m.a.run(ctx, s.prepare()+`printf '%s\n' "$d"`+"\n", nil)
	if err != nil {
		return "", s.failed("the checkout", err)
	}
	d := strings.TrimSpace(string(out))
	if path.Clean(d) != s.folder() {
		return "", fmt.Errorf("the checkout%s isn't the repo's: the machine said %q", s.m.a.on(), out)
	}
	return path.Clean(d), nil
}

// folder is the repo's checkout, absolute, as it is known here.
func (s *Start) folder() string {
	if path.IsAbs(s.repo.folder) {
		return s.repo.folder
	}
	return path.Join(s.gated.home, s.repo.folder)
}

// commitID is a commit's full ID, SHA-1 or SHA-256.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// nameSuffix is what Worktree adds to a name that is taken: -2 to -99.
var nameSuffix = regexp.MustCompile(`^-([2-9]|[1-9][0-9])$`)

// settledOn is whether got is a name Worktree gives when asked for name: it, or it with a nameSuffix, and safe as a
// window's.
func settledOn(name, got string) bool {
	rest, ok := strings.CutPrefix(got, name)
	return ok && tmux.SafeName(got) && (rest == "" || nameSuffix.MatchString(rest))
}

// prepare is the sh lines that set d to the repo's checkout and prepare it.
func (s *Start) prepare() string {
	return "set -e\n" + shellExports(s.grantEnv) + "d=" + s.repo.checkout + "\n" + s.repo.prepare
}

// failed is a step's error: a machine that can't be reached and a failed clone as they are, anything else naming the
// step.
func (s *Start) failed(step string, err error) error { return s.m.failed(step, err) }

func (m Machine) failed(step string, err error) error {
	if errors.Is(err, ErrUnreachable) {
		return err
	}
	if cf, ok := cloneFailed(m.a.name(), err); ok {
		return cf
	}
	return fmt.Errorf("%s%s: %w", step, m.a.on(), err)
}

// ErrUnreachable is a machine that can't be reached: any call may return it on a worker, never on the Mac. A deadline
// that passes on a worker counts.
var ErrUnreachable = errors.New("can't be reached")

// CloneFailed is a first clone of the repo on a worker, or of its own clone on the Mac, that failed, with the last lines of what gh and git said.
type CloneFailed struct {
	Machine string // the worker's alias, or "this Mac"
	Said    string
}

func (e CloneFailed) Error() string {
	return fmt.Sprintf("the clone on %s failed: %s", e.Machine, e.Said)
}

// cloneFailedMark is the line a worker's preparation writes last on stderr when the first clone fails.
const cloneFailedMark = "code-factory: the clone failed"

// cloneFailedTail is how much of what gh and git said a failed clone keeps: its last lines, up to this many
// characters.
const cloneFailedTail = 400

// cloneFailed is the CloneFailed in err, a script's failure on machine whose stderr ends with cloneFailedMark; false
// for any other error.
func cloneFailed(machine string, err error) (CloneFailed, bool) {
	msg := err.Error()
	i := strings.LastIndex(msg, cloneFailedMark)
	if i < 0 {
		return CloneFailed{}, false
	}
	said := msg[:i]
	// What came before the stderr: "… exit status N " (a script's failure on either machine).
	if _, after, ok := strings.Cut(said, "exit status "); ok {
		_, said, _ = strings.Cut(after, " ")
	}
	return CloneFailed{Machine: machine, Said: lastLines(said)}, true
}

// lastLines is the end of what gh and git said (cloneFailedTail), as one line.
func lastLines(said string) string {
	var lines []string
	for _, l := range strings.Split(said, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	tail := strings.Join(lines, "; ")
	if r := []rune(tail); len(r) > cloneFailedTail {
		tail = "…" + string(r[len(r)-cloneFailedTail:])
	}
	if tail == "" {
		tail = "gh said nothing"
	}
	return tail
}

// quote is s quoted for sh.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
