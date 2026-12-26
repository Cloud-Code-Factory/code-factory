package term

import (
	"context"
	"crypto/rand"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A tmux window has one size, whatever the screens showing it. The screen in use sets it: the terminal last opened by
// hand, focused, or typed into. The rest only show it, and have tmux's ignore-size flag. tmux can't tell which is in
// use by itself: it counts attaching and resizing as use, and doesn't see what is typed, which goes to the pane.
//
// tmux ignores a flagged client's size only while some client on the server has no flag, so the flag alone doesn't
// say who sizes a window: each window with a terminal open has one screen without it, unless a terminal attached by
// hand has the window.

const (
	handTick  = 2 * time.Second        // between looks at whether a terminal attached by hand still has the window, and tries after a failure
	nameTick  = 100 * time.Millisecond // between looks for the name of a client that is still attaching
	typedTick = 500 * time.Millisecond // the least between looks at whether what is typed has to take the size back
)

// sizes are the windows with a terminal open, by the machine and tmux server they are on.
type sizes struct {
	mu      sync.Mutex
	windows map[windowKey]*sized
}

type windowKey struct{ host, socket, server, window string }

// sized is one window and the screens showing it. Its follow goroutine alone runs tmux and sizes the ptys; the
// screens only say what happened (used, resized) and wake it.
type sized struct {
	tm           *tmux.Tmux
	window, view string
	wake         chan struct{}
	left         map[string]time.Time // only follow's: the view's clients that are no screen's, by name, and when each was first seen

	mu      sync.Mutex
	screens []*screen
	inUse   *screen // the screen that sets the size; nil while a terminal attached by hand does, or until one is picked
	taking  bool    // inUse was used since the last look: it takes the size even from a terminal attached by hand
	uses    int     // how many times a screen came into use
	looked  time.Time
	looking bool // a look for what was typed is on its way
}

// size is a terminal's, in columns and rows.
type size struct{ cols, rows int }

// screen is one browser terminal on a window.
type screen struct {
	w       *sized
	client  string // what tmux's option holding its client's name is told apart by
	size    size   // the page's
	lastUse int    // w.uses when it was last used; 0: never
	focus   []byte // focus reports to pass on to tmux
	pty     *os.File
	drawn   size // the pty's
	ignored bool // whether its client has the ignore-size flag, as tmux last said

	name string // only follow's: its tmux client's; "" until it has attached
}

// join adds a screen to window, about to attach at size with the ignore-size flag as its ignored says: in the
// background, it takes the size only once nothing else has the window. The caller calls attached or leave.
func (z *sizes) join(key windowKey, tm *tmux.Tmux, view string, at size, background bool) *screen {
	z.mu.Lock()
	defer z.mu.Unlock()
	w := z.windows[key]
	if w == nil {
		w = &sized{tm: tm, window: key.window, view: view, wake: make(chan struct{}, 1)}
		z.windows[key] = w
		go z.follow(key, w)
	}
	s := &screen{w: w, client: rand.Text(), size: at, drawn: at, ignored: background}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.screens = append(w.screens, s)
	if !background {
		w.use(s)
		w.taking = false // tmux gives it the size as it attaches: later, another may have been used since
	}
	return s
}

// attached says the screen's tmux client runs on f.
func (s *screen) attached(f *os.File) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.pty = f
	s.w.nudge()
}

// leave takes the screen off its window. Another one takes the size, if this one had it.
func (s *screen) leave() {
	w := s.w
	w.mu.Lock()
	defer w.mu.Unlock()
	w.screens = slices.DeleteFunc(w.screens, func(o *screen) bool { return o == s })
	if w.inUse == s {
		w.inUse, w.taking = nil, false
	}
	w.nudge()
}

// resize is the page's terminal at another size, or the same. In the background, it isn't a use of the screen.
func (s *screen) resize(to size, background bool) {
	w := s.w
	w.mu.Lock()
	defer w.mu.Unlock()
	s.size = to
	if !background {
		w.use(s)
	}
	// At once where it can't take the size from another: waiting for tmux, a worker's may be slow, would leave the page
	// and the terminal at different sizes meanwhile.
	if s.ignored || !background {
		s.draw(to)
	}
	w.nudge()
}

