package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A live terminal opened from another device lasts only as long as what let the device in (#52): the passkey session,
// the remote token, the level it came through and the live terminal being allowed there. The Mac's own terminals, and
// the session in the window, are touched by none of it.

const accessEnded = "access ended"

// liveTerminal is one open terminal, as the page holds it.
type liveTerminal struct {
	t    *testing.T
	c    *websocket.Conn
	name string
}

// says types a line and waits for the window's cat to answer it: the terminal is open and works.
func (lt liveTerminal) says(line string) {
	lt.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := lt.c.Write(ctx, websocket.MessageBinary, []byte(line+"\r")); err != nil {
		lt.t.Fatalf("%s: typing: %v", lt.name, err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), line) {
		_, b, err := lt.c.Read(ctx)
		if err != nil {
			lt.t.Fatalf("%s: reading for %q: %v", lt.name, line, err)
		}
		seen.Write(b)
	}
}

// ended waits for the server to close the terminal, saying the device's access ended.
func (lt liveTerminal) ended(within time.Duration) {
	lt.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	for {
		_, _, err := lt.c.Read(ctx)
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			lt.t.Errorf("%s: still open after %s", lt.name, within)
		} else if websocket.CloseStatus(err) != term.CloseAccess || !strings.Contains(err.Error(), accessEnded) {
			lt.t.Errorf("%s: closed with %v, want %d %q", lt.name, err, term.CloseAccess, accessEnded)
		}
		return
	}
}

// catJob gives s a tmux server of its own with one running job in it, whose window echoes what is typed, and its live
// terminals. It returns how many terminals are attached there.
func catJob(t *testing.T, s *server.Server, cfg *config.Config) func() int {
	t.Helper()
	tm := ownTmux(t)
	pane, err := tm.Run(ctx(t), "new-session", "-d", "-s", "code-factory", "-n", "acme-widgets-3", "-P", "-F", "#{pane_id}", "cat")
	if err != nil {
		t.Fatal(err)
	}
	pane = strings.TrimSpace(pane)
	store, err := cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(cfstate.Job{ID: "j1", Repo: "acme/widgets", Kind: "issues", Numbers: []int{3}, Name: "acme-widgets-3",
		Status: cfstate.Working, Pane: pane}); err != nil {
		t.Fatal(err)
	}
	s.Jobs = &jobs.Manager{Cfg: cfg, Store: store, Tmux: tm}
	s.Terms = term.New(tm)
	return func() int {
		out, err := tm.Run(context.Background(), "list-clients", "-F", "x")
		if err != nil {
			t.Fatal(err)
		}
		if w, err := tm.Run(context.Background(), "list-panes", "-t", pane, "-F", "#{pane_dead}"); err != nil || strings.TrimSpace(w) != "0" {
			t.Errorf("the job's window: %q %v", w, err)
		}
		return strings.Count(out, "x")
	}
}

