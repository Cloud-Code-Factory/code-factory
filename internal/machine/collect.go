package machine

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Spool is a live job's spool on a machine, where its hooks append (ADR 0007), and how far it was read, as plain
// values.
type Spool struct {
	Path string
	Read int64
	// Whole asks for a full part (SpoolPart) however many spools share the collect: the last read of the spool was
	// cut short, by a part shrunk to share the budget, inside a line that a full part may hold whole.
	Whole bool
}

// Gained is what a spool has gained past where it was read.
type Gained struct {
	// Data is the spool from where it was read on, at most Part bytes of it.
	Data []byte
	// Mid says where it was read falls inside a line: the byte before it isn't a newline.
	Mid bool
	// Part is the most of the spool this collect could read: what remains is read on the following ones. It is
	// SpoolPart, or less when many spools share the collect (Spool.Whole).
	Part int64
}

// Collected is what a collect read: what each spool asked for has gained, in the order asked, and the machine's usage
// files (the status line's, accounts.UsageFile) by name, <account>.json.
type Collected struct {
	Spools []Gained
	Usage  map[string][]byte
	// Tmux is the machine's tmux server as the collect found it; nil when it wasn't read (always on the Mac, whose
	// server code-factory reads itself).
	Tmux *TmuxSeen
	// Panes is what the read of each pane asked for found, by its id. One whose screen passed panePartMax isn't there.
	Panes map[string]tmux.PaneRead
	// HoldRefused is whether a Fly Sprite's keep-awake token is marked refused (workers.HoldRefusedFile).
	HoldRefused bool
	// At is when the machine's answer came; zero when there was none.
	At time.Time
}

// TmuxSeen is a machine's tmux server: its pid (0: none runs; -1: it couldn't be told), and the windows of
// code-factory's session there (none when the session or the server isn't there), and the root process of each live pane
// on it, by the pane's id.
type TmuxSeen struct {
	Server  int
	Windows []tmux.Window
	PIDs    map[string]int
}

// tmuxPart names the collect's read of the machine's tmux server, and tmuxPartMax is the most of it read.
const (
	tmuxPart    = "tmux:"
	tmuxPartMax = 256 << 10
)

// pidsPart names the collect's read of the panes' processes, and panePart starts the name of each pane's. panesMax is the
// most of all the panes' screens read, which they share, and panePartMax the most of one.
const (
	pidsPart    = "pids:"
	panePart    = "pane:"
	panesMax    = 1 << 20
	panePartMax = 256 << 10
)

// tmuxScript prints the machine's tmux server's pid ("0" when none runs, "?" when it couldn't be told), then the
// windows of code-factory's session there (tmux.WindowsFormat). Only tmux's own answer that there is no server, or no
// such session, counts as none, as tmux.Gone has it: any other failure makes the pid "?", since an empty list would pass
// for a session that is gone, and end the terminals there.
func (m Machine) tmuxScript() string {
	t := m.a.tmux()
	return fmt.Sprintf(`none() { case "$1" in *"no server running on "*|*"error connecting to "*"(No such file or directory)"*) return 0;; esac; return 1; }
if p=$(%[1]s display-message -p '#{pid}' 2>&1); then :; elif none "$p"; then p=0; else p='?'; fi
if ws=$(%[1]s list-windows -t %[2]s -F %[3]s 2>&1); then :; else
	case "$ws" in *"can't find session"*|*"no current target"*) ;; *) none "$ws" || p='?';; esac
	ws=
fi
printf '%%s\n%%s\n' "$p" "$ws"
exit 0`, t, quote("="+sessions.TmuxSession), quote(tmux.WindowsFormat))
}

// parseTmux reads what tmuxScript printed.
func parseTmux(out []byte) *TmuxSeen {
	first, rest, _ := strings.Cut(string(out), "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || pid < 0 {
		pid = -1
	}
	return &TmuxSeen{Server: pid, Windows: tmux.ParseWindows(rest)}
}

// SpoolPart is the most of what one spool has gained that a collect reads, less when many spools share it
// (spoolBudget, spoolParts). A hook line longer than SpoolPart can never be read whole; the hook listener refuses one
// over 1 MiB too.
const SpoolPart = 1 << 20

// spoolBudget is what the spools' parts of one collect share, and usagePart the most of each usage file it reads: with
// each part's line of its own, the whole answer stays under the cap on a worker command's output.
const (
	spoolBudget = workers.OutputCap - 2<<20
	usagePart   = 64 << 10
)

