package uses_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

func newUses(t *testing.T) (*uses.Uses, *state.Store) {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return uses.New(window.InUseIn(store), nil), store
}

func begin(t *testing.T, u *uses.Uses, machine string, k uses.Kind) (end func()) {
	t.Helper()
	end, err := u.Begin(machine, k)
	if err != nil {
		t.Fatalf("%v on %q: %v", k, machine, err)
	}
	return end
}

// besideTest is spec #220's table: whether each kind runs beside a capacity test. Every other pair runs together.
var besideTest = map[uses.Kind]bool{
	uses.Job:          false,
	uses.Terminal:     false,
	uses.Install:      false,
	uses.Display:      false,
	uses.FirstRun:     false,
	uses.SignIn:       true,
	uses.CapacityTest: false,
}

func TestEveryKindSaysWhatItIs(t *testing.T) {
	for _, k := range uses.Kinds() {
		if left := uses.Unstated(k); left != "" {
			t.Errorf("kind %d doesn't say %s", k, left)
		}
		if _, ok := besideTest[k]; !ok {
			t.Errorf("kind %d isn't in this test's table", k)
		}
	}
}

// Each pair, whichever comes first: the second gets the machine too, or is told that the first is in the way, and gets it
// once the first has ended. Another machine is never in the way.
func TestWhatRunsBesideWhat(t *testing.T) {
	for machine, kinds := range map[string][]uses.Kind{
		"mini": uses.Kinds(),
		"":     {uses.Job, uses.Terminal, uses.CapacityTest, uses.SignIn},
	} {
		for _, first := range kinds {
			for _, second := range kinds {
				together := first != uses.CapacityTest && second != uses.CapacityTest ||
					first == uses.CapacityTest && besideTest[second] || second == uses.CapacityTest && besideTest[first]
				u, _ := newUses(t)
				endFirst := begin(t, u, machine, first)
				begin(t, u, "other", second)()
				end, err := u.Begin(machine, second)
				if together {
					if err != nil {
						t.Errorf("%d then %d on %q: %v, want both", first, second, machine, err)
						continue
					}
					end()
					continue
				}
				var why uses.InTheWay
				if !errors.As(err, &why) || why.Kind != first || why.Machine != machine || len(why.Open) != 0 {
					t.Errorf("%d then %d on %q: %#v, want the first in the way", first, second, machine, err)
				}
				endFirst()
				endFirst() // counts once
				begin(t, u, machine, second)
			}
		}
	}
}

// Open jobs and terminals keep a capacity test off, and are named. Nothing else asks about them.
func TestOpenJobsAndTerminalsKeepACapacityTestOff(t *testing.T) {
	for _, machine := range []string{"mini", ""} {
		u, store := newUses(t)
		if err := store.Put(state.Job{ID: "a", Name: "gears", Repo: "o/r", Numbers: []int{3}, Worker: machine, Status: state.Working}); err != nil {
			t.Fatal(err)
		}
		if err := store.PutTerminal(state.Terminal{ID: "b", Name: "shell-1", Repo: "o/r", Kind: state.TermShell, Worker: machine}); err != nil {
			t.Fatal(err)
		}
		begin(t, u, machine, uses.Job) // one starting too: the open ones are still named
		_, err := u.Begin(machine, uses.CapacityTest)
		var why uses.InTheWay
		if !errors.As(err, &why) || !slices.Equal(why.Open, []string{"gears", "terminal shell-1"}) || u.Testing(machine) {
			t.Errorf("a test on %q in use: %#v", machine, err)
		}
		begin(t, u, "other", uses.CapacityTest)
		for _, k := range uses.Kinds() {
			if k != uses.CapacityTest {
				begin(t, u, machine, k)
			}
		}
	}
}

func TestTestingLastsAsLongAsTheTest(t *testing.T) {
	u, _ := newUses(t)
	begin(t, u, "mini", uses.SignIn)
	if u.Testing("mini") {
		t.Error("testing with only a sign-in there")
	}
	end := begin(t, u, "mini", uses.CapacityTest)
	if !u.Testing("mini") || u.Testing("") || u.Testing("other") {
		t.Error("only mini is tested")
	}
	end()
	if u.Testing("mini") {
		t.Error("testing once it has ended")
	}
}

