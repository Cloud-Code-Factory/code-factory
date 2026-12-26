package scheduler

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/scheduler.ts is generated from
// this file (make gen; ADR 0011).

// Machine is a machine a repo's job could start on: this machine (Worker "") or a worker, its own slots, and why it
// can't take the job now ("" when it can).
type Machine struct {
	Worker string `json:"worker"` // "" is this machine
	// SessionsAtOnce is its own sessions at once across every repo; 0 is no cap (this machine only).
	SessionsAtOnce int    `json:"sessionsAtOnce"`
	SlotsHeld      int    `json:"slotsHeld"` // its slots held now, by every repo's jobs
	Why            string `json:"why,omitempty"`
	// Unreachable is a worker its last readiness check couldn't reach: it keeps a blank terminal off it, as a
	// repo that may not run on workers and one being set up do (jobs.OpenTerminal). A worker Why keeps from jobs for any other reason can
	// still open one.
	Unreachable bool `json:"unreachable,omitempty"`
	// SettingUp is a worker whose setup isn't finished: it takes no job and no terminal.
	SettingUp bool `json:"settingUp,omitempty"`
	// Testing is a machine running a capacity test: it takes no job and no terminal until that ends, and Why says so.
	Testing bool `json:"testing,omitempty"`
	// Pick is the machine Auto would start the repo's next job on: Start by hand's default. None when no machine can take
	// it: a repo on workers only never has it on this machine.
	Pick bool `json:"pick,omitempty"`
}
