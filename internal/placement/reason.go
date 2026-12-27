package placement

import (
	"fmt"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
)

// Work is what a machine is asked to take.
type Work int

const (
	// ByHand is a job started by hand. What stops one stops every job, so the jobs module asks for it before Auto's
	// starts too.
	ByHand Work = iota
	// Terminal is a blank terminal: a shell or a Claude terminal, a triage or review terminal's too.
	Terminal

	works
)

// Kind is a kind of reason a machine can't take a repo's work. Where several hold, the first in this order is given,
// after which come those asked as the work starts (atStart).
type Kind int

const (
	None         Kind = iota // nothing stops it
	OffWorkers               // the repo may not run on workers
	SettingUp                // the worker is being set up
	Testing                  // the machine runs a capacity test
	Unreachable              // the worker's last readiness check couldn't reach it
	CloudRefuses             // Code Factory Cloud says cloud workers take no job now
	NoApp                    // the Code Factory GitHub App isn't installed on the repo, for a cloud worker
	SlotsFull                // the machine's own slots are all held

	kinds
)

// effect is what a kind of reason does to a kind of work.
type effect int

const (
	unstated effect = iota // a kind without one fails a test
	stops                  // shown in the console, and refused
	shown                  // shown in the console, but not refused on that old answer: the gate checks it afresh
	atStart                // refused on a fresh answer as the work starts, and not shown: the last answer may no longer hold
	passes                 // doesn't stop it
)

// effects is what each kind of reason stops: the one place that says so.
var effects = [kinds][works]effect{
	OffWorkers:   {ByHand: stops, Terminal: stops},
	SettingUp:    {ByHand: stops, Terminal: stops},
	Testing:      {ByHand: stops, Terminal: stops},
	Unreachable:  {ByHand: shown, Terminal: passes},
	CloudRefuses: {ByHand: atStart, Terminal: passes},
	NoApp:        {ByHand: atStart, Terminal: passes},
	SlotsFull:    {ByHand: stops, Terminal: passes},
}

// Reason is why a machine can't take a repo's work: its kind, and what its sentence needs. The zero Reason is that it
// can.
type Reason struct {
	Kind   Kind
	atOnce int    // SlotsFull: the machine's sessions at once
	said   string // CloudRefuses, NoApp: why, in the words of what answered
}

// Slots is SlotsFull for a machine with held of its atOnce slots held (0 is no cap), or the zero Reason while it has one
// free.
func Slots(atOnce, held int) Reason {
	if atOnce == 0 || held < atOnce {
		return Reason{}
	}
	return Reason{Kind: SlotsFull, atOnce: atOnce}
}

const (
	settingUp  = "being set up: press Finish in Settings › Workers once it is ready"
	offWorkers = "may not run on workers (Where jobs run, in its settings, is The Mac only)"
)

// String is the reason as a machine's own line says it, such as "it is unreachable"; "" for the zero Reason.
func (r Reason) String() string {
	switch r.Kind {
	case OffWorkers:
		return "this repo " + offWorkers
	case SettingUp:
		return "it is " + settingUp
	case Testing:
		return machine.HeldWhy
	case Unreachable:
		return "it is unreachable"
	case CloudRefuses, NoApp:
		return r.said
	case SlotsFull:
		if r.atOnce == 1 {
			return "its 1 session at once is in use"
		}
		return fmt.Sprintf("its %d sessions at once are in use", r.atOnce)
	}
	return ""
}

// Refusal is what refusing repo's work on worker ("" the Mac) for the reason says.
func (r Reason) Refusal(work Work, repo, worker string) string {
	name, called := worker, "worker "+worker
	if worker == "" {
		name, called = "the Mac", "the Mac"
	}
	if work == ByHand {
		return fmt.Sprintf("%s can't take %s's job now: %s", name, repo, r)
	}
	switch r.Kind {
	case OffWorkers:
		return fmt.Sprintf("%s %s: no terminal opened on %s", repo, offWorkers, name)
	case SettingUp:
		return called + " is " + settingUp
	}
	return fmt.Sprintf("%s can't take it now: %s: no terminal opened", called, r)
}
