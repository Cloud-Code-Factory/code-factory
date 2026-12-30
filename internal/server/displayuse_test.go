package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// fleet is a server whose workers answer for their figures with the addresses it gives them, read by displays on the LAN.
type fleet struct {
	*wall
	rm    *remote
	cfg   *config.Config
	lan   http.Handler
	token string

	mu     sync.Mutex
	addrs  map[string]string // each worker's addresses; none: it can't be reached
	memory map[string]int    // the memory each has in use, in percent
	status map[string]workers.Status
	runs   int // connections to workers
}

func (f *fleet) Test(context.Context, string) workers.Readiness {
	f.connected()
	return workers.Readiness{}
}
func (f *fleet) Check(context.Context, string) workers.Readiness {
	f.connected()
	return workers.Readiness{}
}
func (f *fleet) Forget(string) {}
func (f *fleet) Last(alias string) (workers.Readiness, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.status[alias]; ok {
		return workers.Readiness{Status: s}, true
	}
	return workers.Readiness{Status: workers.Ready}, true
}

func (f *fleet) connected() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs++
}

func (f *fleet) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func startFleet(t *testing.T, aliases ...string) *fleet {
	t.Helper()
	cfg := &config.Config{}
	f := &fleet{cfg: cfg, addrs: map[string]string{}, memory: map[string]int{}, status: map[string]workers.Status{}}
	for i, alias := range aliases {
		cfg.Workers = append(cfg.Workers, config.Worker{Alias: alias, SessionsAtOnce: 1})
		f.addrs[alias], f.memory[alias] = "192.168.1.3"+string(rune('0'+i)), 10*(i+1)
	}
	f.wall, f.rm = startWallWith(t, cfg), startRemote(t, false)
	f.token = displayToken(t, f.rm.dir)
	f.s.Workers, f.lan = f, f.s.RemoteHandler(f.rm.guard)
	f.s.RunOnWorker = func(context.Context, string, string) ([]byte, error) { f.connected(); return nil, errors.New("no") }
	f.s.WorkerResources = &resources.Remotes{Run: func(_ context.Context, alias, _ string) ([]byte, error) {
		f.connected()
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.addrs[alias] == "" {
			return nil, errors.New("no route")
		}
		out := "os Darwin\nlevel 1\nmemsize 1638400\nncpu 1\ncpupct 20\nvm (page size of 16384 bytes)\nvm Pages wired down: " + string(rune('0'+f.memory[alias]/10)) + "0.\n"
		for a := range strings.FieldsSeq(f.addrs[alias]) {
			out += "addr " + a + "\n"
		}
		return []byte(out + "ps\n"), nil
	}}
	return f
}

// from is the summary a display at addr reads.
func (f *fleet) from(t *testing.T, addr string) (server.Display, string) {
	t.Helper()
	r := f.rm.as(f.token, "GET", "/api/display")
	r.RemoteAddr = addr
	rec := serve(f.lan, r)
	var d server.Display
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("the summary from %s: %d %s (%v)", addr, rec.Code, rec.Body, err)
	}
	return d, rec.Body.String()
}

// graphed is the worker whose graph a display at addr gets.
func (f *fleet) graphed(t *testing.T, addr string) string {
	t.Helper()
	d, _ := f.from(t, addr)
	if d.Graph == nil {
		return ""
	}
	return d.Graph.Worker
}

