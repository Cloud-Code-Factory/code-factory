// Package uses knows what is using each machine, the Mac or a worker. Whatever Code Factory wants to run on one asks here
// first (Begin), and in one step either gets the machine or is told what is in the way. What may run beside what, and what
// keeps a Fly Sprite awake, is said once per kind, in entries. A machine is a worker's alias, or "" for the Mac.
package uses

import (
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Kind is a kind of use. A new one goes here and in entries.
type Kind int

const (
	_            Kind = iota
	Job               // a job's start, until its record is in the state file: an open one is read from there
	Terminal          // a blank terminal's start, likewise
	CapacityTest      // until nothing of it is left on the machine
	Install           // an install plan's run, until its worker was checked again
	Display           // the setup or removal of a wall display, or its new link, likewise
	FirstRun          // a first-run terminal, until its claude is gone
	SignIn            // to Claude or GitHub, until the account or worker was checked again

	kinds
)

// answer is a yes or no that a kind has to give.
type answer int

const (
	unstated answer = iota // a kind without one fails a test
	yes
	no
)

// entry is what is said of a kind of use.
type entry struct {
	what       string // what it is, in a sentence
	besideTest answer // whether it may run beside a capacity test: any two others may run together
	keepsAwake answer // whether a Fly Sprite is awake during it
}

// entries is the one place that says what excludes what, and what keeps a Sprite awake.
var entries = [kinds]entry{
	Job:          {what: "a job's start", besideTest: no, keepsAwake: yes},
	Terminal:     {what: "a terminal's start", besideTest: no, keepsAwake: yes},
	CapacityTest: {what: "a capacity test", besideTest: no, keepsAwake: yes},
	Install:      {what: "an install", besideTest: no, keepsAwake: yes},
	Display:      {what: "a change to the wall display", besideTest: no, keepsAwake: yes},
	FirstRun:     {what: "a first-run terminal", besideTest: no, keepsAwake: yes},
	SignIn:       {what: "a sign-in", besideTest: yes, keepsAwake: yes},
}

// exclude says whether a and b can't use one machine together, whichever is there first.
func exclude(a, b Kind) bool {
	return a == CapacityTest && entries[b].besideTest != yes || b == CapacityTest && entries[a].besideTest != yes
}

// InTheWay is why a machine wasn't given: the jobs and terminals open there, by name, or else the kind of use there.
type InTheWay struct {
	Machine string
	Open    []string // as workers.InUse names them
	Kind    Kind     // while Open is empty
}

func (e InTheWay) Error() string {
	name := e.Machine
	if name == "" {
		name = "the Mac"
	}
	if len(e.Open) > 0 {
		return name + " is in use: " + strings.Join(e.Open, ", ")
	}
	return entries[e.Kind].what + " is under way on " + name
}

// Uses are the uses of every machine. A nil one gives every machine to whoever asks, and knows of no use.
type Uses struct {
	store *state.Store

	mu  sync.Mutex
	now map[string]*[kinds]int // how many uses of each kind there are, by machine
}

// New is a Uses that reads the open jobs and terminals from store.
func New(store *state.Store) *Uses { return &Uses{store: store, now: map[string]*[kinds]int{}} }

// Begin gives the machine to a use of this kind until end is called, which can be called again; or it is an InTheWay, and
// nothing began. No other use can begin between the look and the answer.
func (u *Uses) Begin(machine string, kind Kind) (end func(), err error) {
	if u == nil {
		return func() {}, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if exclude(kind, Job) || exclude(kind, Terminal) {
		if open := u.open(machine); len(open) > 0 {
			return nil, InTheWay{Machine: machine, Open: open}
		}
	}
	now := u.now[machine]
	if now == nil {
		now = &[kinds]int{}
		u.now[machine] = now
	}
	for k, n := range now {
		if n > 0 && exclude(kind, Kind(k)) {
			return nil, InTheWay{Machine: machine, Kind: Kind(k)}
		}
	}
	now[kind]++
	return sync.OnceFunc(func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		now[kind]--
	}), nil
}

// open are the machine's open jobs and terminals.
func (u *Uses) open(machine string) []string {
	return workers.InUse(u.store.Jobs(), u.store.Terminals(), machine)
}

// Testing says whether the machine is held for a capacity test, and takes no job or terminal.
func (u *Uses) Testing(machine string) bool {
	return u.any(machine, func(k Kind) bool { return k == CapacityTest })
}

// Awake says whether anything there keeps the machine awake, were it a Fly Sprite: a use, or an open job or terminal. A
// terminal closed while the worker was unreachable doesn't, as workers.InUse doesn't count it.
func (u *Uses) Awake(machine string) bool {
	if u == nil {
		return false
	}
	// The uses first: a start's ends once its record is in the state file.
	return u.any(machine, func(k Kind) bool { return entries[k].keepsAwake != no }) || len(u.open(machine)) > 0
}

// any says whether the machine has a use of a kind that is says yes to.
func (u *Uses) any(machine string, is func(Kind) bool) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	now := u.now[machine]
	if now == nil {
		return false
	}
	for k, n := range now {
		if n > 0 && is(Kind(k)) {
			return true
		}
	}
	return false
}
