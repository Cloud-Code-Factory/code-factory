package state

import (
	"slices"
	"time"
)

// Blank terminal kinds.
const (
	TermShell  = "shell"  // the user's login shell
	TermClaude = "claude" // the claude binary with no prompt (a triage, explain or review terminal's aside), on the repo's account
)

// Terminal is a blank terminal: a shell or a Claude Code session opened by hand in a repo's checkout, in a tmux window
// of its own, with no prompt but a triage, explain or review terminal's. Not a job: no claim, no slot.
type Terminal struct {
	ID      string    `json:"id"`
	Repo    string    `json:"repo"`
	Kind    string    `json:"kind"` // TermShell or TermClaude
	Name    string    `json:"name"` // its window's name
	Created time.Time `json:"created"`
	// WindowRecord is its window, and the machine that is on. A terminal closed while its worker couldn't be reached is
	// off the list, and its entry stays only until what is still to end there has.
	WindowRecord
	// Issue is the issue a triage or explain terminal is for: its Claude Code session started with /triage <Issue>, or by
	// explaining it. 0: none.
	Issue int `json:"issue,omitempty"`
	// Explain makes it an explain terminal, and is which of its repo's lists it was opened from: config.AsideHuman or
	// config.AsideWaiting. "": Issue's is a triage terminal, as is every one saved before there were explain terminals.
	Explain string `json:"explain,omitempty"`
	// PullRequest is the pull request a review terminal is for: its Claude Code session started by reviewing it, in a
	// worktree with the pull request's own branch checked out, unless Fork or Apart. 0: none.
	PullRequest int `json:"pullRequest,omitempty"`
	// Fork: that pull request comes from a fork, as GitHub said when the terminal opened, so its branch isn't checked out:
	// the worktree is on a branch of its own from the default branch, and the pull request can't be fixed or merged there.
	Fork bool `json:"fork,omitempty"`
	// Apart: that pull request's branch was checked out in another worktree on the machine when the terminal opened, so
	// the worktree is on a branch of its own at the pull request's newest commit then, and it can't be merged there.
	Apart bool `json:"apart,omitempty"`
	// Fix: it was opened by Review & fix, to push fixes to that pull request's branch too, not only to review it.
	Fix bool `json:"fix,omitempty"`
	// Mergeable and Merged are a review terminal's pull request as last read from GitHub: open, with the branch checked
	// out here its own, in the repo itself; and merged, which is final.
	Mergeable bool `json:"mergeable,omitempty"`
	Merged    bool `json:"merged,omitempty"`
	// MergeTyped is when Merge last typed into a review terminal's session; zero, never.
	MergeTyped time.Time `json:"mergeTyped,omitzero"`
	// Worked is whether a review terminal's session was seen at work, or done with a turn, since it opened or since
	// MergeTyped: until then its screen can look idle before its turn has begun. Idle is whether, after that, it was last seen idle:
	// no prompt on its screen, and no background tasks (agents, shells, monitors) still running.
	Worked bool `json:"worked,omitempty"`
	Idle   bool `json:"idle,omitempty"`
	// PluginDir is the plugin folder an explain or review terminal's session runs with, kept while it is open.
	PluginDir string `json:"pluginDir,omitempty"`
	// Worktree, Branch and Base are a Claude terminal's own worktree, the branch checked out there, and the commit it
	// started at. Empty for a shell, and for a terminal opened before Claude terminals had worktrees.
	Worktree string `json:"worktree,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Base     string `json:"base,omitempty"`
	// HadBranch: Branch was there in the checkout before a review terminal's worktree, so it stays when the worktree goes.
	HadBranch bool `json:"hadBranch,omitempty"`
	// Notice is what to know about Base (machine.Worktree's Notice), or why a review terminal is Apart, then why a triage terminal's issue wasn't assigned
	// to you when it should have been: information only, it waits on nothing.
	Notice string `json:"notice,omitempty"`
	// Waiting is what a Claude terminal waits on you for, WaitKind what kind of wait (screen, trust or setup, as a
	// job's), and WaitSince since when, as the screen check last read its screen; empty while it doesn't wait.
	Waiting   string    `json:"waiting,omitempty"`
	WaitKind  string    `json:"waitKind,omitempty"`
	WaitSince time.Time `json:"waitSince,omitzero"`
}

// Terminals is every blank terminal, oldest first (a copy).
func (s *Store) Terminals() []Terminal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.f.Terminals)
}

// Terminal is the blank terminal with this id.
func (s *Store) Terminal(id string) (Terminal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Terminals, func(t Terminal) bool { return t.ID == id })
	if i < 0 {
		return Terminal{}, false
	}
	return s.f.Terminals[i], true
}

// PutTerminal adds a blank terminal and saves the file.
func (s *Store) PutTerminal(t Terminal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.f.Terminals = append(s.f.Terminals, t)
	return s.save()
}

// RemoveTerminal takes the blank terminal with this id off, saving the file; false when there was none.
func (s *Store) RemoveTerminal(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Terminals, func(t Terminal) bool { return t.ID == id })
	if i < 0 {
		return false, nil
	}
	s.f.Terminals = slices.Delete(s.f.Terminals, i, i+1)
	return true, s.save()
}

// UpdateTerminal changes the blank terminal with this id with change, saving the file; false when there was none.
func (s *Store) UpdateTerminal(id string, change func(*Terminal)) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Terminals, func(t Terminal) bool { return t.ID == id })
	if i < 0 {
		return false, nil
	}
	t := &s.f.Terminals[i]
	waited := t.WaitKind != ""
	change(t)
	if t.WaitKind != "" && !waited {
		s.f.LastActivity = s.clock()
	}
	return true, s.save()
}
