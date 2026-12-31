// Package term is the browser terminal. Each open terminal is one WebSocket, bridged to a tmux attach client running
// on a pty, attached to the view session of the window that holds the terminal's pane. What the attach client draws
// goes to the browser as it is; what the browser types goes straight to the pane through tmux, not through the
// client, so it reaches the job's own pane whatever the client shows.
package term

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// Subprotocol is the WebSocket subprotocol the page offers, next to its token.<token>, and the server chooses.
const Subprotocol = "code-factory.v1"

// The codes a terminal closes with, which the page tells apart.
const (
	// CloseEnded: the session ended (the pane is gone, or the attach client exited), or had when the terminal was opened
	// (Gone). The page closes the window.
	CloseEnded websocket.StatusCode = 4000
	// CloseSetup: the terminal couldn't be set up; the reason says why. The session may still be running.
	CloseSetup websocket.StatusCode = 4001
	// CloseUnreachable: the pane is on a worker that can't be reached, or that refused an SSH session (the reason says
	// so). The page tries again until it can.
	CloseUnreachable websocket.StatusCode = 4002
	// CloseAccess: the access of the device it was opened from ended (Admission). The session carries on; the page
	// says so and doesn't try again.
	CloseAccess websocket.StatusCode = 4003
)

const (
	maxOpen       = 32               // terminals open at once
	readLimit     = 64 << 10         // the largest frame from the browser: a paste of 34 KB fits in one
	screenChunk   = 32 << 10         // the most read from the pty at once
	keepaliveTick = 25 * time.Second // between protocol pings
	pingTimeout   = 10 * time.Second // for a pong to come back
	accessTick    = time.Second      // between looks at whether a device's access still stands
	closeWait     = time.Second      // the most CloseOver waits for the terminals it closes to be gone

	minCols, maxCols = 40, 400
	minRows, maxRows = 8, 200
)

// Admission is how a terminal's request was let in. The terminal stays open only while it stands. It must be safe for
// concurrent use.
type Admission interface {
	// Over is whether the access that let the terminal in has ended.
	Over() bool
}

// Terminals serves browser terminals. It is safe for concurrent use.
type Terminals struct {
	tm    *tmux.Tmux
	slots chan struct{} // one held by each open terminal
	modes *modes        // the copy-mode poll the local terminals share
	sizes sizes         // which screen sets each window's size
	// Ended, when set, is called when a session on this machine's tmux has ended, before its terminal closes: the page
	// then reads the state, which mustn't have it any more.
	Ended func()

	mu sync.Mutex
	// admitted are the open terminals with an Admission; this machine's own have none, so nothing here closes them.
	admitted map[*session]bool
}

// New makes the terminals of this machine's tmux t.
func New(t *tmux.Tmux) *Terminals {
	return &Terminals{tm: t, slots: make(chan struct{}, maxOpen), modes: newModes(t.PanesInMode, t.Mac), admitted: map[*session]bool{},
		sizes: sizes{windows: map[windowKey]*sized{}}}
}

// CloseOver closes every open terminal whose Admission is over, its socket (CloseAccess) and its tmux client; the
// window and its session carry on. What ends a device's access calls it, so the terminals close at once; each terminal
// also looks for itself every accessTick, for access that ends with nobody to call this (a session's expiry, another
// process's change). It returns once they are closed, or after closeWait: a device that doesn't answer the close
// can't hold it up, and gets nothing through its terminal meanwhile.
func (t *Terminals) CloseOver() {
	t.mu.Lock()
	open := make([]*session, 0, len(t.admitted))
	for s := range t.admitted {
		open = append(open, s)
	}
	t.mu.Unlock()
	timeout := time.NewTimer(closeWait)
	defer timeout.Stop()
	var closing []*session
	for _, s := range open {
		if s.adm.Over() {
			go s.endAccess()
			closing = append(closing, s)
		}
	}
	for _, s := range closing {
		select {
		case <-s.gone:
		case <-timeout.C:
			return
		}
	}
}

// admit keeps s in admitted until the function it returns is called.
func (t *Terminals) admit(s *session) func() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.admitted[s] = true
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.admitted, s)
	}
}

// Serve is ServeOn on the tmux given to New.
func (t *Terminals) Serve(w http.ResponseWriter, r *http.Request, pane string, adm Admission) {
	t.ServeOn(w, r, t.tm, pane, adm)
}