func openTerminal(t *testing.T, name, base string, hc *http.Client, host string, h http.Header, protocols ...string) liveTerminal {
	t.Helper()
	c, resp, err := websocket.Dial(ctx(t), base+"/api/term?job=j1&cols=100&rows=30", &websocket.DialOptions{HTTPClient: hc, Host: host,
		HTTPHeader: h, Subprotocols: append([]string{term.Subprotocol}, protocols...)})
	if err != nil {
		code := 0
		if resp != nil {
			code = resp.StatusCode
		}
		t.Fatalf("%s: %d %v", name, code, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	c.SetReadLimit(1 << 20)
	lt := liveTerminal{t: t, c: c, name: name}
	lt.says("hello-" + strings.ReplaceAll(name, " ", "-"))
	return lt
}

// macTerminal opens a terminal on the Mac's own console, on loopback with the local token.
func macTerminal(t *testing.T, local *httptest.Server) liveTerminal {
	t.Helper()
	return openTerminal(t, "the Mac", local.URL, nil, "127.0.0.1:7390", http.Header{"Origin": {"http://127.0.0.1:7390"}},
		"token."+strings.Repeat("a", 64))
}

// deviceTerminal opens a terminal on the device d, signed in, through the fake relay.
func (d *relayDevice) deviceTerminal(name string) liveTerminal {
	d.t.Helper()
	hc := d.rig.fake.DeviceClient()
	hc.Timeout = 0 // it would end the terminal
	return openTerminal(d.t, name, "https://"+relayName, hc, "", http.Header{"Origin": {relayOrigin},
		"Cookie": {server.SessionCookie + "=" + d.session}})
}

// signedIn is a new device with a passkey of its own, approved and signed in: the device and the passkey's ID.
func (rig *relayRig) signedIn(t *testing.T) (*relayDevice, string) {
	t.Helper()
	d, a := rig.phone(t), newAuthenticator(t, relayOrigin)
	id, st := d.register(a, rig.enrollLink(t))
	if st != http.StatusOK {
		t.Fatalf("register: %d", st)
	}
	if err := rig.passkeys.Approve(id); err != nil {
		t.Fatal(err)
	}
	if st := d.login(a); st != http.StatusOK {
		t.Fatalf("sign in: %d", st)
	}
	return d, id
}

func waitClients(t *testing.T, clients func() int, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for clients() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d terminals attached to tmux, want %d", clients(), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestADevicesTerminalsEndWithItsPasskeyAccess(t *testing.T) {
	testharness.Parallel(t)
	for name, c := range map[string]struct {
		end func(t *testing.T, rig *relayRig, d *relayDevice, id string)
		// others is whether a terminal opened with another passkey stays open.
		others bool
	}{
		"revoked on the console": {func(t *testing.T, rig *relayRig, _ *relayDevice, id string) {
			if st, b := rig.mac(t, "POST", "/api/passkeys/revoke", `{"id":"`+id+`"}`); st != http.StatusOK {
				t.Fatalf("revoke: %d %s", st, b)
			}
		}, true},
		"revoked by another process": {func(t *testing.T, rig *relayRig, _ *relayDevice, id string) {
			if err := (&passkey.Store{Dir: rig.dir}).Revoke(id); err != nil {
				t.Fatal(err)
			}
		}, true},
		"its devices signed out": {func(t *testing.T, rig *relayRig, _ *relayDevice, id string) {
			if st, b := rig.mac(t, "POST", "/api/passkeys/signout", `{"id":"`+id+`"}`); st != http.StatusOK {
				t.Fatalf("sign out its devices: %d %s", st, b)
			}
		}, true},
		"signed out on the device": {func(t *testing.T, _ *relayRig, d *relayDevice, _ string) {
			if st, b, _ := d.call("POST", "/api/passkey/signout", ""); st != http.StatusOK {
				t.Fatalf("sign out: %d %s", st, b)
			}
		}, true},
		"the live terminal turned off": {func(t *testing.T, rig *relayRig, _ *relayDevice, _ string) {
			if st, b := rig.mac(t, "POST", "/api/remote-access", settingsBody(config.LevelRelay, "", 443, false)); st != http.StatusOK {
				t.Fatalf("the live terminal off: %d %s", st, b)
			}
		}, false},
		"the level turned off": {func(t *testing.T, rig *relayRig, _ *relayDevice, _ string) {
			if err := rig.sw.SetRelay(ctx(t), false); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			rig := relayOn(t, `, "allowTerminal": true`)
			clients := catJob(t, rig.srv, rig.cfg)
			d, id := rig.signedIn(t)
			other, _ := rig.signedIn(t)
			mac, dev, dev2 := macTerminal(t, rig.local), d.deviceTerminal("the device"), other.deviceTerminal("another device")
			waitClients(t, clients, 3)
			c.end(t, rig, d, id)
			dev.ended(5 * time.Second)
			if c.others {
				dev2.says("still-here")
				waitClients(t, clients, 2)
			} else {
				dev2.ended(5 * time.Second)
				waitClients(t, clients, 1)
			}
			mac.says("the-mac-carries-on")
		})
	}
}

// A device whose access ended while its connection was lost finds that out from GET /api/term/access, which answers it
// while it may use the terminal; the terminal itself is refused before any upgrade.
func TestADeviceReconnectingIsToldItsAccessEnded(t *testing.T) {
	testharness.Parallel(t)
	for name, c := range map[string]struct {
		end  func(t *testing.T, rig *relayRig, d *relayDevice, id string)
		want int
	}{
		"signed out": {func(t *testing.T, _ *relayRig, d *relayDevice, _ string) {
			if st, b, _ := d.call("POST", "/api/passkey/signout", ""); st != http.StatusOK {
				t.Fatalf("sign out: %d %s", st, b)
			}
		}, http.StatusUnauthorized},
		"its passkey, the last one, revoked": {func(t *testing.T, rig *relayRig, _ *relayDevice, id string) {
			if st, b := rig.mac(t, "POST", "/api/passkeys/revoke", `{"id":"`+id+`"}`); st != http.StatusOK {
				t.Fatalf("revoke: %d %s", st, b)
			}
		}, http.StatusNotFound},
		"the live terminal turned off": {func(t *testing.T, rig *relayRig, _ *relayDevice, _ string) {
			if st, b := rig.mac(t, "POST", "/api/remote-access", settingsBody(config.LevelRelay, "", 443, false)); st != http.StatusOK {
				t.Fatalf("the live terminal off: %d %s", st, b)
			}
		}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			rig := relayOn(t, `, "allowTerminal": true`)
			catJob(t, rig.srv, rig.cfg)
			d, id := rig.signedIn(t)
			if st, b, _ := d.call("GET", "/api/term/access", ""); st != http.StatusOK {
				t.Fatalf("access while it stands: %d %s", st, b)
			}
			c.end(t, rig, d, id)
			// Turning the live terminal off starts the level again: until it is back, nothing answers.
			st, b := 0, []byte(nil)
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				if st, b = accessNow(d); st == c.want {
					break
				}
			}
			if st != c.want || !strings.Contains(string(b), `"error"`) {
				t.Fatalf("access once it ended: %d %s, want %d and why", st, b, c.want)
			}
			hc := d.rig.fake.DeviceClient()
			for _, job := range []string{"j1", "nope"} {
				conn, resp, err := websocket.Dial(ctx(t), "https://"+relayName+"/api/term?job="+job, &websocket.DialOptions{HTTPClient: hc,
					HTTPHeader: http.Header{"Origin": {relayOrigin}, "Cookie": {server.SessionCookie + "=" + d.session}}, Subprotocols: []string{term.Subprotocol}})
				if err == nil {
					_ = conn.CloseNow()
					t.Errorf("job %s: the terminal opened", job)
				} else if resp == nil || resp.StatusCode != c.want {
					t.Errorf("job %s: %v %v, want %d", job, resp, err, c.want)
				}
			}
		})
	}
}

