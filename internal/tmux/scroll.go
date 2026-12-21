package tmux

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxScroll is the most lines one Scroll moves, whatever a browser asks for.
const maxScroll = 1000

// Scroll moves pane by lines: above 0 back (up), below 0 forward (down).
//
// A full-screen app with mouse tracking on, such as Claude Code, draws on the alternate screen, where tmux keeps no
// history: it scrolls itself on the mouse wheel. For a pane like that, not in a mode, Scroll sends it one wheel event
// a line, as a terminal would for the scroll wheel, and copy mode isn't entered.
//
// Any other pane scrolls through its history in tmux's copy mode: back enters copy mode first, as one that
// leaves once scrolled back to the bottom (copy-mode -e); forward acts only on a pane already in copy mode, and leaves
// it past the bottom (scroll-down-and-cancel), whichever way it was entered.
//
// Two tmux calls, asking what the pane holds and then scrolling it, so it works the same on a worker's tmux.
func (t *Tmux) Scroll(ctx context.Context, pane string, lines int) error {
	if !paneID.MatchString(pane) {
		return errors.New("not a pane id")
	}
	if lines == 0 {
		return nil
	}
	back := lines > 0
	n := strconv.Itoa(min(lines, maxScroll))
	button := wheelUp
	if !back {
		n = strconv.Itoa(-max(lines, -maxScroll)) // not -lines, which overflows for the lowest int
		button = wheelDown
	}
	m, err := t.appMouse(ctx, pane)
	switch {
	case err != nil:
		return err
	case m != nil:
		_, err := t.Run(ctx, append([]string{"send-keys", "-t", pane, "-N", n, "-H"}, m.event(button)...)...)
		return err
	case back:
		_, err := t.Run(ctx, "copy-mode", "-e", "-t", pane, ";", "send-keys", "-t", pane, "-X", "-N", n, "scroll-up")
		return err
	}
	return t.inMode(ctx, pane, "send-keys -t "+pane+" -X -N "+n+" scroll-down-and-cancel")
}

// The mouse buttons a wheel turn is reported as, up (back) and down (forward).
const (
	wheelUp   = 64
	wheelDown = 65
)

// mouseEncoding is how an app asked for mouse events: the legacy bytes, UTF-8 (?1005) or SGR (?1006).
type mouseEncoding int

const (
	mouseLegacy mouseEncoding = iota
	mouseUTF8
	mouseSGR
)

// paneMouse is how to send a pane's app a mouse event: in its encoding, at a cell (from 1).
type paneMouse struct {
	enc  mouseEncoding
	x, y int
}

// appMouseFormat asks tmux what Scroll needs of a pane, one field each, in the order appMouse reads them.
const appMouseFormat = "#{pane_in_mode} #{alternate_on} #{mouse_any_flag} #{mouse_sgr_flag} #{mouse_utf8_flag} " +
	"#{pane_width} #{pane_height}"

// appMouse asks tmux whether pane holds an app that scrolls itself: on the alternate screen, with mouse tracking on,
// and not in a mode (a pane in copy mode scrolls there). nil when it doesn't. The event goes to the pane's middle.
func (t *Tmux) appMouse(ctx context.Context, pane string) (*paneMouse, error) {
	out, err := t.Run(ctx, "display-message", "-p", "-t", pane, appMouseFormat)
	if err != nil {
		return nil, err
	}
	f := strings.Fields(out)
	if len(f) != 7 || f[0] != "0" || f[1] != "1" || f[2] != "1" {
		return nil, nil
	}
	m := &paneMouse{enc: mouseLegacy}
	switch {
	case f[3] == "1":
		m.enc = mouseSGR
	case f[4] == "1":
		m.enc = mouseUTF8
	}
	w, _ := strconv.Atoi(f[5])
	h, _ := strconv.Atoi(f[6])
	m.x, m.y = max((w+1)/2, 1), max((h+1)/2, 1)
	return m, nil
}

// event is a press of button, as the hex bytes send-keys -H takes: ESC [ < b ; x ; y M in the SGR encoding, or ESC [
// M and three values, each 32 more than b, x and y: a byte each in the legacy encoding, which reaches only cell 223,
// or a UTF-8 character each in the UTF-8 one, which reaches cell 2015.
func (m *paneMouse) event(button int) []string {
	var b []byte
	switch m.enc {
	case mouseSGR:
		b = fmt.Appendf(nil, "\x1b[<%d;%d;%dM", button, m.x, m.y)
	case mouseUTF8:
		b = []byte("\x1b[M")
		for _, v := range []int{button, min(m.x, 2015), min(m.y, 2015)} {
			b = utf8.AppendRune(b, rune(32+v))
		}
	default:
		b = []byte{0x1b, '[', 'M', byte(32 + button), byte(32 + min(m.x, 223)), byte(32 + min(m.y, 223))}
	}
	hex := make([]string, len(b))
	for i, c := range b {
		hex[i] = fmt.Sprintf("%02x", c)
	}
	return hex
}

// LeaveCopyMode takes pane out of copy mode, back to its live screen; a pane not in it is left alone.
func (t *Tmux) LeaveCopyMode(ctx context.Context, pane string) error {
	if !paneID.MatchString(pane) {
		return errors.New("not a pane id")
	}
	return t.inMode(ctx, pane, "send-keys -t "+pane+" -X cancel")
}

// inMode runs the tmux command cmd only if pane is in a mode: send-keys -X fails on a pane that isn't. pane is a pane
// id (checked), so cmd holds nothing tmux would read as more than its words.
func (t *Tmux) inMode(ctx context.Context, pane, cmd string) error {
	_, err := t.Run(ctx, "if-shell", "-F", "-t", pane, "#{pane_in_mode}", cmd)
	return err
}
