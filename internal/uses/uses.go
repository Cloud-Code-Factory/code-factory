// Package uses knows what is using each machine, the Mac or a worker. Whatever Code Factory wants to run on one asks here
// first (Begin), and in one step either gets the machine or is told what is in the way. What may run beside what, and what
// keeps a Fly Sprite awake, is said once per kind, in entries. A machine is a worker's alias, or "" for the Mac. Nothing
// begins on a worker that isn't in the config any more, and removing one tells every kind to end what it has there (End).
package uses

import (
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Kind is a kind of use. A new one goes here, in entries, and in the Ends that the server makes (server.Server.Ends): a
// test fails when it is left out of either.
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
	Open    []string // as window.InUse names them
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

// Worker is one worker that has, or had, an alias: one added again under it is another (config.Worker.Added), and may be
// another machine. The Mac is the zero Worker.
type Worker struct{ Alias, Added string }

// Now tells which worker an alias is (Uses.Now). A nil one, for tests, knows one worker by each alias, never removed.
type Now func(alias string) (Worker, error)

// Is is the worker with the alias, or a config.NotFound when there is none.
func (n Now) Is(alias string) (Worker, error) {
	if n == nil {
		return Worker{Alias: alias}, nil
	}
	return n(alias)
}

// Gone is a config.NotFound once w was removed, whether or not another was added under its alias; nil until then.
func (n Now) Gone(w Worker) error {
	if now, err := n.Is(w.Alias); err != nil || now != w {
		return noWorker(w.Alias)
	}
	return nil
}

// Replaced says whether another worker has w's alias now.
func (n Now) Replaced(w Worker) bool {
	now, err := n.Is(w.Alias)
	return err == nil && now != w
}

// Ends says whether what w has is to end when a worker with the alias was removed: not what one added again has.
func (n Now) Ends(w Worker, alias string) bool {
	return w.Alias == alias && (n == nil || n.Gone(w) != nil)
}

func noWorker(alias string) error { return config.NotFound{Msg: "there is no worker " + alias} }

// Uses are the uses of every machine. A nil one gives every machine to whoever asks, and knows of no use.
type Uses struct {
	open  func(machine string) []string
	known func(alias string) (config.Worker, bool)

	// mu is held as the config and the state file are looked at, so nothing that holds one of theirs may wait for it.
	mu  sync.Mutex
	now map[Worker]*[kinds]int // how many uses of each kind there are, by machine
}

// New is a Uses that asks open for a machine's live jobs and open terminals (window.InUseIn), and known for which workers
// there are (config.Config.Worker). A nil known, for tests, has every alias.
func New(open func(machine string) []string, known func(alias string) (config.Worker, bool)) *Uses {
	return &Uses{open: open, known: known, now: map[Worker]*[kinds]int{}}
}

// Now is the worker with the alias, or a config.NotFound when the config has none; "" is the Mac.
func (u *Uses) Now(alias string) (Worker, error) {
	if u == nil || u.known == nil || alias == "" {
		return Worker{Alias: alias}, nil
	}
	w, ok := u.known(alias)
	if !ok {
		return Worker{}, noWorker(alias)
	}
	return Worker{Alias: alias, Added: w.Added}, nil
}

// Begin gives the machine to a use of this kind until end is called, which can be called again; or it is an InTheWay, or a
// config.NotFound for a worker the config doesn't have, and nothing began. No other use can begin, and no worker can be
// removed (Remove), between the look and the answer. A use of a worker removed since counts for nothing on another added
// under its alias.
func (u *Uses) Begin(machine string, kind Kind) (end func(), err error) {
	if u == nil {
		return func() {}, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	w, err := u.Now(machine)
	if err != nil {
		return nil, err
	}
	if exclude(kind, Job) || exclude(kind, Terminal) {
		if open := u.open(machine); len(open) > 0 {
			return nil, InTheWay{Machine: machine, Open: open}
		}
	}
	now := u.now[w]
	if now == nil {
		now = &[kinds]int{}
		u.now[w] = now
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
		if now[kind]--; *now == [kinds]int{} {
			delete(u.now, w)
		}
	}), nil
}

// Keep calls put, which keeps something of w, such as the record of a job that opened there, unless w was removed since:
// false then, with nothing kept. No removal can come in between, so a worker is never removed with one that isn't seen.
func (u *Uses) Keep(w Worker, put func()) bool {
	if u != nil {
		u.mu.Lock()
		defer u.mu.Unlock()
		if Now(u.Now).Gone(w) != nil {
			return false
		}
	}
	put()
	return true
}

// Remove calls out, which takes the worker alias out of the config or says why it can't be: nothing begins or is kept
// meanwhile. inUse is what keeps it from being removed: its live jobs and open terminals, by name, and those starting
// there, which have no name yet. What else runs there goes on until End.
func (u *Uses) Remove(alias string, out func(inUse func(alias string) []string) error) error {
	if u == nil {
		return out(func(string) []string { return nil })
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	// Looked at before out, which holds the config as it asks inUse: which worker the alias is can't be read then.
	starting := u.has(alias, func(k Kind) bool { return k == Job || k == Terminal })
	return out(func(alias string) []string {
		open := u.open(alias)
		if len(open) == 0 && starting {
			return []string{"one is starting"}
		}
		return open
	})
}

// Ends says, for each kind, how to end what it has on a worker that was removed, and forget it: it returns once that has
// ended, or its own limit is up. It leaves alone what another worker added under the alias since has (Now.Ends).
type Ends [kinds]func(alias string)

// Missing are the kinds it leaves out.
func (e Ends) Missing() []Kind {
	var out []Kind
	for k := Kind(1); k < kinds; k++ {
		if e[k] == nil {
			out = append(out, k)
		}
	}
	return out
}

// End tells every kind to end what it has on the worker with this alias, which the config doesn't have any more, all at
// once, and waits until each has. The Uses isn't held meanwhile: other machines, and one added again, are given as ever.
func (u *Uses) End(alias string, how Ends) {
	var ending sync.WaitGroup
	for _, end := range how {
		if end != nil {
			ending.Go(func() { end(alias) })
		}
	}
	ending.Wait()
}

// Testing says whether the machine is held for a capacity test, and takes no job or terminal.
func (u *Uses) Testing(machine string) bool {
	return u.any(machine, func(k Kind) bool { return k == CapacityTest })
}

// Awake says whether anything there keeps the machine awake, were it a Fly Sprite: a use, or an open job or terminal. A
// window still to end there doesn't, as window.InUse doesn't count it.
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
	return u.has(machine, is)
}

// has is any, with u.mu held.
func (u *Uses) has(machine string, is func(Kind) bool) bool {
	w, err := u.Now(machine)
	if err != nil || u.now[w] == nil {
		return false
	}
	now := u.now[w]
	for k, n := range now {
		if n > 0 && is(Kind(k)) {
			return true
		}
	}
	return false
}
