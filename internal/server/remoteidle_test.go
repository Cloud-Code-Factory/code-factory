package server_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// get sends a keep-alive GET on conn and reads its whole answer: the connection stays open for the next request.
func get(t *testing.T, conn net.Conn, br *bufio.Reader, host string) *http.Response {
	t.Helper()
	fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\n\r\n", host)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp
}

// A connection that stays quiet between requests past the idle time is closed: idle connections from the Internet
// don't pile up. One still in use isn't.
func TestTheRemoteListenerClosesAnIdleConnection(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	rig.l.IdleTimeout = 300 * time.Millisecond
	next := rig.sw.Cfg.RemoteAccess()
	next.AllowTerminal = !next.AllowTerminal // a fresh listener, with the idle time above
	if err := rig.sw.SetRemote(next); err != nil {
		t.Fatal(err)
	}
	host := fmt.Sprintf("127.0.0.1:%d", rig.lanPort)
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	get(t, conn, br, host)
	time.Sleep(100 * time.Millisecond)
	get(t, conn, br, host) // within the idle time: the same connection answers
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	start := time.Now()
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("an idle connection: %v, want it closed", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("closed after %v", d)
	}
}

// The idle time is 2 minutes unless set.
func TestTheRemoteListenersIdleTimeIsTwoMinutes(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	host := fmt.Sprintf("127.0.0.1:%d", rig.lanPort)
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	get(t, conn, br, host)
	// Still open a moment later: nothing closes it before the idle time.
	conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := br.ReadByte(); err == io.EOF {
		t.Error("closed at once")
	}
}

// Request headers over 64 KiB are refused, at both levels; headers under it are read as usual.
func TestTheRemoteListenerRefusesOversizedHeaders(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	send := func(size int) int {
		t.Helper()
		req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/", rig.lanPort), nil)
		req.Header.Set("X-Filler", strings.Repeat("x", size))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := send(80 << 10); code != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("80 KiB of headers: %d, want 431", code)
	}
	// 403: read whole, and refused by the guard (the Mac is no LAN peer).
	if code := send(32 << 10); code != http.StatusForbidden {
		t.Errorf("32 KiB of headers: %d, want 403", code)
	}

	l, _ := remoteListener(t)
	certs := t.TempDir()
	writeCert(t, certs, 1)
	port := freePort(t)
	if err := l.Apply(internetConfig(port, certs)); err != nil {
		t.Fatal(err)
	}
	c, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port), &tls.Config{ServerName: internetName, InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s:%d\r\nX-Filler: %s\r\n\r\n", internetName, port, strings.Repeat("x", 80<<10))
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil || resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("80 KiB of headers at the Internet level: %v %v, want 431", resp, err)
	}
}

// A live terminal held open through the remote listener past its idle time stays open, and still answers: the
// idle time is only between requests, and no whole-request deadline is set.
func TestALiveTerminalOutlastsTheRemoteIdleTime(t *testing.T) {
	testharness.Parallel(t)
	certs := t.TempDir()
	cert := writeCert(t, certs, 1)
	port := freePort(t)
	remote, _ := json.Marshal(map[string]any{"allowTerminal": true, "internet": map[string]any{"enabled": true,
		"hostname": internetName, "port": port, "certFile": filepath.Join(certs, "cert.pem"), "keyFile": filepath.Join(certs, "key.pem")}})
	s, _ := widgets(t, testharness.Options{Remote: remote, RemoteIdle: 300 * time.Millisecond})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	ps := &passkey.Store{Dir: s.Dir}
	enroll, err := ps.NewEnrollment()
	if err != nil {
		t.Fatal(err)
	}
	pk, err := ps.AddPending(enroll, internetName, webauthn.Credential{ID: []byte("phone")}, "Safari", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Approve(pk.ID); err != nil {
		t.Fatal(err)
	}
	session, _, err := ps.SignIn(internetName, []byte("phone"), 1)
	if err != nil {
		t.Fatal(err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
		},
	}}
	origin := fmt.Sprintf("https://%s:%d", internetName, port)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(origin, "https")+"/api/term?job="+j.ID+"&cols=100&rows=30",
		&websocket.DialOptions{HTTPClient: client, Subprotocols: []string{"code-factory.v1"},
			HTTPHeader: http.Header{"Origin": {origin}, "Cookie": {server.SessionCookie + "=" + session}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	var seen strings.Builder
	readUntil := func(want string) {
		t.Helper()
		for !strings.Contains(seen.String(), want) {
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("reading for %q: %v (got %q)", want, err, seen.String())
			}
			seen.Write(data)
		}
	}
	readUntil("fake claude: session " + j.SessionID)
	time.Sleep(time.Second) // past the idle time, with nothing sent either way
	if err := c.Write(ctx, websocket.MessageBinary, []byte("after-the-idle-time\r")); err != nil {
		t.Fatal(err)
	}
	readUntil("got: after-the-idle-time")
}
