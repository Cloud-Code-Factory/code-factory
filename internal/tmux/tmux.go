// Package tmux runs tmux for code-factory, on this Mac or on a worker over ssh: it opens, lists and kills the jobs'
// windows, reads a pane's screen to tell what the Claude Code session in it is doing, types into panes, and makes the
// views a browser terminal attaches to.
//
// Only a pane id (%N) or a window id (@N), as tmux printed it, is ever a -t target: a string from a browser could be
// a target expression, so every exported function taking an id checks its form before running anything.
package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/slowness"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
)

// Tmux is one tmux server: this machine's, or a worker's when Over is set.
type Tmux struct {
	Bin    string   // the tmux binary ("tmux", or a fake in tests)
	Socket string   // when set, a server of its own: tmux -L <Socket>
	Env    []string // when set, the environment tmux runs with; nil inherits this process's
	Host   string   // the machine Over reaches, which tells its tmux from another's; "" for this one
	// Over, when set, runs a shell script on another machine (over ssh), with a terminal when tty is true.
	Over func(ctx context.Context, script string, tty bool) *exec.Cmd
	// Refused, when set, is told of each call whose SSH session the other machine refused.
	Refused func(err error)

	// Kept, when set, carries this machine's calls instead of a tmux process for each (Connection). Not used with Over.
	Kept *Connection

	Limit time.Duration // when set, the time limit on one call instead of the usual (tests only)
	Mac   *slowness.Mac // told how long each call on the Mac takes; nil on a worker
}

var (
	paneID   = regexp.MustCompile(`^%[0-9]{1,6}$`)
	windowID = regexp.MustCompile(`^@[0-9]{1,6}$`)
)

// IsPane says whether s is a pane id as tmux prints it.
func IsPane(s string) bool { return paneID.MatchString(s) }

func checkPane(pane string) error {
	if !paneID.MatchString(pane) {
		return fmt.Errorf("%q is not a pane id", pane)
	}
	return nil
}

func checkWindow(w string) error {
	if !windowID.MatchString(w) {
		return fmt.Errorf("%q is not a window id", w)
	}
	return nil
}

// callLimit is the time limit on one tmux call: a busy Mac can hold any program up for seconds, and a worker's call may
// first have to wait for ssh to connect.
const callLimit = 20 * time.Second

// limit is the time limit on one call.
func (t *Tmux) limit() time.Duration {
	if t.Limit > 0 {
		return t.Limit
	}
	return callLimit
}

// Remote says whether this tmux runs on another machine.
func (t *Tmux) Remote() bool { return t.Over != nil }

// argv is tmux's arguments for a call: -L <Socket> first when there is a socket, then a as given.
func (t *Tmux) argv(a []string) []string {
	if t.Socket == "" {
		return a
	}
	return append([]string{"-L", t.Socket}, a...)
}

// shellQuote quotes s for a POSIX shell, as one word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// execLine is a shell line that runs Bin with args, each quoted so the shell passes exactly these words.
func (t *Tmux) execLine(args []string) string {
	var b strings.Builder
	b.WriteString("exec ")
	b.WriteString(shellQuote(t.Bin))
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(shellQuote(a))
	}
	return b.String()
}

// Command is the command that runs tmux with a, here or on the other machine.
func (t *Tmux) Command(ctx context.Context, a ...string) *exec.Cmd {
	args := t.argv(a)
	if t.Over != nil {
		return t.Over(ctx, t.execLine(args), false)
	}
	cmd := exec.CommandContext(ctx, t.Bin, args...)
	cmd.Env = t.Env
	return cmd
}

// Run runs tmux with a, within a time limit, and returns what it printed. A failure returns nothing printed, names the
// subcommand, carries tmux's own message, and wraps the underlying error (and, past the time limit,
// context.DeadlineExceeded).
func (t *Tmux) Run(ctx context.Context, a ...string) (string, error) {
	return t.runInput(ctx, nil, a...)
}

// runInput is Run with input on tmux's stdin, which only a process of its own has.
func (t *Tmux) runInput(ctx context.Context, input []byte, a ...string) (out string, err error) {
	ctx, cancel := context.WithTimeout(ctx, t.limit())
	defer cancel()
	ended := t.Mac.Begin() // once, however the call is made
	defer func() { ended(!cutOff(err)) }()
	if t.Kept == nil || t.Over != nil {
		return t.process(ctx, input, a)
	}
	if input == nil {
		if out, err, ok := t.Kept.call(ctx, t, a); ok {
			return out, failure(a, said(err), err)
		}
	}
	out, err = t.process(ctx, input, a)
	if err == nil {
		t.Kept.answered(t, a)
	}
	return out, err
}

