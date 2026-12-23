package server_test

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/relay"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

const relayName = "alice.relay.test"

var relayAccount = testharness.CloudAccount{Login: "alice", ID: 1234, Relay: true, RelayHostname: relayName}

// relayRig is a Mac whose Code Factory Cloud, relay included, is the fake: its loopback console, its remote listener
// and the switch the CLI and the menu bar turn.
type relayRig struct {
	fake  *testharness.Cloud
	dir   string
	path  string
	cfg   *config.Config
	l     *server.RemoteListener
	sw    server.RemoteSwitch
	local *httptest.Server
	srv   *server.Server
	// passkeys are the Mac's passkeys, in its folder: what the menu bar's Passkeys and `code-factory remote approve`
	// change.
	passkeys *passkey.Store
}

// startRelay is a Mac with the config's remote block extra (JSON fields beside relay's cloudAddress; "" none).
func startRelay(t *testing.T, account testharness.CloudAccount, extra string) *relayRig {
	t.Helper()
	return startRelayAt(t, testharness.StartCloud(t, account), extra)
}

// startRelayAt is startRelay with a fake already started: another Mac of the same account.
func startRelayAt(t *testing.T, fake *testharness.Cloud, extra string) *relayRig {
	t.Helper()
	rig := &relayRig{fake: fake, dir: t.TempDir()}
	rig.path = filepath.Join(t.TempDir(), "config.json")
	remote := fmt.Sprintf(`{"relay": {"cloudAddress": %q}%s}`, rig.fake.URL, extra)
	if err := os.WriteFile(rig.path, []byte(`{"repos": [], "remote": `+remote+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	rig.cfg = cfg
	s := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))})
	rig.local = httptest.NewServer(s)
	t.Cleanup(rig.local.Close)
	rig.srv = s
	rig.l = &server.RemoteListener{Server: s, Dir: rig.dir, Bind: "127.0.0.1", RelayRoots: rig.fake.CAPool()}
	t.Cleanup(rig.l.Close)
	rig.passkeys = &passkey.Store{Dir: rig.dir}
	// As main wires them: passkeys at the public level, whichever it is.
	s.InternetHost, s.Passkeys = rig.l.PublicHost, rig.passkeys
	rig.sw = server.RemoteSwitch{Cfg: cfg, Listener: rig.l, Passkeys: rig.passkeys, Dir: rig.dir}
	s.RemoteAccess = &rig.sw
	s.CloudDir = rig.dir
	return rig
}

// device is a device on the Internet opening path on the console at name, through the fake relay, trusting its test
// CA: the status and body it gets, or the error when it gets none.
func (rig *relayRig) device(name, path string, header ...string) (int, string, error) {
	req, err := http.NewRequest(http.MethodGet, "https://"+name+path, nil)
	if err != nil {
		return 0, "", err
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := rig.fake.DeviceClient().Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), nil
}

func (rig *relayRig) consoleUp(t *testing.T, when string) {
	t.Helper()
	resp, err := http.Get(rig.local.URL + "/")
	if err != nil {
		t.Fatalf("%s: the loopback console: %v", when, err)
	}
	resp.Body.Close()
}