// Every use keeps a Sprite awake while it lasts, and so does an open job or terminal; one closed while the worker was
// unreachable doesn't.
func TestWhatKeepsASpriteAwake(t *testing.T) {
	for _, k := range uses.Kinds() {
		u, _ := newUses(t)
		one, two := begin(t, u, "sprite", k), func() {}
		if k != uses.CapacityTest {
			two = begin(t, u, "sprite", k)
		}
		if !u.Awake("sprite") || u.Awake("other") {
			t.Errorf("kind %d: awake %v, another %v", k, u.Awake("sprite"), u.Awake("other"))
		}
		one()
		if awake := u.Awake("sprite"); awake != (k != uses.CapacityTest) {
			t.Errorf("kind %d: awake %v once one ended", k, awake)
		}
		two()
		if u.Awake("sprite") {
			t.Errorf("kind %d: awake once all ended", k)
		}
	}
	u, store := newUses(t)
	for _, c := range []struct {
		terminal state.Terminal
		awake    bool
	}{
		{state.Terminal{ID: "t1", Repo: "o/r", Kind: state.TermShell, Name: "shell-1", Worker: "sprite", KillOnReach: "@4"}, false},
		{state.Terminal{ID: "t2", Repo: "o/r", Kind: state.TermShell, Name: "shell-2", Worker: "sprite"}, true},
	} {
		if err := store.PutTerminal(c.terminal); err != nil {
			t.Fatal(err)
		}
		if u.Awake("sprite") != c.awake {
			t.Errorf("with %s: awake %v, want %v", c.terminal.Name, !c.awake, c.awake)
		}
	}
}

// A job that ended with its window still to end there doesn't keep a Sprite awake or its worker in use; a live one does.
func TestAnEndedJobUsesNothing(t *testing.T) {
	u, store, cfg := removable(t, "mini")
	job := state.Job{ID: "j1", Repo: "o/r", Name: "o-r-1", Status: state.Working, Worker: "mini"}
	out := func(inUse func(string) []string) error { return cfg.RemoveWorker("mini", inUse) }
	if err := store.Put(job); err != nil {
		t.Fatal(err)
	}
	if err := u.Remove("mini", out); !u.Awake("mini") || err == nil || !strings.Contains(err.Error(), "o-r-1") {
		t.Errorf("with a live job: awake %v, the removal %v", u.Awake("mini"), err)
	}
	job.Status, job.KillOnReach = state.Stopped, "@5"
	if err := store.Put(job); err != nil {
		t.Fatal(err)
	}
	if u.Awake("mini") {
		t.Error("a stopped job keeps mini awake")
	}
	if err := u.Remove("mini", out); err != nil {
		t.Errorf("with a stopped job: %v", err)
	}
}

