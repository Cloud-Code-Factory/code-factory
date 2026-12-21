// Package term is the browser terminal. Each open terminal is one WebSocket, bridged to a tmux attach client running
// on a pty, attached to the view session of the window that holds the terminal's pane. What the attach client draws
// goes to the browser as it is; what the browser types goes straight to the pane through tmux, not through the
// client, so it reaches the job's own pane whatever the client shows.
package term

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// Subprotocol is the WebSocket subprotocol the page offers, next to its token.<token>, and the server chooses.
const Subprotocol = "code-factory.v1"

// The codes a terminal closes with, which the page tells apart.
const (
	// CloseEnded: the session ended (the pane is gone, or the attach client exited). The page closes the window.
	CloseEnded websocket.StatusCode = 4000
	// CloseSetup: the terminal couldn't be set up; the reason says why. The session may still be running.
	CloseSetup websocket.StatusCode = 4001
	// CloseUnreachable: the pane is on a worker that can't be reached. The page tries again until it can.
	CloseUnreachable websocket.StatusCode = 4002
)

const (
	maxOpen       = 32               // terminals open at once
	readLimit     = 64 << 10         // the largest frame from the browser: a paste of 34 KB fits in one
	screenChunk   = 32 << 10         // the most read from the pty at once
	keepaliveTick = 25 * time.Second // between protocol pings
	pingTimeout   = 10 * time.Second // for a pong to come back

	minCols, maxCols = 40, 400
	minRows, maxRows = 8, 200
)

// Terminals serves browser terminals. It is safe for concurrent use.
type Terminals struct {
	tm    *tmux.Tmux
	slots chan struct{} // one held by each open terminal
	modes *modes        // the copy-mode poll the local terminals share
}

// New makes the terminals of this machine's tmux t.
func New(t *tmux.Tmux) *Terminals {
	return &Terminals{tm: t, slots: make(chan struct{}, maxOpen), modes: newModes(t.PanesInMode)}
}

// Serve is ServeOn on the tmux given to New.
func (t *Terminals) Serve(w http.ResponseWriter, r *http.Request, pane string) {
	t.ServeOn(w, r, t.tm, pane)
}

// ServeOn opens a terminal on pane, on tm's tmux server (this machine's or a worker's), at the size the query's cols
// and rows ask for. The caller has checked the token, Host and Origin.
func (t *Terminals) ServeOn(w http.ResponseWriter, r *http.Request, tm *tmux.Tmux, pane string) {
	if !tmux.IsPane(pane) {
		jsonError(w, http.StatusNotFound, "no terminal for that")
		return
	}
	_, window, err := tm.Locate(r.Context(), pane)
	if err != nil {
		if tm.Unreachable(err) {
			// The page reads the reason from the close code, so it needs a socket.
			if c, err := accept(w, r); err == nil {
				_ = c.Close(CloseUnreachable, "the worker can't be reached")
			}
			return
		}
		jsonError(w, http.StatusNotFound, "that job's window is gone")
		return
	}
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	default:
		jsonError(w, http.StatusTooManyRequests, "too many terminals open: close one")
		return
	}
	c, err := accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(readLimit)

	view, err := tm.NewView(r.Context(), window)
	if err != nil {
		slog.Warn("terminal: no view", "pane", pane, "window", window, "err", err)
		_ = c.Close(CloseSetup, "couldn't open that window")
		return
	}
	q := r.URL.Query()
	cols, rows := clampSize(atoi(q.Get("cols")), atoi(q.Get("rows")))
	// The attach client outlives the request's context going away: teardown below ends it.
	procCtx, stopProc := context.WithCancel(context.WithoutCancel(r.Context()))
	defer stopProc()
	cmd := tm.Attach(procCtx, view)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		slog.Warn("terminal: couldn't attach", "pane", pane, "view", view, "err", err)
		_ = c.Close(CloseSetup, "couldn't attach")
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	var wg sync.WaitGroup
	defer func() {
		cancel()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = f.Close()
		wg.Wait()
	}()
	s := &session{c: c, tm: tm, pane: pane, pty: f, cmd: cmd}
	wg.Add(2)
	go func() { defer wg.Done(); s.screen(ctx) }()
	go func() { defer wg.Done(); s.keepalive(ctx) }()
	if !tm.Remote() {
		updates, unsubscribe := t.modes.subscribe()
		defer unsubscribe()
		wg.Add(1)
		go func() { defer wg.Done(); s.copyMode(ctx, updates) }()
	}
	s.input(ctx)
}

