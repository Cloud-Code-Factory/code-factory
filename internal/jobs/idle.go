package jobs

import (
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A Stop hook can be lost (Claude Code posts an http hook once: code-factory restarting, a timeout, a server
// error), which would leave a job working forever. The screen check makes up for it: a busy job whose pane has
// read idle on every check for the grace period, with its screen and its transcript unchanged all that time, has
// ended its turn (CheckScreens). Idle alone only says no working line showed: a long tool run printing its output,
// or a working line in a form the check doesn't know, reads idle too, but changes the screen or the transcript.
// idleClock counts that time, in memory: a restart starts it again.

// idleClock keeps, per job, how long the screen check has seen its pane idle, with the job's Since and what the session
// showed (its mark) all that time.
type idleClock struct {
	mu   sync.Mutex
	seen map[string]idleMark
}

type idleMark struct {
	idle  time.Duration
	last  time.Time // the last check that saw it idle; zero when a check since couldn't read it
	since time.Time
	mark  string
}

// idleFor notes a check at now that saw job j's pane idle, or not, with mark standing for what the session showed
// (its screen and its transcript's size); it is how long the pane has read idle on every check since the first that
// did, with j's status unchanged (its Since the same) and the same mark, less the time around checks that couldn't read
// it (skip). Up to grace, one check adds at most most (0: no limit) to it: the checks thin out while the Mac is slow, and
// a job has to read idle on as many of them as ever. After that it is the time that passed. 0 on that first check, and
// whenever the pane didn't read idle.
func (c *idleClock) idleFor(j state.Job, idle bool, mark string, now time.Time, grace, most time.Duration) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !idle {
		delete(c.seen, j.ID)
		return 0
	}
	m, ok := c.seen[j.ID]
	if !ok || !m.since.Equal(j.Since) || m.mark != mark {
		if c.seen == nil {
			c.seen = map[string]idleMark{}
		}
		c.seen[j.ID] = idleMark{last: now, since: j.Since, mark: mark}
		return 0
	}
	if !m.last.IsZero() {
		idle := now.Sub(m.last)
		if most > 0 && m.idle < grace {
			idle = min(idle, most)
		}
		m.idle += idle
	}
	m.last = now
	c.seen[j.ID] = m
	return m.idle
}

// skip notes a check that couldn't read job id's screen: the time from the check before it to the next one that can isn't
// idle time, and what was counted before stays.
func (c *idleClock) skip(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.seen[id]; ok {
		m.last = time.Time{}
		c.seen[id] = m
	}
}

// forget drops job id's idle time.
func (c *idleClock) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.seen, id)
}

// session is job j's session, for reading its transcript on its machine (machine.Transcript): the account's config
// folder as its machine names it, its worktree and its session id. Without the account, nothing says where it is.
func (m *Manager) session(j state.Job) machine.Session {
	acct, ok := m.Cfg.Account(j.Account)
	if !ok {
		return machine.Session{}
	}
	return machine.Session{ConfigDir: workers.AccountFor(acct, m.home()).Dir, Worktree: j.Worktree, ID: j.SessionID, From: j.TranscriptFrom}
}

// home is the home folder of the environment jobs start from: the default account's config folder is in it.
func (m *Manager) home() string {
	home := ""
	for _, kv := range m.Env {
		if v, ok := strings.CutPrefix(kv, "HOME="); ok {
			home = v
		}
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return home
}