// A job or a terminal that is starting keeps its worker from being removed, before it is on the state file; no other use
// does.
func TestWhatIsStartingKeepsItsWorker(t *testing.T) {
	for _, k := range uses.Kinds() {
		u, _, cfg := removable(t, "mini")
		out := func(inUse func(string) []string) error { return cfg.RemoveWorker("mini", inUse) }
		end := begin(t, u, "mini", k)
		err := u.Remove("mini", out)
		if k != uses.Job && k != uses.Terminal {
			if err != nil {
				t.Errorf("kind %d: %v", k, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "one is starting") {
			t.Errorf("kind %d: removed while it starts: %v", k, err)
		}
		end()
		if err := u.Remove("mini", out); err != nil {
			t.Errorf("kind %d, once it is done: %v", k, err)
		}
	}
}

// Many starts at the same moment: a capacity test never has a machine together with what it excludes.
func TestManyStartsAtOnceNeverShareWithATest(t *testing.T) {
	u, _ := newUses(t)
	for _, machine := range []string{"mini", ""} {
		var tests, others, given atomic.Int32
		for range 200 {
			var wg sync.WaitGroup
			start := make(chan struct{})
			for _, k := range append(uses.Kinds(), uses.CapacityTest) {
				wg.Go(func() {
					<-start
					end, err := u.Begin(machine, k)
					if err != nil {
						return
					}
					defer end()
					given.Add(1)
					switch {
					case k == uses.CapacityTest:
						if tests.Add(1) > 1 || others.Load() > 0 {
							t.Error("a capacity test got a machine that something it excludes has")
						}
						defer tests.Add(-1)
					case !besideTest[k]:
						others.Add(1)
						if tests.Load() > 0 {
							t.Errorf("kind %d got a machine under test", k)
						}
						defer others.Add(-1)
					}
				})
			}
			close(start)
			wg.Wait()
		}
		if given.Load() == 0 || u.Awake(machine) {
			t.Errorf("%q: %d given, still in use %v", machine, given.Load(), u.Awake(machine))
		}
	}
}

func TestANilUsesGivesEveryMachine(t *testing.T) {
	var u *uses.Uses
	begin(t, u, "mini", uses.CapacityTest)
	begin(t, u, "mini", uses.Job)()
	if u.Testing("mini") || u.Awake("mini") {
		t.Error("a nil Uses knows of a use")
	}
}

// removable is a Uses with the workers of a config of its own, which add adds one to.
func removable(t *testing.T, aliases ...string) (u *uses.Uses, store *state.Store, cfg *config.Config) {
	t.Helper()
	_, store = newUses(t)
	cfg = &config.Config{}
	for _, a := range aliases {
		add(t, cfg, a)
	}
	return uses.New(window.InUseIn(store), cfg.Worker), store, cfg
}

func add(t *testing.T, cfg *config.Config, alias string) {
	t.Helper()
	if err := cfg.AddWorker(config.Worker{Alias: alias, SessionsAtOnce: 1}); err != nil {
		t.Fatal(err)
	}
}

func remove(u *uses.Uses, cfg *config.Config, alias string) error {
	return u.Remove(alias, func(func(string) []string) error { return cfg.RemoveWorker(alias, nil) })
}

// Once a worker is removed no kind of use begins there, and the refusal says that there is no such worker. The Mac and
// other workers are given as ever.
func TestNothingBeginsOnARemovedWorker(t *testing.T) {
	u, _, cfg := removable(t, "mini", "other")
	if err := remove(u, cfg, "mini"); err != nil {
		t.Fatal(err)
	}
	for _, k := range uses.Kinds() {
		_, err := u.Begin("mini", k)
		if !errors.As(err, new(config.NotFound)) || err.Error() != "there is no worker mini" {
			t.Errorf("kind %d: %v", k, err)
		}
		begin(t, u, "other", k)()
		begin(t, u, "", k)()
	}
	if u.Awake("mini") || u.Testing("mini") {
		t.Error("a removed worker is in use")
	}
}

// Starts at the same moment as a removal: each either began before it, and is there to be told to end, or is refused.
func TestStartsDuringARemovalAreSeenOrRefused(t *testing.T) {
	for range 200 {
		u, _, cfg := removable(t, "mini")
		var wg sync.WaitGroup
		var removed atomic.Bool
		start := make(chan struct{})
		for _, k := range uses.Kinds() {
			wg.Go(func() {
				<-start
				after := removed.Load()
				if _, err := u.Begin("mini", k); err == nil && after {
					t.Errorf("kind %d began after the removal", k)
				}
			})
		}
		wg.Go(func() {
			<-start
			if err := remove(u, cfg, "mini"); err != nil {
				t.Error(err)
			}
			removed.Store(true)
		})
		close(start)
		wg.Wait()
	}
}

// Every kind is told to end at once, so one that is slow holds up no other, and End waits for the slowest. Another machine
// can be used meanwhile, and so can one added again.
func TestEndTellsEveryKindAtOnce(t *testing.T) {
	u, _, cfg := removable(t, "mini", "other")
	if err := remove(u, cfg, "mini"); err != nil {
		t.Fatal(err)
	}
	var told sync.WaitGroup
	told.Add(len(uses.Kinds()))
	slow, ended := make(chan struct{}), make(chan struct{})
	var ends uses.Ends
	for _, k := range uses.Kinds() {
		ends[k] = func(alias string) {
			if alias != "mini" {
				t.Errorf("told to end on %q", alias)
			}
			told.Done()
			told.Wait() // until every other was told
			if k == uses.Install {
				<-slow
			}
		}
	}
	go func() { defer close(ended); u.End("mini", ends) }()
	told.Wait()
	begin(t, u, "other", uses.CapacityTest)()
	add(t, cfg, "mini")
	begin(t, u, "mini", uses.CapacityTest)()
	select {
	case <-ended:
		t.Fatal("it didn't wait for the slowest")
	case <-time.After(50 * time.Millisecond):
	}
	close(slow)
	<-ended
	if left := (uses.Ends{uses.Job: func(string) {}}).Missing(); len(left) != len(uses.Kinds())-1 || slices.Contains(left, uses.Job) {
		t.Errorf("missing %v", left)
	}
}

// A worker added again under the alias is another: what the old one's uses held isn't held there, and their late end frees
// nothing of its own.
func TestAnOldWorkersLateEndLeavesTheNewOneAlone(t *testing.T) {
	u, _, cfg := removable(t, "mini")
	oldTest, oldSignIn := begin(t, u, "mini", uses.CapacityTest), begin(t, u, "mini", uses.SignIn)
	was, err := u.Now("mini")
	if err != nil {
		t.Fatal(err)
	}
	if err := remove(u, cfg, "mini"); err != nil {
		t.Fatal(err)
	}
	add(t, cfg, "mini")
	if u.Testing("mini") || u.Awake("mini") {
		t.Error("the new worker is held by the old one's uses")
	}
	begin(t, u, "mini", uses.Job)()
	end := begin(t, u, "mini", uses.CapacityTest)
	oldTest()
	oldSignIn()
	if !u.Testing("mini") {
		t.Error("the old one's end freed the new one")
	}
	end()
	now, _ := u.Now("mini")
	if n := uses.Now(u.Now); !n.Ends(was, "mini") || n.Ends(now, "mini") || !n.Replaced(was) || n.Gone(was) == nil || n.Gone(now) != nil {
		t.Errorf("which is which: %+v, %+v", was, now)
	}
}

// A worker put back, as a cloud worker that couldn't be deleted is, is the same one, with what runs there.
func TestAWorkerPutBackIsTheSameOne(t *testing.T) {
	u, _, cfg := removable(t, "mini")
	end := begin(t, u, "mini", uses.CapacityTest)
	was, _ := cfg.Worker("mini")
	if err := remove(u, cfg, "mini"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddWorker(was); err != nil {
		t.Fatal(err)
	}
	if !u.Testing("mini") {
		t.Error("its test was forgotten")
	}
	end()
	begin(t, u, "mini", uses.Job)()
}

// A job that opened as its worker is removed is either kept, and then the removal is refused with its name, or it isn't.
func TestAJobIsNeverKeptOnARemovedWorker(t *testing.T) {
	for i := range 200 {
		u, store, cfg := removable(t, "mini")
		w, err := u.Now("mini")
		if err != nil {
			t.Fatal(err)
		}
		var kept bool
		var refused error
		var wg sync.WaitGroup
		wg.Go(func() {
			kept = u.Keep(w, func() {
				if err := store.Put(state.Job{ID: "a", Name: "gears", Repo: "o/r", Worker: "mini", Status: state.Working}); err != nil {
					t.Error(err)
				}
			})
		})
		wg.Go(func() {
			refused = u.Remove("mini", func(inUse func(string) []string) error { return cfg.RemoveWorker("mini", inUse) })
		})
		wg.Wait()
		if kept != (refused != nil) || kept != (len(store.Jobs()) == 1) {
			t.Fatalf("round %d: kept %v, the removal %v, %d jobs", i, kept, refused, len(store.Jobs()))
		}
	}
}
