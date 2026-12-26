package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// With no workers configured, nothing about them is written: a repo edit leaves no workers or sessions-at-once key
// in the file, and the Mac has no cap of its own.
func TestNoWorkersLeavesTheFileAsItWas(t *testing.T) {
	path := writeConfig(t, `{"repos": [{"name": "o/r", "folder": "/r"}]}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateRepo("o/r", func(r *config.Repo) error { r.SessionsAtOnce = 2; return nil }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "workers") || strings.Contains(string(b), "machineSessionsAtOnce") {
		t.Errorf("the file gained workers keys:\n%s", b)
	}
	if len(c.WorkerList()) != 0 || c.MachineSessionsAtOnce() != 0 {
		t.Errorf("workers %v, the Mac's sessions at once %d", c.WorkerList(), c.MachineSessionsAtOnce())
	}
}

// A worker added is in the file, and a restart reads it back with its sessions at once.
func TestAddWorkerWritesTheFile(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, _ := config.Load(path)
	if err := c.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 4}); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := again.Worker("mini"); !ok || w.SessionsAtOnce != 4 {
		t.Errorf("after a restart: %+v %v", w, ok)
	}
	var conflict config.Conflict
	if err := c.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 1}); !errors.As(err, &conflict) {
		t.Errorf("adding mini twice: %v", err)
	}
}

// An alias has to be one ssh takes as a host: never empty, never with spaces, and never starting with - (which ssh
// would read as an option). A worker's sessions at once is at least 1.
func TestWorkerChecks(t *testing.T) {
	c, _ := config.Load(writeConfig(t, `{"repos": []}`))
	for _, w := range []config.Worker{
		{Alias: "", SessionsAtOnce: 1},
		{Alias: "a b", SessionsAtOnce: 1},
		{Alias: "-oProxyCommand=x", SessionsAtOnce: 1},
		{Alias: "mini", SessionsAtOnce: 0},
		{Alias: "mini", SessionsAtOnce: -1},
	} {
		var invalid config.Invalid
		if err := c.AddWorker(w); !errors.As(err, &invalid) {
			t.Errorf("%+v: %v", w, err)
		}
	}
	if len(c.WorkerList()) != 0 {
		t.Errorf("workers %v", c.WorkerList())
	}
	if err := c.AddWorker(config.Worker{Alias: "me@box.example.net", SessionsAtOnce: 2}); err != nil {
		t.Errorf("user@host alias: %v", err)
	}
}

// Changing a worker sets its sessions at once; one the config doesn't have is NotFound.
func TestSetWorker(t *testing.T) {
	c, _ := config.Load(writeConfig(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}]}`))
	if err := c.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: 6}); err != nil {
		t.Fatal(err)
	}
	if w, _ := c.Worker("mini"); w.SessionsAtOnce != 6 {
		t.Errorf("mini: %+v", w)
	}
	var nf config.NotFound
	if err := c.SetWorker(config.Worker{Alias: "nope", SessionsAtOnce: 1}); !errors.As(err, &nf) {
		t.Errorf("nope: %v", err)
	}
}

