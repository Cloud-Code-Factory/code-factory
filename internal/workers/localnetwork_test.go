package workers_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const noRoute = "ssh: connect to host somewhere port 22: No route to host"

// lan is the worker alias, whose SSH host is host, and a monitor of the app's on a Mac.
func lan(t *testing.T, alias, host string) (*fakeSSH, *workers.Monitor) {
	t.Helper()
	f := newFakeSSH(t)
	f.worker(alias, "Linux", "x86_64", 4)
	f.file(alias, "hostname", host)
	return f, &workers.Monitor{SSH: f.ssh(), Reach: &workers.Reach{}, LocalNetworkHint: true}
}

// hints is how many of r's notes are the local network one.
func hints(r workers.Readiness) int {
	n := 0
	for _, note := range r.Notes {
		if note == workers.LocalNetworkNote {
			n++
		}
	}
	return n
}

// A check that finds no route to a worker notes macOS's Local Network permission when the host its alias resolves to is
// on the local network, on a Mac, and for no other error; ssh's message stays as it is.
func TestNoRouteToALocalWorkerIsHintedAt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, alias, host, says, proxy string
		notMac, cloud                  bool
		want                           int
	}{
		{name: "a .local name", alias: "box.example.com", host: "mini.local", want: 1},
		{name: "a .local name, fully qualified", alias: "box.example.com", host: "Mini.Local.", want: 1},
		{name: "a name with no dots", alias: "box.example.com", host: "mini", want: 1},
		{name: "a private IPv4 address", alias: "box.example.com", host: "192.168.1.20", want: 1},
		{name: "a link-local IPv4 address", alias: "box.example.com", host: "169.254.3.4", want: 1},
		{name: "a private IPv6 address", alias: "box.example.com", host: "fd12:3456::1", want: 1},
		{name: "a link-local IPv6 address", alias: "box.example.com", host: "fe80::1%en0", want: 1},
		{name: "a public name with a local alias", alias: "mini", host: "mini.example.com"},
		{name: "a public IPv4 address", alias: "mini", host: "203.0.113.7"},
		{name: "a public IPv6 address", alias: "mini", host: "2001:4860::1"},
		{name: "a cloud worker", alias: "mini", host: "mini.local", cloud: true},
		{name: "a refused connection", alias: "mini", host: "mini.local", says: "ssh: connect to host mini.local port 22: Connection refused"},
		{name: "a timeout", alias: "mini", host: "mini.local", says: "ssh: connect to host mini.local port 22: Operation timed out"},
		{name: "through a jump host", alias: "mini", host: "10.0.0.5", proxy: "proxyjump bastion.example.com"},
		{name: "through a proxy command", alias: "mini", host: "10.0.0.5", proxy: "proxycommand nc %h %p"},
		{name: "a proxy turned off", alias: "mini", host: "10.0.0.5", proxy: "proxycommand none", want: 1},
		{name: "not a Mac, or the CLI", alias: "mini", host: "mini.local", notMac: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, m := lan(t, c.alias, c.host)
			m.LocalNetworkHint = !c.notMac
			m.SSH.Cloud = func(string) bool { return c.cloud }
			if c.says == "" {
				c.says = noRoute
			}
			f.file(c.alias, "unreachable", c.says)
			f.file(c.alias, "proxy", c.proxy)
			checked := m.Check(context.Background(), c.alias)
			last, _ := m.Last(c.alias)
			for when, r := range map[string]workers.Readiness{"check": checked, "last": last} {
				if r.Status != workers.Unreachable || r.Error != "ssh "+c.alias+": "+c.says {
					t.Errorf("%s: %s %q", when, r.Status, r.Error)
				}
				if got := hints(r); got != c.want {
					t.Errorf("%s: %d hints, want %d: %q", when, got, c.want, r.Notes)
				}
			}
		})
	}
}

// A Ready worker that drops off between checks has the hint once, however often it is read and with no ssh started for
// it, for as long as that is ssh's error.
func TestTheLocalNetworkHintComesAndGoesWithTheError(t *testing.T) {
	t.Parallel()
	f, m := lan(t, "box.example.com", "mini.local")
	const alias = "box.example.com"
	if r := m.Check(context.Background(), alias); r.Status != workers.Ready || hints(r) != 0 {
		t.Fatalf("ready: %+v", r)
	}
	calls := len(f.calls())
	m.Reach.Note(alias, workers.UnreachableError{Msg: noRoute})
	for range 3 {
		if r, _ := m.Last(alias); r.Status != workers.Unreachable || r.Error != noRoute || hints(r) != 1 {
			t.Fatalf("dropped off: %+v", r)
		}
	}
	if got := len(f.calls()); got != calls {
		t.Errorf("reading the last check ran ssh %d times", got-calls)
	}
	m.Reach.Note(alias, workers.UnreachableError{Msg: "ssh: Connection refused"})
	if r, _ := m.Last(alias); hints(r) != 0 {
		t.Errorf("another error: %q", r.Notes)
	}
	m.Reach.Note(alias, workers.UnreachableError{Msg: noRoute})
	m.Reach.Note(alias, nil)
	if r, _ := m.Last(alias); r.Status != workers.Ready || hints(r) != 0 {
		t.Errorf("answers again: %+v", r)
	}

	// The same through checks: one that fails, then one that gets through.
	f.file(alias, "unreachable", noRoute)
	m.Check(context.Background(), alias)
	if r := m.Check(context.Background(), alias); hints(r) != 1 {
		t.Errorf("a second failed check: %q", r.Notes)
	}
	if err := os.Remove(filepath.Join(f.dir, alias, "unreachable")); err != nil {
		t.Fatal(err)
	}
	m.Check(context.Background(), alias)
	if r, _ := m.Last(alias); r.Status != workers.Ready || hints(r) != 0 {
		t.Errorf("a check that got through: %+v", r)
	}
}

// A remote device sees neither what ssh said nor the hint drawn from it; any other note stays.
func TestARemoteDeviceGetsNoLocalNetworkHint(t *testing.T) {
	t.Parallel()
	r := workers.Readiness{Status: workers.Unreachable, Error: noRoute, Notes: []string{workers.SpriteNote, workers.LocalNetworkNote}}
	got := r.ForRemote("mini")
	if got.Error != "" || !slices.Equal(got.Notes, []string{workers.SpriteNote}) {
		t.Errorf("a remote device gets %q %q", got.Error, got.Notes)
	}
	if len(r.Notes) != 2 || r.Notes[1] != workers.LocalNetworkNote {
		t.Errorf("the notes here changed: %q", r.Notes)
	}
}
