package server_test

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The Relay level keeps working without the operator: it reconnects, renews its certificate, and says plainly
// when it can't, in one status.

// quickRelay is a Mac with the Relay level on whose reconnecting and checks take milliseconds, not minutes.
func quickRelay(t *testing.T, extra string) *relayRig {
	t.Helper()
	rig := startRelay(t, relayAccount, extra)
	rig.l.RelayRetry, rig.l.RelayRetryMax, rig.l.RelayCheck = 10*time.Millisecond, 50*time.Millisecond, 20*time.Millisecond
	rig.fake.SignInMac(t, rig.dir)
	return rig
}

// waitRelay waits for the Relay level's status to satisfy ok, failing with the last one seen.
func (rig *relayRig) waitRelay(t *testing.T, what string, ok func(server.RelayStatus) bool) server.RelayStatus {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := rig.sw.RelayStatus()
		if ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: the Relay level's status is %+v", what, st)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func relayIs(s string) func(server.RelayStatus) bool {
	return func(st server.RelayStatus) bool { return st.State == s }
}

// The fake drops the tunnel, and while the relay won't take it back the status says reconnecting, with the last
// error; once it does, connected, and a device gets through again.
func TestRelayReconnectsAfterTheTunnelDrops(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	st := rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	if st.Hostname != relayName || st.Error != "" {
		t.Errorf("connected: %+v", st)
	}

	rig.fake.RefuseTunnel(cloud.CodeRateLimited)
	rig.fake.DropTunnel()
	st = rig.waitRelay(t, "the tunnel dropped", func(st server.RelayStatus) bool {
		return st.State == server.RelayReconnecting && strings.Contains(st.Error, "refused")
	})
	if rig.sw.Level() != config.LevelRelay {
		t.Errorf("reconnecting, the level is %q", rig.sw.Level())
	}
	rig.consoleUp(t, "while reconnecting")

	rig.fake.RefuseTunnel("")
	rig.waitRelay(t, "the relay takes the tunnel again", relayIs(server.RelayConnected))
	if code, _, err := rig.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("a device after reconnecting: %d, %v", code, err)
	}
}

// An expired tunnel token is replaced without the operator doing anything: the Mac asks for new tunnel credentials.
func TestRelayReplacesAnExpiredTunnelToken(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	rig.fake.ExpireTunnelTokens()
	rig.fake.DropTunnel()
	deadline := time.Now().Add(10 * time.Second)
	for tunnelRequests(rig.fake) < 2 || rig.fake.Tunnels() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("%d tunnel credentials asked for, %d tunnels; status %+v", tunnelRequests(rig.fake), rig.fake.Tunnels(), rig.sw.RelayStatus())
		}
		time.Sleep(10 * time.Millisecond)
	}
	rig.waitRelay(t, "a new token", relayIs(server.RelayConnected))
	if code, _, err := rig.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("a device after the new token: %d, %v", code, err)
	}
}

func tunnelRequests(fake *testharness.Cloud) int {
	n := 0
	for _, r := range fake.Requests() {
		if r.Path == "/api/v1/relay/tunnel" {
			n++
		}
	}
	return n
}