// A display gets the history of the worker whose address it asks from and no other's; none when no worker, or more than
// one, has that address. No address is in the answer.
func TestADisplayGetsTheGraphOfTheWorkerItIsOn(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "forge", "anvil", "bench")
	f.set(func() {
		f.addrs["anvil"] += " fd00::31 172.17.0.1"
		f.addrs["bench"] += " 172.17.0.1"
	})
	if got := f.graphed(t, "192.168.1.30:5000"); got != "" {
		t.Errorf("before any sample: %q", got)
	}
	f.s.SampleWorkers(t.Context())
	for addr, want := range map[string]string{
		"192.168.1.30:5000":          "forge",
		"192.168.1.31:5000":          "anvil",
		"[::ffff:192.168.1.31]:5000": "anvil", // the same address, IPv4-mapped
		"[fd00::31]:5000":            "anvil",
		"192.168.1.99:5000":          "", // a tablet
		"172.17.0.1:5000":            "", // two workers have it
	} {
		d, body := f.from(t, addr)
		got := ""
		if d.Graph != nil {
			got = d.Graph.Worker
			if m := d.Graph.Memory[len(d.Graph.Memory)-1]; m == nil || *m != f.memory[want] {
				t.Errorf("from %s: another worker's history: %s", addr, body)
			}
		}
		if got != want {
			t.Errorf("from %s: the graph of %q, want %q", addr, got, want)
		}
		for _, secret := range []string{"192.168", "172.17", "fd00"} {
			if strings.Contains(body, secret) {
				t.Errorf("an address is in the answer: %s", body)
			}
		}
	}

	// An address that moved to another worker is picked up, and one that a worker reports as IPv4-mapped is IPv4.
	f.set(func() { f.addrs["forge"], f.addrs["bench"] = "192.168.1.77", "::ffff:192.168.1.30" })
	f.s.SampleWorkers(t.Context())
	if got := f.graphed(t, "192.168.1.30:5000"); got != "bench" {
		t.Errorf("after the address moved: %q, want bench", got)
	}
	// A worker that can't be reached keeps its address, so its display keeps its graph.
	f.set(func() { f.addrs["bench"] = "" })
	f.s.SampleWorkers(t.Context())
	if got := f.graphed(t, "192.168.1.30:5000"); got != "bench" {
		t.Errorf("while it can't be reached: %q, want bench", got)
	}
}

// A display gets the theme of the worker it is on, matching the device included, and none where that isn't known or the
// worker's display wasn't set up from Settings.
func TestADisplayGetsTheThemeOfTheWorkerItIsOn(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "forge", "anvil", "bench", "plain")
	f.set(func() {
		f.addrs["forge"] += " 172.17.0.1"
		f.addrs["anvil"] += " 172.17.0.1"
	})
	for alias, theme := range map[string]string{"forge": config.ThemeDark, "anvil": config.ThemeLight, "bench": ""} {
		if err := errors.Join(f.cfg.NoteWallDisplay(alias, "x"), f.cfg.SetWallDisplayTheme(alias, theme)); err != nil {
			t.Fatal(err)
		}
	}
	theme := func(addr string) string {
		t.Helper()
		d, body := f.from(t, addr)
		if (d.Theme == "") == strings.Contains(body, `"theme"`) {
			t.Errorf("from %s: %s", addr, body)
		}
		return d.Theme
	}
	if got := theme("192.168.1.30:5000"); got != "" {
		t.Errorf("before any sample: %q", got)
	}
	f.s.SampleWorkers(t.Context())
	for addr, want := range map[string]string{
		"192.168.1.30:5000": "dark",
		"192.168.1.31:5000": "light",
		"192.168.1.32:5000": "device",
		"192.168.1.33:5000": "", // no wall display from Settings
		"192.168.1.99:5000": "", // a tablet
		"172.17.0.1:5000":   "", // two workers have it
	} {
		if got := theme(addr); got != want {
			t.Errorf("from %s: %q, want %q", addr, got, want)
		}
	}
	if err := f.cfg.SetWallDisplayTheme("forge", config.ThemeLight); err != nil {
		t.Fatal(err)
	}
	if got := theme("192.168.1.30:5000"); got != "light" {
		t.Errorf("once changed: %q", got)
	}
}

// A removed worker's history, addresses and figures go with it: one added under its alias again starts empty.
func TestARemovedWorkersHistoryGoes(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "forge")
	f.s.SampleWorkers(t.Context())
	if got := f.graphed(t, "192.168.1.30:5000"); got != "forge" {
		t.Fatalf("before the removal: %q", got)
	}
	r := httptestRequest("POST", "/api/worker/remove", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Content-Type", "application/json")
	r.Body = ioNopCloser(`{"alias":"forge"}`)
	if rec := serve(f.s, r); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if err := f.cfg.AddWorker(config.Worker{Alias: "forge", SessionsAtOnce: 1}); err != nil {
		t.Fatal(err)
	}
	if d, body := f.from(t, "192.168.1.30:5000"); d.Graph != nil || len(d.Workers) != 1 || d.Workers[0].Figures != nil {
		t.Errorf("a worker added again has the old one's figures: %s", body)
	}
}

