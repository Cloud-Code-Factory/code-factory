package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func runRemote(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runRemoteIn(t, dir, "", args...)
}

// runRemoteIn runs a remote command with stdin as what is typed.
func runRemoteIn(t *testing.T, dir, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = remoteCommand(args, dir, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func writeConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pending is a passkey a phone made through an enrollment link, waiting for approval.
func pending(t *testing.T, dir string) passkey.Passkey {
	t.Helper()
	s := &passkey.Store{Dir: dir}
	code, err := s.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.AddPending(code, "cf.example.net", webauthn.Credential{ID: []byte("phone")}, "Safari on iPhone", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRemoteEnrollPrintsTheLinkAndQRCode(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net", "port": 8443}}}`)
	code, out, errOut := runRemote(t, dir, "enroll", "-dir", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	i := strings.Index(out, "https://cf.example.net:8443/enroll#")
	if i < 0 || !strings.Contains(out, "█") || !strings.Contains(out, "5 minutes") {
		t.Fatalf("output:\n%s", out)
	}
	link := strings.Fields(out[i:])[0]
	c := strings.TrimPrefix(link, "https://cf.example.net:8443/enroll#")
	if err := (&passkey.Store{Dir: dir}).CheckEnrollment(c); err != nil {
		t.Errorf("the printed link's code: %v", err)
	}
}

// At the Relay level the enrollment link is for the account's relay hostname.
func TestRemoteEnrollAtTheRelayLevel(t *testing.T) {
	dir := t.TempDir()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Relay: true, RelayHostname: "alice.relay.test"})
	fake.SignInMac(t, dir)
	writeConfig(t, dir, `{"repos": [], "remote": {"relay": {"enabled": true, "cloudAddress": "`+fake.URL+`"}}}`)
	code, out, errOut := runRemote(t, dir, "enroll", "-dir", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	i := strings.Index(out, "https://alice.relay.test/enroll#")
	if i < 0 {
		t.Fatalf("output:\n%s", out)
	}
	c := strings.TrimPrefix(strings.Fields(out[i:])[0], "https://alice.relay.test/enroll#")
	if err := (&passkey.Store{Dir: dir}).CheckEnrollment(c); err != nil {
		t.Errorf("the printed link's code: %v", err)
	}
}

func TestRemoteEnrollNeedsTheInternetLevel(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "remote": {"lan": {"enabled": true}}}`)
	if code, _, errOut := runRemote(t, dir, "enroll", "-dir", dir); code != 1 || !strings.Contains(errOut, "Internet level") {
		t.Errorf("exit %d: %s", code, errOut)
	}
}

func TestRemoteApproveDenyPasskeysRevoke(t *testing.T) {
	dir := t.TempDir()
	p := pending(t, dir)
	code, out, _ := runRemote(t, dir, "passkeys", "-dir", dir)
	if code != 0 || !strings.Contains(out, p.ID) || !strings.Contains(out, "waiting for approval") ||
		!strings.Contains(out, "Safari on iPhone") || !strings.Contains(out, "203.0.113.9") {
		t.Fatalf("passkeys %d:\n%s", code, out)
	}
	if code, out, errOut := runRemote(t, dir, "approve", p.ID, "-dir", dir); code != 0 || !strings.Contains(out, "approved") {
		t.Fatalf("approve %d: %s %s", code, out, errOut)
	}
	s := &passkey.Store{Dir: dir}
	if !s.HasPasskey("cf.example.net") {
		t.Fatal("approved, but it can't sign in")
	}
	tok, _, _ := s.SignIn("cf.example.net", []byte("phone"), 1)
	if code, _, errOut := runRemote(t, dir, "deny", "-dir", dir, p.ID); code != 1 || errOut == "" {
		t.Errorf("deny an approved passkey: %d %s", code, errOut)
	}
	if code, out, _ := runRemote(t, dir, "revoke", "-dir", dir, p.ID); code != 0 || !strings.Contains(out, "revoked") {
		t.Fatalf("revoke %d: %s", code, out)
	}
	if s.Session("cf.example.net", tok) {
		t.Error("the revoked passkey's session still works")
	}

	q := pending(t, dir)
	if code, _, _ := runRemote(t, dir, "deny", q.ID, "-dir", dir); code != 0 {
		t.Fatalf("deny %d", code)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Errorf("after deny: %+v", list)
	}
	if code, _, errOut := runRemote(t, dir, "approve", q.ID, "-dir", dir); code != 1 || !strings.Contains(errOut, "no such passkey") {
		t.Errorf("approve a denied passkey: %d %s", code, errOut)
	}
}

func TestRemoteUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"nope"}, {"approve"}, {"revoke", "-dir"}} {
		if code, _, errOut := runRemote(t, t.TempDir(), args...); code != 2 || !strings.Contains(errOut, "usage") {
			t.Errorf("%q: %d %s", args, code, errOut)
		}
	}
}

// The menu bar's passkeys carry when each last signed in, as `code-factory remote passkeys` and the console show.
func TestMenuPasskeysCarryLastUsed(t *testing.T) {
	dir := t.TempDir()
	p := pending(t, dir)
	s := &passkey.Store{Dir: dir}
	if got := menuPasskeys(s); len(got) != 1 || !got[0].LastUsed.IsZero() {
		t.Fatalf("before a sign-in: %+v", got)
	}
	if err := s.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SignIn("cf.example.net", []byte("phone"), 1); err != nil {
		t.Fatal(err)
	}
	if got := menuPasskeys(s); len(got) != 1 || got[0].LastUsed.IsZero() {
		t.Errorf("after a sign-in: %+v", got)
	}
}

func loadRemote(t *testing.T, dir string) config.Remote {
	t.Helper()
	cfg, err := config.Load(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.RemoteAccess()
}

// remote setup writes the Internet fields and turns on LAN + Internet the first time; checks come first.
func TestRemoteSetup(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	code, out, errOut := runRemote(t, dir, "setup", "--hostname", "cf.example.net", "--port", "8443", "-dir", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	r := loadRemote(t, dir)
	if r.Internet.Hostname != "cf.example.net" || r.Internet.Port != 8443 || r.Level() != config.LevelLANInternet {
		t.Errorf("after setup: %+v\n%s", r, out)
	}
	for _, bad := range [][]string{{"--hostname", "https://cf.example.net"}, {"--hostname", "cf.example.net", "--port", "70000"},
		{"--hostname", "cf.example.net", "--cert", "/nowhere/cert.pem"}, {}} {
		if code, _, _ := runRemote(t, dir, append(append([]string{"setup"}, bad...), "-dir", dir)...); code == 0 {
			t.Errorf("setup %q was taken", bad)
		}
	}
	if again := loadRemote(t, dir); again.Internet.Hostname != "cf.example.net" {
		t.Errorf("a refused setup changed the file: %+v", again)
	}
}

// remote setup warns when a new hostname stops the passkeys made for the old one; none is deleted.
func TestRemoteSetupWarnsAboutPasskeys(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net"}}}`)
	pending(t, dir)
	code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "-dir", dir)
	if code != 0 || !strings.Contains(out+errOut, "1 passkey made for cf.example.net will stop signing in") {
		t.Errorf("exit %d:\n%s%s", code, out, errOut)
	}
	if list, _ := (&passkey.Store{Dir: dir}).List(); len(list) != 1 {
		t.Errorf("passkeys: %d", len(list))
	}
}

func TestRemoteTerminal(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "remote": {"lan": {"enabled": true}}}`)
	if code, _, errOut := runRemote(t, dir, "terminal", "on", "-dir", dir); code != 0 || !loadRemote(t, dir).AllowTerminal {
		t.Fatalf("on: %d %s", code, errOut)
	}
	if code, _, errOut := runRemote(t, dir, "terminal", "off", "-dir", dir); code != 0 || loadRemote(t, dir).AllowTerminal {
		t.Fatalf("off: %d %s", code, errOut)
	}
	if code, _, _ := runRemote(t, dir, "terminal", "maybe", "-dir", dir); code != 2 {
		t.Errorf("maybe: %d", code)
	}
}

// remote confirm shows the pending change and applies it after a yes; a no declines it, and with none waiting it
// says so.
func TestRemoteConfirm(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	if code, out, _ := runRemote(t, dir, "confirm", "-dir", dir); code != 0 || !strings.Contains(out, "No remote access change") {
		t.Errorf("none waiting: %d %s", code, out)
	}
	propose := func() {
		t.Helper()
		cfg, _ := config.Load(filepath.Join(dir, "config.json"))
		sw := server.RemoteSwitch{Cfg: cfg, Pending: &server.PendingRemote{Dir: dir}}
		if _, applied, err := sw.Propose(server.RemoteSettings{Level: config.LevelLANInternet, Hostname: "cf.example.net"}); err != nil || applied {
			t.Fatalf("propose: %v %v", applied, err)
		}
	}
	propose()
	code, out, _ := runRemoteIn(t, dir, "n\n", "confirm", "-dir", dir)
	if code != 1 || !strings.Contains(out, "cf.example.net") || loadRemote(t, dir).Internet.Hostname != "" {
		t.Errorf("no: %d %s", code, out)
	}
	if code, out, _ := runRemote(t, dir, "confirm", "-dir", dir); code != 0 || !strings.Contains(out, "No remote access change") {
		t.Errorf("declined still waits: %d %s", code, out)
	}
	propose()
	code, out, errOut := runRemoteIn(t, dir, "yes\n", "confirm", "-dir", dir)
	if r := loadRemote(t, dir); code != 0 || r.Internet.Hostname != "cf.example.net" || r.Level() != config.LevelLANInternet {
		t.Errorf("yes: %d %s %s %+v", code, out, errOut, r)
	}
}

// remote setup changes only what its flags give: a new hostname keeps the port and the certificate files set before.
func TestRemoteSetupKeepsWhatItsFlagsLeaveOut(t *testing.T) {
	dir := t.TempDir()
	certs := t.TempDir()
	cert, key := writeTestCert(t, certs)
	writeConfig(t, dir, `{"repos": [], "remote": {"lan": {"enabled": true}, "internet": {"enabled": true,
		"hostname": "cf.example.net", "port": 8443, "certFile": "`+cert+`", "keyFile": "`+key+`"}}}`)
	if code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "-dir", dir); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	r := loadRemote(t, dir)
	if r.Internet.Hostname != "new.example.net" || r.Internet.Port != 8443 || r.Internet.CertFile != cert ||
		r.Internet.KeyFile != key {
		t.Errorf("after setup with only a hostname: %+v", r.Internet)
	}
	// --cert and --key together switch to own files; with neither the ones set stay.
	if code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "--port", "9443", "-dir", dir); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if r := loadRemote(t, dir); r.Internet.Port != 9443 || r.Internet.CertFile != cert {
		t.Errorf("after setup with a port: %+v", r.Internet)
	}
	if code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "--lets-encrypt", "-dir", dir); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if r := loadRemote(t, dir); r.Internet.Port != 9443 || r.Internet.CertFile != "" || r.Internet.KeyFile != "" {
		t.Errorf("after setup with --lets-encrypt: %+v", r.Internet)
	}
	if code, _, _ := runRemote(t, dir, "setup", "--hostname", "new.example.net", "--lets-encrypt", "--cert", cert,
		"--key", key, "-dir", dir); code == 0 {
		t.Error("--lets-encrypt with --cert and --key was taken")
	}
}

// remote setup says what happened: when the Internet level stays off (a hostname set before, the level turned down
// since), it says so and that it comes first, before enrolling.
func TestRemoteSetupWithTheInternetLevelOff(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "remote": {"lan": {"enabled": true}, "internet": {"hostname": "cf.example.net"}}}`)
	code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "-dir", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if r := loadRemote(t, dir); r.Internet.Enabled || r.Internet.Hostname != "new.example.net" {
		t.Errorf("after setup: %+v", r)
	}
	if !strings.Contains(out, "Internet level is off") || !strings.Contains(out, "turn on LAN + Internet") {
		t.Errorf("setup with the Internet level off says:\n%s", out)
	}
	writeConfig(t, dir, `{"repos": []}`)
	if _, out, _ := runRemote(t, dir, "setup", "--hostname", "cf.example.net", "-dir", dir); !strings.Contains(out, "remote enroll") {
		t.Errorf("the first setup doesn't say to enroll:\n%s", out)
	}
}

