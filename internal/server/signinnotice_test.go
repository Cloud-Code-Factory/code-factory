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

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// lanNotice and passkeyNotice are how the two sign-in notifications start: the title, then ": " and the body.
const (
	lanNotice     = "Code Factory: a new device signed in: "
	passkeyNotice = "Code Factory: a device signed in: "
)

// seenFile is the saved record of the addresses announced at the LAN level.
const seenFile = "remote-addresses.json"

// signIns waits for want sign-in notifications, then a little longer for one too many: the ones posted.
func (n *notes) signIns(want int) []string {
	posted := func() []string {
		var got []string
		for _, s := range n.all() {
			if strings.Contains(s, "device signed in") {
				got = append(got, s)
			}
		}
		return got
	}
	for deadline := time.Now().Add(5 * time.Second); len(posted()) < want && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	return posted()
}

// restart is Code Factory started again: a guard that remembers only what the folder holds.
func (rm *remote) restart() {
	rm.guard = &server.RemoteGuard{Port: rm.guard.Port, Dir: rm.dir, Notify: rm.notes, Hosts: rm.guard.Hosts, Now: rm.guard.Now}
	rm.lan = rm.server.RemoteHandler(rm.guard)
}

// open is the console asking for the state from addr with the current remote token, which must let it in.
func (rm *remote) open(t *testing.T, addr string) {
	t.Helper()
	r := rm.request("GET", "/api/state")
	r.RemoteAddr = addr + ":5000"
	if w := serve(rm.lan, r); w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", addr, w.Code, w.Body)
	}
}

// rotate replaces the remote token as `code-factory remote rotate` does in its own process: only the file changes.
func (rm *remote) rotate(t *testing.T) {
	t.Helper()
	tok, err := server.RotateRemoteToken(rm.dir)
	if err != nil {
		t.Fatal(err)
	}
	rm.remoteToken = string(tok)
}

func TestARestartDoesNotAnnounceALANAddressAgain(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	rm.open(t, "192.168.1.20")
	rm.restart()
	rm.open(t, "192.168.1.20")
	if got := rm.notes.signIns(1); len(got) != 1 || !strings.HasPrefix(got[0], lanNotice+"192.168.1.20 ") {
		t.Fatalf("notifications %q, want one for 192.168.1.20", got)
	}
	rm.open(t, "192.168.1.21")
	if got := rm.notes.signIns(2); len(got) != 2 {
		t.Errorf("notifications %q, want another for 192.168.1.21", got)
	}
}

func TestARotatedTokenAnnouncesEveryAddressAgain(t *testing.T) {
	for name, whileStopped := range map[string]bool{"while the app runs": false, "while the app is stopped": true} {
		t.Run(name, func(t *testing.T) {
			testharness.Parallel(t)
			rm := startRemote(t, false)
			rm.open(t, "192.168.1.20")
			rm.rotate(t)
			if whileStopped {
				rm.restart()
			}
			rm.open(t, "192.168.1.20")
			rm.open(t, "192.168.1.20")
			if got := rm.notes.signIns(2); len(got) != 2 {
				t.Fatalf("notifications %q, want one before the rotation and one after", got)
			}
			rm.restart()
			rm.open(t, "192.168.1.20")
			if got := rm.notes.signIns(2); len(got) != 2 {
				t.Errorf("notifications %q after a restart, want none more", got)
			}
		})
	}
}

// The record is the owner's alone, names the token by its hash only, and drops its oldest addresses.
func TestTheSavedAddressesAreBoundedAndHoldNoToken(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	path := filepath.Join(rm.dir, seenFile)
	rm.open(t, "192.168.1.20")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	for i := range 1000 {
		rm.open(t, fmt.Sprintf("10.0.%d.%d", i/250, i%250+1))
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), rm.remoteToken) {
		t.Error("the record holds the remote token")
	}
	var rec struct{ Addresses []string }
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if n := len(rec.Addresses); n != 1000 || rec.Addresses[0] != "10.0.0.1" || rec.Addresses[n-1] != "10.0.3.250" {
		t.Errorf("%d addresses, from %s to %s", n, rec.Addresses[0], rec.Addresses[n-1])
	}
}

// A record that can't be read or written lets the token in all the same, is logged, and what is in memory still
// counts. Serial: it captures the log.
func TestABadRecordOfAddressesRefusesNobody(t *testing.T) {
	for name, spoil := range map[string]func(path string) error{
		"corrupt":    func(path string) error { return os.WriteFile(path, []byte("{nonsense"), 0o600) },
		"unwritable": func(path string) error { return os.MkdirAll(filepath.Join(path, "in-the-way"), 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			logs := logtest.Capture(t)
			rm := startRemote(t, false)
			if err := spoil(filepath.Join(rm.dir, seenFile)); err != nil {
				t.Fatal(err)
			}
			rm.open(t, "192.168.1.20")
			rm.open(t, "192.168.1.20")
			if got := rm.notes.signIns(1); len(got) != 1 {
				t.Errorf("notifications %q, want one", got)
			}
			if len(logs.Find("remote access: reading the announced addresses")) != 1 {
				t.Errorf("the unreadable record isn't logged once: %v", logs.All())
			}
			saved := logs.Find("remote access: saving the announced addresses")
			if want := map[string]int{"corrupt": 0, "unwritable": 1}[name]; len(saved) != want {
				t.Errorf("failed saves logged: %v, want %d", saved, want)
			}
		})
	}
}

