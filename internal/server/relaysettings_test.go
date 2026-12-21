package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The Relay level in the menu bar and the console: the menu offers it once the Mac is signed in, the Mac's
// console proposes it as a pending remote change, a remote device can do neither, and Remote access settings show its
// link and QR code.

// propose is POST /api/remote-access from the Mac's console, with level.
func (rig *relayRig) propose(t *testing.T, level string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptestRequest(http.MethodPost, "/api/remote-access", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	r.Header.Set("Content-Type", "application/json")
	r.Body = ioNopCloser(settingsBody(level, "", 0, false))
	return serve(rig.srv, r)
}

// withPending gives the rig's switch a slot for a pending remote change, as main wires it.
func (rig *relayRig) withPending() {
	rig.sw.Pending = &server.PendingRemote{Dir: rig.dir}
}

// The menu bar offers the Relay levels once the Mac is signed in to Code Factory Cloud, and asks Code Factory Cloud
// nothing to know it; signed out, it offers neither.
func TestTheMenuOffersTheRelayLevelOnceSignedIn(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	if got := rig.sw.Levels(); slices.Contains(got, config.LevelRelay) || slices.Contains(got, config.LevelLANRelay) {
		t.Errorf("signed out, the menu offers %q", got)
	}
	rig.fake.SignInMac(t, rig.dir)
	before := len(rig.fake.Requests())
	if got := rig.sw.Levels(); !slices.Contains(got, config.LevelRelay) || !slices.Contains(got, config.LevelLANRelay) {
		t.Errorf("signed in, the menu offers %q", got)
	}
	if n := len(rig.fake.Requests()); n != before {
		t.Errorf("offering the levels called Code Factory Cloud %d times", n-before)
	}
}

// From the menu bar, the Relay level turns on and off, and its link is the relay hostname's, to copy.
func TestTheMenuTurnsTheRelayLevel(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	if err := rig.sw.SetLevel(config.LevelRelay); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	if rig.sw.Level() != config.LevelRelay {
		t.Errorf("level %q", rig.sw.Level())
	}
	links, err := rig.sw.Links()
	if err != nil || len(links) != 1 || links[0].Level != config.LevelRelay || links[0].URL != "https://"+relayName {
		t.Errorf("links %+v, %v", links, err)
	}
	if line := rig.sw.RelayStatus().Line(); !strings.Contains(line, "connected") || !strings.Contains(line, "https://"+relayName) {
		t.Errorf("status line %q", line)
	}
	if err := rig.sw.SetLevel(config.LevelOff); err != nil {
		t.Fatal(err)
	}
	if rig.sw.Level() != "" || rig.onDisk(t).Relay.Enabled || rig.sw.RelayStatus().Line() != "" {
		t.Errorf("off: level %q, status %+v", rig.sw.Level(), rig.sw.RelayStatus())
	}
	rig.consoleUp(t, "with the Relay level off")
}

// The Mac's console proposes the Relay level: it waits as a pending remote change, and once the Mac confirms it the
// relay connects. Proposing it is refused, with Code Factory Cloud's reason, while the Mac is signed out or the
// account lacks the relay.
func TestTheConsoleProposesTheRelayLevel(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	rig.withPending()
	w := rig.propose(t, config.LevelRelay)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"applied":false`) {
		t.Fatalf("propose: %d %s", w.Code, w.Body)
	}
	if rig.onDisk(t).Relay.Enabled || rig.sw.Level() != "" {
		t.Fatal("the proposal turned the Relay level on")
	}
	ch, ok := rig.sw.PendingChange()
	if !ok || !strings.Contains(ch.Describe(), "Level: Off → Relay") {
		t.Fatalf("pending %v:\n%s", ok, ch.Describe())
	}
	if err := rig.sw.Confirm(ch.ID); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "confirmed", relayIs(server.RelayConnected))
	if !rig.onDisk(t).Relay.Enabled {
		t.Error("confirmed, the config file has the Relay level off")
	}
}

func TestTheConsoleCantProposeTheRelayLevelWithoutTheRelay(t *testing.T) {
	testharness.Parallel(t)
	for name, signIn := range map[string]bool{"remoteRelaySignedOut": false, "remoteRelayNoRelay": true} {
		rig := startRelay(t, testharness.CloudAccount{Login: "bob", ID: 2}, "")
		rig.withPending()
		if signIn {
			rig.fake.SignInMac(t, rig.dir)
		}
		w := rig.propose(t, config.LevelLANRelay)
		want := "isn't signed in"
		if signIn {
			want = "doesn't include the relay"
		}
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		refusals.Check(t, name, w.Code, w.Body.Bytes())
		if _, ok := rig.sw.PendingChange(); ok {
			t.Errorf("%s: a change waits", name)
		}
	}
}

// A change proposed while the account had the relay, confirmed after it lost it, is refused with the reason, and the
// Relay level stays off.
func TestConfirmingTheRelayLevelChecksTheAccount(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	rig.withPending()
	if w := rig.propose(t, config.LevelRelay); w.Code != http.StatusOK {
		t.Fatalf("propose: %d %s", w.Code, w.Body)
	}
	ch, _ := rig.sw.PendingChange()
	rig.fake.SetAccount(testharness.CloudAccount{Login: "alice", ID: 1234})
	if err := rig.sw.Confirm(ch.ID); err == nil || !cloud.Is(err, cloud.CodeNoRelay) {
		t.Errorf("confirm without the relay: %v", err)
	}
	if rig.onDisk(t).Relay.Enabled {
		t.Error("the Relay level is on")
	}
}

// A remote device can neither turn the Relay level on nor propose it: the console's API refuses it, nothing waits,
// and Code Factory Cloud is never asked.
func TestARemoteDeviceCantProposeTheRelayLevel(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	fake := testharness.StartCloud(t, relayAccount)
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"repos": [], "remote": {"lan": {"enabled": true}, "relay": {"cloudAddress": %q}}}`,
		fake.URL)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	fake.SignInMac(t, rm.dir)
	pend := &server.PendingRemote{Dir: rm.dir}
	rm.server.RemoteAccess = &server.RemoteSwitch{Cfg: cfg, Listener: &server.RemoteListener{Server: rm.server, Dir: rm.dir},
		Pending: pend, Dir: rm.dir}
	before := len(fake.Requests())
	for _, level := range []string{config.LevelRelay, config.LevelLANRelay} {
		r := rm.request(http.MethodPost, "/api/remote-access")
		r.Header.Set("Content-Type", "application/json")
		r.Body = ioNopCloser(settingsBody(level, "", 0, false))
		if w := serve(rm.lan, r); w.Code == http.StatusOK {
			t.Errorf("a remote device proposed %s: %d %s", level, w.Code, w.Body)
		}
	}
	if _, ok := pend.Get(); ok {
		t.Error("a change waits")
	}
	if again, _ := config.Load(path); again.RemoteAccess().Relay.Enabled {
		t.Error("the Relay level is on")
	}
	if n := len(fake.Requests()); n != before {
		t.Errorf("Code Factory Cloud was asked %d times", n-before)
	}
}

// Remote access settings carry the relay link's QR code while the Relay level serves its hostname, and none while it
// is off.
func TestRemoteAccessSettingsShowTheRelayQRCode(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	if got := rig.remoteAccess(t); got.RelayQR != "" {
		t.Error("off: a QR code")
	}
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	got := rig.remoteAccess(t)
	if !strings.HasPrefix(got.RelayQR, "<svg") || got.Relay.Hostname != relayName {
		t.Errorf("on: relay %+v, QR %.40q", got.Relay, got.RelayQR)
	}
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"relayQr"`) {
		t.Errorf("the JSON has no relayQr: %.200s", b)
	}
}
