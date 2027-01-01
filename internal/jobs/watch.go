package jobs

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// A live job moves between working, needs you and turn ended. Its session's hooks say so first (Hook); the screen
// check (WatchScreens, and on workers WatchWorkers) is the fallback when a hook doesn't arrive, and the only way to see a prompt answered.
//
// Every change of status, here and in Start, Stop, Recover and the flow, goes through move (or changeFrom, recordEnd for
// a job that ended (ending.go), or add for a new job), which saves it, sends the macOS notification when a job starts
// waiting on you or fails, then calls OnChange (the scheduler's seam) and moves the job on in the PR and merge flow
// (afterMove, flow.go).

// HookEvent is what a Stop or Notification hook posts (Claude Code's hook input); the rest of it is ignored.
type HookEvent struct {
	Event            string `json:"hook_event_name"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
	AgentID          string `json:"agent_id"` // set inside a subagent: not the job's own turn
	// Stop: the turn's last message, or where to read it (flow.go reads its last line for the merge's result).
	LastAssistantMessage string `json:"last_assistant_message"`
	TranscriptPath       string `json:"transcript_path"`
	BackgroundTasks      []struct {
		Status string `json:"status"`
	} `json:"background_tasks"`
}

// HookRefused is a hook post for no job, or without that job's hook token.
var HookRefused = errors.New("no job with that id and hook token")

// waitKinds are the Notification types that mean a prompt or a question waits on you, with what the page says.
var waitKinds = map[string]string{
	"permission_prompt":  "a permission prompt",
	"elicitation_dialog": "a question",
	"idle_prompt":        "waiting for your input",
}

// WaitTrust is the wait kind of a session stopped at Claude Code's folder-trust check, which comes before any hook
// and which only the screen check sees.
const WaitTrust = "trust"

// trustWaiting is what the page says of a session stopped at the folder-trust check: the folder it asks about.
func trustWaiting(worktree string) string {
	if worktree == "" {
		return "the folder-trust check: does its account trust this folder?"
	}
	return "the folder-trust check: does its account trust " + worktree + "?"
}

// WaitSetup is the wait kind of a session on Claude Code's first-run setup (its welcome, theme picker and sign-in
// screens), shown before any hook to an account that hasn't finished it on the machine the job runs on. Only
// the screen check sees it.
const WaitSetup = "setup"

// setupWaiting is what the page says of a session on worker (empty: the Mac) stopped at Claude Code's first-run setup:
// where its account isn't set up.
func setupWaiting(worker string) string {
	if worker == "" {
		return "Claude Code's first-run setup: its account isn't set up on the Mac"
	}
	return "Claude Code's first-run setup: its account isn't set up on " + worker
}

// waitScreen is the wait kind of a permission prompt or a question the screen check saw, a Claude terminal's plain-text
// question (askedWaiting) included.
const waitScreen = "screen"

// screenWait is what a session whose screen reads seen waits on you for, a job's or a Claude terminal's, in worktree
// on worker (empty: the Mac): the kind of wait, and what the page says of it. Both are empty when it isn't waiting.
// code-factory never answers any of them: trusting a folder, and the account's setup and sign-in, are yours.
func screenWait(seen, worktree, worker string) (kind, why string) {
	switch seen {
	case tmux.StateTrust:
		return WaitTrust, trustWaiting(worktree)
	case tmux.StateFirstRun:
		return WaitSetup, setupWaiting(worker)
	case tmux.StatePermission:
		return waitScreen, "a prompt on its screen"
	case tmux.StateInput:
		return waitScreen, "a question on its screen"
	}
	return "", ""
}

// Hook applies one hook post from job id's session, after checking its token (in constant time).
func (m *Manager) Hook(ctx context.Context, id, token string, ev HookEvent) error {
	j, ok := m.Store.Job(id)
	if !ok || j.HookToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(j.HookToken)) != 1 {
		return HookRefused
	}
	return m.hook(ctx, j, ev)
}

// hook applies one hook event from j's session: posted to the hook listener (Hook), or read from its spool on its
// worker (ReadSpools).
func (m *Manager) hook(ctx context.Context, j state.Job, ev HookEvent) error {
	id := j.ID
	tm := m.TmuxOf(j.Worker)
	if ev.AgentID != "" {
		return nil
	}
	if !j.Hooked {
		// its session has started: from now on lostStop ends an idle turn after the normal grace, transcript or not
		if _, _, err := m.Store.Update(id, func(x *state.Job) bool {
			if x.Hooked {
				return false
			}
			x.Hooked = true
			return true
		}); err != nil {
			slog.Error("hook", "job", j.Name, "error", err)
		}
	}
	switch ev.Event {
	case "Notification":
		why, ok := waitKinds[ev.NotificationType]
		if !ok {
			return nil
		}
		if ev.Message != "" {
			why = ev.Message
		}
		wait := func(ctx context.Context) error {
			return m.move(ctx, id, func(j *state.Job) bool {
				// idle_prompt only says a session sits at its prompt: after a turn ended that is expected.
				// So it is while the background tasks its last Stop hook listed run, whatever its screen says: their end
				// starts another turn, and lostStop makes up for one that never comes.
				if !j.Status.Live() || ev.NotificationType == "idle_prompt" && (!busy(j.Status) || j.Background) {
					return false
				}
				j.Status, j.Waiting, j.WaitKind = state.NeedsYou, why, ev.NotificationType
				return true
			})
		}
		// A session whose turn is over while background tasks still run (the skills wait on CI and the
		// Claude review in them) sits at its prompt, and Claude Code sends idle_prompt: nothing waits on you.
		// A screen still reading busy may draw the finished line that says so only just after the hook, so it is read
		// again, after the hook is answered, for up to stopSettle (settleStop) before the job goes to Needs you: no
		// "needs you" notification for a wait that isn't one. One still busy then is still at work, and the hook is
		// dropped: the screen check sees a prompt that comes up, and lostStop ends a turn left with nothing running.
		if ev.NotificationType == "idle_prompt" && j.Pane != "" && tm != nil {
			seen, running, _ := tm.PaneStateAgents(ctx, j.Pane)
			m.noteRead(window.OfJob(j), seen != tmux.StateNotResponding)
			switch {
			case seen == tmux.StateNotResponding:
				return nil // can't tell: the screen check takes over, as for one still at work
			case seen == tmux.StateGone || seen == tmux.StateDead:
				slog.Warn("notification: can't read the screen", "job", j.Name, "pane", j.Pane, "state", seen)
			case seen == tmux.StateIdle && running:
				return nil
			case seen == tmux.StateBusy:
				key := id + " idle_prompt" // apart from a Stop's reads, so neither drops the other's hook
				if !m.startSettle(key) {
					return nil // an idle_prompt before this one is reading the screen again already
				}
				// The Manager has no lifetime of its own to stop this with; it ends within stopSettle.
				go func() {
					defer m.endSettle(key)
					ctx := context.WithoutCancel(ctx)
					if seen, running := m.settleStop(ctx, j); seen == tmux.StateBusy || seen == tmux.StateNotResponding || seen == tmux.StateIdle && running {
						return
					}
					if err := wait(ctx); err != nil {
						slog.Error("notification", "job", j.Name, "error", err)
					}
				}()
				return nil
			}
		}
		return wait(ctx)
	case "Stop":
		// The skills run background agents, and the merge skill waits on CI and the Claude review in background shells:
		// a Stop while either runs isn't the end of the job's turn. Any task running or pending counts, whatever
		// its type. Whether Claude Code lists background shells in background_tasks isn't verified (its hook docs don't
		// say; its task types include local_bash beside local_agent), so the screen is read too: a finished line ending
		// "· 2 shells still running" (or "· 1 still running") says the same. Claude Code may run the hook before it
		// draws that line, and may wait on the hook's answer to draw it, so a screen still reading busy is read again
		// after the hook is answered, for up to stopSettle (settleStop); one that never settles ends the turn anyway.
		if slices.ContainsFunc(ev.BackgroundTasks, func(t struct {
			Status string `json:"status"`
		}) bool {
			return t.Status == "running" || t.Status == "pending"
		}) {
			// A session that waited for your answer, or sat at its prompt, has gone on: this is the end of a turn since.
			// One on a prompt is left to the screen check: that prompt may be a background agent's, still on its screen.
			if err := m.move(ctx, id, func(x *state.Job) bool {
				if !awaitsAnswer(*x) && (x.Status != state.NeedsYou || x.WaitKind != "idle_prompt") {
					return false
				}
				x.Status, x.Waiting, x.WaitKind = busyStatus(*x), "", ""
				return true
			}); err != nil {
				slog.Error("stop", "job", j.Name, "error", err)
			}
			// Noted on the job, so the screen check doesn't end the turn on an idle screen that doesn't say the tasks
			// run (lostStop): the next Stop, once they finished and the session went on, ends it.
			if _, _, err := m.Store.Update(id, func(x *state.Job) bool {
				if !busy(x.Status) && x.Status != state.NeedsYou || x.Background {
					return false
				}
				x.Background = true
				return true
			}); err != nil {
				slog.Error("stop", "job", j.Name, "error", err)
			}
			return nil
		}
		last := lastLine(ev.LastAssistantMessage)
		if last == "" && ev.TranscriptPath != "" {
			// The hook names the transcript on the job's machine: read its end there.
			if tr, err := m.machineFor(j.Worker).Transcript(ctx, machine.Session{Path: ev.TranscriptPath, From: j.TranscriptFrom}, true); err == nil {
				last = lastLine(tr.Last)
			}
		}
		end := func(ctx context.Context, unmoved bool) error {
			return m.move(ctx, id, func(x *state.Job) bool {
				// From needs-you, or pr-open waiting for your answer: you answered, and the turn is over already.
				if !busy(x.Status) && x.Status != state.NeedsYou && !awaitsAnswer(*x) {
					return false
				}
				if unmoved && (x.Status != j.Status || !x.Since.Equal(j.Since)) {
					return false // a hook or the screen check moved it while the screen settled
				}
				x.Status, x.Waiting, x.WaitKind, x.LastLine, x.Background = state.TurnEnded, "", "", last, false
				return true
			})
		}
		if j.Pane == "" || tm == nil {
			return end(ctx, false)
		}
		seen, running, _ := tm.PaneStateAgents(ctx, j.Pane)
		m.noteRead(window.OfJob(j), seen != tmux.StateNotResponding)
		switch {
		case seen == tmux.StateNotResponding:
			return m.noteStop(ctx, j, last)
		case seen == tmux.StateIdle && running:
			return nil
		case seen == tmux.StateBusy:
			if !m.startSettle(id) {
				return nil // a Stop before this one is reading the screen again already
			}
			// The Manager has no lifetime of its own to stop this with; it ends within stopSettle.
			go func() {
				defer m.endSettle(id)
				ctx := context.WithoutCancel(ctx)
				seen, running := m.settleStop(ctx, j)
				if seen == tmux.StateIdle && running {
					return
				}
				next := func() error { return end(ctx, true) }
				if seen == tmux.StateNotResponding {
					next = func() error { return m.noteStop(ctx, j, last) }
				}
				if err := next(); err != nil {
					slog.Error("stop", "job", j.Name, "error", err)
				}
			}()
			return nil
		}
		return end(ctx, false)
	}
	return nil
}

// noteStop records a Stop hook that listed no background tasks and whose job's screen couldn't be read: the screen may say
// they run, so the turn isn't ended on it. The screen check ends it (lostStop), after its normal grace, once the screen
// reads idle, with last, the turn's last line, unless the transcript has a later one. j is the job as the hook found it:
// one that moved meanwhile is left alone.
func (m *Manager) noteStop(ctx context.Context, j state.Job, last string) error {
	unmoved := func(x *state.Job) bool { return x.Status == j.Status && x.Since.Equal(j.Since) }
	now, moved, err := m.moved(ctx, j.ID, func(x *state.Job) bool {
		if !unmoved(x) || x.Status != state.NeedsYou && !awaitsAnswer(*x) {
			return false
		}
		// A session that waited for your answer has had it: this is the end of a turn since.
		x.Status, x.Waiting, x.WaitKind = busyStatus(*x), "", ""
		return true
	})
	if moved {
		j = now
	}
	_, _, uerr := m.Store.Update(j.ID, func(x *state.Job) bool {
		if !busy(x.Status) || !unmoved(x) {
			return false
		}
		x.Background, x.LastLine = false, last
		return true
	})
	return errors.Join(err, uerr)
}

// stopSettle is how long a Stop hook's screen still reading busy is given to settle (settleStop), read every
// stopSettleEvery, or on a worker, where each read is an SSH session, every stopSettleWorker.
const (
	stopSettle       = time.Second
	stopSettleEvery  = 100 * time.Millisecond
	stopSettleWorker = stopSettle / 2
)

// startSettle marks key (a job's id, for its Stop hook; with " idle_prompt" after it, for that Notification) as its
// screen being read again (settleStop); it is false when it already is, so one hook's reads run at a time. With
// " typing" after the id, it marks the flow typing the job's next step (typing).
func (m *Manager) startSettle(key string) bool {
	m.settleMu.Lock()
	defer m.settleMu.Unlock()
	if m.settling[key] {
		return false
	}
	if m.settling == nil {
		m.settling = map[string]bool{}
	}
	m.settling[key] = true
	return true
}

// typing is whether the flow is typing job id's next step into its session (typeStepFrom), and moves it on itself.
func (m *Manager) typing(id string) bool {
	m.settleMu.Lock()
	defer m.settleMu.Unlock()
	return m.settling[id+" typing"]
}

// endSettle unmarks what startSettle marked.
func (m *Manager) endSettle(key string) {
	m.settleMu.Lock()
	defer m.settleMu.Unlock()
	delete(m.settling, key)
}

// settleStop reads j's screen, which read busy at a hook (Stop, or idle_prompt), again until it reads otherwise, for
// up to stopSettle; it returns the state it last read (busy when it never settled) and whether background tasks
// still run. It runs after the hook is answered, since Claude Code may draw its finished line only then.
func (m *Manager) settleStop(ctx context.Context, j state.Job) (seen string, running bool) {
	seen = tmux.StateBusy
	every := stopSettleEvery
	if j.Worker != "" {
		every = stopSettleWorker
	}
	for end := time.Now().Add(stopSettle); seen == tmux.StateBusy && time.Now().Before(end); {
		time.Sleep(every)
		seen, running, _ = m.TmuxOf(j.Worker).PaneStateAgents(ctx, j.Pane)
	}
	return seen, running
}

// WatchScreens runs the screen check of the Mac's jobs until ctx ends, at the Mac's pace (onMacsPace). Those on workers
// are checked apart (WatchWorkers), so a Mac that is slow to answer holds up no check of a job on a worker.
func (m *Manager) WatchScreens(ctx context.Context, every time.Duration) {
	grace := 3 * every
	var loops sync.WaitGroup
	defer loops.Wait()
	loops.Go(func() {
		m.onMacsPace(ctx, every, func() { m.checkMacScreens(ctx, grace, every+every/4) })
	})
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.logLaunchProblems()
		}
	}
}

// logLaunchProblems logs what the launchers of the jobs' sessions on the Mac couldn't do, each once.
func (m *Manager) logLaunchProblems() {
	sessions.TakeProblems(machine.LaunchDir(m.Dir), func(sessionID, problem string) {
		name := sessionID
		for _, j := range m.Store.Jobs() {
			if j.SessionID == sessionID {
				name = j.Name
			}
		}
		slog.Warn("starting a session", "job", name, "problem", problem)
	})
}

// onMacsPace runs check, a repeated read of the Mac's tmux, until ctx ends: every so long after the last one, and less
// often while the Mac answers late (slowness.Pace).
func (m *Manager) onMacsPace(ctx context.Context, every time.Duration, check func()) {
	pace := m.macPace(every)
	defer pace.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-pace.Next():
			check()
		}
	}
}

// onMac and onWorker are the machines a check is for, by alias ("": the Mac).
func onMac(alias string) bool    { return alias == "" }
func onWorker(alias string) bool { return alias != "" }

// CheckScreens is one screen check of every job, as WatchScreens makes them.
func (m *Manager) CheckScreens(ctx context.Context, grace time.Duration) {
	m.checkMacScreens(ctx, grace, 0)
	m.checkScreens(ctx, onWorker, grace, 0, screens{})
}

// checkMacScreens is the screen check of the Mac's jobs (checkScreens). It reads the tmux server's pid first
// (noteServer): a job whose session ended with the server it ran on failed for that. When that read times out, the
// jobs' screens aren't read in this check, and none of them is responding.
func (m *Manager) checkMacScreens(ctx context.Context, grace, most time.Duration) {
	if err := m.noteServer(ctx); errors.Is(err, context.DeadlineExceeded) {
		for _, j := range m.Store.Jobs() {
			if j.Worker == "" && j.Status.Live() && j.Pane != "" {
				m.idle.skip(j.ID)
				m.noteRead(window.OfJob(j), false)
			}
		}
		return
	}
	m.checkScreens(ctx, onMac, grace, most, screens{})
}

// checkScreens reads the screen of each live job: a prompt on it puts the job in needs you, a session working again
// (the prompt answered, or a line typed after its turn ended) puts it back to working, a working job idle and
// unchanged for grace has ended its turn (its Stop hook lost, lostStop), and a session that ended
// (exited or crashed; its window gone or showing a dead pane) makes it a failed job. A job whose screen couldn't be read
// (not responding) is left as it is and marked so (NotResponding), and one whose next step waited for its session to
// respond takes it. A job whose status changed within grace is left alone, so a hook's word isn't undone by a screen that
// hasn't caught up yet. The jobs are those on the machines on says; most is the most idle time one check adds (idleFor), and
// had the screens read already (WatchWorkers): any other is read now.
func (m *Manager) checkScreens(ctx context.Context, on func(alias string) bool, grace, most time.Duration, had screens) {
	m.screens.keep(window.All(m.Store.Jobs(), m.Store.Terminals()))
	for _, j := range m.Store.Jobs() {
		if !on(j.Worker) || !j.Status.Live() || j.Pane == "" || time.Since(j.Since) < grace || !m.WorkerReachable(j.Worker) || m.recoveringOnReach(j.Worker) {
			continue // a job whose worker can't be reached is left as it is until the worker is back
		}
		now, ok := m.Store.Job(j.ID)
		if !ok || !now.Status.Live() || now.Pane != j.Pane {
			continue // stopped while the jobs before it were read
		}
		j = now // as a hook may have moved it meanwhile: what its screen says next is of the job as it is now
		// A job that ran on a tmux server since gone ended with it, whatever its pane id shows now: a server in its
		// place numbers its panes afresh, so another job's pane can have the same id. Each machine's server is its
		// own: the Mac's, read before (checkMacScreens), and a worker's, read on the round trips made to it (the read of a screen there
		// gives its pid too).
		_, onLost := m.lostWith(j)
		seen, agents, screen := "", false, ""
		if !onLost {
			var pid int
			if r, ok := had.pane(j.Pane, j.Since); ok {
				seen, agents, screen, pid = r.State, r.Agents, r.Screen, r.Server
			} else {
				seen, agents, screen, pid = m.TmuxOf(j.Worker).PaneStateServer(ctx, j.Pane)
			}
			m.noteRead(window.OfJob(j), seen != tmux.StateNotResponding)
			if j.Worker != "" && pid > 0 {
				m.noteWorkerServer(j.Worker, pid)
				_, onLost = m.lostWith(j)
			}
		}
		if onLost {
			m.sessionEnded(ctx, j)
			continue
		}
		if seen == tmux.StateNotResponding {
			m.idle.skip(j.ID) // not idle time
			continue
		}
		if seen == tmux.StateGone && !m.stillLive(j) {
			// Stopped (its window killed) since the list above was read: asking its machine for its windows would be
			// a round trip for nothing, and one that wakes a Sprite whose last job that was.
			continue
		}
		if seen == tmux.StateDead || seen == tmux.StateGone && !m.windowAlive(ctx, j) {
			m.sessionEnded(ctx, j)
			continue
		}
		if time.Since(j.Since) < grace {
			continue // a hook moved it since the list was read, and its session is there: the hook's word stands
		}
		was, since := j.Status, j.Since
		if m.lostStop(ctx, j, seen == tmux.StateIdle && !agents, screen, grace, most) {
			continue
		}
		if j.StepWaits && seen == tmux.StateIdle {
			m.stepAgain(ctx, j.ID)
			continue
		}
		err := m.move(ctx, j.ID, func(j *state.Job) bool {
			if j.Status != was || !j.Since.Equal(since) || m.typing(j.ID) {
				return false // a hook moved it meanwhile, or the flow is typing its next step and moves it itself
			}
			kind, why := screenWait(seen, j.Worktree, j.Worker)
			switch {
			case (kind == WaitTrust || kind == WaitSetup) && j.WaitKind != kind,
				// a prompt that came up once you answered takes the place of what the session had stopped to ask
				kind == waitScreen && (j.Status != state.NeedsYou || j.WaitKind == WaitAnswer):
				j.Asked = ""
				if awaitsAnswer(*j) {
					j.Asked = j.Waiting
				}
				j.Status, j.WaitKind, j.Waiting = state.NeedsYou, kind, why
			case seen == tmux.StateIdle && !agents && j.Status == state.NeedsYou && j.WaitKind == waitScreen && j.Asked != "":
				// a menu you opened over what the session had stopped to ask is closed: that waits still. One that was
				// answered and has ended its turn says so with its Stop hook.
				j.Status, j.Waiting, j.WaitKind, j.Asked = askedStatus(j.PR != 0), j.Asked, WaitAnswer, ""
			case seen == tmux.StateBusy && !busy(j.Status),
				// the prompt it waited on is gone; a session idle at its own prompt (idle_prompt, or waiting for your
				// answer) still waits, unless background tasks still run there
				seen == tmux.StateIdle && j.Status == state.NeedsYou && j.WaitKind != "idle_prompt" && j.WaitKind != WaitAnswer,
				seen == tmux.StateIdle && agents && (j.Status == state.NeedsYou || awaitsAnswer(*j)):
				j.Status, j.Waiting, j.WaitKind = busyStatus(*j), "", ""
			default:
				return false
			}
			return true
		})
		if err != nil {
			slog.Error("screen check", "job", j.Name, "error", err)
		}
	}
}

// backgroundGrace is how many times the screen check's grace lostStop waits for a job whose last Stop hook came with
// background tasks still running (Background): its screen can read idle, with nothing saying they run, for as long
// as they take, and they end with another Stop. 300 times the default 6s is 30 minutes.
const backgroundGrace = 300

// lostStop makes up for a busy job's lost Stop hook: once its screen has read idle (idle: plain idle, no background
// tasks still running) on every check for grace, with the screen and the session's transcripts (its own
// and its subagents') unchanged all that time, its turn has ended, with its last line from the transcript, and the
// flow moves on as after a Stop. A job whose last Stop said background tasks still ran waits backgroundGrace times
// as long: Claude Code's line saying they run may be in a form the screen check doesn't know. A session with no
// transcript yet, and no hook yet, hasn't submitted its first prompt (Claude Code still starting, or on its first-run
// setup), so it has had no turn to end: its idle screen doesn't end one, short of the cap below. It is true when it ended the turn: not when a hook
// moved the job meanwhile, nor when the move failed.
func (m *Manager) lostStop(ctx context.Context, j state.Job, idle bool, screen string, grace, most time.Duration) bool {
	if !busy(j.Status) || !idle {
		m.idle.forget(j.ID)
		return false
	}
	wait := grace
	if j.Background {
		wait *= backgroundGrace
	}
	mc, session := m.machineFor(j.Worker), m.session(j)
	tr, err := mc.Transcript(ctx, session, false)
	switch {
	case errors.Is(err, machine.ErrUnreachable):
		return false // left as it is until its machine is back
	case err != nil:
		tr = machine.Transcript{Started: true, Mark: "?"} // can't tell: the clock goes on with what it saw
	}
	h := sha256.Sum256([]byte(screen + "\x00" + tr.Mark))
	mark, started := fmt.Sprintf("%x", h[:8]), tr.Started
	// No transcript holds the turn open only until the session's first hook: once one has fired, it has started, and
	// a transcript still not found is somewhere machine.Transcript doesn't look. Before then, a screen idle and unchanged
	// backgroundGrace times the grace still ends the turn (not more, for a job with background tasks too): the job
	// mustn't stay busy for ever.
	if still := m.idle.idleFor(j, true, mark, time.Now(), grace, most); still < wait || !started && !j.Hooked && still < grace*backgroundGrace {
		return false
	}
	m.idle.forget(j.ID)
	last := ""
	if tr, err := mc.Transcript(ctx, session, true); err == nil {
		last = lastLine(tr.Last)
	}
	if last == "" {
		last = j.LastLine // as its Stop hook had it, when that couldn't end the turn (noteStop); otherwise none
	}
	moved := false
	err = m.move(ctx, j.ID, func(x *state.Job) bool {
		if x.Status != j.Status || !x.Since.Equal(j.Since) {
			return false // a hook moved it meanwhile
		}
		x.Status, x.Waiting, x.WaitKind, x.LastLine, x.Background = state.TurnEnded, "", "", last, false
		moved = true
		return true
	})
	if err != nil {
		slog.Error("screen check", "job", j.Name, "error", err)
		return false
	}
	if !moved {
		return false
	}
	slog.Info("turn ended with no Stop hook", "job", j.Name, "repo", j.Repo, "idle", wait, "background", j.Background)
	return true
}

// move is the one entry for a change to a job's status (with changeFrom, its form for a status the caller expects,
// recordEnd, its form for a job whose window was ended, and add, a new job's first): it changes job id
// with change, under the store's lock, on the record as it is there. When the status, or what the job waits on, changed, it notes when (Since), and the job's change goes on (afterChange).
func (m *Manager) move(ctx context.Context, id string, change func(*state.Job) bool) error {
	_, _, err := m.moved(ctx, id, change)
	return err
}

// moved is move returning the job as it now is, and whether its status, or what it waits on, changed: false when
// change made none, or there is no such job, and then nothing was written and nothing fired. A change the state file
// couldn't save is still the store's (Store.Update keeps it), which the server goes by: it goes on all the same, and
// the error is returned.
func (m *Manager) moved(ctx context.Context, id string, change func(*state.Job) bool) (state.Job, bool, error) {
	var before state.Job
	after, ok, err := m.Store.Update(id, func(j *state.Job) bool {
		before = *j
		if !change(j) || j.Status == before.Status && j.Waiting == before.Waiting {
			return false
		}
		if before.Status == state.NothingToBuild && j.Status.Live() {
			j.Error = "" // a Close or End job GitHub refused: the session works on instead
		}
		if busy(j.Status) && !busy(before.Status) {
			j.LastLine = "" // an earlier turn's: this one has none yet
		}
		j.StepWaits = false
		j.Since = time.Now().UTC()
		return true
	})
	if !ok || after.Status == before.Status && after.Waiting == before.Waiting {
		return after, false, err
	}
	m.afterChange(ctx, before, after)
	return after, true, err
}

// add is the entry for a new job's first status: it records j, Since now, and its change goes on (afterChange) from no
// status at all, so a job that fails to start notifies you and asks Auto for a pass as a later failure does. A state
// file that can't be saved still has j in the store, which is what the server goes by: its change goes on all the same,
// and the error is returned.
func (m *Manager) add(ctx context.Context, j state.Job) (state.Job, error) {
	j.Since = time.Now().UTC()
	err := m.Store.Put(j)
	m.afterChange(ctx, state.Job{}, j)
	return j, err
}

// afterChange is what follows a job's status change, saved: it notifies you when the job starts waiting on you or fails,
// calls OnChange (the scheduler's seam), and moves the job on in the PR and merge flow (afterMove). Stop, Recover and
// the flow call it holding m.mu, so nothing here waits on m.mu: the notification is sent on its own, OnChange only
// asks for a pass (Scheduler.Kick doesn't block), and the flow takes m.mu on a goroutine of its own.
func (m *Manager) afterChange(ctx context.Context, before, after state.Job) {
	switch {
	case after.Status.WaitsOnYou() && !before.Status.WaitsOnYou():
		m.notify(ctx, after.Name+" needs you", after.Waiting, notify.Target{Job: after.ID})
	case after.Status == state.Failed && before.Status != state.Failed:
		m.notifyFailed(ctx, after)
	}
	if before.Status.Live() && after.Status.Finished() && after.Worker != "" {
		// The job has ended: its grant, on a cloud worker, is revoked and its files there go.
		m.endGrantSoon(context.WithoutCancel(ctx), after.Worker, after.ID)
	}
	if before.Status == state.NothingToBuild && after.Status.Live() && after.Unclaiming {
		go m.reclaim(context.WithoutCancel(ctx), after.ID)
	}
	if m.OnChange != nil {
		m.OnChange(before, after)
	}
	m.afterMove(ctx, before, after)
}

// notify shows you a notification, on its own, when the manager has a notifier; a click on it goes to at.
func (m *Manager) notify(ctx context.Context, title, body string, at notify.Target) {
	if m.Notify == nil {
		return
	}
	go func() {
		if err := m.Notify.Notify(context.WithoutCancel(ctx), "Code Factory: "+title, body, at); err != nil {
			slog.Warn("notification", "title", title, "error", err)
		}
	}()
}

// notifyFailed tells you a job failed, and why: a failed job waits on nobody, so without it a failure (its window
// gone, its terminal closed) could pass unseen.
func (m *Manager) notifyFailed(ctx context.Context, j state.Job) {
	m.notify(ctx, j.Name+" failed", j.Error, notify.Target{Job: j.ID})
}

// stillLive is whether job seen, as an earlier read of the store had it, is still live with the same pane.
func (m *Manager) stillLive(seen state.Job) bool {
	j, ok := m.Store.Job(seen.ID)
	return ok && j.Status.Live() && j.Pane == seen.Pane
}

// sessionEnded fails the live job seen, as the screen check read it, whose session ended (endAs). When the tmux server
// it ran on, on its own machine, went (lostWith), that is the reason, and it doesn't count towards the failed-jobs
// pause; otherwise the session ended by itself.
func (m *Manager) sessionEnded(ctx context.Context, seen state.Job) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.stillLive(seen) {
		return // something else ended it meanwhile: its machine isn't asked
	}
	// The server's pid again, on the job's own machine: the check read it before this job's screen, and a server that
	// went in between would otherwise pass for one still running, and its job for one whose session ended by itself.
	if seen.Worker == "" {
		_ = m.noteServer(ctx)
	} else if _, lost := m.lostWith(seen); !lost {
		if pid, err := m.TmuxOf(seen.Worker).ServerPID(ctx); err == nil {
			m.noteWorkerServer(seen.Worker, pid)
		}
	}
	end := failedFor("its session ended")
	if pid, lost := m.lostWith(seen); lost {
		end = failedFor(lostWhy(seen.Worker, pid))
		end.serverLost = true
	}
	_, _ = m.endAs(ctx, seen, end)
}
