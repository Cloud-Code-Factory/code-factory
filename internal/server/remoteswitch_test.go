package server_test

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// listening says whether a listener on 127.0.0.1:port takes connections. A connection that comes up and is dropped at
// once isn't one: on macOS a listener closed a moment ago (a level just turned off, freePort's own) can still take a
// connection, which is reset as soon as the close lands. A live listener (the remote levels' HTTP and TLS servers)
// keeps it open, waiting for the client to speak first.
func listening(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	_, err = c.Read(make([]byte, 1))
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// The menu bar's switch: choosing LAN starts the LAN listener without a restart, Off stops it, and the config file
// keeps the choice. The loopback console answers throughout.
func TestRemoteSwitchTurnsTheListenerOnAndOff(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"repos": [], "remote": {"lan": {"port": %d}}}`, port)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte("t")})
	local := httptest.NewServer(h)
	defer local.Close()
	l := &server.RemoteListener{Server: h, Dir: dir, Bind: "127.0.0.1"}
	defer l.Close()
	sw := server.RemoteSwitch{Cfg: cfg, Listener: l}
	consoleUp := func(when string) {
		t.Helper()
		resp, err := http.Get(local.URL + "/")
		if err != nil {
			t.Fatalf("%s: the loopback console: %v", when, err)
		}
		resp.Body.Close()
	}

	if sw.Level() != "" || listening(port) {
		t.Fatal("remote access is on at the start")
	}
	if err := sw.SetLevel(config.LevelLAN); err != nil {
		t.Fatal(err)
	}
	consoleUp("after LAN")
	if sw.Level() != "LAN" || !listening(port) {
		t.Errorf("after LAN: level %q, listening %v", sw.Level(), listening(port))
	}
	if again, _ := config.Load(path); again.RemoteAccess().Level() != "LAN" {
		t.Error("the config file doesn't say LAN")
	}
	if err := sw.SetLevel(config.LevelOff); err != nil {
		t.Fatal(err)
	}
	consoleUp("after Off")
	if sw.Level() != "" || listening(port) {
		t.Errorf("after Off: level %q, listening %v", sw.Level(), listening(port))
	}
	if again, _ := config.Load(path); again.RemoteAccess().On() {
		t.Error("the config file still has remote access on")
	}
	if got := sw.Levels(); len(got) != 2 {
		t.Errorf("levels %q", got)
	}
}

// Rotate from the menu signs every remote device out: the old remote token gets 401.
func TestRemoteSwitchRotate(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	sw := server.RemoteSwitch{Listener: &server.RemoteListener{Server: rm.server, Dir: rm.dir}}
	if err := sw.Rotate(); err != nil {
		t.Fatal(err)
	}
	if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusUnauthorized {
		t.Errorf("the old remote token: %d", w.Code)
	}
}