func (rig *relayRig) onDisk(t *testing.T) config.Remote {
	t.Helper()
	c, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	return c.RemoteAccess()
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// With the account's relay on, turning the Relay level on makes the console reachable at the relay hostname through
// the relay. While no passkey exists there, a device gets the locked console, and the remote token opens nothing.
func TestRelayLevelReachesTheConsoleThroughTheRelay(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if got := rig.sw.Level(); got != config.LevelRelay {
		t.Errorf("level %q, want %q", got, config.LevelRelay)
	}
	if !rig.onDisk(t).Relay.Enabled {
		t.Error("the config file doesn't have the Relay level on")
	}
	tok, _ := server.ReadRemoteToken(rig.dir)
	for _, p := range []string{"/", "/api/state"} {
		code, _, err := rig.device(relayName, p)
		if err != nil {
			t.Fatalf("GET %s through the relay: %v", p, err)
		}
		if code != http.StatusNotFound {
			t.Errorf("GET %s through the relay: %d, want 404 (locked)", p, code)
		}
		if code, _, _ := rig.device(relayName, p, "Authorization", "Bearer "+string(tok)); code != http.StatusNotFound {
			t.Errorf("GET %s with the remote token: %d, want 404", p, code)
		}
	}
	links, err := rig.sw.Links()
	if err != nil || len(links) != 1 || links[0].URL != "https://"+relayName || links[0].Level != config.LevelRelay {
		t.Errorf("links %+v, %v", links, err)
	}
	rig.consoleUp(t, "with the Relay level on")
}

// A device's connection through the relay takes request after request, as one at the other levels does.
func TestRelayKeepsADevicesConnectionOpen(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	ask := rig.openDevice(t)
	for _, when := range []string{"the first request", "the second", "the third"} {
		ask(when)
	}
}

// Turning the Relay level on is refused, with Code Factory Cloud's reason, while the Mac is signed out and when the
// account lacks the relay; the config file keeps it off.
func TestRelayLevelIsRefusedWithoutTheRelay(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	err := rig.sw.SetRelay(ctx(t), true)
	if err == nil || !cloud.Is(err, cloud.CodeSignedOut) || !strings.Contains(err.Error(), "signed in") {
		t.Errorf("signed out: %v", err)
	}
	if len(rig.fake.Requests()) != 0 {
		t.Errorf("signed out, the Mac called Code Factory Cloud: %+v", rig.fake.Requests())
	}

	rig = startRelay(t, testharness.CloudAccount{Login: "bob", ID: 2}, "")
	rig.fake.SignInMac(t, rig.dir)
	err = rig.sw.SetRelay(ctx(t), true)
	if err == nil || !cloud.Is(err, cloud.CodeNoRelay) || !strings.Contains(err.Error(), "relay") {
		t.Errorf("no relay on the account: %v", err)
	}
	if rig.onDisk(t).Relay.Enabled || rig.sw.Level() != "" {
		t.Error("the Relay level is on")
	}
	if err := rig.sw.SetLevel(config.LevelLANRelay); err == nil || !cloud.Is(err, cloud.CodeNoRelay) {
		t.Errorf("SetLevel(LAN and Relay) without the relay: %v", err)
	}
}

// The Relay level and the Internet level are alternatives.
func TestRelayLevelAndInternetLevelAreRefused(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, `, "internet": {"enabled": true, "hostname": "cf.example.net", "certFile": "/nowhere", "keyFile": "/nowhere"}`)
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err == nil || !strings.Contains(err.Error(), "alternatives") {
		t.Errorf("Relay beside Internet: %v", err)
	}
	if rig.onDisk(t).Relay.Enabled {
		t.Error("the config file has the Relay level on")
	}
}

// The Relay level serves only the relay hostname: the relay routes no other name to the Mac, and were it to, the Mac
// refuses it itself.
func TestRelayLevelRefusesOtherNames(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if code, _, err := rig.device("bob.relay.test", "/"); err == nil {
		t.Errorf("another name through the relay: %d", code)
	}
	rig.fake.RouteAnyName()
	if code, _, err := rig.device("bob.relay.test", "/"); err == nil {
		t.Errorf("another name routed to the Mac: %d", code)
	}
	conn, err := rig.fake.DialDevice("bob.relay.test", &tls.Config{InsecureSkipVerify: true})
	if err == nil {
		conn.Close()
		t.Error("the Mac finished a handshake for another name")
	}
	if code, _, err := rig.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("the relay hostname: %d, %v", code, err)
	}
}

// The Mac makes its relay key once, owner-only, and sends only a certificate request: the key is in no request the
// fake gets.
func TestRelayKeyNeverLeavesTheMac(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(rig.dir, relay.KeyFile)
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("the relay key's mode is %v", fi.Mode().Perm())
	}
	keyPEM, _ := os.ReadFile(keyPath)
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		t.Fatal("the relay key isn't PEM")
	}
	der := base64.StdEncoding.EncodeToString(block.Bytes)
	var csrs int
	for _, req := range rig.fake.Requests() {
		if strings.Contains(req.Body, "PRIVATE KEY") || strings.Contains(req.Body, der[:40]) {
			t.Errorf("%s %s carried the relay key", req.Method, req.Path)
		}
		if strings.Contains(req.Body, "CERTIFICATE REQUEST") {
			csrs++
		}
	}
	if csrs != 1 {
		t.Errorf("%d certificate requests, want 1", csrs)
	}

	// Off and on again: the same key, and the certificate it has, so no new request.
	if err := rig.sw.SetRelay(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(keyPath); string(again) != string(keyPEM) {
		t.Error("the relay key was made again")
	}
	n := 0
	for _, req := range rig.fake.Requests() {
		if req.Path == "/api/v1/relay/certificate" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d certificate requests after turning it on again, want 1", n)
	}
}