// session is one open terminal.
type session struct {
	c    *websocket.Conn
	tm   *tmux.Tmux
	pane string // the job's own pane, which keys go to
	pty  *os.File
	cmd  *exec.Cmd
}

// screen copies what the attach client draws to the browser until the pty ends, then closes with why.
func (s *session) screen(ctx context.Context) {
	buf := make([]byte, screenChunk)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			if werr := s.c.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		return // torn down: nothing ended
	}
	if s.tm.Remote() {
		if _, _, err := s.tm.Locate(ctx, s.pane); err != nil && s.tm.Unreachable(err) {
			_ = s.c.Close(CloseUnreachable, "the worker can't be reached")
			return
		}
	}
	_ = s.c.Close(CloseEnded, "the terminal ended")
}

// keepalive pings the browser at the protocol level, dropping the connection when a pong doesn't come back.
func (s *session) keepalive(ctx context.Context) {
	tick := time.NewTicker(keepaliveTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		pctx, cancel := context.WithTimeout(ctx, pingTimeout)
		err := s.c.Ping(pctx)
		cancel()
		if err != nil {
			s.c.CloseNow()
			return
		}
	}
}

// copyMode tells the page when copy mode turns on or off in the pane. The page starts out assuming off.
func (s *session) copyMode(ctx context.Context, updates <-chan map[string]bool) {
	on := false
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-updates:
			now, ok := m[s.pane]
			if !ok || now == on {
				continue
			}
			on = now
			frame, _ := json.Marshal(modeFrame{Type: "mode", InMode: on})
			if err := s.c.Write(ctx, websocket.MessageText, frame); err != nil {
				return
			}
		}
	}
}

type modeFrame struct {
	Type   string `json:"type"`
	InMode bool   `json:"in_mode"`
}

// message is a text frame from the browser.
type message struct {
	Type  string `json:"type"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	Lines int    `json:"lines"`
}

var pong = []byte(`{"type":"pong"}`)

// input handles the browser's frames one at a time, in order, until reading fails.
func (s *session) input(ctx context.Context) {
	for {
		typ, data, err := s.c.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageBinary {
			if !s.keys(ctx, data) {
				return
			}
			continue
		}
		var m message
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "resize":
			cols, rows := clampSize(m.Cols, m.Rows)
			if err := pty.Setsize(s.pty, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
				slog.Warn("terminal: resize", "pane", s.pane, "err", err)
			}
			// Always: tmux counts a client's resize as using it, which takes the window back.
			_ = s.cmd.Process.Signal(syscall.SIGWINCH)
		case "scroll":
			if err := s.tm.Scroll(ctx, s.pane, m.Lines); err != nil {
				slog.Warn("terminal: scroll", "pane", s.pane, "err", err)
			}
		case "leave":
			if err := s.tm.LeaveCopyMode(ctx, s.pane); err != nil {
				slog.Warn("terminal: leave copy mode", "pane", s.pane, "err", err)
			}
		case "ping":
			if err := s.c.Write(ctx, websocket.MessageText, pong); err != nil {
				return
			}
		}
	}
}

// keys handles a binary frame: a terminal's reply goes to the pty, anything else is typed into the pane. It is false
// when the terminal should end.
func (s *session) keys(ctx context.Context, data []byte) bool {
	if isReply(data) {
		_, err := s.pty.Write(data)
		return err == nil
	}
	err := s.tm.Type(ctx, s.pane, data)
	if err == nil {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	if s.tm.PaneState(ctx, s.pane) == tmux.StateGone {
		_ = s.c.Close(CloseEnded, "the job's pane is gone")
		return false
	}
	// tmux can refuse or time out for other reasons: drop these keys, keep the terminal.
	slog.Warn("terminal: keys dropped", "pane", s.pane, "bytes", len(data), "err", err)
	return true
}

// accept completes the WebSocket handshake. The caller has checked the Origin, so the library doesn't.
func accept(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{Subprotocol},
		InsecureSkipVerify: true,
	})
	if err != nil {
		slog.Warn("terminal: handshake", "err", err)
	}
	return c, err
}

// clampSize holds a size to what the page draws: 40..400 columns, 8..200 rows.
func clampSize(cols, rows int) (int, int) {
	return min(max(cols, minCols), maxCols), min(max(rows, minRows), maxRows)
}

// atoi is s as a number, or 0.
func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
