package tmux

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A window's size, and the clients it is taken from. The ignore-size flag, refresh-client -f and switch-client -c are
// in every tmux since 3.2 (as is attach-session's -f, and the -T a browser terminal attaches with).

// clientOption is the view's option a browser terminal's client leaves its name in as it attaches: tmux names a client
// by its terminal, which on a worker only the worker knows.
func clientOption(id string) string { return "@code-factory-client-" + id }

// ClientName is the name of the client that attached to view with id (Attach), or "" while it hasn't yet. It is
// forgotten only once it has been read: an answer lost on the way from a worker can be asked for again.
func (t *Tmux) ClientName(ctx context.Context, view, id string) (string, error) {
	target := "=" + view + ":"
	out, err := t.Run(ctx, "show-options", "-qv", "-t", target, clientOption(id))
	name := strings.TrimSpace(out)
	if err != nil || name == "" {
		return "", err
	}
	_, _ = t.Run(ctx, "set-option", "-q", "-u", "-t", target, clientOption(id)) // left behind, it does no harm
	return name, nil
}

// Sizing is how a window is sized.
type Sizing struct {
	Cols, Rows int
	Latest     bool     // it follows the client used last (window-size latest)
	Clients    []Client // the clients showing it; a Connection isn't one: it shows nothing
}

// Client is a tmux client, by its name, the session it is on, and whether it has the ignore-size flag.
type Client struct {
	Name, Session string
	Ignored       bool
}

// Fits is whether the window is as a view's client of cols by rows makes it: a row less, for the status row.
func (s Sizing) Fits(cols, rows int) bool {
	return s.Cols == cols && (s.Rows == rows-1 || s.Rows == rows)
}

// Sizing reads window's.
func (t *Tmux) Sizing(ctx context.Context, window string) (Sizing, error) {
	if err := checkWindow(window); err != nil {
		return Sizing{}, err
	}
	out, err := t.Run(ctx, "display-message", "-p", "-t", window, "#{window_width} #{window_height} #{window-size}", ";",
		"list-clients", "-F", "#{window_id} #{client_name} #{client_flags} #{client_session}")
	if err != nil {
		return Sizing{}, err
	}
	first, rest, _ := strings.Cut(out, "\n")
	f := strings.Fields(first)
	if len(f) != 3 {
		return Sizing{}, fmt.Errorf("tmux gave %q for %s's size", first, window)
	}
	s := Sizing{Latest: f[2] == "latest"}
	s.Cols, _ = strconv.Atoi(f[0])
	s.Rows, _ = strconv.Atoi(f[1])
	for _, l := range strings.Split(rest, "\n") {
		c := strings.SplitN(l, " ", 4) // a session's name can have spaces
		if len(c) != 4 || c[0] != window {
			continue
		}
		flags := strings.Split(c[2], ",")
		if slices.Contains(flags, "control-mode") && slices.Contains(flags, "no-output") {
			continue
		}
		s.Clients = append(s.Clients, Client{Name: c[1], Session: c[3], Ignored: slices.Contains(flags, "ignore-size")})
	}
	return s, nil
}

// SizeFrom is which clients of a view its window's size comes from.
type SizeFrom struct {
	Client string   // the one that sets it; "" for none of them
	Unflag bool     // Client has the ignore-size flag, to take off
	Take   bool     // the window takes Client's size now
	Ignore []string // clients to give the ignore-size flag
}

// SizeWindowFrom sets the flags and size f says on view.
func (t *Tmux) SizeWindowFrom(ctx context.Context, view string, f SizeFrom) error {
	var args []string
	add := func(a ...string) {
		if len(args) > 0 {
			args = append(args, ";")
		}
		args = append(args, a...)
	}
	if f.Unflag {
		add("refresh-client", "-t", f.Client, "-f", "!ignore-size")
	}
	for _, c := range f.Ignore {
		add("refresh-client", "-t", c, "-f", "ignore-size")
	}
	if f.Take {
		// Switched to the session it is on already, a client counts as the one used last. Twice, since some versions
		// (3.5a) work the sizes out before they count it.
		add("switch-client", "-E", "-c", f.Client, "-t", "="+view)
		add("switch-client", "-E", "-c", f.Client, "-t", "="+view)
	}
	if len(args) == 0 {
		return nil
	}
	_, err := t.Run(ctx, args...)
	return err
}
