package machine

// Begin's gate and Open: the gate before a start, and the opening of its window through code-factory's launcher
// (`code-factory launch <file>`), on either machine. The gate and how hooks are delivered are the two things each
// machine does its own way (ADR 0010); the contract test covers both.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Kind is what is about to start.
type Kind int

const (
	// Shell is a blank terminal's shell, in the repo's checkout.
	Shell Kind = iota
	// Claude is a blank terminal's claude (a triage or review terminal's too), in a worktree of its own.
	Claude
	// Job is a job's session.
	Job
)

// KindOf is a blank terminal's kind (state.TermShell or state.TermClaude).
func KindOf(term string) Kind {
	if term == state.TermShell {
		return Shell
	}
	return Claude
}

// ErrNotReady is a gate that said to wait: a worker whose readiness check didn't pass, or a blank terminal's repo
// folder that isn't there on the Mac. Nothing was made.
var ErrNotReady = errors.New("not ready")

// ErrSignInRefused is the Mac's gate refusing a job's account: its sign-in check didn't find a claude.ai login.
// Nothing was made.
var ErrSignInRefused = errors.New("sign-in check")

// refusal is a gate's refusal of a kind (ErrNotReady, ErrSignInRefused, ErrUnreachable), saying why.
type refusal struct {
	kind error
	msg  string
	// name and why are msg's parts when it is about the machine: "worker mini" or "the Mac", and why it can't take the
	// start.
	name string
	why  workers.Clause
}

// refusedBy is the refusal, of this kind, of the machine called name ("worker mini", "the Mac").
func refusedBy(kind error, name string, why workers.Clause) refusal {
	return refusal{kind: kind, msg: why.On(name), name: name, why: why}
}

// Why is a refused Begin's error as the machine's name in it and why, whose On(name) is the error's words; name is ""
// when the words aren't about the machine, and why is then all of them.
func Why(err error) (name string, why workers.Clause) {
	var r refusal
	if errors.As(err, &r) && r.name != "" {
		return r.name, r.why
	}
	return "", workers.Says(err.Error())
}

func (r refusal) Error() string { return r.msg }
func (r refusal) Unwrap() error { return r.kind }

// gated is what a gate found that the start needs: on a worker, its readiness and its home folder.
type gated struct {
	ready workers.Readiness
	home  string
	// skills is the Mac's skills plugin for a Claude session on a worker, copied over at Open; nil none.
	skills *skillsCopy
}

// Starts counts, by worker alias ("" the Mac), the starts of jobs and blank terminals under way on each machine: an asleep
// Fly Sprite isn't asleep while one is. It also keeps them off a machine that is held (Hold). Its zero value is ready to use; a nil
// Starts counts nothing.
type Starts struct {
	mu   sync.Mutex
	n    map[string]int
	held map[string]bool
}

// Hold keeps every start off the worker alias until release is called, unless one is under way there, it is held
// already, or idle, which is asked with no start able to begin, says it isn't idle: then it is false. A start counts until
// what it started is on the state file's list, so idle has only that to look at.
func (s *Starts) Hold(alias string, idle func() bool) (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n[alias] > 0 || s.held[alias] || !idle() {
		return nil, false
	}
	if s.held == nil {
		s.held = map[string]bool{}
	}
	s.held[alias] = true
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.held, alias)
	}), true
}

// Held says whether the worker alias is held (Hold).
func (s *Starts) Held(alias string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held[alias]
}

// On is how many starts are under way on the worker alias.
func (s *Starts) On(alias string) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n[alias]
}

// add counts one more start on alias, and returns what counts it done, once; false when alias is held.
func (s *Starts) add(alias string) (done func(), ok bool) {
	if s == nil {
		return func() {}, true
	}
	s.mu.Lock()
	if s.held[alias] {
		s.mu.Unlock()
		return nil, false
	}
	if s.n == nil {
		s.n = map[string]int{}
	}
	s.n[alias]++
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.n[alias]--; s.n[alias] <= 0 {
				delete(s.n, alias)
			}
		})
	}, true
}

// Held follows the name of a held machine to say why it takes no start: only a capacity test holds one
// (internal/capacity).
const Held = "is running a capacity test, and takes jobs again once that ends"

// What is what is about to start on a machine: a job's session or a blank terminal, the account it runs on, and
// the repo.
type What struct {
	Kind    Kind
	Repo    config.Repo
	Account config.Account
	// Model is the model a job's session or a Claude terminal starts with (config.ModelFor); a shell has none.
	Model string
	// Triage says a Claude terminal is a triage terminal, whose first prompt needs the skills plugin (skillsFor).
	Triage bool
}

