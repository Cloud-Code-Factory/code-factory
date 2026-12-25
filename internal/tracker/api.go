package tracker

import "time"

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/tracker.ts is generated from
// this file (make gen; ADR 0011).

// Item is one queue item: a spec, or an issue group.
type Item struct {
	Kind   string  `json:"kind" tstype:"'spec' | 'issues'"` // "spec" or "issues"
	Number int     `json:"number,omitempty"`                // the spec's
	Title  string  `json:"title,omitempty"`                 // the spec's
	Issues []Issue `json:"issues,omitempty"`                // the group's, in dependency order (blockers first)
	// Stamp changes when any of its issues' (a spec's tickets too) labels (but the claim label) or open sub-issue
	// count does: Auto waits for that, or for a trusted author's comment, after the item's job failed with no pull
	// request.
	Stamp string `json:"-"`
	// Comments is how many comments each of those issues has, anyone's: a count that moved says there may be a trusted
	// author's to look for (TrustedCommentSince).
	Comments map[int]int `json:"-"`
	// NewestTicket is when GitHub says a spec's newest open ticket was created (Settling); zero for an issue group.
	NewestTicket time.Time `json:"-"`
}

// Issue is one issue of a group.
type Issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// Held is an issue that would be available but stays out of the queue, and why.
type Held struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	// WaitsOutside marks a spec held because none of its ready tickets can start (NoTicketCanStart) where one of them
	// waits on an open blocker outside the spec: that blocker closing can bring the spec back with nothing of its own
	// changed.
	WaitsOutside bool `json:"-"`
	// StartAnyway marks a spec with no tickets yet that a start by hand can still start whole, as an issue job of its
	// own (jobs.StartAnyway). Auto never does.
	StartAnyway bool `json:"startAnyway,omitempty"`
}

// PullRequest is one of a repo's open pull requests, whoever opened it. Its title, author and branch are untrusted text.
type PullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author string `json:"author"` // its login, a bot's with [bot] after it; "ghost" for a deleted account, as on GitHub
	Branch string `json:"branch"` // its head branch, in the fork when Fork
	Draft  bool   `json:"draft,omitempty"`
	// Fork: its branch is in another repository, not in the repo itself.
	Fork bool `json:"fork,omitempty"`
	// Checks is where its head commit's checks stand, together; none without checks.
	Checks string `json:"checks,omitempty" tstype:"'passing' | 'failing' | 'running'"`
	// Review is where its review stands; none before an approval or a request for changes decides it.
	Review string `json:"review,omitempty" tstype:"'approved' | 'changes-requested'"`
	// Mine: the login gh is signed in as on the Mac opened it, is assigned to it, or is asked to review it, by name or
	// through a team.
	Mine bool `json:"mine,omitempty"`
}

// MissingLabel is one of the label names a repo is configured with that the repo hasn't got on GitHub. Role is the
// config's name for it: ready, inProgress (the claim label) or triage.
type MissingLabel struct {
	Role string `json:"role" tstype:"'ready' | 'inProgress' | 'triage'"`
	Name string `json:"name"`
}
