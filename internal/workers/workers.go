// Package workers reaches the other machines that run sessions for this one (ADR 0007): each by an alias from the
// user's ~/.ssh/config, over one shared SSH connection, and checks each is ready to run a job.
package workers

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// SSH runs commands on workers with the ssh binary, never prompting (BatchMode), over one shared connection per
// worker (ControlMaster) that every later command reuses.
type SSH struct {
	Bin string // the ssh binary; "" is ssh on PATH
	// ControlDir holds the shared connections' sockets; "" is a folder of its own under the temporary folder.
	ControlDir string
	// Path goes in front of the worker's PATH for the checks and commands: a non-interactive SSH session's PATH often
	// lacks Homebrew's and ~/.local/bin, where tmux, gh and claude are. "" is DefaultPath.
	Path string
	// Config is the ssh config file (ssh -F): the app's is always code-factory's own (WriteSSHConfig); "" is
	// ssh's own (~/.ssh/config).
	Config string
	// Fly is the fly binary here, which gives a Fly Sprite its keep-awake token; "" is fly on PATH.
	Fly string
	// Tokens is where a Fly Sprite's keep-awake token comes from; nil is FlyTokens with Fly.
	Tokens TokenSource
	// Cloud says whether alias is a cloud worker (ADR 0013), whose jobs reach GitHub through a grant, never a
	// gh sign-in there: its readiness doesn't ask for one. nil: none is.
	Cloud func(alias string) bool
	// Addressed says whether alias is a worker added by its address, whose Host entry is in Config itself, as a cloud
	// worker's is. nil: none is.
	Addressed func(alias string) bool
	// Held says whether alias is a worker not to be connected to yet: a cloud worker still being made, whose host keys
	// aren't known, or one whose Host entry isn't written yet. Every command to it fails as unreachable, with no connection made. nil: none is.
	Held func(alias string) bool
	// Certify gets a cloud worker's connection its certificate and makes it (CloudCerts.Connect), before every command to
	// one, unless it is there. Its error is why there can be none: the command then fails as unreachable, and is never
	// sent. nil: none is needed.
	Certify func(ctx context.Context, alias string) error
}

// heldMsg is why a command to a held worker fails.
const heldMsg = "it is still being made, or how it is reached couldn't be saved: not connected to"

func (s SSH) held(alias string) bool { return s.Held != nil && s.Held(alias) }

// blocked is why no connection to alias may be made now; nil when one may.
func (s SSH) blocked(ctx context.Context, alias string) error {
	if s.held(alias) {
		return errors.New(heldMsg)
	}
	if s.Certify != nil && s.cloud(alias) {
		return s.Certify(ctx, alias)
	}
	return nil
}

// cloud says whether alias is a cloud worker.
func (s SSH) cloud(alias string) bool { return s.Cloud != nil && s.Cloud(alias) }

// addressed says whether alias is a worker added by its address.
func (s SSH) addressed(alias string) bool { return s.Addressed != nil && s.Addressed(alias) }

// DefaultPath is where tmux, git, gh and claude usually are on a macOS or Linux worker.
const DefaultPath = "$HOME/.local/bin:$HOME/bin:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin"

// Unreachable is an ssh that didn't get through: the worker is down, or its alias needs a password or a prompt.
type UnreachableError struct{ Msg string }

func (e UnreachableError) Error() string { return e.Msg }

func (s SSH) bin() string {
	if s.Bin == "" {
		return "ssh"
	}
	return s.Bin
}

func (s SSH) controlDir() string {
	dir := s.ControlDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), fmt.Sprintf("code-factory-ssh-%d", os.Getuid()))
	}
	// A socket's path can't be longer than 103 bytes (macOS; Linux allows 107). Its name (controlPath) is 40, and the master
	// first listens on the path plus a temporary "." and 16 random characters: a folder too deep for that has a
	// short stand-in, named for it, under the temporary folder (per user on macOS) when that is short enough, else
	// under /tmp.
	fits := func(d string) bool { return len(d)+1+40+17 <= 103 }
	if !fits(dir) {
		sum := sha256.Sum256([]byte(dir))
		name := fmt.Sprintf("cf-ssh-%d-%x", os.Getuid(), sum[:6])
		if dir = filepath.Join(os.TempDir(), name); !fits(dir) {
			dir = filepath.Join("/tmp", name)
		}
	}
	return dir
}

// controlPath is the socket in ctl of the worker's shared connection. ssh's %C is of the host, user and port alone, so two
// aliases of one place share a connection, and only the one that opened it had the host key checked. A worker whose Host
// entry is code-factory's own (HostEntry) has a connection of its own, named as long as %C is by that entry, which has its
// host keys and, for a cloud worker, names its certificate: held to another key, or with a renewed certificate, it is
// another connection.
func (s SSH) controlPath(alias, ctl string) string {
	name := "%C"
	if e := ownEntry(s.Config, alias); e != "" {
		sum := sha256.Sum256([]byte(e))
		name = fmt.Sprintf("%x", sum[:20])
	}
	return filepath.Join(ctl, name)
}

// readyControlDir makes the control folder, private to this user, and returns it; "" when it isn't safe to keep
// sockets in: a folder under a shared /tmp may have been made first by someone else, or be a link, and a socket
// there could hand them the commands.
func (s SSH) readyControlDir() string {
	dir := s.controlDir()
	_ = os.MkdirAll(dir, 0o700)
	if !privateDir(dir) {
		return ""
	}
	return dir
}

