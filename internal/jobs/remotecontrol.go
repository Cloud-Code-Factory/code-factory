package jobs

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// remoteReadTimeout bounds a read of a worker's session files for Open in Claude: the page waits on it.
const remoteReadTimeout = 5 * time.Second

// JobRemoteControl is job id's Remote Control link: its session, found by its session id among the running
// sessions' files on its machine (sessions.RemoteControlURL), or the session list when it can't be found. False when
// there is no such job.
func (m *Manager) JobRemoteControl(ctx context.Context, id string) (string, bool) {
	j, ok := m.Store.Job(id)
	if !ok {
		return "", false
	}
	return sessions.RemoteControlURL(m.liveSessionFiles(ctx, j.Worker, j.Account), j.SessionID, ""), true
}

// TerminalRemoteControl is blank terminal id's Remote Control link, found by its window's name, as JobRemoteControl is
// for a job; a triage, explain or review terminal's name can be another's too, so its session must also work in its worktree. False when
// there is no such terminal running, or it is a shell (no Claude, no link).
func (m *Manager) TerminalRemoteControl(ctx context.Context, id string) (string, bool) {
	t, ok := m.Store.Terminal(id)
	if !ok || !window.OfTerminal(t).Open() || t.Kind != state.TermClaude {
		return "", false
	}
	acct := ""
	if r, ok := m.Cfg.Repo(t.Repo); ok {
		acct = r.Account
	}
	files := m.liveSessionFiles(ctx, t.Worker, acct)
	if window.SharedName(t) && t.Worktree != "" {
		files = sessions.InWorktree(files, t.Worktree)
	}
	return sessions.RemoteControlURL(files, "", t.Name), true
}

// liveSessionFiles is the running sessions' files in account's config folder on the machine alias ("" this one; on a
// worker, read over its connection); none when they can't be read.
func (m *Manager) liveSessionFiles(ctx context.Context, alias, account string) []sessions.SessionFile {
	acct, _ := m.Cfg.Account(account)
	if alias == "" {
		dir := acct.ConfigDir
		if dir == "" {
			dir = filepath.Join(m.home(), ".claude")
		}
		return sessions.LiveSessionFiles(dir)
	}
	if m.Workers == nil {
		return nil
	}
	if _, _, down := m.Reach.Down(alias); down {
		return nil
	}
	var dir string
	switch d := workers.AccountFor(acct, m.home()).Dir; {
	case d == "":
		dir = `"$HOME"/.claude`
	case strings.HasPrefix(d, "~/"):
		dir = `"$HOME"/` + shellQuote(strings.TrimPrefix(d, "~/"))
	default:
		dir = shellQuote(d)
	}
	ctx, cancel := context.WithTimeout(ctx, remoteReadTimeout)
	defer cancel()
	out, err := m.Workers.Run(ctx, alias, sessions.LiveSessionFilesScript(dir))
	if err != nil {
		return nil
	}
	return sessions.ParseSessionFiles(out)
}