// Every ready worker shows its current figures; one that isn't ready shows only its health.
func TestTheSummarysFigures(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "forge", "broken", "dozing")
	f.s.SampleWorkers(t.Context())
	f.set(func() { f.status["broken"], f.status["dozing"] = workers.NotReady, workers.Asleep })
	d, body := f.from(t, "192.168.1.99:5000")
	if w := d.Workers[0]; w.Health != "ok" || w.Figures == nil || w.Figures.CPU == nil || *w.Figures.CPU != 20 || w.Figures.Memory != 10 || w.Figures.Level != "" {
		t.Errorf("a ready worker: %s", body)
	}
	if d.Workers[1].Figures != nil || d.Workers[1].Health != "problem" || d.Workers[2].Figures != nil || d.Workers[2].Health != "ok" {
		t.Errorf("workers that aren't ready: %s", body)
	}
	// One that stops answering has no figures from its last answer.
	f.set(func() { f.addrs["forge"] = "" })
	f.s.SampleWorkers(t.Context())
	if d, body := f.from(t, "192.168.1.99:5000"); d.Workers[0].Figures != nil {
		t.Errorf("after a failed read: %s", body)
	}
}

// With more workers than fit, the one the display is on is among them, the others in the order they had.
func TestTheDisplaysOwnWorkerIsNeverLeftOut(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "a", "b", "c", "own", "bad")
	f.s.SampleWorkers(t.Context())
	f.set(func() { f.status["bad"] = workers.NotReady })
	for addr, want := range map[string]string{"192.168.1.33:5000": "bad a own", "192.168.1.30:5000": "bad a b", "192.168.1.99:5000": "bad a b"} {
		d, _ := f.from(t, addr)
		var got []string
		for _, w := range d.Workers {
			got = append(got, w.Name)
		}
		if strings.Join(got, " ") != want || d.WorkerCount != 5 {
			t.Errorf("from %s: %q of %d, want %q of 5", addr, got, d.WorkerCount, want)
		}
	}
}

// machineSource is this machine's figures; Procs fails the test, as the summary needs no process listing.
type machineSource struct {
	t     *testing.T
	reads int
}

func (m *machineSource) Procs(context.Context) ([]resources.Proc, error) {
	m.t.Error("the summary listed the processes")
	return nil, nil
}

func (m *machineSource) Machine(context.Context) (resources.Reading, error) {
	m.reads++
	return resources.Reading{Ticks: resources.Ticks{Busy: uint64(m.reads) * 25, Total: uint64(m.reads) * 100}, MemoryUsed: 3, MemoryTotal: 4,
		Pressure: resources.PressureWarn}, nil
}

// Reading the summary connects to no worker, and reads only the Mac's own figures: with a placeholder for the CPU until
// the second reading, and the level the console colours them by. The graph stays while Needs you takes the screen over.
func TestTheSummaryConnectsToNoWorker(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "forge", "anvil")
	f.s.Resources = &resources.Sampler{Src: &machineSource{t: t}}
	f.s.SampleWorkers(t.Context())
	before := f.runs
	d, body := f.from(t, "192.168.1.30:5000")
	if d.Mac == nil || d.Mac.CPU != nil || d.Mac.Memory != 75 || d.Mac.Level != "warn" {
		t.Errorf("the Mac's first figures: %s", body)
	}
	if d, body := f.from(t, "192.168.1.30:5000"); d.Mac == nil || d.Mac.CPU == nil || *d.Mac.CPU != 25 || d.Graph == nil {
		t.Errorf("the Mac's next figures: %s", body)
	}
	f.add(t, cfstate.Job{ID: "w", Repo: "acme/widgets", Title: "Waits", Status: cfstate.NeedsYou, Waiting: "x"})
	if d, body := f.from(t, "192.168.1.30:5000"); d.NeedsYouCount != 1 || d.Graph == nil || d.Graph.Worker != "forge" {
		t.Errorf("in a takeover: %s", body)
	}
	if d, body := f.from(t, "192.168.1.99:5000"); d.NeedsYouCount != 1 || d.Graph != nil {
		t.Errorf("in a takeover, on a screen that is no worker's: %s", body)
	}
	if f.runs != before {
		t.Errorf("%d connections to workers", f.runs-before)
	}
}