// accessNow is the device's GET /api/term/access; 0 when nothing answered.
func accessNow(d *relayDevice) (int, []byte) {
	r, err := http.NewRequest("GET", "https://"+relayName+"/api/term/access", nil)
	if err != nil {
		d.t.Fatal(err)
	}
	r.Header.Set("Cookie", server.SessionCookie+"="+d.session)
	resp, err := d.rig.fake.DeviceClient().Do(r)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// A passkey session's terminals close when its 7 days are up, with nothing asked of the server meanwhile.
func TestADevicesTerminalEndsWhenItsSessionExpires(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, `, "allowTerminal": true`)
	clients := catJob(t, rig.srv, rig.cfg)
	d, _ := rig.signedIn(t)
	creds := rig.passkeys.Credentials(relayName)
	if len(creds) != 1 {
		t.Fatalf("%d passkeys", len(creds))
	}
	old := &passkey.Store{Dir: rig.dir, Now: func() time.Time { return time.Now().Add(4*time.Second - passkey.SessionTTL) }}
	session, _, err := old.SignIn(relayName, creds[0].ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	d.session = session
	mac, dev := macTerminal(t, rig.local), d.deviceTerminal("the device")
	dev.ended(10 * time.Second)
	waitClients(t, clients, 1)
	mac.says("the-mac-carries-on")
}

// Code Factory quitting ends no device's access: its terminals are cut off, as by a lost connection, and never told
// that it ended.
func TestQuittingDoesNotSayADevicesAccessEnded(t *testing.T) {
	testharness.Parallel(t)
	rig := relayOn(t, `, "allowTerminal": true`)
	catJob(t, rig.l.Server, rig.cfg)
	d, _ := rig.signedIn(t)
	dev := d.deviceTerminal("the device")
	rig.l.Close()
	for {
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _, err := dev.c.Read(rctx)
		cancel()
		if err == nil {
			continue
		}
		if websocket.CloseStatus(err) == term.CloseAccess {
			t.Errorf("closed with %v", err)
		}
		return
	}
}

// A LAN device's terminals, opened with the remote token, close when it is rotated, from the menu bar or by another
// process (`code-factory remote rotate`), and when the LAN level stops.
func TestALANDevicesTerminalsEndWithTheRemoteToken(t *testing.T) {
	testharness.Parallel(t)
	for name, end := range map[string]func(t *testing.T, l *server.RemoteListener, srv interface{ Close() error }){
		"rotated from the menu bar": func(t *testing.T, l *server.RemoteListener, _ interface{ Close() error }) {
			if err := (server.RemoteSwitch{Listener: l}).Rotate(); err != nil {
				t.Fatal(err)
			}
		},
		"rotated by another process": func(t *testing.T, l *server.RemoteListener, _ interface{ Close() error }) {
			if _, err := server.RotateRemoteToken(l.Dir); err != nil {
				t.Fatal(err)
			}
		},
		"the level stopped": func(t *testing.T, _ *server.RemoteListener, srv interface{ Close() error }) {
			if err := srv.Close(); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			l, dir := remoteListener(t)
			clients := catJob(t, l.Server, &config.Config{})
			local := httptest.NewServer(l.Server)
			t.Cleanup(local.Close)
			tok, err := server.ReadRemoteToken(dir)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ln := &handedIn{Listener: raw, device: netip.MustParseAddr("192.168.1.20")}
			g := &server.RemoteGuard{Port: 7391, Dir: dir, AllowTerminal: true, Hosts: func() []string { return []string{"studio.local"} }}
			srv := l.ServeLevel("LAN", ln, g, nil)
			t.Cleanup(func() { _ = srv.Close() })

			mac := macTerminal(t, local)
			dev := openTerminal(t, "the device", "http://"+raw.Addr().String(), nil, "studio.local:7391",
				http.Header{"Origin": {"http://studio.local:7391"}}, "token."+string(tok))
			waitClients(t, clients, 2)
			end(t, l, srv)
			dev.ended(5 * time.Second)
			waitClients(t, clients, 1)
			mac.says("the-mac-carries-on")
		})
	}
}
