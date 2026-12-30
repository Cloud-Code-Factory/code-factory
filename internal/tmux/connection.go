package tmux

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// Connection is one tmux client in control mode (tmux -C) kept attached to Session on this machine's tmux server, which
// Run sends its calls over instead of starting a tmux for each (ADR 0022). It is only a shortcut: while it is down or
// busy, a call runs as a process of its own.
//
// It carries one call at a time. So a call that hangs holds up no other, and when it is cut off it is the only one whose
// answer is lost.
type Connection struct {
	Session string // the session it attaches to; opening it never makes one

	mu      sync.Mutex
	live    *link         // the open one; nil while there is none
	opening bool          // one is being opened
	wait    time.Duration // how long to leave it after the last failure to open one, and until when
	until   time.Time
	logged  bool // that tmux refused one
}

// The wait before opening it is tried again: from firstWait, doubled at each failure up to mostWait.
const (
	firstWait = time.Second
	mostWait  = time.Minute
)

// busyLimit is how long a call may be out before others stop waiting for it and run as processes of their own.
const busyLimit = 250 * time.Millisecond

// call sends the call a over the connection. ok is false when it must run as a process of its own: it wasn't sent, or only
// asked something and the connection closed before the answer.
func (k *Connection) call(ctx context.Context, t *Tmux, a []string) (out string, err error, ok bool) {
	cmds := commands(a)
	if len(cmds) == 0 || slices.ContainsFunc(a, func(s string) bool { return strings.Contains(s, "\x00") }) {
		return "", nil, false // for a process to refuse
	}
	l := k.get()
	if l == nil || !l.take(ctx) {
		return "", nil, false
	}
	defer l.release()
	out, err = l.ask(ctx, commandLine(cmds, l.path), len(cmds) == 1 && cmds[0][0] != "if-shell")
	if errors.As(err, new(errCut)) && onlyAsks(cmds) {
		return "", nil, false
	}
	return out, err, true
}

// get is the open connection, or nil while there is none.
func (k *Connection) get() *link {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.live != nil && !k.live.usable() {
		k.live.close()
		k.live = nil
	}
	return k.live
}

// answered is told that tmux answered the call a, made by a process while the connection was down or busy: with none
// open, one is opened in the background, unless that failed just now. Never before tmux has answered: a client that comes
// as the server starts, with no session yet, can end it.
func (k *Connection) answered(t *Tmux, a []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if slices.Contains(a, "new-session") { // the session may be there now, whatever failed before
		k.wait, k.until = 0, time.Time{}
	}
	if k.live == nil && !k.opening && !time.Now().Before(k.until) {
		k.opening = true
		go k.open(t)
	}
}

// open opens the connection, which nobody waits for.
func (k *Connection) open(t *Tmux) {
	ctx, cancel := context.WithTimeout(context.Background(), t.limit())
	defer cancel()
	l, err := t.attachControl(ctx, k.Session)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.opening = false
	if err == nil {
		k.live, k.wait, k.until = l, 0, time.Time{}
		return
	}
	k.wait = min(max(2*k.wait, firstWait), mostWait)
	k.until = time.Now().Add(k.wait)
	if answered(err) && !Gone(err) && !k.logged {
		k.logged = true
		slog.Warn("tmux: it takes no connection in control mode, so each call starts a tmux of its own", "error", err.Error())
	}
}

// closeLimit is how long a connection given up may take to close.
const closeLimit = 5 * time.Second

// link is one opened connection.
type link struct {
	session string
	path    string // the PATH code-factory's tmux runs with
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	stderr  bytes.Buffer // whole once exited is closed
	socket  string       // the server's socket, and the file it was when this was opened
	file    os.FileInfo

	turn chan struct{} // holds a value while a call is out
	once sync.Once
	gone chan struct{} // closed once it can't be used any more

	exited chan struct{} // closed once its process has ended

	mu      sync.Mutex
	since   time.Time // when the call that is out was sent
	asked   *question
	refusal string // what tmux said as it refused to attach
}

// question is a call that is out, and what has been answered so far.
type question struct {
	end    string // what tmux prints once the call is over
	out    strings.Builder
	errs   []string
	blocks int // the answers so far, one for each command
	done   chan struct{}
}