// The wall display's requests post nothing and don't count as its address's first sign-in.
func TestTheWallDisplayIsNotAnnounced(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	if w := serve(rm.lan, rm.as(displayToken(t, rm.dir), "GET", "/api/display")); w.Code != http.StatusOK {
		t.Fatalf("the display: %d", w.Code)
	}
	if got := rm.notes.signIns(0); len(got) != 0 {
		t.Fatalf("the wall display posted %q", got)
	}
	rm.open(t, "192.168.1.20")
	if got := rm.notes.signIns(1); len(got) != 1 {
		t.Errorf("the console at the display's address: %q, want one", got)
	}
}

// A completed passkey sign-in posts one notification, naming the passkey and the address, each time and from a known
// address too. Its session then posts none: not on its first request, from another address, or after a restart; the
// new address is logged. Serial: it captures the log.
func TestAPasskeySignInIsAnnouncedAndItsSessionIsNot(t *testing.T) {
	logs := logtest.Capture(t)
	f := startFlow(t)
	sent := &notes{}
	f.guard.Notify = sent
	phone := newAuthenticator(t, "https://cf.example.net")
	id, code := f.register(phone, f.enrollLink())
	if code != http.StatusOK {
		t.Fatalf("register: %d", code)
	}
	if err := f.passkeys.Approve(id); err != nil {
		t.Fatal(err)
	}
	phone.verified = false
	if _, code := f.login(phone); code != http.StatusUnauthorized {
		t.Fatalf("an unverified sign-in: %d", code)
	}
	if got := sent.signIns(0); len(got) != 0 {
		t.Fatalf("a failed sign-in posted %q", got)
	}
	phone.verified = true
	ck, code := f.login(phone)
	if code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	got := sent.signIns(1)
	if len(got) != 1 || !strings.HasPrefix(got[0], passkeyNotice) {
		t.Fatalf("notifications %q, want one passkey sign-in", got)
	}
	for _, want := range []string{"Safari on iPhone", id, "203.0.113.9", "code-factory remote revoke"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the notification lacks %q: %q", want, got[0])
		}
	}

	from := func(addr string) {
		t.Helper()
		r := f.request("GET", "/api/state", ck.Value)
		r.RemoteAddr = addr + ":5000"
		if w := serve(f.h, r); w.Code != http.StatusOK {
			t.Fatalf("%s: %d", addr, w.Code)
		}
	}
	from("203.0.113.9")
	from("198.51.100.7")
	from("198.51.100.7")
	logged := func() (n int) {
		for _, rec := range logs.Find("remote access: a passkey session at a new address") {
			if rec.Attrs["address"] == "198.51.100.7" {
				n++
			}
		}
		return n
	}
	if logged() != 1 {
		t.Errorf("the session's new address was logged %d times, want once: %v", logged(), logs.All())
	}
	f.guard = &server.RemoteGuard{Port: 443, Hostname: "cf.example.net", Dir: f.dir, Notify: sent, Now: f.guard.Now}
	f.h = f.server.RemoteHandler(f.guard)
	from("198.51.100.7")
	if logged() != 2 {
		t.Errorf("after a restart the address was logged %d times in all, want 2", logged())
	}
	if got := sent.signIns(1); len(got) != 1 {
		t.Fatalf("the session posted: %q", got)
	}

	if _, code := f.login(phone); code != http.StatusOK {
		t.Fatalf("a second sign-in: %d", code)
	}
	if got := sent.signIns(2); len(got) != 2 {
		t.Errorf("notifications %q, want a second sign-in's too", got)
	}
}

// The Relay level announces as the Internet level does: the sign-in, by the device's own address, and not its session
// after a restart.
func TestARelaySignInIsAnnouncedOnce(t *testing.T) {
	testharness.Parallel(t)
	rig := startRelay(t, relayAccount, "")
	sent := &notes{}
	rig.l.Notify = sent
	rig.fake.SignInMac(t, rig.dir)
	if err := rig.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	phone := newAuthenticator(t, relayOrigin)
	id := enrollDirect(t, rig, phone, relayName)
	d := rig.phone(t)
	if st := d.login(phone); st != http.StatusOK {
		t.Fatalf("sign in: %d", st)
	}
	if st, _, _ := d.call("GET", "/api/state", ""); st != http.StatusOK {
		t.Fatalf("the console: %d", st)
	}
	if got := sent.signIns(1); len(got) != 1 || !strings.HasPrefix(got[0], passkeyNotice) || !strings.Contains(got[0], id) {
		t.Fatalf("notifications %q, want one passkey sign-in", got)
	}

	// Code Factory started again: a listener of its own on the same folder.
	r := rig.onDisk(t)
	rig.l.Close()
	l := &server.RemoteListener{Server: rig.srv, Dir: rig.dir, Bind: "127.0.0.1", RelayRoots: rig.fake.CAPool(), Notify: sent}
	t.Cleanup(l.Close)
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := d.call("GET", "/api/state", ""); st != http.StatusOK {
		t.Fatalf("the console after a restart: %d", st)
	}
	if got := sent.signIns(1); len(got) != 1 {
		t.Errorf("notifications %q after a restart, want none more", got)
	}
}

// A change of level builds new guards that share what the last ones remember: an address announced at the LAN level
// isn't announced again, even with its saved record gone.
func TestAChangeOfLevelKeepsAnnouncedAddresses(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	rm.guard.SignIns = &server.SignIns{}
	rm.open(t, "192.168.1.20")
	if err := os.Remove(filepath.Join(rm.dir, seenFile)); err != nil {
		t.Fatal(err)
	}
	remembered := rm.guard.SignIns
	rm.restart()
	rm.guard.SignIns = remembered
	rm.open(t, "192.168.1.20")
	if got := rm.notes.signIns(1); len(got) != 1 {
		t.Errorf("notifications %q, want one", got)
	}
}