// Removing a worker that still has jobs is refused, naming them; one with none goes.
func TestRemoveWorkerWithJobsIsRefused(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}]}`)
	c, _ := config.Load(path)
	busy := func(alias string) []string {
		if alias == "mini" {
			return []string{"o-r-12", "o-r-14"}
		}
		return nil
	}
	var conflict config.Conflict
	err := c.RemoveWorker("mini", busy)
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "o-r-12") || !strings.Contains(err.Error(), "o-r-14") {
		t.Fatalf("removing mini with jobs: %v", err)
	}
	if _, ok := c.Worker("mini"); !ok {
		t.Error("mini went")
	}
	if err := c.RemoveWorker("mini", func(string) []string { return nil }); err != nil {
		t.Fatal(err)
	}
	again, _ := config.Load(path)
	if len(again.WorkerList()) != 0 {
		t.Errorf("after a restart: %v", again.WorkerList())
	}
	var nf config.NotFound
	if err := c.RemoveWorker("mini", nil); !errors.As(err, &nf) {
		t.Errorf("removing it again: %v", err)
	}
}

// The Mac's sessions at once is unset (no cap) until set; 0 unsets it, and it can't be negative.
func TestMachineSessionsAtOnce(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, _ := config.Load(path)
	if err := c.SetMachineSessionsAtOnce(3); err != nil {
		t.Fatal(err)
	}
	again, _ := config.Load(path)
	if again.MachineSessionsAtOnce() != 3 {
		t.Errorf("after a restart: %d", again.MachineSessionsAtOnce())
	}
	var invalid config.Invalid
	if err := c.SetMachineSessionsAtOnce(-1); !errors.As(err, &invalid) {
		t.Errorf("-1: %v", err)
	}
	if err := c.SetMachineSessionsAtOnce(0); err != nil || c.MachineSessionsAtOnce() != 0 {
		t.Errorf("0: %v %d", err, c.MachineSessionsAtOnce())
	}
}

// The first config takes the Mac's numbers the setup wizard gives it at once, and a later edit of anything else keeps
// them, and the lack of them, as they are.
func TestTheFirstConfigTakesTheMacsNumbers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c := config.Empty(path)
	if err := c.Update(func(next *config.Config) error { next.MachineSessions, next.MachineImplementers = 2, 3; return nil }); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*config.Config{"in memory": c, "the file": again} {
		if c.MachineSessionsAtOnce() != 2 || c.MachineImplementersAtOnce() != 3 {
			t.Errorf("%s: %d sessions, %d implementers", name, c.MachineSessionsAtOnce(), c.MachineImplementersAtOnce())
		}
	}

	path = writeConfig(t, `{"repos": []}`)
	c, _ = config.Load(path)
	if err := c.Update(func(next *config.Config) error { next.DefaultModel = "sonnet"; return nil }); err != nil {
		t.Fatal(err)
	}
	if again, _ := config.Load(path); again.MachineSessions != 0 || again.MachineImplementers != 0 {
		t.Errorf("an existing config's numbers are now %d and %d", again.MachineSessions, again.MachineImplementers)
	}
}

// The CLI adds a worker from its own process: the running code-factory's later edits (a repo's) keep it in the file,
// and ReloadWorkers takes it in.
func TestWorkersFromAnotherProcessAreKept(t *testing.T) {
	path := writeConfig(t, `{"repos": [{"name": "o/r", "folder": "/r"}]}`)
	running, _ := config.Load(path)
	cli, _ := config.Load(path)
	if err := cli.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := running.UpdateRepo("o/r", func(r *config.Repo) error { r.SessionsAtOnce = 3; return nil }); err != nil {
		t.Fatal(err)
	}
	again, _ := config.Load(path)
	if _, ok := again.Worker("mini"); !ok {
		t.Fatal("the running config's repo edit dropped the CLI's worker")
	}
	changed, err := running.ReloadWorkers()
	if err != nil || !changed {
		t.Fatalf("ReloadWorkers: %v %v", changed, err)
	}
	if _, ok := running.Worker("mini"); !ok {
		t.Error("not taken in")
	}
	if changed, _ := running.ReloadWorkers(); changed {
		t.Error("a second reload changed something")
	}
}

// Implementers at once: 5 on every machine until set; a worker's and the Mac's own survive a restart, and
// a value outside 1 to 10 doesn't load, saying so.
func TestImplementersAtOnce(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}]}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.ImplementersOn("") != 5 || c.ImplementersOn("mini") != 5 || c.ImplementersOn("gone") != 5 {
		t.Errorf("defaults: the Mac %d, mini %d, gone %d", c.ImplementersOn(""), c.ImplementersOn("mini"), c.ImplementersOn("gone"))
	}
	if err := c.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: 2, ImplementersAtOnce: 3}); err != nil {
		t.Fatal(err)
	}
	impl := 8
	if err := c.SetMachine(new(int), &impl); err != nil {
		t.Fatal(err)
	}
	again, _ := config.Load(path)
	if again.ImplementersOn("mini") != 3 || again.ImplementersOn("") != 8 || again.MachineSessionsAtOnce() != 0 {
		t.Errorf("after a restart: mini %d, the Mac %d", again.ImplementersOn("mini"), again.ImplementersOn(""))
	}
	var invalid config.Invalid
	if err := c.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: 2, ImplementersAtOnce: 11}); !errors.As(err, &invalid) ||
		!strings.Contains(err.Error(), "implementers at once is 11: it must be 1 to 10") {
		t.Errorf("11 on mini: %v", err)
	}
	bad := -1
	four := 4
	if err := c.SetMachine(&four, &bad); !errors.As(err, &invalid) {
		t.Errorf("-1 on the Mac: %v", err)
	}
	if c.MachineSessionsAtOnce() != 0 || c.ImplementersOn("") != 8 {
		t.Errorf("a refused change changed the Mac: %d %d", c.MachineSessionsAtOnce(), c.ImplementersOn(""))
	}
	for _, body := range []string{
		`{"repos": [], "machineImplementersAtOnce": 11}`,
		`{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2, "implementersAtOnce": -2}]}`,
	} {
		if _, err := config.Load(writeConfig(t, body)); !errors.As(err, &invalid) || !strings.Contains(err.Error(), "implementers at once") {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// A change made from a read older than a cloud worker's host keys leaves them; SetCloudWorker changes only the worker
// with its ID.
func TestSetWorkerKeepsHowACloudWorkerIsReached(t *testing.T) {
	c, _ := config.Load(writeConfig(t, `{"repos": []}`))
	if err := c.AddWorker(config.Worker{Alias: "forge", SessionsAtOnce: 1,
		Cloud: &config.CloudWorker{ID: "w1", Host: "old.dev", User: "u", Creating: true}}); err != nil {
		t.Fatal(err)
	}
	stale, _ := c.Worker("forge")
	if err := c.SetCloudWorker("forge", config.CloudWorker{ID: "w1", Host: "new.dev", User: "u"}); err != nil {
		t.Fatal(err)
	}
	stale.SessionsAtOnce = 4
	if err := c.SetWorker(stale); err != nil {
		t.Fatal(err)
	}
	if w, _ := c.Worker("forge"); w.SessionsAtOnce != 4 || w.Cloud == nil || w.Cloud.Host != "new.dev" || w.Cloud.Creating {
		t.Errorf("after a change from an older read: %+v, cloud %+v", w, w.Cloud)
	}
	var nf config.NotFound
	if err := c.SetCloudWorker("forge", config.CloudWorker{ID: "w2", Host: "x.dev", User: "u"}); !errors.As(err, &nf) {
		t.Errorf("another worker's ID: %v, want NotFound", err)
	}
}

// Each add of an alias is told from the one before it, and a change keeps when the worker was added.
func TestAddedTellsWorkersOfOneAliasApart(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, _ := config.Load(path)
	add := func() string {
		t.Helper()
		if err := c.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 1}); err != nil {
			t.Fatal(err)
		}
		w, _ := c.Worker("mini")
		return w.Added
	}
	first := add()
	if err := c.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: 3}); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := again.Worker("mini"); first == "" || w.Added != first || w.SessionsAtOnce != 3 {
		t.Errorf("after a change: %+v, want added %q", w, first)
	}
	if err := c.RemoveWorker("mini", nil); err != nil {
		t.Fatal(err)
	}
	if second := add(); second == "" || second == first {
		t.Errorf("added again: %q, the first time %q", second, first)
	}
}

// A worker's address is a host name or an IP address, with a plain user name, never anything ssh could read otherwise.
func TestAWorkersAddressIsChecked(t *testing.T) {
	for _, c := range []struct {
		host, user string
		port       int
		ok         bool
	}{
		{"mini.local", "me", 0, true}, {"192.168.1.20", "first.last", 65535, true}, {"fd7a::1", "_svc", 22, true}, {"my_box", "a-b", 1, true},
		{"fe80::1%en0", "me", 0, false}, {"[::1]", "me", 0, false}, {"a:22", "me", 0, false}, {"-v", "me", 0, false}, {".", "me", 0, false},
		{"mini", "-l", 0, false}, {"mini", "a b", 0, false}, {"mini", "", 0, false}, {"mini", "me", 65536, false}, {"mini", "me", -1, false},
	} {
		if err := (config.WorkerAddress{Host: c.host, User: c.user, Port: c.port}).CheckTarget(); (err == nil) != c.ok {
			t.Errorf("%s@%s port %d: %v", c.user, c.host, c.port, err)
		}
	}
}

// A worker added in the console keeps its being-set-up mark, whatever else of it changes, until its setup is finished.
func TestFinishWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"repos": [], "workers": [{"alias": "old", "sessionsAtOnce": 1}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 1, SettingUp: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: 3}); err != nil {
		t.Fatal(err)
	}
	marked := func(alias string) bool {
		t.Helper()
		onDisk, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		w, ok := onDisk.Worker(alias)
		if !ok {
			t.Fatalf("no worker %s", alias)
		}
		return w.SettingUp
	}
	if !marked("mini") || marked("old") {
		t.Errorf("being set up: mini %v, old %v", marked("mini"), marked("old"))
	}
	if err := c.FinishWorker("mini"); err != nil || marked("mini") {
		t.Errorf("finished: %v, still marked %v", err, marked("mini"))
	}
	if w, _ := c.Worker("mini"); w.SessionsAtOnce != 3 || w.Added == "" {
		t.Errorf("finishing changed more: %+v", w)
	}
	if err := c.FinishWorker("nobody"); !errors.As(err, new(config.NotFound)) {
		t.Errorf("one that isn't there: %v", err)
	}
}

// A change of either number, by the operator or to those first suggested, is dated; saving the same numbers isn't, nor
// is any other change.
func TestAChangeOfAWorkersNumbersIsDated(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 2}, {"alias": "new", "sessionsAtOnce": 1, "implementersAtOnce": 1, "suggestNumbers": true}]}`)
	c, _ := config.Load(path)
	dated := func(alias string) string {
		t.Helper()
		again, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := again.Worker(alias)
		return w.NumbersChanged
	}
	set := func(sessions, implementers int) {
		t.Helper()
		if err := c.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: sessions, ImplementersAtOnce: implementers}); err != nil {
			t.Fatal(err)
		}
	}
	set(2, 5) // the default, now written out
	if got := dated("mini"); got != "" {
		t.Errorf("the same numbers saved: dated %q", got)
	}
	set(2, 4)
	first := dated("mini")
	if _, err := time.Parse(time.RFC3339Nano, first); err != nil {
		t.Errorf("fewer implementers: %v", err)
	}
	if err := c.FinishWorker("mini"); err != nil {
		t.Fatal(err)
	}
	set(2, 4)
	if got := dated("mini"); got != first {
		t.Errorf("the same numbers saved again: dated %q, was %q", got, first)
	}
	set(3, 4)
	if got := dated("mini"); got == first || got == "" {
		t.Errorf("more sessions: dated %q, was %q", got, first)
	}
	if err := c.SetSuggested("new", "another's", 6, 3); err != nil {
		t.Fatal(err)
	}
	if w, _ := c.Worker("new"); w.SessionsAtOnce != 1 || !w.SuggestNumbers {
		t.Errorf("a check of the worker that had its alias before set its numbers: %+v", w)
	}
	if err := c.SetSuggested("new", "", 2, 3); err != nil {
		t.Fatal(err)
	}
	if got := dated("new"); got == "" {
		t.Error("the first suggested numbers aren't dated")
	}
}

