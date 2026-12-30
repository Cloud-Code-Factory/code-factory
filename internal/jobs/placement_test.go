package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// placedManager is a manager of acme/widgets, which may run on workers, and acme/local, which may not, with the worker
// mini and the Mac at one session at once each.
func placedManager(t *testing.T) *Manager {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: store, Uses: uses.New(window.InUseIn(store), nil), Workers: &workers.SSH{}, Cfg: &config.Config{MachineSessions: 1,
		Repos:   []config.Repo{{Name: "acme/widgets", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}, {Name: "acme/local", AutoRunsOn: []config.MachineKind{config.TheMac}, NeverUseWorkers: true}},
		Workers: []config.Worker{{Alias: "mini", SessionsAtOnce: 1}}}}
}

// refusedFor checks err is a start its machine refused, for this kind of reason and with this sentence.
func refusedFor(t *testing.T, what string, err error, kind placement.Kind, want string) {
	t.Helper()
	var machine WorkerNotReady
	var refused Refused
	if !errors.As(err, &machine) || !errors.As(err, &refused) || machine.Reason.Kind != kind || refused.Msg != want {
		t.Errorf("%s: %#v, want refused for its machine: %q", what, err, want)
	}
}

// A job start is refused by the jobs module itself, with no caller asking first: by hand, for a spec with no tickets,
// or Auto's.
func TestAJobStartRefusesAMachineThatCantTakeIt(t *testing.T) {
	ctx := context.Background()
	for name, start := range map[string]func(m *Manager, repo, worker string) (state.Job, error){
		"by hand": func(m *Manager, repo, worker string) (state.Job, error) {
			return m.StartItemOn(ctx, repo, tracker.Spec, []int{3}, nil, worker)
		},
		"anyway": func(m *Manager, repo, worker string) (state.Job, error) {
			return m.StartAnyway(ctx, repo, tracker.Issues, []int{3}, nil, worker)
		},
		"Auto": func(m *Manager, repo, worker string) (state.Job, error) {
			return m.StartForAuto(ctx, repo, tracker.Spec, []int{3}, worker, nil)
		},
	} {
		m := placedManager(t)
		_, err := start(m, "acme/local", "mini")
		refusedFor(t, name+", a repo off workers", err, placement.OffWorkers,
			"mini can't take acme/local's job now: this repo may not run on workers (Never use workers, in its settings, is on)")

		m = placedManager(t)
		if err := m.Store.Put(state.Job{ID: "a", Repo: "acme/other", Numbers: []int{50}, Status: state.Working}); err != nil {
			t.Fatal(err)
		}
		_, err = start(m, "acme/widgets", "")
		refusedFor(t, name+", a full Mac", err, placement.SlotsFull, "the Mac can't take acme/widgets's job now: its 1 session at once is in use")

		m = placedManager(t)
		release, err := m.Uses.Begin("mini", uses.CapacityTest)
		if err != nil {
			t.Fatal(err)
		}
		_, err = start(m, "acme/widgets", "mini")
		refusedFor(t, name+", a capacity test", err, placement.Testing,
			"mini can't take acme/widgets's job now: it is running a capacity test, and takes jobs again once that ends")
		release()

		if len(m.Store.Jobs()) != 0 {
			t.Errorf("%s: jobs recorded: %+v", name, m.Store.Jobs())
		}
	}
}

// So is a blank terminal.
func TestABlankTerminalRefusesAMachineThatCantTakeIt(t *testing.T) {
	ctx := context.Background()
	for name, o := range map[string]TerminalOpening{
		"a shell":  {Kind: state.TermShell},
		"a Claude": {Kind: state.TermClaude},
		"a triage": {Kind: state.TermClaude, Issue: 9},
		"a review": {Kind: state.TermClaude, PullRequest: 20},
	} {
		m := placedManager(t)
		o.Repo, o.Worker = "acme/local", "mini"
		_, err := m.OpenTerminal(ctx, o)
		refusedFor(t, name+", a repo off workers", err, placement.OffWorkers,
			"acme/local may not run on workers (Never use workers, in its settings, is on): no terminal opened on mini")

		m.Cfg.Workers[0].SettingUp = true
		o.Repo = "acme/widgets"
		_, err = m.OpenTerminal(ctx, o)
		refusedFor(t, name+", a worker being set up", err, placement.SettingUp,
			"worker mini is being set up: press Finish in Settings › Workers once it is ready")

		release, err := m.Uses.Begin("", uses.CapacityTest)
		if err != nil {
			t.Fatal(err)
		}
		o.Worker = ""
		_, err = m.OpenTerminal(ctx, o)
		refusedFor(t, name+", the Mac under test", err, placement.Testing,
			"the Mac can't take it now: it is running a capacity test, and takes jobs again once that ends: no terminal opened")
		release()
	}
}

// A machine with nothing left to start a job on is the machine's refusal, not the item's: Auto tries another.
func TestAWorkerGoneFromTheConfigIsItsMachinesRefusal(t *testing.T) {
	var machine WorkerNotReady
	_, err := placedManager(t).StartForAuto(context.Background(), "acme/widgets", tracker.Spec, []int{3}, "gone", nil)
	if !errors.As(err, &machine) || machine.Worker != "gone" || machine.Msg != `no worker named "gone" in the config` {
		t.Errorf("a removed worker: %#v", err)
	}
}