// changingReader is what is typed at remote confirm's question, read after change runs: another process (the menu
// bar, another CLI) changing remote access while the CLI waits for the answer.
type changingReader struct {
	change func()
	r      *strings.Reader
}

func (c *changingReader) Read(p []byte) (int, error) {
	if c.change != nil {
		c.change()
		c.change = nil
	}
	return c.r.Read(p)
}

// A confirm of a change remote access moved on from is refused, and the change still waits: the menu bar or the CLI
// can show the newer state, and the console proposes it again.
func TestRemoteConfirmOfAStaleChangeKeepsIt(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	cfg, _ := config.Load(filepath.Join(dir, "config.json"))
	sw := server.RemoteSwitch{Cfg: cfg, Pending: &server.PendingRemote{Dir: dir}}
	ch, applied, err := sw.Propose(server.RemoteSettings{Level: config.LevelLANInternet, Hostname: "cf.example.net"})
	if err != nil || applied {
		t.Fatalf("propose: %v %v", applied, err)
	}
	typed := &changingReader{r: strings.NewReader("y\n"), change: func() {
		other, _ := config.Load(filepath.Join(dir, "config.json"))
		next := other.RemoteAccess()
		next.AllowTerminal = true
		if err := other.SetRemote(next); err != nil {
			t.Fatal(err)
		}
	}}
	var out, errOut bytes.Buffer
	if code := remoteCommand([]string{"confirm", "-dir", dir}, dir, typed, &out, &errOut); code == 0 {
		t.Errorf("a stale change was confirmed: %s", out.String())
	}
	if r := loadRemote(t, dir); r.Internet.Hostname != "" || !r.AllowTerminal {
		t.Errorf("after the stale confirm: %+v", r)
	}
	if still, ok := sw.PendingChange(); !ok || still.ID != ch.ID {
		t.Errorf("the stale change no longer waits: %v %+v", ok, still)
	}
}

