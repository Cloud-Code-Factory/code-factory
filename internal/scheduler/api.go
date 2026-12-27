package scheduler

import "github.com/Cloud-Code-Factory/code-factory/internal/placement"

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/scheduler.ts is generated from
// this file (make gen; ADR 0011).

// Machine is a machine a repo's job could start on: this machine (Worker "") or a worker, its own slots, and what it
// can't take now: a job from Auto (Why), a job started by hand (StartWhy) and a blank terminal (TerminalWhy), each ""
// when it can. All are from what is known already: the last readiness check, and Code Factory Cloud's last answer.
type Machine struct {
	Worker string `json:"worker"` // "" is this machine
	// SessionsAtOnce is its own sessions at once across every repo; 0 is no cap (this machine only).
	SessionsAtOnce int `json:"sessionsAtOnce"`
	SlotsHeld      int `json:"slotsHeld"` // its slots held now, by every repo's jobs
	// Why is why Auto puts no job of the repo there.
	Why string `json:"why,omitempty"`
	// MenuWhy is what the card's By hand on menu says against it: Why, but for a machine only the repo's Where jobs run
	// keeps Auto off, which says nothing of a start by hand.
	MenuWhy string `json:"menuWhy,omitempty"`
	// StartWhy is why Start by hand can't start a job there. A worker last seen unreachable has one, though a start that
	// reaches the server is checked afresh. What only a fresh check can tell (its readiness, Code Factory Cloud, the
	// GitHub App) isn't one, nor is a memory pause.
	StartWhy string `json:"startWhy,omitempty"`
	// TerminalWhy is why no blank terminal opens there.
	TerminalWhy string `json:"terminalWhy,omitempty"`
	// MenuDisabled says the By hand on menu doesn't let it be picked: no terminal opens there, or it was last seen
	// unreachable. The menu may still show it, when it has no better one.
	MenuDisabled bool `json:"menuDisabled,omitempty"`
	// Pick is the machine Auto would start the repo's next job on: By hand on's default, and the card's next job. None when no machine can take
	// it: a repo on workers only never has it on this machine, nor one on the Mac only on a worker.
	Pick bool `json:"pick,omitempty"`
	// why is what Why says, as placement or a refused start gave it: what Auto goes by. Not sent.
	why placement.Reason
}