// process makes a call as a tmux process of its own.
func (t *Tmux) process(ctx context.Context, input []byte, a []string) (string, error) {
	cmd := t.Command(ctx, a...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = time.Second
	}
	err := cmd.Run()
	if t.Over != nil && ctx.Err() == nil {
		if refused, ok := sshrefusal.In(stdout.String(), stderr.String()); ok && (err != nil || !refused.SpendLimit) {
			err = failure(a, "", refused)
			if t.Refused != nil {
				t.Refused(err)
			}
			return "", err
		}
	}
	if err == nil {
		return stdout.String(), nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
		err = fmt.Errorf("%w (%w)", err, ctxErr)
	}
	return "", failure(a, stderr.String(), err)
}

// failure is the error of the call a that failed with err (nil: it didn't), tmux saying msg.
func failure(a []string, msg string, err error) error {
	if err == nil {
		return nil
	}
	sub := ""
	if len(a) > 0 {
		sub = a[0]
	}
	if msg = strings.TrimSpace(msg); msg != "" {
		msg = ": " + msg
	}
	return fmt.Errorf("tmux %s%s: %w", sub, msg, err)
}

// Unreachable says whether err means the other machine couldn't be reached: ssh failed to connect (exit status 255),
// its SSH side refused the session (sshrefusal), or the call timed out. Never for this machine's tmux.
func (t *Tmux) Unreachable(err error) bool {
	if t.Over == nil || err == nil {
		return false
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 255 || errors.As(err, new(sshrefusal.Error)) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

// ErrGone is Locate's error when tmux answered that the pane isn't there. Any other error is a lookup that failed, which
// says nothing about the pane.
var ErrGone = errors.New("no such pane")

// Gone or not responding: a pane, window, session or server is gone only when tmux itself answers that it isn't there
// (Gone). Any other failure (a time limit, a cancelled request, a machine that can't be reached, a tmux that failed)
// says nothing about it: it is not responding. This is the one place that tells the two apart.

// notThere is what tmux says (exit status 1) when it looked and what it was asked for isn't there ("no current target": a
// server that holds no session), and noServer when no server is running to have it.
var (
	notThere = regexp.MustCompile(`(?m)(^|: )(can't find (pane|window|session)|no current target)`)
	noServer = regexp.MustCompile(`(?m)(^|: )(no server running on |error connecting to .*\(No such file or directory\))`)
)

// Gone is whether err, from a call of this package, is tmux's own answer that what it was asked for isn't there.
func Gone(err error) bool {
	return saysNoServer(err) || answered(err) && notThere.MatchString(err.Error())
}

// saysNoServer is whether err is tmux's own answer that no server is running.
func saysNoServer(err error) bool { return answered(err) && noServer.MatchString(err.Error()) }

// answered is whether err is a tmux that ran and refused, in time.
func answered(err error) bool {
	var exit *exec.ExitError
	refused := errors.As(err, &exit) && exit.ExitCode() == 1 || errors.As(err, new(errRefused))
	return refused && !cutOff(err)
}

// cutOff is whether err is a call given up before tmux answered. tmux may have carried it out, or do so yet: one that
// changes something is never sent again.
func cutOff(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// FromSlowMac is whether err is a call that got no answer in time from a Mac that is slow, which the log says once
// already (slowness.Mac): it needs no line of its own.
func (t *Tmux) FromSlowMac(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) && t.Mac.Slow()
}

// unread is the state of a pane whose read failed with err.
func unread(err error) string {
	if Gone(err) {
		return StateGone
	}
	return StateNotResponding
}

// literalArg makes s arrive as itself: tmux reads a word ending in ; as a command separator and drops the ;.
func literalArg(s string) string {
	if strings.HasSuffix(s, ";") {
		return s[:len(s)-1] + `\;`
	}
	return s
}

func literalArgs(a []string) []string {
	out := make([]string, len(a))
	for i, s := range a {
		out[i] = literalArg(s)
	}
	return out
}

// Pane states.
const (
	StateBusy       = "busy"
	StatePermission = "needs-permission"
	StateInput      = "needs-input"
	StateTrust      = "needs-trust"
	StateFirstRun   = "needs-setup"
	StateIdle       = "idle"
	StateDead       = "dead"
	StateGone       = "gone" // tmux answered that the pane, or its server, isn't there
	// StateNotResponding: the screen couldn't be read, which says nothing of the session.
	StateNotResponding = "not-responding"
)

// Capture is pane's screen as plain text, with tmux's own line wraps joined, and with history lines of scrollback
// above it when history > 0.
func (t *Tmux) Capture(ctx context.Context, pane string, history int) (string, error) {
	if err := checkPane(pane); err != nil {
		return "", err
	}
	args := []string{"capture-pane", "-p", "-J", "-t", pane}
	if history > 0 {
		args = append(args, "-S", "-"+strconv.Itoa(history))
	}
	return t.Run(ctx, args...)
}

// PaneState is what the session in pane is doing.
func (t *Tmux) PaneState(ctx context.Context, pane string) string {
	state, _, _, _ := t.PaneStateServer(ctx, pane)
	return state
}

// PaneStateAgents is PaneStateServer without the server's pid.
func (t *Tmux) PaneStateAgents(ctx context.Context, pane string) (state string, agents bool, screen string) {
	state, agents, screen, _ = t.PaneStateServer(ctx, pane)
	return state, agents, screen
}

// PaneStateServer reads pane: its state, whether background tasks are still running after the last turn,
// the screen it read, and the pid of the tmux server that answered (0 when none did).
func (t *Tmux) PaneStateServer(ctx context.Context, pane string) (state string, agents bool, screen string, server int) {
	if !IsPane(pane) {
		return StateGone, false, "", 0
	}
	if t.Over != nil { // one round trip, not two
		out, err := t.Run(ctx, paneArgs(pane)...)
		if err != nil {
			return unread(err), false, "", 0
		}
		r := readPane(out)
		return r.State, r.Agents, r.Screen, r.Server
	}
	out, err := t.Run(ctx, "display-message", "-p", "-t", pane, paneFormat)
	if err != nil {
		return unread(err), false, "", 0
	}
	r := readPane(out + "\n")
	if r.State == StateDead || r.State == StateNotResponding {
		return r.State, false, "", r.Server
	}
	screen, err = t.Capture(ctx, pane, 0)
	if err != nil {
		return unread(err), false, "", r.Server
	}
	return screenState(screen), agentsRunning(screen), screen, r.Server
}

// PaneRead is what one read of a pane found, as PaneStateServer gives it.
type PaneRead struct {
	State  string
	Agents bool   // background tasks (agents, shells, monitors) still run after the last turn
	Screen string // "" when it couldn't be read, or the pane is dead
	Server int    // the pid of the tmux server that answered; 0 when none did
}

const paneFormat = "#{pane_dead} #{pid}"

// paneArgs is the one tmux call that reads pane: its paneFormat line, then its screen as Capture reads it.
func paneArgs(pane string) []string {
	return []string{"display-message", "-p", "-t", pane, paneFormat, ";", "capture-pane", "-p", "-J", "-t", pane}
}

// readPane reads what paneArgs' call printed.
func readPane(out string) PaneRead {
	first, screen, _ := strings.Cut(out, "\n")
	f := strings.Fields(first)
	if len(f) == 0 {
		return PaneRead{State: StateNotResponding}
	}
	r := PaneRead{}
	if len(f) > 1 {
		r.Server, _ = strconv.Atoi(f[1])
	}
	if f[0] == "1" {
		r.State = StateDead
		return r
	}
	r.State, r.Agents, r.Screen = screenState(screen), agentsRunning(screen), screen
	return r
}

// PaneScript is an sh line that reads pane with tmux (its sh words, with its server), for a script that reads more on
// the same round trip; ParsePane reads what it prints. "" for what is no pane id.
func PaneScript(tmux, pane string) string {
	if !IsPane(pane) {
		return ""
	}
	var b strings.Builder
	b.WriteString(tmux)
	for _, a := range paneArgs(pane) {
		b.WriteString(" " + shellQuote(a))
	}
	return b.String() + ` 2>&1; printf '\n%s' "$?"`
}

// ParsePane reads what PaneScript printed, whole: tmux's answer, then on the last line its exit status.
func ParsePane(out string) PaneRead {
	i := strings.LastIndexByte(out, '\n')
	switch {
	case i < 0:
		return PaneRead{State: StateNotResponding}
	case out[i+1:] == "0":
		return readPane(out[:i])
	case out[i+1:] == "1" && (notThere.MatchString(out[:i]) || noServer.MatchString(out[:i])):
		return PaneRead{State: StateGone}
	}
	return PaneRead{State: StateNotResponding}
}

// SendKeys sends keys into pane: as literal characters, or as one named tmux key (such as Enter).
func (t *Tmux) SendKeys(ctx context.Context, pane, keys string, literal bool) error {
	if err := checkPane(pane); err != nil {
		return err
	}
	if literal {
		_, err := t.Run(ctx, "send-keys", "-t", pane, "-l", "--", literalArg(keys))
		return err
	}
	_, err := t.Run(ctx, "send-keys", "-t", pane, keys)
	return err
}

// Most text one tmux call carries, and most one send-keys word carries: tmux refuses a command over its message size
// (about 16 KiB). Over ssh, an apostrophe takes 16 bytes of the one word the command is (workers.SSH.Cmd), which Linux
// holds to 128 KiB.
const (
	maxChunk = 6 << 10
	maxBatch = 6 << 10
)

// keyNames are the escape sequences Type gives tmux as keys, so tmux encodes them as the pane's app asked.
var keyNames = map[string]string{
	"\x1bOA": "Up", "\x1bOB": "Down", "\x1bOC": "Right", "\x1bOD": "Left", "\x1bOH": "Home", "\x1bOF": "End",
	"\x1b[A": "Up", "\x1b[B": "Down", "\x1b[C": "Right", "\x1b[D": "Left", "\x1b[H": "Home", "\x1b[F": "End",
	"\x1bOP": "F1", "\x1bOQ": "F2", "\x1bOR": "F3", "\x1bOS": "F4",
}

// Type sends a frame of a browser terminal's keystrokes into pane, in order. A bracketed paste in it is pasted by tmux,
// so its markers reach only a program that asked for them.
func (t *Tmux) Type(ctx context.Context, pane string, data []byte) error {
	if err := checkPane(pane); err != nil {
		return err
	}
	before, text, after, ok := cutPaste(data)
	if err := t.typeKeys(ctx, pane, before); err != nil || !ok {
		return err
	}
	if err := t.paste(ctx, pane, text); err != nil {
		return err
	}
	return t.typeKeys(ctx, pane, after)
}

// typeKeys sends keystrokes into pane, in order, markers of a paste included.
func (t *Tmux) typeKeys(ctx context.Context, pane string, data []byte) error {
	var batch []string
	size := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, err := t.Run(ctx, batch...)
		batch, size = nil, 0
		return err
	}
	add := func(n int, cmd ...string) error {
		if len(batch) > 0 && size+n > maxBatch {
			if err := flush(); err != nil {
				return err
			}
		}
		if len(batch) > 0 {
			batch = append(batch, ";")
		}
		batch = append(batch, cmd...)
		size += n
		return nil
	}
	var text []byte
	sendText := func() error {
		for len(text) > 0 {
			n := min(len(text), maxChunk)
			for n < len(text) && n > 0 && !isRuneStart(text[n]) {
				n--
			}
			if n == 0 {
				n = min(len(text), maxChunk)
			}
			if err := add(n, "send-keys", "-t", pane, "-l", "--", literalArg(string(text[:n]))); err != nil {
				return err
			}
			text = text[n:]
		}
		return nil
	}
	for i := 0; i < len(data); {
		key := ""
		width := 1
		if data[i] == 0 {
			key = "C-Space"
		} else if data[i] == 0x1b && i+3 <= len(data) {
			key = keyNames[string(data[i:i+3])]
			width = 3
		}
		if key == "" {
			text = append(text, data[i])
			i++
			continue
		}
		if err := sendText(); err != nil {
			return err
		}
		if err := add(len(key), "send-keys", "-t", pane, key); err != nil {
			return err
		}
		i += width
	}
	if err := sendText(); err != nil {
		return err
	}
	return flush()
}

// isRuneStart says whether b can begin a UTF-8 character (it isn't a continuation byte).
func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// Locate finds the session and window holding pane. ErrGone when tmux answered that there is no such pane.
func (t *Tmux) Locate(ctx context.Context, target string) (session, window string, err error) {
	session, window, _, err = t.LocateServer(ctx, target)
	return session, window, err
}

// LocateServer is Locate, with the pid of the tmux server that answered: ids start over with a new server, so a pane or
// window id is the same one only on the same server.
func (t *Tmux) LocateServer(ctx context.Context, target string) (session, window, server string, err error) {
	if err := checkPane(target); err != nil {
		return "", "", "", err
	}
	out, err := t.Run(ctx, "display-message", "-p", "-t", target, "#{?window_id,#{pid},} #{window_id} #{session_name}")
	if Gone(err) {
		return "", "", "", fmt.Errorf("%w: %w", ErrGone, err)
	}
	if err != nil {
		return "", "", "", err
	}
	if out != "" && strings.TrimSpace(out) == "" { // display-message fills the format with nothing for a pane it can't find
		return "", "", "", fmt.Errorf("%w: %s", ErrGone, target)
	}
	server, rest, _ := strings.Cut(strings.TrimRight(out, "\r\n"), " ")
	window, session, _ = strings.Cut(rest, " ")
	if !windowID.MatchString(window) || session == "" {
		return "", "", "", fmt.Errorf("tmux gave %q for %s", out, target)
	}
	return session, window, server, nil
}

// ViewPrefix begins every view's session name.
const ViewPrefix = "web-"

// placeholder is the command of a view's throwaway first window, given to tmux as words so it runs with no shell
// (a shell killed while starting can hang opening its terminal and keep its pty).
var placeholder = []string{"sleep", "30"}

// viewName is window's view: the same for the same window, always, and the name views had before the rewrite,
// so those are found again rather than left behind.
func viewName(window string) string { return ViewPrefix + "w" + strings.TrimPrefix(window, "@") }

// viewStatus is the commands that give view a blank, quiet status row.
func viewStatus(view string) []string {
	t := "=" + view + ":" // set-option reads a pane target, where an exact session name needs its colon
	return []string{
		"set-option", "-t", t, "status", "on", ";",
		"set-option", "-t", t, "status-format[0]", "", ";",
		"set-option", "-t", t, "status-style", "bg=default,fg=colour244",
	}
}

// holds says whether view exists and has window in it. An error is a tmux that couldn't say.
func (t *Tmux) holds(ctx context.Context, view, window string) (bool, error) {
	out, err := t.Run(ctx, "list-windows", "-t", "="+view, "-F", "#{window_id}")
	if Gone(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return slices.Contains(strings.Fields(out), window), nil
}

// NewView returns the view of window, making it when there is none: a session of its own holding just that window,
// linked in, for a browser terminal to attach to.
func (t *Tmux) NewView(ctx context.Context, window string) (string, error) {
	if err := checkWindow(window); err != nil {
		return "", err
	}
	view := viewName(window)
	there, err := t.holds(ctx, view, window)
	if err != nil {
		return "", err // it may be there, with other terminals attached to it
	}
	if there {
		// The status row is cosmetic: a view that exists is still one to attach to when restyling it fails.
		_, _ = t.Run(ctx, viewStatus(view)...)
		return view, nil
	}
	args := append([]string{"new-session", "-d", "-s", view}, literalArgs(placeholder)...)
	args = append(args, ";", "link-window", "-a", "-d", "-s", window, "-t", "="+view+":^",
		";", "kill-window", "-t", "="+view+":^")
	_, err = t.Run(ctx, args...)
	there = err == nil
	if err != nil {
		var herr error
		if there, herr = t.holds(ctx, view, window); herr != nil {
			return "", err // as above; a half-made one goes by itself, with its placeholder
		}
	}
	if there { // after a failure: another terminal made it
		// Styled in a call of its own: tmux stops a command sequence at its first error, and a status row that can't
		// be set mustn't keep the window from being linked in.
		_, _ = t.Run(ctx, viewStatus(view)...)
		return view, nil
	}
	// The window is gone, or the view couldn't be made: leave no half-made view, and so no placeholder, behind.
	_, _ = t.Run(ctx, "kill-session", "-t", "="+view)
	return "", err
}

// AttachArgs is the tmux argv a browser terminal runs to attach to view: with ignoreSize, as a client whose size
// doesn't count while another's does. ClientName says its client's name, by id.
func (t *Tmux) AttachArgs(view, id string, ignoreSize bool) []string {
	a := []string{"-u", "-T", "hyperlinks,clipboard", "attach-session", "-E"}
	if ignoreSize {
		a = append(a, "-f", "ignore-size")
	}
	return t.argv(append(a, "-t", "="+view, ";", "set-option", "-F", "-t", "="+view+":", clientOption(id), "#{client_name}"))
}

// Attach is the command a browser terminal runs, on its pty, to attach to view (AttachArgs).
func (t *Tmux) Attach(ctx context.Context, view, id string, ignoreSize bool) *exec.Cmd {
	args := t.AttachArgs(view, id, ignoreSize)
	if t.Over != nil {
		return t.Over(ctx, "TERM=xterm-256color; export TERM; "+t.execLine(args), true)
	}
	cmd := exec.CommandContext(ctx, t.Bin, args...)
	env := t.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color")
	return cmd
}

// PanesInMode says, for every pane on the server, whether it is in a mode (such as copy mode).
func (t *Tmux) PanesInMode(ctx context.Context) (map[string]bool, error) {
	out, err := t.Run(ctx, "list-panes", "-a", "-F", "#{pane_id} #{pane_in_mode}")
	if err != nil {
		return nil, err
	}
	modes := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		id, mode, _ := strings.Cut(strings.TrimSpace(l), " ")
		if IsPane(id) {
			modes[id] = mode == "1"
		}
	}
	return modes, nil
}

// TerminalOption is the window option holding a blank terminal's id on its window; a rename by hand keeps it.
// Scripts on workers read and set it by this name.
const TerminalOption = "@code-factory-terminal"

// Window is one tmux window.
type Window struct {
	ID       string // "@3"
	Name     string
	Pane     string // "%12"
	Dead     bool
	Terminal string // the TerminalOption value; "" when unset
}

// windowPlaceholder is what a new window runs until its options are set, as words so no shell runs.
var windowPlaceholder = []string{"sleep", "60"}

// NewWindow opens a window named name in session (made when missing), running argv (no shell) in dir. With keepDead
// the window stays, dead, when the command exits; otherwise it goes. terminal, when set, marks the window with a
// blank terminal's id.
func (t *Tmux) NewWindow(ctx context.Context, session, name, dir string, keepDead bool, terminal string, argv []string) (Window, error) {
	if len(argv) == 0 {
		return Window{}, errors.New("no command for the window")
	}
	if _, err := t.Run(ctx, "has-session", "-t", "="+session); err != nil {
		if cutOff(err) || t.Unreachable(err) {
			return Window{}, err // nothing says it is missing
		}
		if _, err := t.Run(ctx, "new-session", "-d", "-s", literalArg(session), "-n", "home", "-x", "200", "-y", "50"); err != nil {
			if _, again := t.Run(ctx, "has-session", "-t", "="+session); again != nil {
				return Window{}, err
			}
		}
	}
	args := []string{"new-window", "-d", "-P", "-F", "#{window_id} #{pane_id}", "-t", "=" + session + ":",
		"-n", literalArg(name), "-c", literalArg(dir)}
	out, err := t.Run(ctx, append(args, windowPlaceholder...)...)
	if err != nil {
		return Window{}, err
	}
	id, pane, _ := strings.Cut(strings.TrimSpace(out), " ")
	if !windowID.MatchString(id) || !paneID.MatchString(pane) {
		return Window{}, fmt.Errorf("tmux new-window gave %q", out)
	}
	remain := "off"
	if keepDead {
		remain = "on"
	}
	set := []string{
		"set-option", "-w", "-t", id, "remain-on-exit", remain, ";",
		"set-option", "-w", "-t", id, "window-size", "latest", ";",
	}
	if terminal != "" {
		set = append(set, "set-option", "-w", "-t", id, TerminalOption, literalArg(terminal), ";")
	}
	set = append(set, "respawn-pane", "-k", "-t", pane, "-c", literalArg(dir))
	set = append(set, literalArgs(argv)...)
	if _, err := t.Run(ctx, set...); err != nil {
		_, _ = t.Run(ctx, "kill-window", "-t", id)
		return Window{}, err
	}
	return Window{ID: id, Name: name, Pane: pane, Terminal: terminal}, nil
}

// SizeToLatest makes window take the size of the client that used it last.
func (t *Tmux) SizeToLatest(ctx context.Context, w string) error {
	if err := checkWindow(w); err != nil {
		return err
	}
	_, err := t.Run(ctx, "set-option", "-w", "-t", w, "window-size", "latest")
	return err
}

// WindowsFormat is the list-windows format ParseWindows reads: window id, pane id, pane-dead flag, the TerminalOption
// value, and the name last, since a name can hold spaces.
const WindowsFormat = "#{window_id} #{pane_id} #{pane_dead} #{" + TerminalOption + "} #{window_name}"

// ParseWindows reads list-windows output in WindowsFormat, skipping lines it can't read.
func ParseWindows(out string) []Window {
	var ws []Window
	for _, l := range strings.Split(out, "\n") {
		f := strings.SplitN(l, " ", 5)
		if len(f) != 5 || !windowID.MatchString(f[0]) || !paneID.MatchString(f[1]) {
			continue
		}
		ws = append(ws, Window{ID: f[0], Pane: f[1], Dead: f[2] == "1", Terminal: f[3], Name: f[4]})
	}
	return ws
}

// Windows lists session's windows in order; none when tmux answers that there is no such session or no server.
func (t *Tmux) Windows(ctx context.Context, session string) ([]Window, error) {
	out, err := t.Run(ctx, "list-windows", "-t", "="+session, "-F", WindowsFormat)
	if t.Unreachable(err) || cutOff(err) {
		return nil, err // has-session would only wait as long again
	}
	if err != nil {
		if _, herr := t.Run(ctx, "has-session", "-t", "="+session); Gone(herr) {
			return nil, nil
		}
		return nil, err
	}
	return ParseWindows(out), nil
}

// KillWindow kills a window, by its id only.
func (t *Tmux) KillWindow(ctx context.Context, window string) error {
	if err := checkWindow(window); err != nil {
		return err
	}
	_, err := t.Run(ctx, "kill-window", "-t", window)
	return err
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// SafeName is whether s has only the characters WindowName keeps.
func SafeName(s string) bool { return s != "" && !unsafeName.MatchString(s) }

// maxWindowName is the longest name WindowName gives.
const maxWindowName = 40

// WindowName makes label safe as a window name: tmux reads : and . in a target.
func WindowName(label string) string {
	s := strings.Trim(unsafeName.ReplaceAllString(label, "-"), "-")
	if len(s) > maxWindowName {
		s = strings.TrimRight(s[:maxWindowName], "-")
	}
	return s
}

// WindowNameEnding is WindowName for head+tail, with head shortened rather than tail when the whole is too long. tail
// must be safe in a window name.
func WindowNameEnding(head, tail string) string {
	head = WindowName(head)
	if most := max(0, maxWindowName-len(tail)); len(head) > most {
		head = strings.TrimRight(head[:most], "-")
	}
	return WindowName(head + tail)
}

// ServerPID is the tmux server's pid, or 0 when no server runs.
func (t *Tmux) ServerPID(ctx context.Context) (int, error) {
	out, err := t.Run(ctx, "display-message", "-p", "#{pid}")
	if err != nil {
		if saysNoServer(err) {
			return 0, nil
		}
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("tmux gave %q for its pid", out)
	}
	return pid, nil
}

// PIDsFormat is the list-panes format ParsePIDs reads.
const PIDsFormat = "#{pane_id} #{pane_dead} #{pane_pid}"

// PanePIDs maps every live pane on the server to its root process's pid; none when no server runs.
func (t *Tmux) PanePIDs(ctx context.Context) (map[string]int, error) {
	out, err := t.Run(ctx, "list-panes", "-a", "-F", PIDsFormat)
	if Gone(err) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParsePIDs(out), nil
}

// ParsePIDs reads list-panes output in PIDsFormat, skipping dead panes and lines it can't read.
func ParsePIDs(out string) map[string]int {
	pids := map[string]int{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) != 3 || !IsPane(f[0]) || f[1] == "1" {
			continue
		}
		if pid, err := strconv.Atoi(f[2]); err == nil && pid > 0 {
			pids[f[0]] = pid
		}
	}
	return pids
}