// remote setup behind a tunnel needs no certificate files, and ends with the cloudflared entry, never with advice to
// forward a port.
func TestRemoteSetupBehindATunnel(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	code, out, errOut := runRemote(t, dir, "setup", "--hostname", "cf.example.net", "--listen-port", "8443", "--tunnel", "on", "-dir", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	r := loadRemote(t, dir)
	if !r.Internet.Enabled || !r.Internet.TrustForwardedFor || r.Internet.ListenPort != 8443 || r.Internet.CertFile != "" {
		t.Errorf("after setup: %+v", r)
	}
	entry := "  - hostname: cf.example.net\n    service: https://localhost:8443\n    originRequest:\n" +
		"      originServerName: cf.example.net\n      caPool: " + filepath.Join(dir, "tunnel-ca.pem") + "\n"
	if !strings.Contains(out, entry) || strings.Contains(out, "forward port") || strings.Contains(out, "→ Let's Encrypt") ||
		!strings.Contains(out, "remote enroll") {
		t.Errorf("setup says:\n%s", out)
	}

	// Left out, the tunnel stays as it is; off, the advice is the router's again.
	if code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "-dir", dir); code != 0 ||
		!loadRemote(t, dir).Internet.TrustForwardedFor || !strings.Contains(out, "originServerName: new.example.net") {
		t.Errorf("without --tunnel: %d %s%s", code, out, errOut)
	}
	if code, out, errOut := runRemote(t, dir, "setup", "--hostname", "new.example.net", "--tunnel", "off", "-dir", dir); code != 0 ||
		loadRemote(t, dir).Internet.TrustForwardedFor || !strings.Contains(out, "forward port 443 to port 8443 on the Mac") {
		t.Errorf("--tunnel off: %d %s%s", code, out, errOut)
	}
	if code, out, _ := runRemote(t, dir, "setup", "--hostname", "new.example.net", "-dir", dir); code != 0 ||
		loadRemote(t, dir).Internet.TrustForwardedFor || strings.Contains(out, "originServerName") {
		t.Errorf("without --tunnel, off before: %d %s", code, out)
	}
	// macOS refuses a port below 1024 behind a tunnel: one left out is 8443, one asked for is refused.
	fresh := t.TempDir()
	writeConfig(t, fresh, `{"repos": []}`)
	if code, out, errOut := runRemote(t, fresh, "setup", "--hostname", "cf.example.net", "--tunnel", "on", "-dir", fresh); code != 0 ||
		loadRemote(t, fresh).Internet.ListenPort != 8443 || !strings.Contains(out, "service: https://localhost:8443") {
		t.Errorf("--tunnel on with no port: %d %s%s", code, out, errOut)
	}
	for _, port := range []string{"0", "443"} {
		if code, _, errOut := runRemote(t, fresh, "setup", "--hostname", "cf.example.net", "--listen-port", port, "-dir", fresh); code == 0 ||
			!strings.Contains(errOut, "--listen-port") || loadRemote(t, fresh).Internet.ListenPort != 8443 {
			t.Errorf("--listen-port %s behind a tunnel: %d %s", port, code, errOut)
		}
	}
	// A tunnel saved with the level off gets 8443 too, whether setup turns the level on (no hostname before) or not.
	for _, hostname := range []string{"", "cf.example.net"} {
		saved := t.TempDir()
		writeConfig(t, saved, fmt.Sprintf(`{"repos": [], "remote": {"internet": {"hostname": %q, "trustForwardedFor": true}}}`, hostname))
		if code, out, errOut := runRemote(t, saved, "setup", "--hostname", "cf.example.net", "-dir", saved); code != 0 ||
			loadRemote(t, saved).Internet.ListenPort != 8443 || !strings.Contains(out, "service: https://localhost:8443") {
			t.Errorf("a saved tunnel, the level off, hostname %q: %d %s%s", hostname, code, out, errOut)
		}
	}
	if code, _, _ := runRemote(t, dir, "setup", "--hostname", "new.example.net", "--tunnel", "maybe", "-dir", dir); code != 2 {
		t.Errorf("--tunnel maybe: %d", code)
	}
}