// privateDir says whether dir is a folder (not a link) of this user's that nobody else can write.
func privateDir(dir string) bool {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0o022 != 0 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// noForwarding turns agent and X11 forwarding off and clears port forwardings: code-factory needs none (ADR
// 0007), and on the command line they override whatever the alias's entry in ~/.ssh/config says, so a compromised
// worker can't use the operator's keys through code-factory's connection.
var noForwarding = []string{"-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-o", "ClearAllForwardings=yes"}

// args are the options every command to a worker goes with; with no control folder (ctl ""), no shared connection.
func (s SSH) args(alias, ctl string) []string {
	var a []string
	if s.Config != "" {
		a = append(a, "-F", s.Config)
	}
	a = append(a, "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15")
	a = append(a, noForwarding...)
	if ctl == "" {
		a = append(a, "-o", "ControlMaster=no", "-o", "ControlPath=none")
	} else {
		a = append(a,
			"-o", "ControlMaster=auto",
			"-o", "ControlPath="+s.controlPath(alias, ctl),
			"-o", "ControlPersist=10m",
		)
	}
	return append(a, "--", alias)
}

// SearchPath is what goes in front of the worker's PATH: Path, or DefaultPath.
func (s SSH) SearchPath() string {
	if s.Path == "" {
		return DefaultPath
	}
	return s.Path
}

// Cmd is the command that runs script with /bin/sh on the worker, with s.Path in front of its PATH, over the shared
// connection; the caller sets its input and output and runs it. With tty, ssh gives the script a terminal (ssh -t),
// as tmux attach needs. ssh exits 255 when it didn't get through (IsUnreachable tells), as the command for a worker
// that is held (Held) or couldn't be connected to (Certify) does. For a cloud worker it may first wait for a certificate
// and the shared connection.
func (s SSH) Cmd(ctx context.Context, alias, script string, tty bool) *exec.Cmd {
	if err := s.blocked(ctx, alias); err != nil {
		return exec.CommandContext(ctx, "/bin/sh", "-c", `echo "$1" >&2; exit 255`, "sh", err.Error())
	}
	return s.cmd(ctx, alias, script, tty, s.readyControlDir())
}

// cmd is Cmd over the shared connection whose socket is in ctl, or with ctl "" over one of its own.
func (s SSH) cmd(ctx context.Context, alias, script string, tty bool, ctl string) *exec.Cmd {
	script = "PATH=\"" + s.SearchPath() + ":$PATH\"; export PATH\n" + script
	args := s.args(alias, ctl)
	if tty {
		args = append([]string{"-t"}, args...)
	}
	return exec.CommandContext(ctx, s.bin(), append(args, underSh(script))...)
}

// underSh is the command line that runs script with /bin/sh, whatever the shell that reads it. A worker's login shell may
// be any, and before it a Fly Sprite's SSH side refuses a line whose quotes it takes to be unbalanced (invalid_command):
// both it and fish read a backslash before a quote in single quotes as an escape, which sh doesn't, and csh takes no
// newline or ! there. So none of these is in the line: each quote, backslash, !, % and byte that isn't printable ASCII goes as
// a backslash and its three octal digits, which the first sh's printf, whose format it is, turns back. The rest stays as it is, to be read in ps and a
// log. The second sh runs the script as sh -c alone would, its input and terminal untouched.
func underSh(script string) string {
	var b strings.Builder
	b.WriteString(`/bin/sh -c 'exec /bin/sh -c "$(printf "$1")"' sh '`)
	for i := range len(script) {
		if c := script[i]; c < ' ' || c > '~' || strings.IndexByte(`'"\!%`, c) >= 0 {
			fmt.Fprintf(&b, `\%03o`, c)
		} else {
			b.WriteByte(c)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// IsUnreachable says whether err, from running a Cmd, is ssh not getting through (exit 255) rather than the script
// failing, or a session the worker's SSH side refused, which Run's errors and tmux.Tmux's tell: a Cmd's own error has
// only its exit status (sshrefusal.In reads what it said).
func IsUnreachable(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, new(sshrefusal.Error)) || errors.As(err, &exit) && exit.ExitCode() == 255 || errors.As(err, new(UnreachableError))
}

// Run runs script with /bin/sh on the worker and returns what it printed. An ssh that didn't get through (exit 255) is an
// UnreachableError, with what ssh said, and so is a session the worker's SSH side refused, whatever ssh's exit status.
func (s SSH) Run(ctx context.Context, alias, script string) ([]byte, error) {
	return s.RunWith(ctx, alias, script, nil)
}

// OutputCap is the most of a command's output Run keeps: no answer from a worker is read without a bound, so a
// worker can't exhaust the Mac's memory.
const OutputCap = 8 << 20

// capped keeps what is written to it up to OutputCap; past it, it keeps nothing more and stops the command (over).
type capped struct {
	buf  bytes.Buffer
	over bool
	stop func()
}

var errOverCap = errors.New("output past the cap")

// firstPart keeps the first n bytes written to it and drops the rest: what ssh or a script says on stderr, kept for
// an error's message.
type firstPart struct {
	buf bytes.Buffer
	n   int
}

func (f *firstPart) Write(p []byte) (int, error) {
	f.buf.Write(p[:min(len(p), max(f.n-f.buf.Len(), 0))])
	return len(p), nil
}

func (f *firstPart) String() string { return f.buf.String() }

func (c *capped) Write(p []byte) (int, error) {
	if room := OutputCap - c.buf.Len(); len(p) > room {
		c.buf.Write(p[:room])
		c.over = true
		c.stop()
		return room, errOverCap
	}
	return c.buf.Write(p)
}

// RunWith is Run with stdin as the script's input. A ctx whose deadline passed before the script ended is an
// UnreachableError too. Output past OutputCap stops the script and fails the call, naming the worker and the cap: the
// worker answered, so it isn't an UnreachableError.
func (s SSH) RunWith(ctx context.Context, alias, script string, stdin io.Reader) ([]byte, error) {
	return s.run(ctx, alias, stdin, func(ctx context.Context) *exec.Cmd { return s.Cmd(ctx, alias, sshrefusal.RanScript+script, false) })
}

// Unreachable is err, which IsUnreachable is true of, from any command to alias, as an UnreachableError. Of a Sprite
// stopped at its spend limit it says what Stopped does.
func (s SSH) Unreachable(alias string, err error) UnreachableError {
	var refused sshrefusal.Error
	if errors.As(err, &refused) && refused.SpendLimit {
		return UnreachableError{s.Stopped(alias, refused)}
	}
	return UnreachableError{err.Error()}
}

// Stopped is that alias, a Sprite, is stopped at its spend limit, which refused says, and what the operator can do: for a
// cloud worker, whose Fly organization isn't theirs, not what Fly says.
func (s SSH) Stopped(alias string, refused sshrefusal.Error) string {
	if s.cloud(alias) {
		return alias + " is stopped at its spend limit for this month: it can be used again next month, " +
			"or once you raise your spend cap on your Code Factory Cloud account page"
	}
	return refused.Stopped(alias)
}

// run is RunWith for the command make gives.
func (s SSH) run(ctx context.Context, alias string, stdin io.Reader, make func(ctx context.Context) *exec.Cmd) ([]byte, error) {
	cctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := make(cctx)
	stderr := &firstPart{n: 64 << 10}
	stdout := &capped{stop: stop}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = stdout, stderr, stdin
	cmd.WaitDelay = time.Second // a stopped command's children may hold its output open
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		// ssh ended cleanly, but something it started (a ControlPersist master) still holds its output open: the
		// command answered, so this is no failure.
		err = nil
	}
	out := stdout.buf.Bytes()
	if stdout.over {
		return out, fmt.Errorf("on %s: its output passed the cap of %d MiB, so the command was stopped", alias, OutputCap>>20)
	}
	said, ran := sshrefusal.CutRan(stderr.String())
	if refused, ok := sshrefusal.In(stdout.buf.String(), said); ok && !ran && ctx.Err() == nil && (err != nil || !refused.SpendLimit) {
		return nil, s.Unreachable(alias, fmt.Errorf("ssh %s: %w", alias, refused))
	}
	if err != nil {
		var exit *exec.ExitError
		msg := strings.TrimSpace(said)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// No answer in time: a connection that dropped without a word (the worker asleep, the network gone).
			return out, UnreachableError{fmt.Sprintf("ssh %s: no answer in time", alias)}
		}
		if errors.As(err, &exit) && exit.ExitCode() != 255 {
			return out, fmt.Errorf("on %s: %v %s", alias, err, msg)
		}
		if msg == "" {
			msg = err.Error()
		}
		if s.addressed(alias) && hostKeyChanged(msg) {
			msg = "its host key isn't the one you confirmed" + nowShows(msg) + ". Another machine may be answering at its " +
				"address. If you reinstalled it, remove this worker and add it again"
		}
		return out, UnreachableError{fmt.Sprintf("ssh %s: %s", alias, msg)}
	}
	return out, nil
}

// Close ends the worker's shared connection, if one is open, rather than leave it open for ControlPersist: an asleep
// Fly Sprite suspends only once nothing is connected. It is ssh -O stop, not exit: the connection takes no new
// sessions and ends once those still running (a start's check just begun, a job's last reads) are done, rather than
// cutting them off. A worker whose Host entry is code-factory's own is closed while that is still written, as the entry
// names its connection (controlPath). It talks to the connection here only, never to the worker; one that isn't open is no error.
func (s SSH) Close(ctx context.Context, alias string) { s.closing(alias)(ctx) }

// closing is Close for the connection alias has now, to call later: once its Host entry has changed, new commands
// open another.
func (s SSH) closing(alias string) func(ctx context.Context) {
	ctl := s.readyControlDir()
	if ctl == "" {
		return func(context.Context) {}
	}
	var args []string
	if s.Config != "" {
		args = append(args, "-F", s.Config)
	}
	args = append(args, "-o", "ControlPath="+s.controlPath(alias, ctl), "-O", "stop", "--", alias)
	return func(ctx context.Context) { _ = exec.CommandContext(ctx, s.bin(), args...).Run() }
}

// Hostname is the host ssh connects to for alias, as ssh -G works it out from ~/.ssh/config; "" when it can't say.
func (s SSH) Hostname(ctx context.Context, alias string) string {
	host, _, _ := s.target(ctx, alias)
	return host
}

// Account is an account a repo that may run on workers uses: its claude sign-in is checked on the worker.
type Account struct {
	Name string // "" the default account
	// Dir is its config folder on the worker: "" for the default account (CLAUDE_CONFIG_DIR unset), ~/… for a
	// folder under the worker's home, or a full path.
	Dir string
	// Local is the login the Mac's claude auth status reports for the account; zero when unknown. The check
	// warns when the worker's login for it differs.
	Local Identity
	// Repos are the repos that may run on workers and use it: those it holds back while it isn't ready there.
	Repos []string
}

// sameCheck says whether a check for a finds what one for b does: Repos changes only what its findings hold back.
func (a Account) sameCheck(b Account) bool {
	return a.Name == b.Name && a.Dir == b.Dir && a.Local == b.Local
}

// Identity is a claude.ai login as claude auth status --json reports it: its email and organization, each "" when
// claude didn't say.
type Identity struct {
	Email   string `json:"email,omitempty"`
	OrgID   string `json:"orgId,omitempty"`
	OrgName string `json:"orgName,omitempty"`
}

// String is the login as the console names it: its email, with its organization in brackets; "" when neither is
// known.
func (a Identity) String() string {
	switch {
	case a.Email != "" && a.OrgName != "":
		return a.Email + " (" + a.OrgName + ")"
	case a.Email != "":
		return a.Email
	}
	return a.OrgName
}

// OtherLogin says whether the account is signed in on the worker to another login than here: its usage there
// is that login's, so it isn't taken in here, and Auto places none of the account's jobs on the worker.
func (c AccountCheck) OtherLogin() bool { return c.SignedIn && c.Differs != "" }

// OtherLogin says whether the check found the account name ("" the default account) signed in to another login on
// the worker than here (AccountCheck.OtherLogin).
func (r Readiness) OtherLogin(name string) bool {
	for _, c := range r.Accounts {
		if c.Name == name {
			return c.OtherLogin()
		}
	}
	return false
}

// ShownDir is the account's config folder on the worker as the console names it: ~/.claude for the default account.
func (a Account) ShownDir() string {
	if a.Dir == "" {
		return "~/.claude"
	}
	return a.Dir
}

// SignInCommand is the command, run on the Mac, that signs the account whose config folder on the worker alias
// is dir ("" the default account) in to claude there, in a terminal (ssh -t). claude is where the readiness check found
// claude on the worker, ~/… under its home: an ssh session's PATH often lacks that folder (DefaultPath). "" is claude
// on the worker's PATH.
func SignInCommand(alias, claude, dir string) string {
	return claudeCommand("", alias, claude, dir, " auth login")
}

// SetupCommand is the command, run on the Mac, that runs claude in a terminal (ssh -t) on the worker alias with
// the account's config folder dir ("" the default account), so its first-run setup can be finished there. claude
// is as for SignInCommand.
func SetupCommand(alias, claude, dir string) string {
	return claudeCommand("", alias, claude, dir, "")
}

// claudeCommand is ssh -t alias running claude with args (each with a leading space) and the config folder dir. config
// is the ssh config file the alias is in (ssh -F), as for a cloud worker or one added by its address, whose alias is in
// code-factory's own file and never in ~/.ssh/config; "" is ssh's own.
func claudeCommand(config, alias, claude, dir, args string) string {
	if claude == "" {
		claude = "claude"
	} else if !plainPath(claude) {
		claude = remotePath(claude)
	}
	remote := claude + args
	if dir != "" {
		d := dir
		if !plainPath(d) {
			d = remotePath(d)
		}
		remote = "CLAUDE_CONFIG_DIR=" + d + " " + remote
	}
	if strings.Contains(remote, `\`) { // a folder with a quote or a backslash in its name
		remote = underSh(remote)
	}
	alias = shellWord(alias)
	ssh := "ssh"
	if config != "" {
		ssh += " -F " + shellWord(config)
	}
	return ssh + " -t " + alias + " " + shellQuote(remote)
}

// LoginScript is the script that signs the account whose config folder on the worker is dir ("" the default account,
// CLAUDE_CONFIG_DIR unset) in to claude there, run with no terminal over the worker's connection (Cmd), as the
// console's Sign in runs `claude auth login` here: the folder is made, private, when missing; claude's output is
// the script's; each line the script reads goes to claude's input. ssh's end of a connection leaves a process on the
// worker running when no terminal is there to hang up, so claude reads its input from a pipe the script feeds, and the
// script kills claude once its own input ends: Cancel, a timeout or a dropped connection.
func LoginScript(dir string) string {
	var b strings.Builder
	if dir == "" {
		b.WriteString("unset CLAUDE_CONFIG_DIR\n")
	} else {
		fmt.Fprintf(&b, "CLAUDE_CONFIG_DIR=%s; export CLAUDE_CONFIG_DIR\n", remotePath(dir))
		b.WriteString(`mkdir -p "$CLAUDE_CONFIG_DIR" && chmod 700 "$CLAUDE_CONFIG_DIR" || exit 1` + "\n")
	}
	b.WriteString(`d=$(mktemp -d) || exit 1
trap 'rm -rf "$d"' EXIT
mkfifo "$d/in" || exit 1
exec 3<&0
claude auth login <"$d/in" &
pid=$!
(while IFS= read -r l <&3; do printf '%s\n' "$l"; done; kill "$pid" 2>/dev/null) >"$d/in" &
fwd=$!
wait "$pid"
rc=$?
kill "$fwd" 2>/dev/null
exit "$rc"
`)
	return b.String()
}

// GitHubLoginScript is the script that signs gh in to github.com on the worker with GitHub's one-time code, run with no
// terminal over the worker's connection (Cmd): gh's output, the code in it, is the script's. With no terminal gh prints
// the code and waits, asking nothing and opening no browser; a gh from before 2.5 opens one all the same, so the browser
// it would open is `true`. Its debug output, which can hold the token, is off. gh reads nothing, and like LoginScript's
// claude it is killed once the script's own input ends. Signed in, git on the worker is set to use gh for GitHub, and gh
// to clone over HTTPS: with no terminal, gh auth login itself leaves git alone. Nor does it ask for the workflow scope then,
// as it does in a terminal, and without it GitHub refuses a push that changes .github/workflows.
func GitHubLoginScript() string {
	return gitHubLoginStart + `exec 3<&0
gh auth login --hostname github.com --web --scopes workflow </dev/null &
pid=$!
(while IFS= read -r l <&3; do :; done; kill "$pid" 2>/dev/null) &
watch=$!
wait "$pid"
rc=$?
kill "$watch" 2>/dev/null
[ "$rc" -eq 0 ] || exit "$rc"
` + gitHubLoginEnd
}

// GitHubTokenScript is GitHubLoginScript for a token, the first line the script reads. Only gh's standard input and the
// shell's own memory ever hold it: read and printf are the shell's own, so it is in no command line. A token GitHub
// refuses leaves the sign-in there as it was. gh asks GitHub about a token before it keeps it (as of 2.108), and should
// one keep it first, in its hosts.yml, that file is put back.
func GitHubTokenScript() string {
	return gitHubLoginStart + `umask 077
d=$(mktemp -d) || exit 1
trap 'rm -rf "$d"' EXIT
mkfifo "$d/in" || exit 1
hosts="${GH_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/gh}/hosts.yml"
[ ! -f "$hosts" ] || cat "$hosts" >"$d/hosts" || exit 1
IFS= read -r t && [ -n "$t" ] || { echo "no token came" >&2; exit 1; }
exec 3<&0
gh auth login --hostname github.com --with-token <"$d/in" &
pid=$!
(printf '%s\n' "$t" >"$d/in"; while IFS= read -r l <&3; do :; done; kill "$pid" 2>/dev/null) &
watch=$!
wait "$pid"
rc=$?
kill "$watch" 2>/dev/null
if [ "$rc" -ne 0 ]; then
	if [ -f "$hosts" ]; then
		case "$(cat "$hosts")" in *"$t"*) if [ -f "$d/hosts" ]; then cat "$d/hosts" >"$hosts"; else rm -f "$hosts"; fi ;; esac
	fi
	exit "$rc"
fi
` + gitHubLoginEnd
}

// What GitHubLoginScript and GitHubTokenScript share: before gh auth login, and once it has signed in.
const (
	gitHubLoginStart = `command -v git >/dev/null 2>&1 || { echo "git isn't installed there: install it, then sign in" >&2; exit 1; }
unset GH_DEBUG DEBUG GH_FORCE_TTY
GH_PROMPT_DISABLED=1 GH_BROWSER=true BROWSER=true
export GH_PROMPT_DISABLED GH_BROWSER BROWSER
`
	gitHubLoginEnd = `gh config set --host github.com git_protocol https && gh auth setup-git --hostname github.com && exit 0
echo "gh is signed in, but git there couldn't be set to use it" >&2
exit 1
`
)

// shellWord is s as one word of a shell command, quoted when it needs it.
func shellWord(s string) string {
	if plainPath(s) {
		return s
	}
	return shellQuote(s)
}

// plainPath says whether s needs no quoting for the shell: letters, digits and ._-/, with a ~ only as a leading ~/.
func plainPath(s string) bool {
	rest, _ := strings.CutPrefix(s, "~/")
	if rest == "" {
		return false
	}
	for _, c := range rest {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-/", c)) {
			return false
		}
	}
	return true
}

// Status is where a worker stands.
type Status string

const (
	Ready       Status = "ready"
	NotReady    Status = "not-ready"
	Unreachable Status = "unreachable"
	// Asleep is a Fly Sprite with no jobs: it isn't checked, so it can suspend, until a job is about to start on
	// it. Its readiness keeps what its last check found (LastStatus).
	Asleep Status = "asleep"
)

// RepoTools is a repo's tools a worker needs (config.Repo.WorkerTools): the commands it looks for on a worker, beyond
// the ones every worker needs.
type RepoTools struct {
	Repo  string
	Tools []string
	// Go is the version of Go its go.mod asks for (ToolsOf); "" when it doesn't list go, or none could be read.
	Go string
	// Installs are the operator's own install commands for some of Tools, by name (config.Repo.WorkerToolInstalls).
	Installs map[string]string
}

// Lacks are the tools of tools the check found missing on the worker, in their order. A tool it didn't look for isn't
// counted: a job's start checks the worker afresh for its repo's tools.
func (r Readiness) Lacks(tools []string) []string {
	var out []string
	for _, t := range tools {
		if has, checked := r.Tools[t]; checked && !has {
			out = append(out, t)
		}
	}
	return out
}

// ValidToolName says whether t can be in a repo's tools a worker needs: a command's name (letters, digits and ._+-, not
// starting with -), no path or spaces. The probe looks for no other.
func ValidToolName(t string) bool {
	if t == "" || t[0] == '-' {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._+-", c)) {
			return false
		}
	}
	return true
}

// toolsOf are the tools of needs, each once, in their order.
func toolsOf(needs []RepoTools) []string {
	var out []string
	for _, n := range needs {
		for _, t := range n.Tools {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// Check is the readiness check: ssh gets through with no prompt; the worker runs macOS or Linux on amd64 or arm64;
// tmux, git and gh are there and gh is signed in; node is there, at least the plugin's engines.node; claude is
// there. On a Mac whose login Keychain is locked, no account's sign-in can be read: it is "Keychain locked". Each of
// accounts is signed in to claude.ai and has finished claude's first-run setup: one that hasn't holds back only its own
// repos' jobs (HoldsBack), with a warning, unless none is usable, which makes the worker Not ready; none asked for is
// a note that no repo may run there. It also looks for each of needs' tools: one missing keeps only that repo's jobs off
// the worker (Lacks), with a warning naming the repo and the tool. The common tools are looked for too, only to say which are
// there (Readiness.Common). docker is there only when its daemon answers
// (docker.go). And it asks GitHub whether the sign-in there can push
// to each of accounts' repos: one it can't push to holds back only its own jobs, with a warning (push.go).
// The check itself installs and changes nothing on the worker: an install is a click of its own (internal/install).
func (s SSH) Check(ctx context.Context, alias string, accounts []Account, needs ...RepoTools) Readiness {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	r := Readiness{Checked: time.Now()}
	host, user, proxied := s.target(ctx, alias)
	r.Sprite, r.localNetwork = IsSprite(host), onLocalNetwork(host) && !proxied
	var repos []string
	if !s.cloud(alias) { // a cloud worker's jobs push with a grant
		repos = reposOf(accounts)
	}
	script := s.probe(accounts, repos, toolsOf(needs))
	if r.Sprite {
		script = strings.Replace(script, "export PATH\n", "export PATH\n"+spriteProbe, 1)
	}
	out, err := s.Run(ctx, alias, script)
	if err != nil {
		var u UnreachableError
		if errors.As(err, &u) {
			r.Status, r.Error = Unreachable, u.Msg
			return r
		}
		r.Status = NotReady
		r.add(Problem{Kind: ProblemCheckFailed, Blocks: true, Error: err.Error(), Text: "a readiness check that runs (" + err.Error() + ")"})
		return r
	}
	r.noGhSignIn = s.cloud(alias)
	if s.cloud(alias) || s.addressed(alias) {
		r.sshConfig = s.Config
	}
	r.read(out, alias, accounts, needs)
	// Not read, it is a machine whose packages, and Docker, the operator installs.
	more := ""
	if r.docker.state != "" {
		more = dockerProbe
	}
	sudo := r.lacksOwnSudo()
	if sudo && r.OS == "darwin" {
		more += sudoProbe
	}
	if r.lacksPackages() || sudo && r.OS != "darwin" {
		more += systemProbe
	}
	if more != "" {
		if out, err := s.Run(ctx, alias, more+"exit 0\n"); err == nil {
			r.system = readSystem(r.OS, r.system.root, out)
			r.docker.read(out)
		}
	}
	if r.Sprite {
		lines := strings.Split(string(out), "\n")
		if !s.canHold(ctx, alias, user, slices.Contains(lines, "has fly"), slices.Contains(lines, "sprite-token"),
			slices.Contains(lines, "sprite-refused")) {
			r.found.notes = append(r.found.notes, SpriteNote)
		}
	}
	return r.forAccounts(accounts)
}

// probe is the script the check runs on the worker. It prints one fact a line, and each account's claude auth status
// between claude-begin and claude-end lines. An account whose .claude.json says its first-run setup is finished
// (hasCompletedOnboarding true) gets an onboarded line: the file itself is never printed, as it holds the account's
// details. The default account's is ~/.claude.json, a named account's <its folder>/.claude.json. It is read by the
// shell alone, so a worker needs no grep. repos are those the GitHub sign-in is asked whether it can push to.
func (s SSH) probe(accounts []Account, repos, tools []string) string {
	path := s.Path
	if path == "" {
		path = DefaultPath
	}
	var b strings.Builder
	fmt.Fprintf(&b, "PATH=\"%s:$PATH\"; export PATH\n", path)
	// Each repo tool and each common one, looked for as the built-in ones are; a name that can't be a command's is never
	// sent (ValidToolName).
	for _, t := range union(tools, commonTools) {
		if ValidToolName(t) && t != "docker" {
			fmt.Fprintf(&b, "command -v %s >/dev/null 2>&1 && echo %s\n", shellQuote(t), shellQuote("tool "+t))
		}
	}
	if slices.Contains(tools, "go") {
		// Its own version, not one a go.mod in the home folder would have it fetch.
		b.WriteString(`command -v go >/dev/null 2>&1 && echo "go-version $(GOTOOLCHAIN=local go version 2>/dev/null </dev/null)"` + "\n")
	}
	if slices.Contains(tools, "docker") {
		b.WriteString(dockerCheck())
	}
	b.WriteString(`[ "$(id -u 2>/dev/null)" = 0 ] && echo root
echo "home $HOME"
echo "os $(uname -s)"
echo "arch $(uname -m)"
echo "cpus $(getconf _NPROCESSORS_ONLN 2>/dev/null)"
` + memoryProbe + `for t in tmux git gh claude curl bash apt-get dnf brew; do command -v "$t" >/dev/null 2>&1 && echo "has $t"; done
case "$(uname -s) $(uname -m)" in "Linux aarch64"|"Linux arm64")
	for f in /usr/lib/aarch64-linux-gnu /lib/aarch64-linux-gnu /usr/lib64 /lib64 /usr/lib /lib; do [ -e "$f/libatomic.so.1" ] && echo "has libatomic" && break; done ;;
esac
for f in /lib/ld-musl-*; do [ -e "$f" ] && ! getconf GNU_LIBC_VERSION >/dev/null 2>&1 && echo "has musl" && break; done
if command -v node >/dev/null 2>&1; then echo "node $(node --version 2>/dev/null)"; fi
if command -v gh >/dev/null 2>&1; then
if l=$(gh api user --hostname github.com --jq .login 2>/dev/null) && [ -n "$l" ]; then echo "gh-login $l"
` + pushProbe(repos) + `else gh auth status >/dev/null 2>&1 && echo "gh-auth ok"; fi
fi
if [ "$(uname -s)" = Darwin ]; then security show-keychain-info "$HOME/Library/Keychains/login.keychain-db" >/dev/null 2>&1 || echo "keychain locked"; fi
if command -v claude >/dev/null 2>&1; then
echo "claude-path $(command -v claude)"
` + onboardedFunc)
	// Each sign-in check runs as the job's session will: without the forbidden variables (CLAUDE_CONFIG_DIR among
	// them), from the one list every window uses.
	unset := sessions.UnsetForbidden()
	for i, a := range accounts {
		fmt.Fprintf(&b, "echo claude-begin %d\n", i)
		if a.Dir == "" {
			b.WriteString("(" + unset + "claude auth status --json 2>/dev/null)\n")
		} else {
			fmt.Fprintf(&b, "(%sCLAUDE_CONFIG_DIR=%s; export CLAUDE_CONFIG_DIR; claude auth status --json 2>/dev/null)\n", unset, remotePath(a.Dir))
		}
		b.WriteString("echo; echo claude-end\n")
		fmt.Fprintf(&b, "%s && echo onboarded %d\n", onboarded(a.Dir), i)
	}
	b.WriteString("fi\nexit 0\n")
	return b.String()
}

// onboardedFunc is the shell function onboarded: whether a .claude.json says claude's first-run setup is finished.
const onboardedFunc = `onboarded() {
	while IFS= read -r l || [ -n "$l" ]; do
		case "$l" in *'"hasCompletedOnboarding": true'*|*'"hasCompletedOnboarding":true'*) return 0 ;; esac
	done <"$1"
	return 1
}
`

// onboarded is the shell command that says whether the account whose config folder is dir ("" the default account) has
// finished claude's first-run setup, once onboardedFunc is defined. Claude Code reads its older .config.json in the
// config folder in place of .claude.json when it is there.
func onboarded(dir string) string {
	file, legacy := `"$HOME/.claude.json"`, `"$HOME/.claude/.config.json"`
	if dir != "" {
		file = remotePath(strings.TrimSuffix(dir, "/") + "/.claude.json")
		legacy = remotePath(strings.TrimSuffix(dir, "/") + "/.config.json")
	}
	return fmt.Sprintf(`f=%s; [ -f "$f" ] || f=%s; onboarded "$f" 2>/dev/null`, legacy, file)
}

// remotePath is dir quoted for the worker's shell, a leading ~/ as the worker's home.
func remotePath(dir string) string {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		return `"$HOME"/` + shellQuote(rest)
	}
	return shellQuote(dir)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// read takes in the probe's output from the worker alias into found: each account's findings, and each problem of the
// machine itself (add), what is missing in a fixed order. forAccounts makes the readiness of them.
func (r *Readiness) read(out []byte, alias string, accounts []Account, needs []RepoTools) {
	has := map[string]bool{}
	var osName, arch, claudePath, home string
	ghAuth, keychainLocked := false, false
	nodeFound, nodeVersion, goVersion := false, "", ""
	hasTool, docker := map[string]bool{}, DockerMissing
	auths := map[int]string{}
	onboarded := map[int]bool{}
	cur, inClaude, inPush := 0, false, false
	push := ""
	var body strings.Builder
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if inClaude {
			if line == "claude-end" {
				auths[cur], inClaude = body.String(), false
				body.Reset()
				continue
			}
			body.WriteString(line)
			continue
		}
		if inPush {
			if line == "push-end" {
				push, inPush = body.String(), false
				body.Reset()
				continue
			}
			body.WriteString(line)
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "push-begin":
			inPush = true
		case "os":
			osName = strings.TrimSpace(val)
		case "arch":
			arch = strings.TrimSpace(val)
		case "cpus":
			r.CPUs, _ = strconv.Atoi(strings.TrimSpace(val))
		case "memory", "memory-kb", "memory-limit":
			r.readMemory(key, val)
		case "root":
			r.system.root = true
		case "has":
			has[val] = true
		case "node":
			nodeFound, nodeVersion = true, strings.TrimSpace(val)
		case "go-version":
			goVersion = val
		case "tool":
			hasTool[val] = true
		case "docker":
			docker = DockerState(strings.TrimSpace(val))
		case "gh-auth":
			ghAuth = true
		case "gh-login":
			// Signed in to github.com as this login, whatever gh auth status says of another account or host.
			ghAuth = true
			if !r.noGhSignIn {
				r.GitHubLogin = strings.TrimSpace(val)
			}
		case "keychain":
			keychainLocked = true
		case "claude-path":
			claudePath = val
		case "home":
			home = val
			r.Home = strings.TrimSpace(val)
		case "claude-begin":
			cur, _ = strconv.Atoi(val)
			inClaude = true
		case "onboarded":
			if i, err := strconv.Atoi(val); err == nil {
				onboarded[i] = true
			}
		}
	}
	missing := func(p Problem) {
		p.Blocks = true
		r.add(p)
	}
	if r.OS = goOS(osName); r.OS == "" {
		missing(Problem{Kind: ProblemOS, Found: orUnknown(osName), Text: fmt.Sprintf("macOS or Linux (this is %s)", orUnknown(osName))})
	}
	if r.Arch = goArch(arch); r.Arch == "" {
		missing(Problem{Kind: ProblemCPU, Found: orUnknown(arch), Text: fmt.Sprintf("an amd64 or arm64 CPU (this is %s)", orUnknown(arch))})
	}
	for _, t := range []string{"tmux", "git", "gh"} {
		if !has[t] {
			missing(Problem{Kind: ProblemTool, Tools: []string{t}, Text: t})
		}
	}
	if has["gh"] && !ghAuth && !r.noGhSignIn {
		missing(Problem{Kind: ProblemGitHubSignIn, Text: "gh sign-in"})
	}
	if p, ok := NodeProblem(nodeFound, nodeVersion); ok {
		missing(p)
	}
	r.noCurl, r.noLibatomic = !has["curl"], r.OS == "linux" && r.Arch == "arm64" && !has["libatomic"]
	r.musl, r.noBash = has["musl"], has["musl"] && !has["bash"]
	r.PackageManager = managerOf(r.OS, has)
	r.Common = map[string]bool{}
	for _, t := range commonTools {
		r.Common[t] = hasTool[t]
	}
	hasTool["docker"] = docker == dockerAnswers
	r.readTools(alias, needs, hasTool)
	r.readDocker(alias, docker, needs)
	r.readGo(alias, goVersion, needs)
	if !has["claude"] {
		missing(Problem{Kind: ProblemTool, Tools: []string{"claude"}, Text: "claude"})
	}
	r.found = &findings{alias: alias, problems: r.Problems, claude: has["claude"], keychainLocked: r.OS == "darwin" && keychainLocked,
		cantPush: cantPush(push, reposOf(accounts))}
	if !has["claude"] {
		return
	}
	if !strings.HasPrefix(claudePath, "/") {
		claudePath = "" // not a file (an alias, say): claude on PATH
	} else if rest, ok := strings.CutPrefix(claudePath, strings.TrimSuffix(home, "/")+"/"); ok && home != "" {
		claudePath = "~/" + rest
	}
	r.found.claudePath, r.found.accounts = claudePath, map[string]accountFound{}
	for i, a := range accounts {
		in, id := signedIn(auths[i])
		r.found.accounts[a.Dir] = accountFound{Account: a, signedIn: in, login: id, onboarded: onboarded[i]}
	}
}

// goOS is the OS uname -s names, as Go names it; "" for one code-factory doesn't run on.
func goOS(uname string) string {
	switch uname {
	case "Darwin":
		return "darwin"
	case "Linux":
		return "linux"
	}
	return ""
}

// goArch is the CPU uname -m names, as Go names it; "" for one code-factory doesn't run on.
func goArch(uname string) string {
	switch uname {
	case "x86_64", "amd64":
		return "amd64"
	case "arm64", "aarch64":
		return "arm64"
	}
	return ""
}

// signedIn says whether claude auth status's JSON reports a claude.ai login on Anthropic's own service, and which.
func signedIn(status string) (bool, Identity) {
	var st struct {
		LoggedIn    bool   `json:"loggedIn"`
		AuthMethod  string `json:"authMethod"`
		APIProvider string `json:"apiProvider"`
		Identity
	}
	if json.Unmarshal([]byte(status), &st) != nil {
		return false, Identity{}
	}
	return st.LoggedIn && st.AuthMethod == "claude.ai" && (st.APIProvider == "" || st.APIProvider == "firstParty"), st.Identity
}

// differentLogin is the warning that the account name is signed in on the worker alias as another login than here:
// there and here name both logins, or, both "", neither (as a remote device sees it).
func differentLogin(name, alias, there, here string) string {
	if there == "" || here == "" {
		return fmt.Sprintf("%s is signed in to another login on %s than on the Mac: its jobs there run, and count usage, as that login",
			accountLabel(name), alias)
	}
	return fmt.Sprintf("%s is signed in as %s on %s but %s on the Mac: its jobs there run, and count usage, as %s",
		accountLabel(name), there, alias, here, there)
}

func accountLabel(name string) string {
	if name == "" {
		return "the default account"
	}
	return "the " + name + " account"
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// Aliases are the Host aliases in the ssh config file at path and the files it includes: those without patterns
// (*, ?, !), sorted. A file that can't be read gives none.
func Aliases(path string) []string {
	seen := map[string]bool{}
	readAliases(path, filepath.Dir(path), seen, 0)
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	slices.Sort(out)
	return out
}

func readAliases(path, base string, seen map[string]bool, depth int) {
	if depth > 8 {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// A keyword and its arguments, parted by spaces, tabs or one =.
		key, rest := line, ""
		if i := strings.IndexAny(line, " \t="); i >= 0 {
			key, rest = line[:i], strings.TrimLeft(line[i:], " \t=")
		}
		switch strings.ToLower(key) {
		case "host":
			for _, h := range strings.Fields(rest) {
				if strings.HasPrefix(h, "#") {
					break // a comment ends the line
				}
				h = strings.Trim(h, `"`)
				if !strings.ContainsAny(h, "*?!") {
					seen[h] = true
				}
			}
		case "include":
			for _, pat := range strings.Fields(rest) {
				if strings.HasPrefix(pat, "~/") {
					if home, err := os.UserHomeDir(); err == nil {
						pat = filepath.Join(home, pat[2:])
					}
				} else if !filepath.IsAbs(pat) {
					pat = filepath.Join(base, pat)
				}
				matches, _ := filepath.Glob(pat)
				for _, m := range matches {
					readAliases(m, base, seen, depth+1)
				}
			}
		}
	}
}

