package placement

import (
	"fmt"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Work is what a machine is asked to take.
type Work int

const (
	// Auto is a job Auto starts: which machines it passes over, by the last answers. As the start itself begins, the jobs
	// module asks for ByHand, for Auto's too: what stops a job by hand stops every job.
	Auto Work = iota
	// ByHand is a job started by hand.
	ByHand
	// Terminal is a blank terminal: a shell or a Claude terminal, a triage, explain or review terminal's too.
	Terminal

	works
)

// Kind is a kind of reason a machine can't take a repo's work. Where several hold, the first in this order is given,
// after which come those asked as the work starts (atStart). A new kind goes here, in effects, in Checker.holds and in
// Reason.clause, and nowhere else.
type Kind int

const (
	None         Kind = iota // nothing stops it
	OffWorkers               // the repo never uses workers
	SettingUp                // the worker is being set up
	Testing                  // the machine runs a capacity test
	NotChecked               // the worker's first readiness check hasn't finished
	Unreachable              // the worker's last readiness check couldn't reach it
	NotReady                 // the worker's last readiness check found something of its own missing
	CloudRefuses             // Code Factory Cloud says cloud workers take no job now
	NoApp                    // the Code Factory GitHub App isn't installed on the repo, for a cloud worker
	HoldsBack                // the worker takes other repos' jobs, but not this one's, for its account, tools or GitHub access (ADR 0018)
	OtherLogin               // the repo's account is signed in to another login there than on the Mac
	MemoryPause              // the machine's memory pressure is critical
	MacSlow                  // the Mac is slow (package slowness)
	SlotsFull                // the machine's own slots are all held
	KindOff                  // the machine's kind is off in the repo's Where jobs run: after what else is wrong there, which a start by hand meets too
	StartRefused             // the start got past placement, and the machine's gate or a grant refused it (Refused)

	kinds
)

// effect is what a kind of reason does to a kind of work.
type effect int

const (
	unstated  effect = iota // a kind without one fails a test
	stops                   // shown in the console, and refused
	shown                   // shown in the console, but not refused on that old answer: the gate checks it afresh
	atStart                 // refused on a fresh answer as the work starts, and not shown: the last answer may no longer hold
	passes                  // doesn't stop it
	elsewhere               // placement never gives it: the start's own checks do
)

// effects is what each kind of reason stops: the one place that says so.
var effects = [kinds][works]effect{
	OffWorkers:   {Auto: stops, ByHand: stops, Terminal: stops},
	SettingUp:    {Auto: stops, ByHand: stops, Terminal: stops},
	Testing:      {Auto: stops, ByHand: stops, Terminal: stops},
	NotChecked:   {Auto: stops, ByHand: passes, Terminal: passes},
	Unreachable:  {Auto: stops, ByHand: shown, Terminal: passes},
	NotReady:     {Auto: stops, ByHand: passes, Terminal: passes},
	CloudRefuses: {Auto: stops, ByHand: atStart, Terminal: passes},
	NoApp:        {Auto: stops, ByHand: atStart, Terminal: passes},
	HoldsBack:    {Auto: stops, ByHand: passes, Terminal: passes},
	OtherLogin:   {Auto: stops, ByHand: passes, Terminal: passes},
	MemoryPause:  {Auto: stops, ByHand: passes, Terminal: passes},
	MacSlow:      {Auto: stops, ByHand: passes, Terminal: passes},
	SlotsFull:    {Auto: stops, ByHand: stops, Terminal: passes},
	KindOff:      {Auto: stops, ByHand: passes, Terminal: passes},
	StartRefused: {Auto: elsewhere, ByHand: elsewhere, Terminal: elsewhere},
}

// Reason is why a machine can't take a repo's work: its kind, and what its sentence needs. The zero Reason is that it
// can.
type Reason struct {
	Kind    Kind
	atOnce  int                // SlotsFull: the machine's sessions at once
	missing string             // NotReady: what the worker lacks
	asleep  bool               // NotReady: it is an asleep Fly Sprite, which nothing checks on a timer
	kind    config.MachineKind // KindOff: the machine's kind
	account string             // OtherLogin: the repo's account
	said    workers.Clause     // CloudRefuses, NoApp, HoldsBack, StartRefused: why, in the words of what answered
	name    string             // StartRefused: what its own message calls the machine, "" when it names none
}

// Refused is StartRefused: why the machine refused a start that placement let go ahead. name is what its message calls
// the machine ("worker mini"), "" when it names none.
func Refused(name string, why workers.Clause) Reason {
	return Reason{Kind: StartRefused, said: why, name: name}
}

const (
	settingUp  = "being set up: press Finish in Settings › Workers once it is ready"
	offWorkers = "may not run on workers (Never use workers, in its settings, is on)"
)

// KindName is the kind of machine as a sentence names it.
func KindName(k config.MachineKind) string {
	switch k {
	case config.MyWorkers:
		return "My workers"
	case config.CloudWorkers:
		return "Cloud workers"
	}
	return "the Mac"
}

// AutoOnly says whether the reason is where the repo's Where jobs run has Auto start its jobs, and nothing about the
// machine: it means nothing to a start by hand or a terminal.
func (r Reason) AutoOnly() bool { return r.Kind == KindOff }

// String is the reason as a machine's own line says it, such as "it is unreachable"; "" for the zero Reason.
func (r Reason) String() string {
	if r.name != "" {
		return r.clause().On(r.name)
	}
	return r.clause().String()
}

// Unnamed is String without the name a refusal's own message gives the machine, for a line that already names it.
func (r Reason) Unnamed() string { return r.clause().String() }

// On is the reason with its machine named, such as "mini is unreachable"; "" for the zero Reason.
func (r Reason) On(name string) string { return r.clause().On(name) }

func (r Reason) clause() workers.Clause {
	switch r.Kind {
	case OffWorkers:
		return workers.Says("this repo " + offWorkers)
	case SettingUp:
		return workers.It("is " + settingUp)
	case Testing:
		return workers.It(machine.Held)
	case NotChecked:
		return workers.Its("readiness check hasn't finished yet")
	case Unreachable:
		return workers.It("is unreachable")
	case NotReady:
		if r.asleep {
			// Nothing checks an asleep Sprite on a timer, which would keep it awake: Check again checks it once it is fixed.
			return workers.It("isn't ready: it needs " + r.missing + " (it is asleep: press Check again in Settings › Workers once that is fixed)")
		}
		return workers.It("isn't ready: it needs " + r.missing)
	case OtherLogin:
		label := "the default account"
		if r.account != "" {
			label = "the " + r.account + " account"
		}
		return workers.Says(label + " is signed in to another login there than on the Mac, so its jobs would spend that login's usage: " +
			"use Sign in beside it in Settings › Workers")
	case KindOff:
		return workers.Says("Auto doesn't start this repo's jobs on " + KindName(r.kind))
	case MemoryPause:
		return workers.Its("memory pressure is critical")
	case MacSlow:
		return workers.It("is slow")
	case SlotsFull:
		if r.atOnce == 1 {
			return workers.Its("1 session at once is in use")
		}
		return workers.Its(fmt.Sprintf("%d sessions at once are in use", r.atOnce))
	case CloudRefuses, NoApp, HoldsBack, StartRefused:
		return r.said
	}
	return workers.Clause{}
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
