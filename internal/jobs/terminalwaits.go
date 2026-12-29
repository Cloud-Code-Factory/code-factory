package jobs

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// A blank or triage Claude terminal runs without the job hooks, so the screen check alone says when it waits on you: on
// a prompt on its screen, or on a plain-text question that ended its turn. It is then in Needs you, with a notification,
// as a job is. It stays no job: it has no status, OnChange isn't called, and nothing here answers it.

// WatchTerminals runs the terminals' screen check until ctx ends: every interval for those on workers, waiting for no
// worker (one still being read is left out of the next check), and at the Mac's pace (onMacsPace) for its own. It runs apart from the jobs'
// (WatchScreens), so a terminal that is slow to read holds no job's screen up.
func (m *Manager) WatchTerminals(ctx context.Context, every time.Duration) {
	var reads sync.WaitGroup
	defer reads.Wait()
	reads.Go(func() {
		m.onMacsPace(ctx, every, func() {
			var mac sync.WaitGroup
			m.checkTerminals(ctx, onMac, &mac)
			mac.Wait()
		})
	})
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.checkTerminals(ctx, onWorker, &reads)
		}
	}
}

// CheckTerminals reads the screen of each open Claude terminal, never a shell's, and records what it waits on
// (noteTerminal); one that has ended comes off the list (stillRunning). Each machine is read on its own, so a slow
// worker doesn't hold up the others'. Only a worker with an open Claude terminal is reached, and never one known to be
// unreachable: the spool pass tries it again (ReadSpools), and until it is back its terminals' waits stay as they were.
func (m *Manager) CheckTerminals(ctx context.Context) {
	var reads sync.WaitGroup
	m.checkTerminals(ctx, func(string) bool { return true }, &reads)
	reads.Wait()
}

// checkTerminals starts CheckTerminals' reads, in reads, on each machine that on says and that isn't still being read.
func (m *Manager) checkTerminals(ctx context.Context, on func(alias string) bool, reads *sync.WaitGroup) {
	open := map[string][]state.Terminal{}
	for _, t := range m.Store.Terminals() {
		if on(t.Worker) && t.Kind == state.TermClaude && window.OfTerminal(t).Open() {
			open[t.Worker] = append(open[t.Worker], t)
		}
	}
	for alias, ts := range open {
		if alias != "" {
			if _, ok := m.Cfg.Worker(alias); !ok || !m.WorkerReachable(alias) {
				continue
			}
		}
		if _, reading := m.termChecks.LoadOrStore(alias, true); reading {
			continue
		}
		reads.Go(func() {
			defer m.termChecks.Delete(alias)
			// Its windows first: once a tmux server is gone, a later one's pane can have a terminal's pane id.
			ws, ok := m.terminalWindows(ctx, alias)
			if !ok {
				for _, t := range ts {
					m.noteUnread(t.ID, true)
				}
				return
			}
			for _, t := range m.stillRunning(ctx, ts, ws) {
				m.checkTerminal(ctx, t)
			}
		})
	}
}

// checkTerminal reads t's screen, on a worker for at most termReadTimeout.
func (m *Manager) checkTerminal(ctx context.Context, t state.Terminal) {
	if now, ok := m.Store.Terminal(t.ID); !ok || !window.OfTerminal(now).Open() || !m.WorkerReachable(t.Worker) {
		return // closed, or its worker dropped off, while those before it were read
	}
	rctx := ctx
	if t.Worker != "" {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, termReadTimeout)
		defer cancel()
	}
	turn := m.TmuxOf(t.Worker).PaneTurn(rctx, t.Pane)
	m.noteUnread(t.ID, turn.State == tmux.StateNotResponding)
	m.noteTerminal(ctx, t.ID, turn.State, turn.Asks)
	m.noteReviewIdle(ctx, t.ID, turn)
}

// read is whether a screen that read seen says anything of the session on it.
func read(seen string) bool {
	return seen != tmux.StateGone && seen != tmux.StateDead && seen != tmux.StateNotResponding
}

// noteUnread notes whether the last check of terminal id couldn't read its screen: its record stays as it was, and Merge
// isn't offered meanwhile (CanMergeTerminal). It is kept in memory only.
func (m *Manager) noteUnread(id string, unread bool) {
	if !unread {
		m.unreadTerms.Delete(id)
	} else if _, ok := m.Store.Terminal(id); ok {
		m.unreadTerms.Store(id, true)
	}
}

// askedWaiting is what the page says of a Claude terminal whose turn ended on a plain-text question. Its wait kind is a
// question dialog's, waitScreen.
const askedWaiting = "a question in its last message"

// noteTerminal records on terminal id what its screen, read as seen, waits on, and notifies you when it starts
// waiting; asks is whether an idle one ended its turn on a plain-text question. A wait lasts until its screen reads busy,
// or idle on no such question, whatever other prompt or question takes the first one's place: it keeps its start and is
// notified once, across a restart too, as it is saved. A screen that couldn't be read changes nothing, nor does an idle
// one that doesn't show how the last message ends, for a wait on such a question.
func (m *Manager) noteTerminal(ctx context.Context, id, seen string, asks tmux.Asks) {
	t, ok := m.Store.Terminal(id)
	if !ok || !read(seen) {
		return
	}
	kind, why := screenWait(seen, t.Worktree, t.Worker)
	if seen == tmux.StateIdle && (asks == tmux.AsksYes || asks == tmux.AsksUnseen && t.Waiting == askedWaiting) {
		kind, why = waitScreen, askedWaiting
	}
	if t.WaitKind == kind && t.Waiting == why {
		return
	}
	started := false
	_, err := m.Store.UpdateTerminal(id, func(x *state.Terminal) {
		if !window.OfTerminal(*x).Open() {
			return // closed meanwhile
		}
		started = kind != "" && x.WaitKind == ""
		x.WaitKind, x.Waiting = kind, why
		switch {
		case started:
			x.WaitSince = time.Now().UTC()
		case kind == "":
			x.WaitSince = time.Time{}
		}
	})
	if err != nil {
		slog.Error("terminal screen check", "terminal", t.Name, "error", err)
	}
	if started {
		m.notify(ctx, t.Name+" needs you", why, notify.Target{Terminal: id})
	}
}

// WaitingTerminals is the open terminals waiting on you, as last read.
func (m *Manager) WaitingTerminals() []state.Terminal {
	return slices.DeleteFunc(m.Store.Terminals(), func(t state.Terminal) bool { return t.WaitKind == "" || !window.OfTerminal(t).Open() })
}