// ForRemote is the readiness as a remote device sees it: without what ssh said, which names the Mac's ssh setup, nor
// LocalNetworkNote, which is drawn from that and is for the Mac's settings. It keeps which accounts are signed in on the
// worker, and that one is signed in to another login than on the Mac, but no login's email or organization, no GitHub
// login, and no command to run on the Mac: the page shows those only there. The copy shares nothing with r, which the
// monitor keeps.
func (r Readiness) ForRemote(alias string) Readiness {
	out := r
	out.Error, out.GitHubLogin = "", ""
	out.past, out.found = nil, nil
	out.Notes = slices.DeleteFunc(slices.Clone(r.Notes), func(n string) bool { return n == LocalNetworkNote })
	out.Accounts = make([]AccountCheck, len(r.Accounts))
	out.Warnings = slices.Clone(r.Warnings)
	out.Problems = slices.Clone(r.Problems)
	out.Tools, out.Common = maps.Clone(r.Tools), maps.Clone(r.Common)
	for i, p := range out.Problems {
		if p.Kind == ProblemOtherLogin {
			p.Login, p.MacLogin, p.Text = nil, nil, differentLogin(p.Account, alias, "", "")
			out.Problems[i] = p
		}
		if p.Kind == ProblemReads {
			out.Problems[i].Error = ""
		}
	}
	for i, c := range r.Accounts {
		if c.Differs != "" {
			// Only this account's different-login warning changes: any other warning stays as it is.
			named := differentLogin(c.Name, alias, c.Login, c.Differs)
			for j, w := range out.Warnings {
				if w == named {
					out.Warnings[j] = differentLogin(c.Name, alias, "", "")
				}
			}
			c.Differs = "another login"
		}
		c.Login, c.SignIn, c.Setup = "", "", ""
		out.Accounts[i] = c
	}
	if len(r.Accounts) == 0 {
		out.Accounts = nil
	}
	return out
}

