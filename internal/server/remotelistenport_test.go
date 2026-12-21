package server_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// With a listen port, the Internet level listens there while devices still address the public port: the router
// forwards 443 to it when something else on the Mac has 443.
func TestInternetLevelListensOnTheForwardedPort(t *testing.T) {
	testharness.Parallel(t)
	l, dir := remoteListener(t)
	certs := t.TempDir()
	cert := writeCert(t, certs, 1)
	listen := freePort(t)
	r := internetConfig(443, certs)
	r.Internet.ListenPort = listen
	if err := l.Apply(r); err != nil {
		t.Fatal(err)
	}
	if _, err := handshake(t, listen, internetName); err != nil {
		t.Fatalf("nothing serves TLS on the listen port: %v", err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", listen))
		},
	}}
	tok, _ := server.ReadRemoteToken(dir)
	get := func(host string) int {
		req, _ := http.NewRequest("GET", "https://"+internetName+"/api/state", nil)
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+string(tok))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	// By the public address (443, so no port): past the Host check, and locked until a passkey is approved.
	if code := get(internetName); code != http.StatusNotFound {
		t.Errorf("by the public address: %d", code)
	}
	// By the port the Mac listens on: no device opens that, so it isn't the console's address.
	if code := get(fmt.Sprintf("%s:%d", internetName, listen)); code != http.StatusForbidden {
		t.Errorf("by the listen port: %d", code)
	}
	links, err := l.Links()
	if want := "[{Internet https://" + internetName + "}]"; err != nil || fmt.Sprint(links) != want {
		t.Errorf("links %v %v, want %s", links, err, want)
	}
}

// When the port is taken, the Internet level says how to get round it.
func TestInternetPortTakenSaysWhatToDo(t *testing.T) {
	testharness.Parallel(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port
	l, _ := remoteListener(t)
	l.BindRetry = 100 * time.Millisecond
	certs := t.TempDir()
	writeCert(t, certs, 1)
	err = l.Apply(internetConfig(port, certs))
	if err == nil || !strings.Contains(err.Error(), "the port on the Mac") {
		t.Errorf("error: %v", err)
	}
}

// The listen port is a change to confirm, never one that narrows; it leaves passkeys alone (they hold to the public
// port), and one the same as the public port is no listen port at all.
func TestListenPortChange(t *testing.T) {
	testharness.Parallel(t)
	cur := config.Remote{Internet: config.Internet{Enabled: true, Hostname: internetName, Port: 443}}
	store := &passkey.Store{Dir: t.TempDir()}
	code, _ := store.NewEnrollment()
	if _, err := store.AddPending(code, internetName, webauthn.Credential{ID: []byte("phone")}, "Safari", "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	s := server.SettingsOf(cur)
	s.ListenPort = 8443
	ch, err := server.PlanRemoteChange(cur, s, store)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Remote.Internet.ListenPort != 8443 || ch.Remote.Internet.Port != 443 || ch.Remote.Internet.Listen() != 8443 {
		t.Errorf("the block: %+v", ch.Remote.Internet)
	}
	if server.Narrows(cur, ch.Remote) {
		t.Error("a new listen port narrows")
	}
	if ch.PasskeyWarning != "" {
		t.Errorf("passkey warning %q", ch.PasskeyWarning)
	}
	if d := ch.Describe(); !strings.Contains(d, "Port on the Mac: 443 (the same) → 8443") {
		t.Errorf("described:\n%s", d)
	}

	s.ListenPort = 443
	if ch, _ := server.PlanRemoteChange(cur, s, store); ch.Remote.Internet.ListenPort != 0 {
		t.Errorf("the same as the port: %d", ch.Remote.Internet.ListenPort)
	}
	s.ListenPort = 70000
	if _, err := server.PlanRemoteChange(cur, s, store); err == nil {
		t.Error("70000 is a port")
	}
}