// A cloud worker that was still being made when Code Factory was updated from 0.7 keeps its number left to its machine.
func TestACloudWorkerFromAnEarlierVersionStillGetsSuggestedNumbers(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "workers": [{"alias": "forge", "sessionsAtOnce": 1,
		"cloud": {"id": "w1", "host": "h.sprites.dev", "user": "u", "creating": true, "suggestSessions": true}}]}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := c.Worker("forge"); !w.SuggestNumbers || w.Cloud.SuggestSessions || !w.Cloud.Creating {
		t.Errorf("loaded as %+v, cloud %+v", w, w.Cloud)
	}
}

// One whose numbers the operator changed while it was being made keeps them.
func TestACloudWorkerFromAnEarlierVersionKeepsTheOperatorsNumbers(t *testing.T) {
	for _, numbers := range []string{`"sessionsAtOnce": 1, "implementersAtOnce": 2`, `"sessionsAtOnce": 3`} {
		c, err := config.Load(writeConfig(t, `{"repos": [], "workers": [{"alias": "forge", `+numbers+`,
			"cloud": {"id": "w1", "host": "h.sprites.dev", "user": "u", "creating": true, "suggestSessions": true}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if w, _ := c.Worker("forge"); w.SuggestNumbers || w.Cloud.SuggestSessions {
			t.Errorf("%s: loaded as %+v, cloud %+v", numbers, w, w.Cloud)
		}
	}
}

// One number changed alone keeps the other as the config file has it, not as it was last read here.
func TestOneNumberChangedKeepsTheOtherInTheFile(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "workers": [{"alias": "mini", "sessionsAtOnce": 1, "implementersAtOnce": 1, "suggestNumbers": true}]}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	sessions, implementers := 6, 4
	if err := cli.SetWorkerNumbers("mini", &sessions, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWorkerNumbers("mini", nil, &implementers); err != nil {
		t.Fatal(err)
	}
	if w, _ := c.Worker("mini"); w.SessionsAtOnce != 6 || w.ImplementersAtOnce != 4 || w.SuggestNumbers || w.NumbersChanged == "" {
		t.Errorf("mini: %+v", w)
	}
	var nf config.NotFound
	if err := c.SetWorkerNumbers("nope", &sessions, nil); !errors.As(err, &nf) {
		t.Errorf("nope: %v", err)
	}
}