// draw gives the screen's pty its size. w.mu is held.
func (s *screen) draw(to size) {
	if s.pty == nil || s.drawn == to || !slices.Contains(s.w.screens, s) { // one that has left has closed its pty
		return
	}
	if err := pty.Setsize(s.pty, &pty.Winsize{Cols: uint16(to.cols), Rows: uint16(to.rows)}); err != nil {
		slog.Warn("terminal: resize", "window", s.w.window, "err", err)
	}
	s.drawn = to
}

// typed is input from the screen. In use already, it may have to take the size back from a terminal attached by hand,
// which is looked at every typedTick at most.
func (s *screen) typed() {
	w := s.w
	w.mu.Lock()
	defer w.mu.Unlock()
	wait := time.Until(w.looked.Add(typedTick))
	if w.inUse != s || !w.taking && wait <= 0 {
		w.use(s)
		w.nudge()
		return
	}
	if !w.looking {
		s.lookIn(wait)
	}
}

// lookIn has the window looked at after wait for what s typed. Not while a look for it is still on its way: another use
// would start that one over, and with tmux slow to answer (a worker's), typing on would keep it from ever ending.
// w.mu is held.
func (s *screen) lookIn(wait time.Duration) {
	w := s.w
	if w.taking {
		wait = max(wait, typedTick)
	}
	w.looking = true
	time.AfterFunc(wait, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.looking = false
		switch {
		case w.inUse != s:
		case w.taking:
			s.lookIn(typedTick)
		default:
			w.use(s)
			w.nudge()
		}
	})
}

// focused passes a focus report on to the screen's tmux client. tmux counts one as using the client.
func (s *screen) focused(report []byte) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.focus = append(s.focus, report...)
	s.w.nudge()
}

// use makes s the screen in use. w.mu is held.
func (w *sized) use(s *screen) {
	w.uses++
	s.lastUse = w.uses
	w.inUse, w.taking = s, true
}

func (w *sized) nudge() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// follow gives w the size of its screen in use until no screen is left.
func (z *sizes) follow(key windowKey, w *sized) {
	var again <-chan time.Time
	for {
		select {
		case <-w.wake:
		case <-again:
		}
		z.mu.Lock()
		w.mu.Lock()
		over := len(w.screens) == 0
		if over {
			delete(z.windows, key)
		}
		w.mu.Unlock()
		z.mu.Unlock()
		if over {
			return
		}
		again = nil
		if wait := w.settle(); wait > 0 {
			again = time.After(wait)
		}
	}
}

