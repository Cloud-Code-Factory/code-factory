package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// `code-factory remote relay on` turns the Relay level on in the config file; the running code-factory takes it from
// there (Sync), and a device dialing the relay hostname through the relay gets the console's locked page. `relay off`
// closes the tunnel.
func TestRemoteRelayOnAndOff(t *testing.T) {
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Relay: true, RelayHostname: "alice.relay.test"})
	dir := t.TempDir()
	writeConfig(t, dir, fmt.Sprintf(`{"repos": [], "remote": {"relay": {"cloudAddress": %q}}}`, fake.URL))
	fake.SignInMac(t, dir)
	cfg, err := config.Load(dir + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	s := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))})
	l := &server.RemoteListener{Server: s, Dir: dir, Bind: "127.0.0.1", RelayRoots: fake.CAPool()}
	defer l.Close()
	app := server.RemoteSwitch{Cfg: cfg, Listener: l, Dir: dir}

	code, out, errOut := runRemote(t, dir, "relay", "on")
	if code != 0 {
		t.Fatalf("relay on: %d %s", code, errOut)
	}
	if !strings.Contains(out, "alice.relay.test") {
		t.Errorf("relay on doesn't name the relay link: %s", out)
	}
	app.Sync()
	if l.Level() != config.LevelRelay {
		t.Fatalf("the running code-factory's level is %q (%s)", l.Level(), l.Err())
	}
	resp, err := fake.DeviceClient().Get("https://alice.relay.test/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("a device through the relay: %d %s, want the locked page", resp.StatusCode, body)
	}

	if code, _, errOut := runRemote(t, dir, "relay", "off"); code != 0 {
		t.Fatalf("relay off: %d %s", code, errOut)
	}
	app.Sync()
	if l.Level() != "" {
		t.Errorf("level %q after relay off", l.Level())
	}
	if _, err := fake.DeviceClient().Get("https://alice.relay.test/"); err == nil {
		t.Error("the relay still reaches the Mac")
	}
}

// Turning the Relay level on is refused with Code Factory Cloud's reason while signed out and without the relay, and
// beside the Internet level.
func TestRemoteRelayOnIsRefused(t *testing.T) {
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "bob", ID: 2})
	dir := t.TempDir()
	writeConfig(t, dir, fmt.Sprintf(`{"repos": [], "remote": {"relay": {"cloudAddress": %q}}}`, fake.URL))
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 1 || !strings.Contains(errOut, "isn't signed in") {
		t.Errorf("signed out: %d %s", code, errOut)
	}
	fake.SignInMac(t, dir)
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 1 || !strings.Contains(errOut, "doesn't include the relay") {
		t.Errorf("no relay: %d %s", code, errOut)
	}
	writeConfig(t, dir, fmt.Sprintf(`{"repos": [], "remote": {"relay": {"cloudAddress": %q}, "internet": {"enabled": true, "hostname": "cf.example.net"}}}`, fake.URL))
	fake.SetAccount(testharness.CloudAccount{Login: "bob", ID: 2, Relay: true, RelayHostname: "bob.relay.test"})
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 1 || !strings.Contains(errOut, "alternatives") {
		t.Errorf("beside the Internet level: %d %s", code, errOut)
	}
	if c, _ := config.Load(dir + "/config.json"); c.RemoteAccess().Relay.Enabled {
		t.Error("the config file has the Relay level on")
	}
}

// `code-factory remote status` shows the Relay level's status as the running code-factory keeps it: connected at the
// relay link, down with the reason, and off.
func TestRemoteStatusShowsTheRelay(t *testing.T) {
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Relay: true, RelayHostname: "alice.relay.test"})
	dir := t.TempDir()
	writeConfig(t, dir, fmt.Sprintf(`{"repos": [], "remote": {"relay": {"cloudAddress": %q}}}`, fake.URL))
	fake.SignInMac(t, dir)
	if code, out, errOut := runRemote(t, dir, "status"); code != 0 || !strings.Contains(out, "Remote access is off") {
		t.Errorf("off: %d %q %q", code, out, errOut)
	}
	cfg, err := config.Load(dir + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	s := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))})
	l := &server.RemoteListener{Server: s, Dir: dir, Bind: "127.0.0.1", RelayRoots: fake.CAPool(),
		RelayRetry: 10 * time.Millisecond, RelayRetryMax: 20 * time.Millisecond}
	defer l.Close()
	app := server.RemoteSwitch{Cfg: cfg, Listener: l, Dir: dir}
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 0 {
		t.Fatalf("relay on: %d %s", code, errOut)
	}
	if code, out, errOut := runRemote(t, dir, "status"); code != 0 || !strings.Contains(out, "isn't running") {
		t.Errorf("on in the file, nothing running it: %d %q %q", code, out, errOut)
	}
	app.Sync()
	code, out, errOut := runRemote(t, dir, "status")
	for _, want := range []string{"Relay", "connected", "https://alice.relay.test"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("connected: %d %q %q, without %q", code, out, errOut, want)
		}
	}
	fake.LapseSubscription()
	deadline := time.Now().Add(10 * time.Second)
	for app.RelayStatus().State != server.RelayDown && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	code, out, _ = runRemote(t, dir, "status")
	for _, want := range []string{"down", "lapsed"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("lapsed: %d %q, without %q", code, out, want)
		}
	}
}

// `code-factory cloud sign-out` turns the Relay level off.
func TestCloudSignOutTurnsTheRelayOff(t *testing.T) {
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Relay: true, RelayHostname: "alice.relay.test"})
	dir := t.TempDir()
	writeConfig(t, dir, fmt.Sprintf(`{"repos": [], "remote": {"relay": {"cloudAddress": %q}}}`, fake.URL))
	fake.SignInMac(t, dir)
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 0 {
		t.Fatalf("relay on: %d %s", code, errOut)
	}
	code, out, errOut := runCloud(t, dir, "sign-out")
	if code != 0 || !strings.Contains(out, "Relay level") {
		t.Errorf("sign-out: %d %q %q", code, out, errOut)
	}
	if c, _ := config.Load(dir + "/config.json"); c.RemoteAccess().Relay.Enabled {
		t.Error("the config file still has the Relay level on")
	}
}