// ServeOn opens a terminal on pane, on tm's tmux server (this machine's or a worker's), at the size the query's cols
// and rows ask for. With background in the query, the page opened it by itself, and it leaves the window's size to
// another screen that has it (sizes); a resize frame can say so too. The caller has checked the token, Host and Origin.
// adm is how it let the request in from another device; nil for this machine's own page, whose terminals no one's access
// ends. A terminal on a window (the query's window) is told which tmux server it is on, and gives it as server when it
// connects again: a new server gives the window's id to another window, so there the one it was on is Gone.
func (t *Terminals) ServeOn(w http.ResponseWriter, r *http.Request, tm *tmux.Tmux, pane string, adm Admission) {
	if !tmux.IsPane(pane) {
		jsonError(w, http.StatusNotFound, "no terminal for that")
		return
	}
	_, window, server, err := tm.LocateServer(r.Context(), pane)
	if err != nil {
		if tm.Unreachable(err) {
			Unreachable(w, r, err)
			return
		}
		if errors.Is(err, tmux.ErrGone) {
			Gone(w, r, "that job's window is gone")
			return
		}
		// No proof that it is gone: refused, so the page tries again.
		if !tm.FromSlowMac(err) {
			slog.Warn("terminal: couldn't look the pane up", "pane", pane, "err", err)
		}
		jsonError(w, http.StatusServiceUnavailable, "tmux couldn't be read")
		return
	}
	q := r.URL.Query()
	if was := q.Get("server"); was != "" && was != server {
		Gone(w, r, "that window's tmux server is gone")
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
		if tm.Unreachable(err) {
			_ = c.Close(CloseUnreachable, unreachableWhy(err))
			return
		}
		if !tm.FromSlowMac(err) {
			slog.Warn("terminal: no view", "pane", pane, "window", window, "err", err)
		}
		if errors.Is(err, context.DeadlineExceeded) { // tmux gave no answer: the page tries again
			_ = c.Close(websocket.StatusTryAgainLater, "tmux isn't responding")
			return
		}
		_ = c.Close(CloseSetup, "couldn't open that window")
		return
	}
	cols, rows := clampSize(atoi(q.Get("cols")), atoi(q.Get("rows")))
	// The attach client outlives the request's context going away: teardown below ends it.
	procCtx, stopProc := context.WithCancel(context.WithoutCancel(r.Context()))
	defer stopProc()
	scr := t.sizes.join(windowKey{tm.Host, tm.Socket, server, window}, tm, view, size{cols, rows}, q.Has("background"))
	defer scr.leave()
	cmd := tm.Attach(procCtx, view, scr.client, scr.ignored)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		slog.Warn("terminal: couldn't attach", "pane", pane, "view", view, "err", err)
		_ = c.Close(CloseSetup, "couldn't attach")
		return
	}
	scr.attached(f)

	s := &session{c: c, tm: tm, pane: pane, pty: f, cmd: cmd, scr: scr, adm: adm, gone: make(chan struct{})}
	if !tm.Remote() {
		s.ended = t.Ended
	}
	ctx, cancel := context.WithCancel(r.Context())
	var wg sync.WaitGroup
	defer close(s.gone) // after the teardown
	defer func() {
		cancel()
		scr.leave()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = f.Close()
		wg.Wait()
	}()
	if adm != nil {
		defer t.admit(s)()
		if adm.Over() { // it ended while the terminal opened, before CloseOver could find it
			s.endAccess()
			return
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.watchAccess(ctx) }()
	}
	if q.Has("window") {
		frame, _ := json.Marshal(serverFrame{Type: "server", Server: server})
		if err := c.Write(ctx, websocket.MessageText, frame); err != nil {
			return
		}
	}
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

// Gone answers a request for a terminal whose session is known to have ended: never for one that couldn't be looked up,
// since the page closes the window. A browser can't read the HTTP status a WebSocket is refused with, so the page gets a
// socket that closes with CloseEnded; a request that isn't a WebSocket's gets a 404 saying why. As for ServeOn, the
// caller has checked the token, Host and Origin.
func Gone(w http.ResponseWriter, r *http.Request, why string) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		jsonError(w, http.StatusNotFound, why)
		return
	}
	refuse(w, r, CloseEnded, why)
}

// Unreachable answers a request for a terminal on a worker that can't be reached, as Gone does: CloseUnreachable. err is
// what its tmux's call failed with.
func Unreachable(w http.ResponseWriter, r *http.Request, err error) {
	refuse(w, r, CloseUnreachable, unreachableWhy(err))
}

