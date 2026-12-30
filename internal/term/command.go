package term

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
)

// lastDraw is how long a command that has exited has for its last output to be read.
const lastDraw = 500 * time.Millisecond

// firstDrawn is how much of what a command drew Command.Ended gets: enough for what ssh says of a command that never ran.
const firstDrawn = 4 << 10

// opening holds back the first of what an ssh's terminal draws while it may be a refused session's words
// (sshrefusal.Begins): the page would take them for its screen, and so try the worker again without waiting longer.
type opening struct {
	held []byte
	over bool
}

// take is what to show now that b was drawn.
func (o *opening) take(b []byte) []byte {
	if o.over {
		return b
	}
	o.held = append(o.held, b...)
	if len(o.held) < firstDrawn && sshrefusal.Begins(string(o.held)) {
		return nil
	}
	return o.rest()
}

// rest is what is still held back, which isn't any more.
func (o *opening) rest() []byte {
	b := o.held
	o.held, o.over = nil, true
	return b
}

// refused is the refusal that was all the ssh said, once it has ended.
func (o *opening) refused() (sshrefusal.Error, bool) { return sshrefusal.In("", string(o.held)) }

// Command is a terminal on a command of its own, on a pty, rather than on a tmux pane: it lives exactly as long as its
// socket does.
type Command struct {
	Cmd *exec.Cmd // not started yet
	// End ends the terminal once it is closed: the command is killed, as when the browser goes away. nil: never.
	End <-chan struct{}
	// Ended runs once the command has exited or been killed, however that came about, and answers the code and reason the
	// socket closes with. drew is the start of what it drew (firstDrawn). say shows text on the terminal's screen, while a browser is there to see it.
	Ended func(state *os.ProcessState, drew string, say func(string)) (websocket.StatusCode, string)
}

// ServeCommand opens a terminal on c, at the size the query's cols and rows ask for, and returns once its command is
// gone and c.Ended has answered. The caller has checked the token, Host and Origin.
func (t *Terminals) ServeCommand(w http.ResponseWriter, r *http.Request, c Command) {
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	default:
		jsonError(w, http.StatusTooManyRequests, "too many terminals open: close one")
		return
	}
	ws, err := accept(w, r)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(readLimit)
	q := r.URL.Query()
	cols, rows := clampSize(atoi(q.Get("cols")), atoi(q.Get("rows")))
	f, err := pty.StartWithSize(c.Cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		slog.Warn("terminal: couldn't start its command", "err", err)
		_ = ws.Close(CloseSetup, "couldn't start it")
		return
	}

	s := &session{c: ws, pty: f, cmd: c.Cmd}
	// The context outlives the request's: a server that is stopping still ends the command and says why.
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	exited := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { s.keepalive(ctx) })
	wg.Go(func() { // the browser gone, or its socket dead: the command goes too
		s.input(ctx)
		_ = c.Cmd.Process.Kill()
	})
	wg.Go(func() {
		select {
		case <-c.End:
			_ = c.Cmd.Process.Kill()
		case <-exited:
		}
	})
	// What it draws is read until it ends, whether or not a browser still takes it, so the command never blocks on it.
	drawn := make(chan struct{})
	var drew []byte // once drawn is closed, as is first
	var first opening
	go func() {
		defer close(drawn)
		buf := make([]byte, screenChunk)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				drew = append(drew, buf[:min(n, firstDrawn-len(drew))]...)
				if show := first.take(buf[:n]); len(show) > 0 {
					_ = ws.Write(ctx, websocket.MessageBinary, show)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	_ = c.Cmd.Wait()
	s.ending.Store(true) // what is still typed is dropped
	close(exited)
	select { // the last of what it drew, unless something it left behind (an ssh master) holds its terminal open
	case <-drawn:
	case <-time.After(lastDraw):
	}
	_ = f.Close()
	<-drawn
	if _, refused := first.refused(); !refused {
		if show := first.rest(); len(show) > 0 {
			_ = ws.Write(ctx, websocket.MessageBinary, show)
		}
	}
	code, why := c.Ended(c.Cmd.ProcessState, string(drew), func(text string) {
		_ = ws.Write(ctx, websocket.MessageBinary, []byte(text))
	})
	_ = ws.Close(code, why)
	cancel()
	ws.CloseNow()
	wg.Wait()
}
