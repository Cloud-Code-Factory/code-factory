package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Every display gets the one theme, wherever it asks from: on a worker, at an address no worker has, at one that two have,
// and before any worker's address is known. With none chosen it is told to match its device.
func TestEveryDisplayGetsTheOneTheme(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t, "forge", "anvil")
	f.set(func() {
		f.addrs["forge"] += " 172.17.0.1"
		f.addrs["anvil"] += " 172.17.0.1"
	})
	want := func(theme string) {
		t.Helper()
		for _, addr := range []string{"192.168.1.30:5000", "192.168.1.99:5000", "172.17.0.1:5000"} {
			if d, body := f.from(t, addr); d.Theme != theme {
				t.Errorf("from %s, want %q: %s", addr, theme, body)
			}
		}
	}
	want("device")
	f.s.SampleWorkers(t.Context())
	want("device")
	runs := f.runs
	for _, theme := range []string{config.ThemeDark, config.ThemeLight} {
		f.cfg.WallDisplayTheme = theme
		want(theme)
	}
	if f.runs != runs {
		t.Error("it connected to a worker")
	}
}

// The Mac's console sets the theme at once, with nothing to confirm, and the config file keeps it.
func TestTheDisplaysThemeIsSetFromTheConsole(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	want := func(when, shown, kept string) {
		t.Helper()
		if got := rig.get()["displayTheme"]; got != shown {
			t.Errorf("%s: the console has %v, want %s", when, got, shown)
		}
		saved, err := config.Load(rig.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := saved.DisplayTheme(); got != kept {
			t.Errorf("%s: the file has %q, want %q", when, got, kept)
		}
		if _, ok := rig.sw.PendingChange(); ok {
			t.Errorf("%s: waits for a confirmation", when)
		}
	}
	want("not set", "device", "")
	for _, c := range []struct {
		body        string
		code        int
		shown, kept string
	}{
		{`{"theme": "dark"}`, http.StatusOK, "dark", "dark"},
		{`{"theme": "sepia"}`, http.StatusBadRequest, "dark", "dark"},
		{`{}`, http.StatusBadRequest, "dark", "dark"},
		{`{"theme": "light"}`, http.StatusOK, "light", "light"},
		{`{"theme": "device"}`, http.StatusOK, "device", ""},
	} {
		if w := serve(rig.h, rig.post("/api/display-theme", c.body)); w.Code != c.code {
			t.Fatalf("%s: %d %s", c.body, w.Code, w.Body)
		}
		want(c.body, c.shown, c.kept)
	}
}

// Neither a remote device nor a wall display can set the theme, and a remote device isn't told it.
func TestTheDisplaysThemeIsTheMacsAlone(t *testing.T) {
	testharness.Parallel(t)
	f := startFleet(t)
	for who, token := range map[string]string{"a remote device": f.rm.remoteToken, "a wall display": f.token} {
		if w := serve(f.lan, jsonBody(f.rm.as(token, "POST", "/api/display-theme"), `{"theme": "dark"}`)); w.Code != http.StatusForbidden {
			t.Errorf("from %s: %d %s", who, w.Code, w.Body)
		}
	}
	if got := f.cfg.DisplayTheme(); got != "" {
		t.Errorf("it was set to %q", got)
	}
	f.s.RemoteAccess = &server.RemoteSwitch{Cfg: f.cfg, Listener: &server.RemoteListener{Server: f.s, Dir: f.rm.dir}, Pending: &server.PendingRemote{Dir: f.rm.dir}}
	if w := serve(f.lan, f.rm.request("GET", "/api/remote-access")); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "displayTheme") {
		t.Errorf("a remote device is told: %d %s", w.Code, w.Body)
	}
}

// The running program takes the theme from its console, and the wall display's summary has it.
func TestTheProgramGivesDisplaysTheChosenTheme(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{})
	want := func(theme string) {
		t.Helper()
		var d server.Display
		s.GetJSON("/api/display", &d)
		if d.Theme != theme {
			t.Errorf("the summary has %q, want %q", d.Theme, theme)
		}
	}
	want("device")
	if code, b := s.Post("/api/display-theme", `{"theme": "dark"}`); code != http.StatusOK {
		t.Fatalf("dark: %d %s", code, b)
	}
	want("dark")
	if code, b := s.Post("/api/display-theme", `{"theme": "sepia"}`); code != http.StatusBadRequest {
		t.Errorf("sepia: %d %s", code, b)
	}
	want("dark")
}