// spoolParts is each spool's part of a collect: SpoolPart when they all fit in spoolBudget; otherwise the first of
// the spools asking for a whole part (Spool.Whole), as many as fit in half the budget, get SpoolPart, and the rest
// share what is left. A spool given its whole part reads its line whole or skips it, and asks no more, so those after
// it get theirs on the following collects.
func spoolParts(spools []Spool) []int64 {
	each := make([]int64, len(spools))
	n := int64(len(spools))
	if n*SpoolPart <= spoolBudget {
		for i := range each {
			each[i] = SpoolPart
		}
		return each
	}
	whole := int64(0)
	for i, s := range spools {
		if s.Whole && (whole+1)*SpoolPart <= spoolBudget/2 {
			each[i] = SpoolPart
			whole++
		}
	}
	shared := max(min(SpoolPart, (spoolBudget-whole*SpoolPart)/(n-whole)), 1)
	for i := range each {
		if each[i] == 0 {
			each[i] = shared
		}
	}
	return each
}

// usageFiles is where the status line of a job on a worker saves its accounts' usage, in the worker's home: under
// its own folder (Folders.Own), as accounts.UsageFile lays it out.
var usageFiles = filepath.ToSlash(accounts.UsageFile(".code-factory", "*"))

// Collect reads what the spools of a machine's live jobs have gained since where each was read, the machine's
// usage files, its tmux server (Collected.Tmux), a Sprite's refused mark (Collected.HoldRefused), and the panes there whose ids are given (Collected.Panes), in one round
// trip however many there are, as a worker's SSH side may refuse sessions that come too often. Each spool's part is
// bounded so that the whole answer stays under the cap on a worker command's output (SpoolPart, spoolBudget). Handling the lines, and recording
// how far each spool was read, are the caller's. On the Mac there is nothing to collect: hooks are posted, and the
// usage files are already the Mac's. A worker known to be down, and not yet due another try, fails at once with no
// round trip.
func (m Machine) Collect(ctx context.Context, spools []Spool, panes ...string) (Collected, error) {
	c := Collected{Spools: make([]Gained, len(spools))}
	if !m.a.spooled() {
		return c, nil
	}
	if !m.a.due() {
		return c, fmt.Errorf("worker %s %w: not due another try yet", m.a.name(), ErrUnreachable)
	}
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	each := spoolParts(spools)
	parts := make([]part, 0, len(spools)+1)
	for i, s := range spools {
		if s.Read > 0 {
			parts = append(parts, part{path: s.Path, off: s.Read - 1, max: each[i] + 1}) // the byte before, to tell Mid
		} else {
			parts = append(parts, part{path: s.Path, max: each[i]})
		}
	}
	parts = append(parts, part{path: tmuxPart, cmd: m.tmuxScript(), max: tmuxPartMax}, part{path: usageFiles, max: usagePart},
		part{path: workers.HoldRefusedFile},
		part{path: pidsPart, cmd: m.a.tmux() + " list-panes -a -F " + quote(tmux.PIDsFormat), max: tmuxPartMax})
	for _, p := range panes {
		if script := tmux.PaneScript(m.a.tmux(), p); script != "" {
			parts = append(parts, part{path: panePart + p, cmd: script, max: min(panePartMax, panesMax/int64(len(panes)))})
		}
	}
	gots, err := m.a.read(ctx, parts)
	if err != nil {
		return c, m.failed("collecting the spools and usage", err)
	}
	c.At = time.Now()
	if len(gots) < len(spools) {
		return c, fmt.Errorf("collecting the spools and usage%s: %d answers for %d spools", m.a.on(), len(gots), len(spools))
	}
	for i, s := range spools {
		g := gots[i]
		if g.path != s.Path {
			return c, fmt.Errorf("collecting the spools and usage%s: no answer for %s", m.a.on(), s.Path)
		}
		c.Spools[i] = Gained{Data: g.data, Part: each[i]}
		if s.Read > 0 && len(g.data) > 0 {
			c.Spools[i] = Gained{Data: g.data[1:], Mid: g.data[0] != '\n', Part: each[i]}
		}
	}
	for _, g := range gots[len(spools):] {
		if g.path == tmuxPart {
			c.Tmux = parseTmux(g.data)
			continue
		}
		if g.path == pidsPart {
			if c.Tmux != nil {
				c.Tmux.PIDs = tmux.ParsePIDs(string(g.data))
			}
			continue
		}
		if g.path == workers.HoldRefusedFile {
			c.HoldRefused = g.size >= 0
			continue
		}
		if p, ok := strings.CutPrefix(g.path, panePart); ok {
			if g.size == int64(len(g.data)) { // cut short, it has lost its end, which the state is read from
				if c.Panes == nil {
					c.Panes = map[string]tmux.PaneRead{}
				}
				c.Panes[p] = tmux.ParsePane(string(g.data))
			}
			continue
		}
		if g.size >= 0 {
			if c.Usage == nil {
				c.Usage = map[string][]byte{}
			}
			c.Usage[path.Base(g.path)] = g.data
		}
	}
	return c, nil
}