// A certificate whose names aren't the relay hostname alone is refused: the Relay level doesn't start.
func TestRelayLevelRefusesACertificateForAnotherName(t *testing.T) {
	testharness.Parallel(t)
	for name, names := range map[string][]string{
		"another name":     {"mallory.relay.test"},
		"an extra name":    {relayName, "mallory.relay.test"},
		"a wildcard alone": {"*.relay.test"},
	} {
		rig := startRelay(t, relayAccount, "")
		rig.fake.SignInMac(t, rig.dir)
		rig.fake.SignCertificateFor(names...)
		err := rig.sw.SetRelay(ctx(t), true)
		if err == nil || !strings.Contains(err.Error(), "certificate") {
			t.Errorf("%s: %v", name, err)
		}
		if rig.sw.Level() != "" || rig.fake.Tunnels() != 0 {
			t.Errorf("%s: level %q, %d tunnels", name, rig.sw.Level(), rig.fake.Tunnels())
		}
		if _, err := os.Stat(filepath.Join(rig.dir, relay.CertFile)); err == nil {
			t.Errorf("%s: the certificate was kept", name)
		}
	}
}

// ownTmux is a tmux server of the test's own, on its own socket, ended with the test.
func ownTmux(t *testing.T) *tmux.Tmux {
	t.Helper()
	testenv.RequireTmux(t)
	tm := &tmux.Tmux{Bin: "tmux", Socket: fmt.Sprintf("cf-relay-test-%d-%d", os.Getpid(), time.Now().UnixNano())}
	t.Cleanup(func() { _, _ = tm.Run(context.Background(), "kill-server") })
	return tm
}

// runningJob gives the rig's jobs a tmux server of their own with one job's window running in it, and returns whether
// that window still runs.
func (rig *relayRig) runningJob(t *testing.T) func() bool {
	t.Helper()
	tm := ownTmux(t)
	if _, err := tm.Run(ctx(t), "new-session", "-d", "-s", "jobs", "-n", "acme-widgets-3", "sleep 600"); err != nil {
		t.Fatal(err)
	}
	store, err := cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	rig.srv.Jobs = &jobs.Manager{Cfg: rig.cfg, Store: store, Tmux: tm}
	return func() bool {
		out, err := tm.Run(ctx(t), "list-windows", "-t", "jobs", "-F", "#{window_name}")
		return err == nil && strings.Contains(out, "acme-widgets-3")
	}
}

// Turning the Relay level off closes the tunnel: the relay reaches the Mac no more, while the loopback console, the
// LAN level and running jobs carry on.
func TestTurningTheRelayLevelOffClosesTheTunnel(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	rig := startRelay(t, relayAccount, fmt.Sprintf(`, "lan": {"enabled": true, "port": %d}`, port))
	jobRuns := rig.runningJob(t)
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.l.Apply(rig.cfg.RemoteAccess()); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if rig.sw.Level() != config.LevelLANRelay || rig.fake.Tunnels() != 1 {
		t.Fatalf("level %q, %d tunnels", rig.sw.Level(), rig.fake.Tunnels())
	}
	if err := rig.sw.SetRelay(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	if rig.sw.Level() != config.LevelLAN {
		t.Errorf("level %q after Relay off", rig.sw.Level())
	}
	deadline := time.Now().Add(5 * time.Second)
	for rig.fake.Tunnels() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := rig.fake.Tunnels(); n != 0 {
		t.Errorf("%d tunnels after Relay off", n)
	}
	if code, _, err := rig.device(relayName, "/"); err == nil {
		t.Errorf("through the relay after Relay off: %d", code)
	}
	if !listening(port) {
		t.Error("the LAN level stopped")
	}
	if !jobRuns() {
		t.Error("the running job's window went with the Relay level")
	}
	rig.consoleUp(t, "after Relay off")
}

// A change to the Internet section alone (whether it trusts X-Forwarded-For, say) is no change to the Relay level,
// which never trusts it: the relay tunnel stays up, and no new one is asked for.
func TestAnInternetSettingChangeLeavesTheRelayUp(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if rig.fake.Tunnels() != 1 {
		t.Fatalf("%d tunnels", rig.fake.Tunnels())
	}
	asked := tunnelRequests(rig.fake)
	next := rig.cfg.RemoteAccess()
	next.Internet.TrustForwardedFor = !next.Internet.TrustForwardedFor
	next.Internet.Hostname = "cf.example.net"
	if err := rig.l.Apply(next); err != nil {
		t.Fatal(err)
	}
	if n := tunnelRequests(rig.fake); n != asked {
		t.Errorf("%d tunnel credentials asked for after an Internet setting changed, want %d", n, asked)
	}
	if n := rig.fake.Tunnels(); n != 1 {
		t.Errorf("%d tunnels after an Internet setting changed", n)
	}
	if code, _, err := rig.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("through the relay after an Internet setting changed: %d, %v", code, err)
	}
}