// With own files behind a tunnel there is no entry (the operator's CA is theirs to name), nor port-forwarding advice.
// With the Internet level off, setup says so, and still gives the entry.
func TestRemoteSetupTunnelAdvice(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeTestCert(t, t.TempDir())
	writeConfig(t, dir, `{"repos": []}`)
	code, out, errOut := runRemote(t, dir, "setup", "--hostname", "cf.example.net", "--listen-port", "8443", "--tunnel", "on",
		"--cert", cert, "--key", key, "-dir", dir)
	if code != 0 || strings.Contains(out, "caPool") || strings.Contains(out, "forward port") || !strings.Contains(out, "https://localhost:8443") {
		t.Errorf("own files: %d %s%s", code, out, errOut)
	}
	writeConfig(t, dir, `{"repos": [], "remote": {"lan": {"enabled": true}, "internet": {"hostname": "cf.example.net"}}}`)
	code, out, errOut = runRemote(t, dir, "setup", "--hostname", "cf.example.net", "--tunnel", "on", "-dir", dir)
	if code != 0 || !strings.Contains(out, "Internet level is off") || !strings.Contains(out, "caPool") ||
		!strings.Contains(out, "then once the Internet level is on, start the tunnel") {
		t.Errorf("the level off: %d %s%s", code, out, errOut)
	}
}