// With the clock moved to within 30 days of the certificate's expiry, the Mac renews it while the level runs, and
// devices get the new one.
func TestRelayRenewsTheCertificate(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	var ahead atomic.Int64
	clock := func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
	rig.l.Now = clock
	rig.fake.SetClock(clock)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	first := deviceLeaf(t, rig)

	ahead.Store(int64(70 * 24 * time.Hour))
	deadline := time.Now().Add(10 * time.Second)
	for {
		leaf := deviceLeaf(t, rig)
		if !leaf.NotAfter.Equal(first.NotAfter) {
			if !leaf.NotAfter.After(first.NotAfter) {
				t.Errorf("the new certificate expires %s, before the old one's %s", leaf.NotAfter, first.NotAfter)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the certificate was never renewed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := certificateRequests(rig.fake); n != 2 {
		t.Errorf("%d certificate requests, want 2", n)
	}
	if st := rig.sw.RelayStatus(); st.State != server.RelayConnected {
		t.Errorf("after renewing: %+v", st)
	}
}

func deviceLeaf(t *testing.T, rig *relayRig) *x509.Certificate {
	t.Helper()
	conn, err := rig.fake.DialDevice(relayName, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates[0]
}

func certificateRequests(fake *testharness.Cloud) int {
	n := 0
	for _, r := range fake.Requests() {
		if r.Path == "/api/v1/relay/certificate" {
			n++
		}
	}
	return n
}

// The relay hostname changes: the Mac asks for a certificate for the new one, and serves it there.
func TestRelayFollowsAHostnameChange(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	rig.fake.SetAccount(testharness.CloudAccount{Login: "alice", ID: 1234, Relay: true, RelayHostname: "alice2.relay.test"})
	rig.waitRelay(t, "the new hostname", func(st server.RelayStatus) bool {
		return st.State == server.RelayConnected && st.Hostname == "alice2.relay.test"
	})
	if code, _, err := rig.device("alice2.relay.test", "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("a device at the new hostname: %d, %v", code, err)
	}
	links, _ := rig.sw.Links()
	if len(links) != 1 || links[0].URL != "https://alice2.relay.test" {
		t.Errorf("links %+v", links)
	}
}

// The fake lapses the subscription, or switches the hostname off: the status says down, with that reason, and the
// LAN level and the loopback console carry on.
func TestRelayDownSaysWhy(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct {
		code string
		do   func(*testharness.Cloud)
	}{
		{cloud.CodeLapsed, (*testharness.Cloud).LapseSubscription},
		{cloud.CodeHostnameOff, (*testharness.Cloud).SwitchHostnameOff},
	} {
		port := freePort(t)
		rig := quickRelay(t, fmt.Sprintf(`, "lan": {"enabled": true, "port": %d}`, port))
		if err := rig.l.Apply(rig.cfg.RemoteAccess()); err != nil {
			t.Fatal(err)
		}
		if err := rig.sw.SetRelay(ctx(t), true); err != nil {
			t.Fatal(err)
		}
		rig.waitRelay(t, c.code+": on", relayIs(server.RelayConnected))
		c.do(rig.fake)
		st := rig.waitRelay(t, c.code, relayIs(server.RelayDown))
		if st.Code != c.code || st.Error == "" {
			t.Errorf("%s: %+v", c.code, st)
		}
		if !listening(port) {
			t.Errorf("%s: the LAN level stopped", c.code)
		}
		if rig.sw.Level() != config.LevelLANRelay {
			t.Errorf("%s: level %q", c.code, rig.sw.Level())
		}
		rig.consoleUp(t, c.code)
	}
}

// After the Mac wakes from sleep it tries the relay at once, whatever the backoff had it wait for.
func TestRelayReconnectsOnWake(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	rig.l.RelayRetry, rig.l.RelayRetryMax = time.Hour, time.Hour
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	rig.fake.DropTunnel()
	rig.waitRelay(t, "dropped", relayIs(server.RelayReconnecting))
	time.Sleep(50 * time.Millisecond)
	if st := rig.sw.RelayStatus(); st.State != server.RelayReconnecting {
		t.Fatalf("before waking: %+v", st)
	}
	rig.l.Wake()
	rig.waitRelay(t, "woken", relayIs(server.RelayConnected))
}

// The status is off while the Relay level is, and the console's Remote access settings carry it.
func TestRelayStatusInRemoteAccessSettings(t *testing.T) {
	testharness.Parallel(t)
	rig := quickRelay(t, "")
	if st := rig.sw.RelayStatus(); st.State != "" {
		t.Errorf("off: %+v", st)
	}
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	if got := rig.remoteAccess(t); got.Relay.State != server.RelayConnected || got.Relay.Hostname != relayName {
		t.Errorf("GET /api/remote-access: relay %+v", got.Relay)
	}
	rig.fake.LapseSubscription()
	rig.waitRelay(t, "lapsed", relayIs(server.RelayDown))
	if got := rig.remoteAccess(t); got.Relay.State != server.RelayDown || got.Relay.Code != cloud.CodeLapsed || got.Relay.Error == "" {
		t.Errorf("GET /api/remote-access, lapsed: relay %+v", got.Relay)
	}
	if err := rig.sw.SetRelay(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	if st := rig.sw.RelayStatus(); st.State != "" {
		t.Errorf("turned off: %+v", st)
	}
	if got := rig.remoteAccess(t); got.Relay.State != "" {
		t.Errorf("GET /api/remote-access, off: relay %+v", got.Relay)
	}
}

// remoteAccess is GET /api/remote-access on the Mac's console.
func (rig *relayRig) remoteAccess(t *testing.T) server.RemoteAccess {
	t.Helper()
	r := httptestRequest(http.MethodGet, "/api/remote-access", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	w := serve(rig.srv, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/remote-access: %d %s", w.Code, w.Body)
	}
	var v server.RemoteAccess
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Signing out of Code Factory Cloud from the Mac's console turns the Relay level off: in the config file and in the
// remote listener, the LAN level and the loopback console carrying on.
func TestSigningOutTurnsTheRelayLevelOff(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	rig := quickRelay(t, fmt.Sprintf(`, "lan": {"enabled": true, "port": %d}`, port))
	if err := rig.l.Apply(rig.cfg.RemoteAccess()); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	rig.waitRelay(t, "on", relayIs(server.RelayConnected))
	r := httptestRequest(http.MethodPost, "/api/cloud/sign-out", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	if w := serve(rig.srv, r); w.Code != http.StatusOK {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	if rig.onDisk(t).Relay.Enabled {
		t.Error("the config file still has the Relay level on")
	}
	if rig.sw.Level() != config.LevelLAN {
		t.Errorf("level %q after signing out", rig.sw.Level())
	}
	if st := rig.sw.RelayStatus(); st.State != "" {
		t.Errorf("status after signing out: %+v", st)
	}
	if !listening(port) {
		t.Error("the LAN level stopped")
	}
	rig.consoleUp(t, "after signing out")
}