// NodeProblem is what is wrong with a machine's node, found or not and the version it printed; false when it is at
// least the plugin's engines.node: the jobs' skills run the plugin's scripts with it.
func NodeProblem(found bool, version string) (Problem, bool) {
	min := plugin.NodeMinimum()
	p := Problem{Kind: ProblemNode, Need: min, Text: "node >=" + min}
	switch {
	case !found:
	case plugin.ParseVersion(version) == nil:
		// There, but it printed no version: Node's arm64 build without libatomic.so.1, say.
		p.Broken = true
		p.Text += " (the node there doesn't run)"
	case !plugin.AtLeast(version, min):
		p.Found = version
		p.Text += " (this is " + version + ")"
	default:
		return Problem{}, false
	}
	return p, true
}

// readTools notes which of needs' tools the worker has (hasTool) and warns, for each repo lacking one, that none of its
// jobs run there.
func (r *Readiness) readTools(alias string, needs []RepoTools, hasTool map[string]bool) {
	tools := toolsOf(needs)
	if len(tools) == 0 {
		return
	}
	r.installs = installsOf(needs)
	r.Tools = map[string]bool{}
	for _, t := range tools {
		r.Tools[t] = hasTool[t] && ValidToolName(t)
	}
	for _, n := range needs {
		lacks := slices.DeleteFunc(r.Lacks(n.Tools), func(t string) bool { return t == "docker" }) // readDocker says why
		if len(lacks) > 0 {
			r.add(Problem{Kind: ProblemRepoTools, Repos: []string{n.Repo}, Tools: lacks, Text: LacksWarning(n.Repo, alias, lacks)})
		}
	}
}

// LacksWarning is the warning that the worker alias lacks commands repo's jobs need on a worker.
func LacksWarning(repo, alias string, tools []string) string {
	return fmt.Sprintf("%s needs %s on %s: none of its jobs run there until %s installed there (or taken off the repo's \"Commands its jobs need on a worker\" list)",
		repo, strings.Join(tools, ", "), alias, map[bool]string{true: "it is", false: "they are"}[len(tools) == 1])
}
