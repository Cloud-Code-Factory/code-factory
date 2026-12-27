package uses_test

import (
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

func newUses(t *testing.T) (*uses.Uses, *state.Store) {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return uses.New(store), store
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
		"":     {uses.Job, uses.Terminal, uses.CapacityTest},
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