// --auto-cert drops the files with or without a tunnel; --lets-encrypt is refused with one, and changes nothing.
func TestRemoteSetupAutoCert(t *testing.T) {
	cert, key := writeTestCert(t, t.TempDir())
	config := func(tunnel bool) string {
		return fmt.Sprintf(`{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net",
			"listenPort": 8443, "certFile": %q, "keyFile": %q, "trustForwardedFor": %v}}}`, cert, key, tunnel)
	}
	for _, tunnel := range []bool{true, false} {
		dir := t.TempDir()
		writeConfig(t, dir, config(tunnel))
		code, out, errOut := runRemote(t, dir, "setup", "--hostname", "cf.example.net", "--auto-cert", "-dir", dir)
		in := loadRemote(t, dir).Internet
		if code != 0 || in.CertFile != "" || in.KeyFile != "" || in.TrustForwardedFor != tunnel || strings.Contains(out, "caPool") != tunnel {
			t.Errorf("--auto-cert, tunnel %v: %d %+v\n%s%s", tunnel, code, in, out, errOut)
		}
	}
	for name, c := range map[string]struct {
		tunnel bool
		args   []string
		taken  bool
	}{
		"the saved tunnel":          {true, nil, false},
		"the flag's":                {false, []string{"--tunnel", "on"}, false},
		"the saved one, turned off": {true, []string{"--tunnel", "off"}, true},
	} {
		dir := t.TempDir()
		writeConfig(t, dir, config(c.tunnel))
		before := loadRemote(t, dir)
		args := append([]string{"setup", "--hostname", "new.example.net", "--lets-encrypt", "-dir", dir}, c.args...)
		code, _, errOut := runRemote(t, dir, args...)
		if c.taken {
			if code != 0 || loadRemote(t, dir).Internet.CertFile != "" {
				t.Errorf("--lets-encrypt, %s: %d %s", name, code, errOut)
			}
			continue
		}
		if code == 0 || !strings.Contains(errOut, "--auto-cert") || loadRemote(t, dir) != before {
			t.Errorf("--lets-encrypt, %s: %d %s", name, code, errOut)
		}
	}
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": []}`)
	for _, both := range [][]string{{"--auto-cert", "--lets-encrypt"}, {"--auto-cert", "--cert", cert, "--key", key},
		{"--auto-cert", "--key", key}, {"--lets-encrypt", "--cert", cert, "--key", key}} {
		if code, _, errOut := runRemote(t, dir, append([]string{"setup", "--hostname", "cf.example.net", "-dir", dir}, both...)...); code != 2 ||
			!strings.Contains(errOut, "--auto-cert") || loadRemote(t, dir).Internet.Hostname != "" {
			t.Errorf("%v: %d %s", both, code, errOut)
		}
	}
	if u := remoteUsage(false); !strings.Contains(u, "--tunnel on|off") || !strings.Contains(u, "--auto-cert") {
		t.Errorf("the usage:\n%s", u)
	}
}

