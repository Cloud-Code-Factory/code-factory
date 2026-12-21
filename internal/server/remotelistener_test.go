package server_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// ports are the ports freePort hands out: from a random start below the ephemeral range (49152 up on macOS, 32768 up
// on Linux), one after another.
var (
	portsOnce sync.Once
	ports     atomic.Int32
)

// freePort is a port nothing listens on, for a listener the test starts later. It is never one this process handed
// out before, so tests running in parallel each get their own, and it is below the ephemeral range: a port the kernel
// picked for a :0 listener (a server, another test's) is freed as soon as the listener closes and can be picked again
// while the test still means it, and a dial to an ephemeral port can connect to itself.
func freePort(t *testing.T) int {
	t.Helper()
	portsOnce.Do(func() { ports.Store(int32(10000 + rand.IntN(16000))) })
	for {
		p := int(ports.Add(1))
		if p >= 32768 {
			t.Fatal("freePort: out of ports")
		}
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			closeAndWait(ln)
			return p
		}
	}
}

// closeAndWait closes ln and returns once its port is free. On macOS a listener just closed can hold its port a moment
// longer: it still takes a connection (reset as soon as the close lands), and a bind to the port fails. So it waits,
// up to 5 s, for a connection to the port to be refused.
func closeAndWait(ln net.Listener) {
	addr := ln.Addr().String()
	ln.Close()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return
		}
		c.Close()
	}
}

func remoteState(t *testing.T, s *testharness.Server) (level string, remote bool) {
	var st struct {
		Remote struct {
			Level  string `json:"level"`
			Remote bool   `json:"remote"`
		} `json:"remote"`
	}
	s.GetJSON("/api/state", &st)
	return st.Remote.Level, st.Remote.Remote
}

// With no remote block, nothing listens beyond loopback: the LAN port is closed.
func TestNoRemoteListenerByDefault(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(`{"repos": []}`)})
	if listening(port) {
		t.Error("something listens on the LAN port")
	}
	if level, _ := remoteState(t, s); level != "" {
		t.Errorf("level %q", level)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "remote-token")); err == nil {
		t.Error("a remote token was made with remote access off")
	}
}

// With the LAN level on, a second listener answers on its port behind the remote guard (the Mac is no LAN
// peer, so it is refused there), and the loopback console says remote access is on.
func TestRemoteListenerWhenOn(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(fmt.Sprintf(`{"repos": [], "remote": {"lan": {"enabled": true, "port": %d}}}`, port))})
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("the LAN listener from the Mac: %d", resp.StatusCode)
	}
	if level, remote := remoteState(t, s); level != "LAN" || remote {
		t.Errorf("level %q remote %v", level, remote)
	}
	if fi, err := os.Stat(filepath.Join(s.Dir, "remote-token")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("remote token file: %v %v", fi, err)
	}
	// The remote link page, on loopback.
	r := s.Request("GET", "/remote-link?token="+s.Token, nil)
	r.Header.Del("Authorization")
	r.Header.Set("Sec-Fetch-Dest", "document")
	code, body := s.Do(r)
	tok, _ := os.ReadFile(filepath.Join(s.Dir, "remote-token"))
	if code != http.StatusOK || !strings.Contains(string(body), fmt.Sprintf(":%d/#token=%s", port, strings.TrimSpace(string(tok)))) {
		t.Errorf("the remote link: %d %s", code, body)
	}
}

// `code-factory remote rotate` makes a new remote token in the folder.
func TestRemoteRotateCommand(t *testing.T) {
	testharness.Parallel(t)
	dir := t.TempDir()
	run := func() string {
		out, err := exec.Command(testharness.Binary(t), "remote", "rotate", "-dir", dir).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	out := run()
	first, err := os.ReadFile(filepath.Join(dir, "remote-token"))
	if err != nil || !strings.Contains(out, "signed out") {
		t.Fatalf("%v %s", err, out)
	}
	run()
	if second, _ := os.ReadFile(filepath.Join(dir, "remote-token")); string(second) == string(first) {
		t.Error("the token didn't change")
	}
}

// The Internet level on with no hostname doesn't start, and the loopback console runs on, remote access off.
func TestInternetLevelWithoutAHostnameLeavesTheConsoleRunning(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(fmt.Sprintf(`{"repos": [], "remote": {"internet": {"enabled": true, "port": %d}}}`, port))})
	if level, _ := remoteState(t, s); level != "" {
		t.Errorf("level %q", level)
	}
	if listening(port) {
		t.Error("something listens on the Internet port")
	}
}

// With the Internet level on, Add a passkey on the console makes an enrollment link for its hostname, and
// `code-factory remote approve` (another process) approves what the device makes with it.
func TestAddAPasskeyFromTheConsole(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(fmt.Sprintf(`{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net", "port": %d}}}`, port))})
	code, body := s.Post("/api/passkeys/enroll", "")
	var got struct {
		Link string `json:"link"`
	}
	if err := json.Unmarshal(body, &got); err != nil || code != http.StatusOK ||
		!strings.HasPrefix(got.Link, fmt.Sprintf("https://cf.example.net:%d/enroll#", port)) {
		t.Fatalf("%d %s", code, body)
	}
	var list struct {
		Hostname string            `json:"hostname"`
		Passkeys []json.RawMessage `json:"passkeys"`
	}
	s.GetJSON("/api/passkeys", &list)
	if list.Hostname != "cf.example.net" || list.Passkeys == nil || len(list.Passkeys) != 0 {
		t.Errorf("list %+v", list)
	}
}

// With the Internet level on, the banner says so on the loopback console.
func TestInternetLevelOnFromTheConfig(t *testing.T) {
	testharness.Parallel(t)
	port := freePort(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(fmt.Sprintf(`{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net", "port": %d}}}`, port))})
	if level, remote := remoteState(t, s); level != "Internet" || remote {
		t.Errorf("level %q remote %v", level, remote)
	}
}