// CantReach is the reason of a CloseUnreachable for a worker that didn't answer.
const CantReach = "the worker can't be reached"

// unreachableWhy is what CloseUnreachable's reason says of err: a refused SSH session, which is logged, or CantReach.
func unreachableWhy(err error) string {
	var refused sshrefusal.Error
	if !errors.As(err, &refused) {
		return CantReach
	}
	slog.Warn("terminal: the worker refused an SSH session, so the page connects again", "err", err)
	return Refused(refused)
}

// Refused is the reason of a CloseUnreachable for a worker that refused an SSH session. What to do about a spend limit
// depends on whose worker it is and doesn't fit in a reason: the worker's own line says it.
func Refused(e sshrefusal.Error) string {
	if e.SpendLimit {
		return "the worker is stopped at its spend limit: Settings › Workers says when it can start"
	}
	return "the worker refused the connection (" + e.Reason + ")"
}

// CantOpen answers a request for a terminal that can't be opened now, as Gone does: CloseSetup, with why, which the page
// shows (at most 123 bytes, a WebSocket's limit).
func CantOpen(w http.ResponseWriter, r *http.Request, why string) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		jsonError(w, http.StatusConflict, why)
		return
	}
	refuse(w, r, CloseSetup, why)
}

// refuse accepts the socket only to close it with code, which the page reads.
func refuse(w http.ResponseWriter, r *http.Request, code websocket.StatusCode, why string) {
	if c, err := accept(w, r); err == nil {
		_ = c.Close(code, why)
	}
}

// session is one open terminal.
type session struct {
	c     *websocket.Conn
	tm    *tmux.Tmux // nil for a terminal on a command of its own (ServeCommand)
	pane  string     // the job's own pane, which keys go to
	pty   *os.File
	cmd   *exec.Cmd
	scr   *screen // its part in the window's size; nil with tm
	ended func()  // Terminals.Ended; nil: none

	adm    Admission     // how its device was let in; nil on this machine's own page
	ending atomic.Bool   // its device's access ended (endAccess): nothing more goes in or out
	gone   chan struct{} // closed once it is torn down
}

// watchAccess closes the terminal once its admission is over.
func (s *session) watchAccess(ctx context.Context) {
	tick := time.NewTicker(accessTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if s.adm.Over() {
			s.endAccess()
			return
		}
	}
}

// endAccess ends the terminal because its device's access did: what the device still sends is dropped from here on, the
// tmux client goes, and the socket closes with CloseAccess.
func (s *session) endAccess() {
	if s.ending.Swap(true) {
		return
	}
	slog.Info("terminal: closed, the device's access ended", "pane", s.pane)
	_ = s.cmd.Process.Kill()
	_ = s.c.Close(CloseAccess, "access ended")
}

