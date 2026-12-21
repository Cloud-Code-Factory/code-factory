package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// settingsRig is a server with a config file, its remote listener and its RemoteSwitch, as main wires them: the
// console's Remote access section (ADR 0006).
type settingsRig struct {
	path     string
	dir      string
	local    string
	h        *server.Server
	l        *server.RemoteListener
	sw       *server.RemoteSwitch
	lanPort  int
	now      time.Time
	passkeys *passkey.Store
}

func startSettings(t *testing.T, remote string) *settingsRig {
	t.Helper()
	rig := &settingsRig{dir: t.TempDir(), local: strings.Repeat("a", 64), lanPort: freePort(t),
		now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	rig.path = filepath.Join(t.TempDir(), "config.json")
	remote = strings.ReplaceAll(remote, "LANPORT", fmt.Sprint(rig.lanPort))
	if err := os.WriteFile(rig.path, []byte(`{"repos": [], "remote": `+remote+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return rig.now }
	rig.h = server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.local)})
	rig.l = &server.RemoteListener{Server: rig.h, Dir: rig.dir, Bind: "127.0.0.1"}
	t.Cleanup(rig.l.Close)
	rig.passkeys = &passkey.Store{Dir: rig.dir, Now: clock}
	rig.sw = &server.RemoteSwitch{Cfg: cfg, Listener: rig.l, Passkeys: rig.passkeys,
		Pending: &server.PendingRemote{Dir: rig.dir, Now: clock}}
	rig.h.RemoteAccess = rig.sw
	if err := rig.l.Apply(cfg.RemoteAccess()); err != nil {
		t.Fatal(err)
	}
	return rig
}

// post is a request from the Mac's console (the page, with the local token): what a compromised tab can send.
func (rig *settingsRig) post(path, body string) *http.Request {
	r := httptestRequest("POST", path, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+rig.local)
	r.Header.Set("Content-Type", "application/json")
	r.Body = ioNopCloser(body)
	return r
}