// attachControl opens a connection to session. -N keeps tmux from starting a server for it. It leaves the session's
// terminals alone: with ignore-size it has no say in a window's size, and with no-output it is sent no pane's output.
func (t *Tmux) attachControl(ctx context.Context, session string) (*link, error) {
	cmd := t.Command(context.Background(), "-N", "-C",
		"attach-session", "-E", "-f", "ignore-size,no-output", "-t", "="+session)
	l := &link{session: session, cmd: cmd, turn: make(chan struct{}, 1),
		gone: make(chan struct{}), exited: make(chan struct{})}
	for _, v := range cmd.Environ() {
		if p, ok := strings.CutPrefix(v, "PATH="); ok {
			l.path = p
		}
	}
	cmd.Stderr = &l.stderr
	cmd.WaitDelay = time.Second
	var err error
	if l.stdin, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	// A pipe of our own, not StdoutPipe, which would have the process waited for only once all it printed was read.
	stdout, theirs, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	l.stdout, cmd.Stdout = stdout, theirs
	err = cmd.Start()
	_ = theirs.Close()
	if err != nil {
		_ = stdout.Close()
		return nil, err
	}
	go func() {
		_ = cmd.Wait()
		_ = l.stdin.Close()
		close(l.exited)
	}()
	go l.read()
	out, err := l.ask(ctx, `display-message -p "#{socket_path}"`, true)
	if err == nil {
		l.socket = strings.TrimSuffix(out, "\n")
		l.file, err = os.Stat(l.socket)
	}
	if err == nil {
		return l, nil
	}
	said := ""
	if errors.As(err, new(errCut)) { // tmux ended it, and may have said why
		l.mu.Lock()
		said = l.refusal
		l.mu.Unlock()
		<-l.exited
		if said == "" {
			said = l.stderr.String()
		}
		if said != "" {
			err = errRefused{}
		}
	}
	l.close()
	return nil, failure([]string{"attach-session"}, said, err)
}

// usable is whether the connection is open, to the server that a new process would reach: one whose socket was removed or
// replaced can't be reached any more, and only looks as if it could from here.
func (l *link) usable() bool {
	select {
	case <-l.gone:
		return false
	default:
	}
	now, err := os.Stat(l.socket)
	return err == nil && os.SameFile(now, l.file)
}

// take waits for the call that is out to be over, but no longer than one normally takes.
func (l *link) take(ctx context.Context) bool {
	select {
	case l.turn <- struct{}{}:
		return true
	default:
	}
	l.mu.Lock()
	since := l.since
	l.mu.Unlock()
	late := time.NewTimer(max(0, busyLimit-time.Since(since)))
	defer late.Stop()
	select {
	case l.turn <- struct{}{}:
		return true
	case <-late.C:
	case <-l.gone:
	case <-ctx.Done():
	}
	return false
}

func (l *link) release() { <-l.turn }

// close ends the connection. A call that is out gets no answer.
func (l *link) close() {
	l.once.Do(func() {
		_ = l.stdin.Close()
		_ = l.cmd.Process.Kill()
		close(l.gone)
		// It is read to its end, so that tmux isn't left with something to write; but not for good.
		time.AfterFunc(closeLimit, func() { _ = l.stdout.Close() })
	})
}