// Begin is the gate before a start, and returns the start. On the Mac a job's account goes through the sign-in
// check, with the job's cleaned environment in the repo's folder (ErrSignInRefused), and a blank terminal needs only
// the repo's folder (ErrNotReady); on a worker the gate is its readiness check, for a job and a blank terminal alike
// (ErrNotReady, or ErrUnreachable). A worker known to be down and not yet due another try fails at once, with no
// round trip, and so does one that is held (Starts.Hold: ErrNotReady). Nothing is made when it refuses. The start
// counts as under way (Starts) from here until Done. The Mac is held the same way.
func (m Machine) Begin(ctx context.Context, w What) (*Start, error) {
	done, ok := m.a.starting()
	if !ok {
		name := "worker " + m.a.name()
		if _, ok := m.a.(mac); ok {
			name = "the Mac"
		}
		return nil, refusedBy(ErrNotReady, name, workers.It("can't take it now: it "+Held))
	}
	s := &Start{m: m, what: w, repo: m.a.repo(w.Repo), done: done}
	if !m.a.due() {
		s.Done()
		return nil, refusal{kind: ErrUnreachable, msg: "it gave no answer lately, and isn't due another try yet"}
	}
	g, err := m.a.gate(ctx, w)
	if err != nil {
		s.Done()
		return nil, err
	}
	s.gated = g
	return s, nil
}

// Done ends the start's count as under way (Starts). It can be called again.
func (s *Start) Done() { s.done() }

// Opening is the window a start opens: its name, its folder (Start.Worktree's path, or Start.Checkout), and what
// runs in it, a job's session or the blank terminal Begin was asked for.
type Opening struct {
	Name string // the window's name (tmux.WindowName)
	Dir  string
	// Prompt is its first prompt: a job's session's, or a triage or review terminal's; "" none.
	Prompt string
	// A job's session: the job's id, its session's id and its hook token.
	JobID, SessionID, HookToken string
	// A blank terminal: its id, which marks its window as its own (tmux.TerminalOption).
	Terminal string
	// Plugin has a blank terminal's claude load code-factory's plugin, as a job's session does: a review terminal's, as
	// Merge types one of its commands.
	Plugin bool
}

// Opened is a window Open opened, with the folder of code-factory's plugin its session runs with ("" none) and, for a
// job's on a worker, the spool its hooks append to.
type Opened struct {
	Window    tmux.Window
	PluginDir string
	Spool     string
}

// Open builds the window's environment, its settings and its launch file, and opens the window through the
// launcher. The environment is the machine's: code-factory's own, cleaned, on the Mac; the worker's own, cleaned by
// the launcher, on a worker. A job's hooks are delivered the machine's way: posted with the job's token on the Mac,
// appended to the job's spool on a worker. On a worker, code-factory's binary and plugin are copied there first,
// once per version. A window that fails to open leaves no launch file.
func (s *Start) Open(ctx context.Context, o Opening) (Opened, error) {
	got, err := s.m.a.open(ctx, s, o)
	if err != nil {
		if errors.Is(err, ErrUnreachable) {
			return got, err
		}
		return got, fmt.Errorf("opening its window%s: %w", s.m.a.on(), err)
	}
	return got, nil
}

// terminalArgv is a blank terminal's command line: the shell, or claude with Remote Control on under the window's
// name, as a job's session has (sessions.Spec.Argv: --remote-control always gets the name, or it would take the next
// argument as one), on model, with the plugins in the folders plugins, and "--" and its first prompt when it has one.
func terminalArgv(claude string, shell []string, kind Kind, name, model string, plugins []string, prompt string) []string {
	if kind == Shell {
		return slices.Clone(shell)
	}
	argv := []string{claude, "-n", name, "--remote-control", name, "--model", model}
	for _, p := range plugins {
		argv = append(argv, "--plugin-dir", p)
	}
	if prompt != "" {
		argv = append(argv, "--", prompt)
	}
	return argv
}

// loginShell is $SHELL in env, or /bin/sh.
func loginShell(env []string) string {
	for _, kv := range slices.Backward(env) {
		if v, ok := strings.CutPrefix(kv, "SHELL="); ok && v != "" {
			return v
		}
	}
	return "/bin/sh"
}