// settle makes tmux's clients and the window as w says they should be. It returns how long until it should look again,
// or 0: once something happens.
func (w *sized) settle() time.Duration {
	ctx := context.Background()
	w.mu.Lock()
	screens := slices.DeleteFunc(slices.Clone(w.screens), func(s *screen) bool { return s.pty == nil })
	w.mu.Unlock()
	var again time.Duration
	attached := screens[:0]
	for _, s := range screens {
		if s.name == "" {
			var err error
			if s.name, err = w.tm.ClientName(ctx, w.view, s.client); err != nil {
				again = w.failed(err) // the others needn't wait for it
				continue
			}
		}
		if s.name == "" {
			again = max(again, nameTick)
			continue
		}
		attached = append(attached, s)
	}
	if len(attached) == 0 {
		return again
	}
	// What the reading of the window is judged against is what had happened before it: the rest is for the next look.
	w.mu.Lock()
	in, uses := w.inUse, w.uses
	to := map[*screen]size{}
	reports := map[*screen]int{}
	for _, s := range attached {
		to[s], reports[s] = s.size, len(s.focus)
	}
	w.mu.Unlock()
	now, err := w.tm.Sizing(ctx, w.window)
	if err != nil {
		return w.failed(err)
	}
	byHand, going, stale := w.others(now.Clients, attached)
	if going && again == 0 {
		again = handTick
	}

	w.mu.Lock()
	if w.inUse != in || w.uses != uses { // used or closed meanwhile
		w.nudge()
		w.mu.Unlock()
		return 0
	}
	w.looked = time.Now()
	// One that has left since the look began mustn't be picked: nothing would take the size from it again.
	attached = slices.DeleteFunc(attached, func(s *screen) bool { return !slices.Contains(w.screens, s) })
	for _, s := range attached { // read, not remembered: a call that failed may have set some of them
		for _, c := range now.Clients {
			if c.Name == s.name {
				s.ignored = c.Ignored
			}
		}
	}
	taking := w.taking
	if in != nil && !slices.Contains(attached, in) { // still attaching: the window stays as it is until it has
		w.mu.Unlock()
		return max(again, nameTick)
	}
	w.taking = false
	if in != nil && !taking && byHand && !now.Fits(in.drawn.cols, in.drawn.rows) && (to[in] != in.drawn || reports[in] > 0) {
		in = nil // used by hand since: what happens in the background doesn't take the size back
	}
	if in == nil && !byHand {
		for _, s := range attached {
			if in == nil || s.lastUse >= in.lastUse {
				in = s
			}
		}
		taking = true
	}
	w.inUse = in
	focus := map[*screen][]byte{}
	for _, s := range attached {
		focus[s], s.focus = s.focus[:reports[s]:reports[s]], s.focus[reports[s]:]
	}
	var use tmux.SizeFrom
	if in != nil {
		// tmux gives the window an unflagged client's size as it resizes; for one that is still flagged, it is told to.
		resizes := !in.ignored && in.drawn != to[in]
		if in.drawn != in.size { // else it has been drawn since, at a newer size than to's
			in.draw(to[in])
		}
		use.Client, use.Unflag = in.name, in.ignored
		use.Take = !now.Fits(to[in].cols, to[in].rows) && !resizes && (in.ignored || taking && now.Latest)
	}
	use.Ignore = stale
	var flagged []*screen
	for _, s := range attached {
		if s != in && !s.ignored {
			flagged = append(flagged, s)
			use.Ignore = append(use.Ignore, s.name)
		}
	}
	w.mu.Unlock()
	if err := w.tm.SizeWindowFrom(ctx, w.view, use); err != nil {
		w.mu.Lock()
		w.taking = w.taking || taking && w.inUse == in && in != nil
		for _, s := range attached {
			s.focus = append(focus[s], s.focus...)
		}
		w.mu.Unlock()
		return w.failed(err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range flagged {
		s.ignored = true
	}
	if in != nil {
		in.ignored = false
	}
	for _, s := range attached {
		if s != in {
			s.draw(s.size) // now that it doesn't count
		}
		if len(focus[s]) > 0 {
			_, _ = s.pty.Write(focus[s])
		}
	}
	if in == nil && again == 0 {
		again = handTick
	}
	return again
}

// others sorts out the clients whose size counts that aren't attached's: byHand is whether a terminal attached by hand
// is one. The rest are on the view, which only screens attach to: one still attaching, one that has just left, or one a
// worker holds on to after its connection dropped, which may be from before this process started. going is whether one
// may only need a moment to go or to be named, and stale are the names of those that had it. One flagged wrongly isn't
// lost: what tmux says of a screen's flag is read at every look.
func (w *sized) others(clients []tmux.Client, attached []*screen) (byHand, going bool, stale []string) {
	seen := map[string]time.Time{}
	for _, c := range clients {
		if c.Ignored || slices.ContainsFunc(attached, func(s *screen) bool { return s.name == c.Name }) {
			continue
		}
		if c.Session != w.view {
			byHand = true
			continue
		}
		first, ok := w.left[c.Name]
		if !ok {
			first = time.Now()
		}
		seen[c.Name] = first
		if time.Since(first) < handTick {
			going = true
		} else {
			stale = append(stale, c.Name)
		}
	}
	w.left = seen // the name of one that has gone can be given to another
	return byHand, going, stale
}

// failed is settle's answer when tmux refused, or its machine couldn't be reached: a client may just have gone.
func (w *sized) failed(err error) time.Duration {
	slog.Debug("terminal: couldn't size the window", "window", w.window, "err", err)
	return handTick
}