// ask sends line, a call's commands, and returns the answer as a process would print it. When ctx ends first, the
// connection is closed, so that a late answer is nobody's. one is whether the first answer is the whole of it.
func (l *link) ask(ctx context.Context, line string, one bool) (string, error) {
	id := make([]byte, 8)
	_, _ = rand.Read(id) // never fails
	q := &question{end: endMark + hex.EncodeToString(id), done: make(chan struct{})}
	l.mu.Lock()
	l.asked, l.since = q, time.Now()
	l.mu.Unlock()
	stop := context.AfterFunc(ctx, l.close)
	defer stop()

	// A command that fails takes the rest of its line with it, and one may give more answers than one: a line of its own
	// says when all of them are in. Nothing else can print what it prints.
	_, werr := io.WriteString(l.stdin, line+"\ndisplay-message -p "+q.end+"\n")
	if werr == nil {
		select {
		case <-q.done:
		case <-l.gone:
		}
	} else if ctx.Err() == nil { // closed at the other end: what it said before that is still to be read
		select {
		case <-l.gone:
		case <-ctx.Done():
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = nil
	select {
	case <-q.done:
	default:
		if !one || q.blocks == 0 { // else it closed because of what the call did, such as ending the last window
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", errCut{}
		}
	}
	if len(q.errs) > 0 {
		return "", errRefused{strings.Join(q.errs, "\n")}
	}
	return q.out.String(), nil
}

// endMark begins what tmux prints once a call's answers are all in (the tests' breakable tmux knows it).
const endMark = "code-factory-end-"

// read takes in what tmux writes, until it ends the connection: each command's answer in a block between a %begin and
// an %end or %error line with the same numbers, and between blocks lines that tell of changes, which nobody needs.
func (l *link) read() {
	r := bufio.NewReader(l.stdout)
	block := "" // the numbers of the block being read
	var body []string
reading:
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimSuffix(line, "\n")
		word, rest, _ := strings.Cut(line, " ")
		switch {
		case block == "" && word == "%begin":
			block, body = rest, nil
		case block != "" && (word == "%end" || word == "%error") && rest == block:
			l.answer(body, word == "%error", strings.HasSuffix(block, " 0"))
			block = ""
		case block != "":
			body = append(body, line)
		case !strings.HasPrefix(word, "%"): // it refuses to begin, as an older tmux does a flag it doesn't know
			l.answer([]string{line}, true, true)
		case word == "%exit":
			_ = l.stdin.Close()
		case word == "%session-changed":
			// Its session is gone and tmux moved it on to another, where it has no business.
			if _, name, _ := strings.Cut(rest, " "); name != l.session {
				_ = l.cmd.Process.Kill()
				break reading
			}
		}
	}
	<-l.exited
	l.close()
}

// answer takes in one block. own is one that isn't a call's, such as the attaching itself.
func (l *link) answer(body []string, failed, own bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	text := strings.Join(body, "\n")
	q := l.asked
	switch {
	case own:
		if failed {
			l.refusal = text
		}
	case q == nil:
	case text == q.end:
		close(q.done)
		l.asked = nil
	case failed:
		q.blocks++
		q.errs = append(q.errs, strings.TrimPrefix(text, "parse error: ")) // which a process leaves out
	default:
		q.blocks++
		if len(body) > 0 {
			q.out.WriteString(text + "\n")
		}
	}
}

// errCut is a connection that closed before it gave the answer. Nothing says whether the call was carried out, as when
// one passes its time limit, so it passes for that.
type errCut struct{}

func (errCut) Error() string { return "the connection closed before tmux answered" }
func (errCut) Unwrap() error { return context.DeadlineExceeded }

// errRefused is tmux's refusal over the connection: what exit status 1 is for a process.
type errRefused struct{ msg string }

func (errRefused) Error() string { return "exit status 1" }

// said is what tmux said as it refused, when err is a refusal over the connection.
func said(err error) string {
	r, _ := errors.AsType[errRefused](err)
	return r.msg
}

// commands splits a call's words into its commands as tmux does those of a process: at each word that ends in ; unless a \
// is before it, which goes.
func commands(a []string) [][]string {
	var all [][]string
	var cmd []string
	for _, w := range a {
		ends := false
		if s, ok := strings.CutSuffix(w, ";"); ok {
			if q, ok := strings.CutSuffix(s, `\`); ok {
				w = q + ";"
			} else {
				w, ends = s, true
			}
		}
		if !ends || w != "" {
			cmd = append(cmd, w)
		}
		if ends && len(cmd) > 0 {
			all, cmd = append(all, cmd), nil
		}
	}
	if len(cmd) > 0 {
		all = append(all, cmd)
	}
	return all
}

// commandLine is cmds as a line for control mode. A program that a process of its own would open gets that process's PATH,
// and one an attached client opens the session's: so path is given with it.
func commandLine(cmds [][]string, path string) string {
	var b strings.Builder
	for i, cmd := range cmds {
		if i > 0 {
			b.WriteString(" ; ")
		}
		if path != "" && (cmd[0] == "new-window" || cmd[0] == "respawn-pane") {
			cmd = slices.Insert(slices.Clone(cmd), 1, "-e", "PATH="+path)
		}
		for j, w := range cmd {
			if j > 0 {
				b.WriteByte(' ')
			}
			writeWord(&b, w)
		}
	}
	return b.String()
}

// writeWord writes w so that tmux's parser reads back exactly its bytes: as it is when it is plain, and otherwise in
// double quotes, with all that could mean something there, or isn't ASCII, as \ and three octal digits.
func writeWord(b *strings.Builder, w string) {
	plain := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
	}
	if w != "" && !slices.ContainsFunc([]byte(w), func(c byte) bool { return !plain(c) }) {
		b.WriteString(w)
		return
	}
	b.WriteByte('"')
	for i := range len(w) {
		if c := w[i]; plain(c) || strings.IndexByte(" #{}@%=:,./?", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(b, `\%03o`, c)
		}
	}
	b.WriteByte('"')
}

// onlyAsks is whether cmds change nothing, so that they can be sent again.
func onlyAsks(cmds [][]string) bool {
	return !slices.ContainsFunc(cmds, func(cmd []string) bool {
		switch cmd[0] {
		case "has-session", "list-clients", "list-panes", "list-sessions", "list-windows", "show-options":
			return false
		case "capture-pane", "display-message":
			return !slices.Contains(cmd, "-p")
		}
		return true
	})
}