// writeTestCert writes a self-signed certificate and its key to dir, and returns their paths.
func writeTestCert(t *testing.T, dir string) (cert, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "cf.example.net"},
		DNSNames: []string{"cf.example.net"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kder, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	cert, key = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		t.Fatal(err)
	}
	return cert, key
}

// A passkey enrolled before passkeys kept a short device name holds its device's user agent: the menu bar, `remote
// passkeys` and `remote approve` name it by the short name, beside its ID, and never show the user agent.
func TestPasskeysShowTheShortDeviceName(t *testing.T) {
	dir := t.TempDir()
	s := &passkey.Store{Dir: dir}
	code, err := s.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	const ua = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1"
	p, err := s.AddPending(code, "cf.example.net", webauthn.Credential{ID: []byte("phone")}, ua, "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if got := menuPasskeys(s); len(got) != 1 || got[0].Name != "Safari on iPhone" {
		t.Errorf("the menu bar's passkeys: %+v", got)
	}
	_, out, _ := runRemote(t, dir, "passkeys", "-dir", dir)
	if !strings.Contains(out, p.ID) || !strings.Contains(out, "Safari on iPhone") || strings.Contains(out, "Mozilla") {
		t.Errorf("passkeys:\n%s", out)
	}
	_, out, _ = runRemote(t, dir, "approve", p.ID, "-dir", dir)
	if !strings.Contains(out, p.ID) || !strings.Contains(out, "Safari on iPhone") || strings.Contains(out, "Mozilla") {
		t.Errorf("approve: %s", out)
	}
}