// The Relay level opens no port on the Mac: the Mac dials the relay. (Not parallel: it counts every port the remote
// listener opens.)
func TestRelayLevelOpensNoPort(t *testing.T) {
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	listens, restore := server.CountListens()
	defer restore()
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if code, _, err := rig.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Fatalf("through the relay: %d, %v", code, err)
	}
	if n := listens(); n != 0 {
		t.Errorf("the Relay level opened %d ports", n)
	}
}

// Narrowing LAN + Relay to Relay asks Code Factory Cloud nothing first, so it works in an outage: the LAN level stops,
// the config file keeps the Relay level alone, and the relay tunnel, whose config didn't change, stays open, so devices
// still get through the relay.
func TestNarrowingToTheRelayLevelWorksInACloudOutage(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	rig := startRelay(t, relayAccount, fmt.Sprintf(`, "lan": {"enabled": true, "port": %d}`, port))
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.l.Apply(rig.cfg.RemoteAccess()); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if rig.sw.Level() != config.LevelLANRelay {
		t.Fatalf("level %q", rig.sw.Level())
	}
	rig.fake.GoDown()
	if err := rig.sw.SetLevel(config.LevelRelay); err != nil {
		t.Errorf("narrowing to Relay in an outage: %v", err)
	}
	if rig.sw.Level() != config.LevelRelay {
		t.Errorf("level %q after narrowing to Relay", rig.sw.Level())
	}
	if code, _, err := rig.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("through the relay after narrowing to Relay: %d, %v", code, err)
	}
	if got := rig.onDisk(t); got.LAN.Enabled || !got.Relay.Enabled {
		t.Errorf("the config file after narrowing to Relay: %+v", got)
	}
	if listening(port) {
		t.Error("the LAN level still listens after narrowing to Relay")
	}
	rig.consoleUp(t, "after narrowing to Relay")
}

// Close ends a Relay level's start that Retry is waiting on Code Factory Cloud for, rather than wait it out.
func TestCloseEndsARelayStartRetryWaitsOn(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	rig.l.RelayRetry, rig.l.RelayRetryMax = time.Millisecond, time.Millisecond
	r := rig.cfg.RemoteAccess()
	r.Relay.Enabled = true
	rig.fake.GoDown()
	if err := rig.l.Apply(r); err == nil {
		t.Fatal("the Relay level started with Code Factory Cloud down")
	}
	rig.fake.Hang()
	asked := len(rig.fake.Requests())
	time.Sleep(10 * time.Millisecond) // past the relay's backoff
	retried := make(chan struct{})
	go func() {
		rig.l.Retry()
		close(retried)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(rig.fake.Requests()) == asked && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(rig.fake.Requests()) == asked {
		t.Fatal("Retry didn't ask Code Factory Cloud")
	}
	closed := make(chan struct{})
	go func() {
		rig.l.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited on the Relay level's start")
	}
	<-retried
}

// Close ends a Relay level's start even when it comes between Retry taking its turn and Retry starting the level:
// Retry's start then begins already ended, rather than wait on Code Factory Cloud for the whole setup timeout.
func TestCloseEndsARelayStartRetryBeginsAsCloseComes(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	rig.fake.SignInMac(t, rig.dir)
	rig.l.RelayRetry, rig.l.RelayRetryMax = time.Millisecond, time.Millisecond
	r := rig.cfg.RemoteAccess()
	r.Relay.Enabled = true
	rig.fake.GoDown()
	if err := rig.l.Apply(r); err == nil {
		t.Fatal("the Relay level started with Code Factory Cloud down")
	}
	rig.fake.Hang()
	time.Sleep(10 * time.Millisecond) // past the relay's backoff
	entered, proceed := make(chan struct{}), make(chan struct{})
	server.OnRetryTurn(rig.l, func() {
		close(entered)
		<-proceed
	})
	retried := make(chan struct{})
	go func() {
		rig.l.Retry()
		close(retried)
	}()
	<-entered
	closed := make(chan struct{})
	go func() {
		rig.l.Close()
		close(closed)
	}()
	time.Sleep(50 * time.Millisecond) // Close has asked to end what runs, and waits for Retry's turn
	close(proceed)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited on the Relay level's start")
	}
	<-retried
}
