package server_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// hold takes port on 127.0.0.1 as another process would, until the returned func releases it. The release returns
// once the port is free (closeAndWait).
func hold(t *testing.T, port int) func() {
	t.Helper()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return func() { closeAndWait(ln) }
}

// A port held a moment longer (the old listener still closing, a second process starting) doesn't leave the level
// off: the bind is tried again for a few seconds, and the level comes up.
func TestApplyRetriesAPortInUse(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	release := hold(t, rig.lanPort)
	time.AfterFunc(500*time.Millisecond, release)
	next := rig.sw.Cfg.RemoteAccess()
	next.LAN.Enabled = true
	if err := rig.sw.SetRemote(next); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rig.l.Level() != config.LevelLAN || rig.l.Err() != "" {
		t.Errorf("level %q, err %q", rig.l.Level(), rig.l.Err())
	}
}

// A port held past the retry window fails Apply with "address in use"; once it is free, the next Watch tick (Sync)
// brings the level up and the error clears.
func TestAFailedLevelIsRetriedInTheBackground(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	rig.l.BindRetry = 200 * time.Millisecond
	release := hold(t, rig.lanPort)
	next := rig.sw.Cfg.RemoteAccess()
	next.LAN.Enabled = true
	err := rig.sw.SetRemote(next)
	if err == nil || !strings.Contains(err.Error(), "address already in use") {
		t.Fatalf("apply: %v", err)
	}
	if rig.l.Level() != "" || rig.l.Err() == "" {
		t.Fatalf("level %q, err %q", rig.l.Level(), rig.l.Err())
	}
	// Still taken: a tick changes nothing.
	rig.sw.Sync()
	if rig.l.Level() != "" || rig.l.Err() == "" {
		t.Fatalf("still taken: level %q, err %q", rig.l.Level(), rig.l.Err())
	}
	release()
	rig.sw.Sync()
	if rig.l.Level() != config.LevelLAN || rig.l.Err() != "" || !listening(rig.lanPort) {
		t.Errorf("after the port is free: level %q, err %q", rig.l.Level(), rig.l.Err())
	}
}

// A background retry starts only the level that is down: the one already up keeps serving its connections.
func TestBackgroundRetryLeavesAnUpLevelAlone(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	rig.l.BindRetry = 100 * time.Millisecond
	certs := t.TempDir()
	writeCert(t, certs, 1)
	inPort := freePort(t)
	release := hold(t, inPort)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", rig.lanPort))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	next := rig.sw.Cfg.RemoteAccess()
	next.Internet = config.Internet{Enabled: true, Hostname: internetName, Port: inPort,
		CertFile: filepath.Join(certs, "cert.pem"), KeyFile: filepath.Join(certs, "key.pem")}
	if err := rig.sw.SetRemote(next); err == nil || !strings.Contains(err.Error(), "the port on the Mac") {
		t.Fatalf("apply: %v", err)
	}
	if rig.l.Level() != config.LevelLAN {
		t.Fatalf("level %q", rig.l.Level())
	}
	conn.Close()
	conn, err = net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", rig.lanPort))
	if err != nil {
		t.Fatal(err)
	}
	release()
	rig.sw.Sync()
	if rig.l.Err() != "" || rig.l.InternetHost() == "" {
		t.Fatalf("after the port is free: err %q, internet %q", rig.l.Err(), rig.l.InternetHost())
	}
	// The LAN connection opened before the retry still gets an answer.
	fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: 127.0.0.1:%d\r\n\r\n", rig.lanPort)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 12)
	if _, err := io.ReadFull(conn, buf); err != nil || !strings.HasPrefix(string(buf), "HTTP/1.1") {
		t.Errorf("the LAN connection after the retry: %q %v", buf, err)
	}
}

// Re-applying a changed remote block on the same port while devices are connected (an idle keep-alive, a raw
// connection) succeeds.
func TestReapplyOnTheSamePortWithDevicesConnected(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	url := fmt.Sprintf("http://127.0.0.1:%d/", rig.lanPort)
	client := &http.Client{}
	for i := 0; i < 5; i++ {
		resp, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		raw, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", rig.lanPort))
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		next := rig.sw.Cfg.RemoteAccess()
		next.AllowTerminal = !next.AllowTerminal
		if err := rig.sw.SetRemote(next); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		if rig.l.Level() != config.LevelLAN || rig.l.Err() != "" {
			t.Fatalf("round %d: level %q err %q", i, rig.l.Level(), rig.l.Err())
		}
	}
}

// An error other than a port in use (a missing certificate file) isn't tried again during Apply, and shows in Err.
func TestABadCertificateIsNotRetried(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	missing := filepath.Join(t.TempDir(), "gone")
	next := rig.sw.Cfg.RemoteAccess()
	next.Internet = config.Internet{Enabled: true, Hostname: internetName, Port: freePort(t), CertFile: missing, KeyFile: missing}
	start := time.Now()
	if err := rig.sw.SetRemote(next); err == nil {
		t.Fatal("no error")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("apply took %v", d)
	}
	if !strings.Contains(rig.l.Err(), "gone") {
		t.Errorf("err %q", rig.l.Err())
	}
	rig.sw.Sync()
	if !strings.Contains(rig.l.Err(), "gone") {
		t.Errorf("after a tick: err %q", rig.l.Err())
	}
}

// Close while Apply is still trying a port in use doesn't wait out the retries: the Apply gives up at once, and
// nothing listens after.
func TestCloseCutsShortApplysBindRetries(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	rig.l.BindRetry = 20 * time.Second
	hold(t, rig.lanPort)
	next := rig.sw.Cfg.RemoteAccess()
	next.LAN.Enabled = true
	applied := make(chan error, 1)
	go func() { applied <- rig.l.Apply(next) }()
	time.Sleep(200 * time.Millisecond) // Apply is retrying the port
	start := time.Now()
	rig.l.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Close waited %v", d)
	}
	select {
	case err := <-applied:
		if err == nil || !strings.Contains(err.Error(), "address already in use") {
			t.Errorf("apply: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Apply still retrying after Close")
	}
	if rig.l.Level() != "" || rig.l.Err() != "" {
		t.Errorf("after Close: level %q, err %q", rig.l.Level(), rig.l.Err())
	}
}

// With both levels' ports taken, the two levels are retried side by side: Apply gives up after about one BindRetry,
// not one per level.
func TestBothLevelsShareOneRetryWindow(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	rig.l.BindRetry = time.Second
	certs := t.TempDir()
	writeCert(t, certs, 1)
	inPort := freePort(t)
	hold(t, rig.lanPort)
	hold(t, inPort)
	next := rig.sw.Cfg.RemoteAccess()
	next.LAN.Enabled = true
	next.Internet = config.Internet{Enabled: true, Hostname: internetName, Port: inPort,
		CertFile: filepath.Join(certs, "cert.pem"), KeyFile: filepath.Join(certs, "key.pem")}
	start := time.Now()
	err := rig.l.Apply(next)
	d := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "the LAN level") || !strings.Contains(err.Error(), "the Internet level") {
		t.Fatalf("apply: %v", err)
	}
	if d < time.Second || d > 1800*time.Millisecond {
		t.Errorf("apply took %v, want about one BindRetry (1s)", d)
	}
}