// screen copies what the attach client draws to the browser until the pty ends, then closes with why.
func (s *session) screen(ctx context.Context) {
	buf := make([]byte, screenChunk)
	first := opening{over: !s.tm.Remote()}
	for {
		n, err := s.pty.Read(buf)
		if s.ending.Load() {
			return // endAccess closes the socket, saying why
		}
		if show := first.take(buf[:n]); len(show) > 0 {
			if werr := s.c.Write(ctx, websocket.MessageBinary, show); werr != nil {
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
	if refused, ok := first.refused(); ok { // the client never ran, which says nothing of the pane
		_ = s.c.Close(CloseUnreachable, unreachableWhy(refused))
		return
	}
	if show := first.rest(); len(show) > 0 {
		_ = s.c.Write(ctx, websocket.MessageBinary, show)
	}
	if s.tm.Remote() {
		// The ssh the client ran over may have dropped and be back already: the session ended only if its pane is gone.
		if _, _, err := s.tm.Locate(ctx, s.pane); !errors.Is(err, tmux.ErrGone) {
			_ = s.c.Close(CloseUnreachable, unreachableWhy(err))
			return
		}
	}
	if s.ended != nil {
		s.ended()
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

type serverFrame struct {
	Type   string `json:"type"`
	Server string `json:"server"`
}

// message is a text frame from the browser.
type message struct {
	Type  string `json:"type"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	Lines int    `json:"lines"`
	// Background: the resize isn't a use of the screen (its box changed size, or the page connected again by itself).
	Background bool `json:"background"`
}

var pong = []byte(`{"type":"pong"}`)

// maxTyped is the most frames read ahead of the one tmux is being given.
const maxTyped = 256

// input handles the browser's frames, in order, until reading fails. Those that wait on tmux are handled beside the
// reading (typing), so that a tmux that is slow to answer doesn't keep a ping, or the browser's own pong, from being
// seen, which would close the terminal.
func (s *session) input(ctx context.Context) {
	reading, stop := context.WithCancel(ctx)
	defer stop()
	typed := make(chan typedFrame, maxTyped)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stop() // the terminal should end
		s.typing(ctx, typed)
	}()
	defer func() {
		close(typed)
		<-done
	}()
	for {
		typ, data, err := s.c.Read(reading)
		if err != nil {
			return
		}
		if s.ending.Load() {
			continue // until the close handshake is over
		}
		f := typedFrame{keys: data}
		if typ != websocket.MessageBinary {
			f = typedFrame{}
			if json.Unmarshal(data, &f.message) != nil {
				continue
			}
		}
		switch f.message.Type {
		case "resize":
			s.resize(f.message)
			continue
		case "ping":
			if err := s.c.Write(ctx, websocket.MessageText, pong); err != nil {
				return
			}
			continue
		}
		select {
		case typed <- f:
		case <-reading.Done():
			return
		}
	}
}

// typedFrame is a frame that waits on tmux: keys, or a message to scroll or leave copy mode.
type typedFrame struct {
	keys    []byte // nil for a message
	message message
}

// typing hands frames to the session one at a time until there are no more, or the terminal should end. What came while
// tmux gave no answer is dropped with what it was asked: typed late, it would go in without what was before it.
func (s *session) typing(ctx context.Context, frames <-chan typedFrame) {
	for f := range frames {
		if s.ending.Load() {
			continue
		}
		var err error
		switch {
		case f.keys != nil:
			var ok bool
			if ok, err = s.keys(ctx, f.keys); !ok {
				return
			}
		case s.tm == nil: // no history to scroll
		case f.message.Type == "scroll":
			if err = s.tm.Scroll(ctx, s.pane, f.message.Lines); err != nil && !s.tm.FromSlowMac(err) {
				slog.Warn("terminal: scroll", "pane", s.pane, "err", err)
			}
		case f.message.Type == "leave":
			if err = s.tm.LeaveCopyMode(ctx, s.pane); err != nil && !s.tm.FromSlowMac(err) {
				slog.Warn("terminal: leave copy mode", "pane", s.pane, "err", err)
			}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			for n := len(frames); n > 0; n-- {
				<-frames
			}
		}
	}
}

// resize gives the terminal the page's size.
func (s *session) resize(m message) {
	cols, rows := clampSize(m.Cols, m.Rows)
	if s.scr != nil {
		s.scr.resize(size{cols, rows}, m.Background)
		return
	}
	if err := pty.Setsize(s.pty, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
		slog.Warn("terminal: resize", "err", err)
	}
}

// keys handles a binary frame: a terminal's reply goes to the pty, anything else is typed into the pane. It is false
// when the terminal should end; an error is keys that were dropped. With no pane, everything goes to the pty.
func (s *session) keys(ctx context.Context, data []byte) (bool, error) {
	if s.scr != nil && isFocus(data) {
		s.scr.focused(data)
		return true, nil
	}
	if s.tm == nil || isReply(data) {
		if s.scr != nil && usesMouse(data) {
			s.scr.typed()
		}
		_, err := s.pty.Write(data)
		return err == nil, err
	}
	s.scr.typed()
	err := s.tm.Type(ctx, s.pane, data)
	if err == nil {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// tmux may have typed them, so they aren't sent again, and it says nothing of the pane.
		if !s.tm.FromSlowMac(err) {
			slog.Warn("terminal: tmux gave no answer to keys", "pane", s.pane, "bytes", len(data))
		}
		return true, err
	}
	if _, _, lerr := s.tm.Locate(ctx, s.pane); errors.Is(lerr, tmux.ErrGone) {
		_ = s.c.Close(CloseEnded, "the job's pane is gone")
		return false, err
	}
	// tmux can refuse or time out for other reasons: drop these keys, keep the terminal.
	slog.Warn("terminal: keys dropped", "pane", s.pane, "bytes", len(data), "err", err)
	return true, err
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