func (rig *settingsRig) get() map[string]any {
	r := httptestRequest("GET", "/api/remote-access", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+rig.local)
	w := serve(rig.h, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func (rig *settingsRig) file(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func settingsBody(level, hostname string, port int, terminal bool) string {
	return fmt.Sprintf(`{"level": %q, "hostname": %q, "port": %d, "certFile": "", "keyFile": "", "allowTerminal": %v}`,
		level, hostname, port, terminal)
}

// Saving a hostname on the loopback console leaves config.json as it was until the Mac confirms it; confirming
// writes it, turns on LAN + Internet the first time, and starts the Internet listener without a restart.
func TestConsoleProposesAHostnameAndTheMachineConfirmsIt(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	before := rig.file(t)
	inetPort := freePort(t)
	w := serve(rig.h, rig.post("/api/remote-access", settingsBody("", "cf.example.net", inetPort, false)))
	if w.Code != http.StatusOK {
		t.Fatalf("propose: %d %s", w.Code, w.Body)
	}
	if rig.file(t) != before {
		t.Fatalf("the proposal changed the config file:\n%s", rig.file(t))
	}
	ch, ok := rig.sw.PendingChange()
	if !ok || !ch.FirstSetup {
		t.Fatalf("pending: %v %+v", ok, ch)
	}
	if !strings.Contains(ch.Describe(), "cf.example.net") || !strings.Contains(ch.Describe(), "This turns on LAN + Internet") {
		t.Errorf("describe:\n%s", ch.Describe())
	}
	if p, _ := rig.get()["pending"].(map[string]any); p == nil || p["id"] != ch.ID {
		t.Errorf("the console doesn't show the pending change: %v", rig.get())
	}
	if err := rig.sw.Confirm(ch.ID); err != nil {
		t.Fatal(err)
	}
	again, _ := config.Load(rig.path)
	if r := again.RemoteAccess(); r.Internet.Hostname != "cf.example.net" || r.Level() != config.LevelLANInternet ||
		r.Internet.Port != inetPort {
		t.Errorf("after confirming: %+v", r)
	}
	if rig.l.InternetHost() == "" || !listening(inetPort) || !listening(rig.lanPort) {
		t.Errorf("the listeners: internet %q, %v, lan %v", rig.l.InternetHost(), listening(inetPort), listening(rig.lanPort))
	}
	if _, ok := rig.sw.PendingChange(); ok {
		t.Error("the confirmed change still waits")
	}
}

// A request from the page, forged or not, to any path, can never apply a change that widens access: the config file
// and the listener stay as they were, whatever it sends.
func TestThePageCanNeverApplyAWideningChange(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}, "internet": {"hostname": "cf.example.net", "port": 8443}}`)
	before := rig.file(t)
	widening := []string{
		settingsBody(config.LevelLAN, "cf.example.net", 8443, false),
		settingsBody(config.LevelLANInternet, "cf.example.net", 8443, false),
		settingsBody(config.LevelInternet, "cf.example.net", 8443, false),
		settingsBody("", "cf.example.net", 8443, true),
		settingsBody("", "evil.example.net", 8443, false),
		settingsBody("", "cf.example.net", 9443, false),
		`{"level": "LAN", "hostname": "cf.example.net", "port": 8443, "allowTerminal": true, "confirm": true}`,
		`{"level": "LAN", "hostname": "cf.example.net", "port": 8443, "allowTerminal": true, "id": "x", "confirmed": true}`,
	}
	for _, body := range widening {
		serve(rig.h, rig.post("/api/remote-access", body))
		if ch, ok := rig.sw.PendingChange(); ok {
			for _, path := range []string{"/api/remote-access/confirm", "/api/remote-access/apply", "/api/remote-access/pending",
				"/api/remote-access?confirm=" + ch.ID, "/api/remote/confirm"} {
				serve(rig.h, rig.post(path, fmt.Sprintf(`{"id": %q}`, ch.ID)))
			}
		}
		if rig.file(t) != before {
			t.Fatalf("%s changed the config file:\n%s", body, rig.file(t))
		}
		if rig.l.Level() != "" || listening(rig.lanPort) {
			t.Fatalf("%s turned the listener on: %q", body, rig.l.Level())
		}
	}
}

// Switching Off, lowering the level and switching the live terminal off apply at once, with nothing to confirm.
func TestNarrowingChangesApplyAtOnce(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}, "allowTerminal": true}`)
	if rig.l.Level() != config.LevelLAN {
		t.Fatalf("level %q", rig.l.Level())
	}
	w := serve(rig.h, rig.post("/api/remote-access", settingsBody(config.LevelLAN, "", 443, false)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"applied":true`) {
		t.Fatalf("terminal off: %d %s", w.Code, w.Body)
	}
	if again, _ := config.Load(rig.path); again.RemoteAccess().AllowTerminal {
		t.Error("the file still allows the terminal")
	}
	w = serve(rig.h, rig.post("/api/remote-access", settingsBody(config.LevelOff, "", 443, false)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"applied":true`) {
		t.Fatalf("off: %d %s", w.Code, w.Body)
	}
	if again, _ := config.Load(rig.path); again.RemoteAccess().On() {
		t.Error("the file still has remote access on")
	}
	if rig.l.Level() != "" || listening(rig.lanPort) {
		t.Error("the listener still runs")
	}
	if _, ok := rig.sw.PendingChange(); ok {
		t.Error("a narrowing change waits for confirmation")
	}
}

// A remote session sees the section read-only, and can't change it.
func TestRemoteSessionCantChangeRemoteAccess(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"repos": [], "remote": {"lan": {"enabled": true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load(path)
	rm.server.RemoteAccess = &server.RemoteSwitch{Cfg: cfg, Listener: &server.RemoteListener{Server: rm.server, Dir: rm.dir},
		Pending: &server.PendingRemote{Dir: rm.dir}}
	r := rm.request("POST", "/api/remote-access")
	r.Header.Set("Content-Type", "application/json")
	r.Body = ioNopCloser(settingsBody(config.LevelOff, "", 443, false))
	if w := serve(rm.lan, r); w.Code != http.StatusForbidden {
		t.Errorf("a remote POST: %d %s", w.Code, w.Body)
	}
	if !cfg.RemoteAccess().On() {
		t.Error("a remote session changed remote access")
	}
	w := serve(rm.lan, rm.request("GET", "/api/remote-access"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"canEdit":false`) {
		t.Errorf("a remote GET: %d %s", w.Code, w.Body)
	}
}

// One change waits at a time: a newer one replaces it, it lapses after 5 minutes, and a lapsed, replaced or declined
// one is never applied.
func TestPendingChangeLapsesAndIsReplaced(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	before := rig.file(t)
	serve(rig.h, rig.post("/api/remote-access", settingsBody(config.LevelLAN, "", 443, false)))
	first, ok := rig.sw.PendingChange()
	if !ok {
		t.Fatal("nothing waits")
	}
	serve(rig.h, rig.post("/api/remote-access", settingsBody(config.LevelLAN, "", 443, true)))
	second, _ := rig.sw.PendingChange()
	if second.ID == first.ID || !second.Remote.AllowTerminal {
		t.Fatalf("not replaced: %+v", second)
	}
	if err := rig.sw.Confirm(first.ID); err == nil {
		t.Error("the replaced change was confirmed")
	}
	if err := rig.sw.Decline(second.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.Confirm(second.ID); err == nil {
		t.Error("the declined change was confirmed")
	}
	serve(rig.h, rig.post("/api/remote-access", settingsBody(config.LevelLAN, "", 443, false)))
	third, _ := rig.sw.PendingChange()
	rig.now = rig.now.Add(5*time.Minute + time.Second)
	if _, ok := rig.sw.PendingChange(); ok {
		t.Error("still waiting after 5 minutes")
	}
	if err := rig.sw.Confirm(third.ID); err == nil {
		t.Error("the lapsed change was confirmed")
	}
	if rig.file(t) != before || rig.l.Level() != "" {
		t.Errorf("something was applied:\n%s", rig.file(t))
	}
}

// What the server can't take is refused before anything is proposed.
func TestBadRemoteSettingsAreRefused(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	certs, other := t.TempDir(), t.TempDir()
	writeCert(t, certs, 1)
	writeCert(t, other, 2)
	cert, key := filepath.Join(certs, "cert.pem"), filepath.Join(other, "key.pem")
	for name, body := range map[string]string{
		"a URL":             settingsBody("", "https://cf.example.net", 443, false),
		"a port in it":      settingsBody("", "cf.example.net:8443", 443, false),
		"a space":           settingsBody("", "cf example.net", 443, false),
		"an @":              settingsBody("", "me@cf.example.net", 443, false),
		"a trailing dot":    settingsBody("", "cf.example.net.", 443, false),
		"a port too big":    settingsBody("", "cf.example.net", 70000, false),
		"a negative port":   settingsBody("", "cf.example.net", -1, false),
		"Internet, no name": settingsBody(config.LevelLANInternet, "", 443, false),
		"a cert, no key": fmt.Sprintf(`{"level": "", "hostname": "cf.example.net", "port": 443, "certFile": %q, "keyFile": ""}`,
			cert),
		"cert and key don't match": fmt.Sprintf(`{"level": "", "hostname": "cf.example.net", "port": 443, "certFile": %q, "keyFile": %q}`,
			cert, key),
		"behind a tunnel with Let's Encrypt": `{"level": "", "hostname": "cf.example.net", "port": 443, "trustForwardedFor": true}`,
	} {
		w := serve(rig.h, rig.post("/api/remote-access", body))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if recording := map[string]string{"a URL": "remoteNotAHostname", "a cert, no key": "remoteCertWithoutKey"}[name]; recording != "" {
			refusals.Check(t, recording, w.Code, w.Body.Bytes())
		}
		if _, ok := rig.sw.PendingChange(); ok {
			t.Errorf("%s: proposed", name)
		}
	}
	good := fmt.Sprintf(`{"level": "", "hostname": "cf.example.net", "port": 443, "certFile": %q, "keyFile": %q}`,
		cert, filepath.Join(certs, "key.pem"))
	if w := serve(rig.h, rig.post("/api/remote-access", good)); w.Code != http.StatusOK {
		t.Errorf("a matching cert and key: %d %s", w.Code, w.Body)
	}
}

// Changing the hostname (or the port) while passkeys exist warns how many stop signing in, in the console's answer
// and the confirmation. No passkey is deleted.
func TestHostnameChangeWarnsAboutPasskeys(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}, "internet": {"hostname": "cf.example.net", "port": 8443}}`)
	for _, cred := range []string{"phone", "tablet"} {
		code, _ := rig.passkeys.NewEnrollment()
		if _, err := rig.passkeys.AddPending(code, "cf.example.net", webauthn.Credential{ID: []byte(cred)}, "Safari", "203.0.113.9"); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := rig.get()["passkeys"].(float64); n != 2 {
		t.Errorf("the console's passkey count: %v", rig.get())
	}
	serve(rig.h, rig.post("/api/remote-access", settingsBody("", "new.example.net", 8443, false)))
	ch, ok := rig.sw.PendingChange()
	want := "2 passkeys made for cf.example.net will stop signing in"
	if !ok || ch.PasskeyWarning != want || !strings.Contains(ch.Describe(), want) {
		t.Errorf("warning %q in:\n%s", ch.PasskeyWarning, ch.Describe())
	}
	serve(rig.h, rig.post("/api/remote-access", settingsBody("", "cf.example.net", 443, false)))
	if ch, _ := rig.sw.PendingChange(); ch.PasskeyWarning == "" {
		t.Error("a port change doesn't warn")
	}
	if list, _ := rig.passkeys.List(); len(list) != 2 {
		t.Errorf("passkeys: %d", len(list))
	}
}

// A change another process wrote to the config file (the CLI's remote setup, terminal or confirm) is applied to the
// running server without a restart.
func TestSyncAppliesTheFilesRemoteBlock(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	cli, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	next := cli.RemoteAccess()
	next.LAN.Enabled = true
	if err := cli.SetRemote(next); err != nil {
		t.Fatal(err)
	}
	rig.sw.Sync()
	if rig.l.Level() != config.LevelLAN || !listening(rig.lanPort) {
		t.Errorf("after the sync: %q", rig.l.Level())
	}
}

// When the Internet listener can't start after a change is applied, the console says why.
func TestListenerFailureIsShown(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	missing := filepath.Join(t.TempDir(), "gone")
	next := rig.sw.Cfg.RemoteAccess()
	next.Internet = config.Internet{Enabled: true, Hostname: "cf.example.net", Port: freePort(t), CertFile: missing, KeyFile: missing}
	if err := rig.sw.SetRemote(next); err == nil {
		t.Error("no error")
	}
	if e, _ := rig.get()["error"].(string); !strings.Contains(e, "gone") {
		t.Errorf("the console's error: %v", rig.get())
	}
}

// Confirming a change remote access has moved on from is refused, and the change still waits: nothing is applied,
// and nothing is lost.
func TestStaleConfirmKeepsThePendingChange(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	serve(rig.h, rig.post("/api/remote-access", settingsBody("", "cf.example.net", 8443, false)))
	ch, ok := rig.sw.PendingChange()
	if !ok {
		t.Fatal("nothing waits")
	}
	cli, _ := config.Load(rig.path)
	next := cli.RemoteAccess()
	next.AllowTerminal = true
	if err := cli.SetRemote(next); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.Confirm(ch.ID); err == nil {
		t.Fatal("a stale change was confirmed")
	}
	if again, ok := rig.sw.PendingChange(); !ok || again.ID != ch.ID {
		t.Errorf("the stale change no longer waits: %v", ok)
	}
	if r, _ := config.Load(rig.path); r.RemoteAccess().Internet.Hostname != "" {
		t.Errorf("the stale change was applied: %+v", r.RemoteAccess())
	}
}

// A remote device sees the section read-only: the level, the hostname and port, whether the terminal is allowed and
// that a change waits, never the certificate files or what the waiting change is.
func TestRemoteSessionSeesNothingSensitive(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"repos": [], "remote": {"lan": {"enabled": true}, "internet": {"hostname":
		"cf.example.net", "port": 8443, "certFile": "/secret/cert.pem", "keyFile": "/secret/key.pem"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	pend := &server.PendingRemote{Dir: rm.dir}
	rm.server.RemoteAccess = &server.RemoteSwitch{Cfg: cfg, Listener: &server.RemoteListener{Server: rm.server, Dir: rm.dir},
		Pending: pend}
	if _, err := pend.Put(server.RemoteChange{To: server.RemoteSettings{Hostname: "evil.example.net",
		CertFile: "/secret/new.pem", KeyFile: "/secret/new.key"}}); err != nil {
		t.Fatal(err)
	}
	w := serve(rm.lan, rm.request("GET", "/api/remote-access"))
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, "/secret") || strings.Contains(body, "evil.example.net") {
		t.Errorf("a remote GET: %d %s", w.Code, body)
	}
	var v struct {
		Settings server.RemoteSettings `json:"settings"`
		Pending  map[string]any        `json:"pending"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	if v.Settings.Hostname != "cf.example.net" || v.Settings.Port != 8443 || v.Pending == nil {
		t.Errorf("the read-only view lost what it shows: %s", body)
	}
	if _, ok := v.Pending["from"]; ok {
		t.Errorf("the pending change's settings: %s", body)
	}
}

// A change whose result has the LAN level on and the live terminal allowed says, in the confirmation the menu bar and
// the CLI show, that anyone on the network who takes the remote token gets a shell on the Mac; any other doesn't.
func TestLANWithTheLiveTerminalWarnsInTheConfirmation(t *testing.T) {
	testharness.Parallel(t)
	const warning = "anyone on the network who takes the remote token gets a shell on the Mac"
	lan := config.Remote{LAN: config.LAN{Enabled: true}}
	lanTerminal := config.Remote{LAN: config.LAN{Enabled: true}, AllowTerminal: true}
	internet := config.Remote{Internet: config.Internet{Enabled: true, Hostname: "cf.example.net", Port: 443}}
	for name, tc := range map[string]struct {
		cur  config.Remote
		to   server.RemoteSettings
		want bool
	}{
		"LAN, the terminal turned on":       {lan, server.RemoteSettings{Level: config.LevelLAN, AllowTerminal: true}, true},
		"LAN turned on with the terminal":   {config.Remote{}, server.RemoteSettings{Level: config.LevelLAN, AllowTerminal: true}, true},
		"LAN + Internet with the terminal":  {internet, server.RemoteSettings{Level: config.LevelLANInternet, Hostname: "cf.example.net", AllowTerminal: true}, true},
		"a hostname, LAN and terminal kept": {lanTerminal, server.RemoteSettings{Level: config.LevelLAN, Hostname: "cf.example.net", AllowTerminal: true}, true},
		"LAN without the terminal":          {config.Remote{}, server.RemoteSettings{Level: config.LevelLAN}, false},
		"Internet alone with the terminal":  {internet, server.RemoteSettings{Level: config.LevelInternet, Hostname: "cf.example.net", AllowTerminal: true}, false},
		"off, the terminal kept":            {lanTerminal, server.RemoteSettings{Level: config.LevelOff, AllowTerminal: true}, false},
	} {
		ch, err := server.PlanRemoteChange(tc.cur, tc.to, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := strings.Contains(ch.Describe(), warning); got != tc.want {
			t.Errorf("%s: the warning %v in:\n%s", name, got, ch.Describe())
		}
	}
}

// The console's Remote access settings turn the Relay level off at once, as any narrowing change (proposing it on is
// relaysettings_test.go's).
func TestConsoleTurnsTheRelayLevelOff(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	before := rig.file(t)
	// The Relay level on in the file (the CLI turned it on): the console turns it off at once.
	if err := os.WriteFile(rig.path, []byte(strings.Replace(before, `"lan"`, `"relay": {"enabled": true}, "lan"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	w := serve(rig.h, rig.post("/api/remote-access", settingsBody(config.LevelLAN, "", 0, false)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"applied":true`) {
		t.Fatalf("propose LAN: %d %s", w.Code, w.Body)
	}
	if c, _ := config.Load(rig.path); c.RemoteAccess().Relay.Enabled {
		t.Error("the Relay level is still on")
	}
}
