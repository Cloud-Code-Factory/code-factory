package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/relay"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Two Macs signed in to one Code Factory Cloud account: the first to open a relay tunnel keeps the relay hostname, and
// the second is refused until the first lets it go.

// secondMac is another Mac signed in to rig's account. It sends no name, so a refusal
// that names rig's says "Mac 1".
func (rig *relayRig) secondMac(t *testing.T) *relayRig {
	t.Helper()
	second := startRelayAt(t, rig.fake, "")
	rig.fake.SignInMac(t, second.dir)
	return second
}

// openDevice is a device's connection to the console through the relay, kept open: each call sends a request on it and
// reads the answer, failing when the connection has closed.
func (rig *relayRig) openDevice(t *testing.T) func(when string) {
	t.Helper()
	conn, err := rig.fake.DialDevice(relayName, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	answers := bufio.NewReader(conn)
	return func(when string) {
		t.Helper()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: "+relayName+"\r\n\r\n"); err != nil {
			t.Fatalf("%s: the device's connection: %v", when, err)
		}
		resp, err := http.ReadResponse(answers, nil)
		if err != nil {
			t.Fatalf("%s: the device's connection: %v", when, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// refusedByMac1 is the status of a Mac refused the hostname "Mac 1" holds: reconnecting, with the relay's sentence.
func refusedByMac1(st server.RelayStatus) bool {
	return st.State == server.RelayReconnecting && strings.Contains(st.Error, "Your relay hostname is in use by Mac 1")
}

// The second Mac turns the Relay level on while the first has it: it says reconnecting and why, tries again less and
// less often, and connects once the first turns the level off. The first's tunnel, and a device's connection through
// it, carry on throughout.
func TestRelaySecondMacWaitsForTheHostname(t *testing.T) {
	testharness.Parallel(t)
	first := quickRelay(t, "")
	if err := first.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	first.waitRelay(t, "the first Mac", relayIs(server.RelayConnected))
	ask := first.openDevice(t)
	ask("before the second Mac")
	firstTunnels := tunnelRequests(first.fake)

	second := first.secondMac(t)
	const retry, longest = 40 * time.Millisecond, 320 * time.Millisecond
	second.l.RelayRetry, second.l.RelayRetryMax, second.l.RelayCheck = retry, longest, 20*time.Millisecond
	if err := second.sw.SetRelay(ctx(t), true); !cloud.Is(err, cloud.CodeHostnameInUse) {
		t.Fatalf("turning it on at the second Mac: %v, want %s", err, cloud.CodeHostnameInUse)
	}
	if st := second.sw.RelayStatus(); !refusedByMac1(st) {
		t.Fatalf("the second Mac's status: %+v", st)
	}

	// The app calls Retry every few seconds; here, all the time, so the waits between tries are the backoff's own.
	// Waits are up to a quarter short of 40, 80, 160 and then 320 ms.
	const tries = 8
	deadline := time.Now().Add(20 * time.Second)
	for len(first.fake.TunnelRefusals()) < tries {
		if time.Now().After(deadline) {
			t.Fatalf("%d refusals", len(first.fake.TunnelRefusals()))
		}
		second.l.Retry()
		if st := second.sw.RelayStatus(); !refusedByMac1(st) {
			t.Fatalf("the second Mac's status after trying again: %+v", st)
		}
		time.Sleep(2 * time.Millisecond)
	}
	refusals := first.fake.TunnelRefusals()
	grew := true // whether every wait after they reached the longest was as long as if they had kept doubling
	for i := 1; i < tries; i++ {
		if code := refusals[i].Code; code != cloud.CodeHostnameInUse {
			t.Errorf("refusal %d: %s", i, code)
		}
		doubled := retry << (i - 1)
		wait, want := refusals[i].At.Sub(refusals[i-1].At), min(doubled, longest)
		// A few ms' grace: a wait is reckoned from when the Mac heard the refusal before, not when the relay gave it.
		if wait < want*3/4-5*time.Millisecond {
			t.Errorf("wait %d was %s, want about %s", i, wait, want)
		}
		if doubled > longest && wait < doubled*3/4 {
			grew = false
		}
	}
	// Were they to double on, the last three would be 640, 1280 and 2560 ms, less up to a quarter. A busy machine adds
	// to every wait, so only one of the three need be shorter than that.
	if grew {
		t.Errorf("the waits grew past the longest, %s", longest)
	}

	ask("after the second Mac was refused")
	if st := first.sw.RelayStatus(); st.State != server.RelayConnected {
		t.Errorf("the first Mac's status: %+v", st)
	}
	if n := first.fake.Tunnels(); n != 1 {
		t.Errorf("%d tunnels open, want the first Mac's alone", n)
	}
	// Every other request for tunnel credentials was the second Mac's, one a try: the first never dialed again.
	if n := tunnelRequests(first.fake) - firstTunnels; n != len(first.fake.TunnelRefusals()) {
		t.Errorf("%d tunnel credentials asked for, for %d refusals", n, len(first.fake.TunnelRefusals()))
	}

	if err := first.sw.SetRelay(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	second.waitRelay(t, "the first Mac let the hostname go", func(st server.RelayStatus) bool {
		second.l.Retry()
		return st.State == server.RelayConnected && st.Hostname == relayName
	})
	if code, _, err := second.device(relayName, "/"); err != nil || code != http.StatusNotFound {
		t.Errorf("a device at the second Mac: %d, %v", code, err)
	}
}

// A Mac whose tunnel drops, and finds another Mac has the hostname when it dials again, says so and waits its turn,
// without asking for new tunnel credentials: its own aren't what was refused.
func TestRelayMacLosesTheHostnameWhileItsTunnelIsDown(t *testing.T) {
	testharness.Parallel(t)
	first := quickRelay(t, "")
	second := first.secondMac(t)
	// It dials again only when woken, so the first Mac gets in before it.
	second.l.RelayRetry, second.l.RelayRetryMax = time.Hour, time.Hour
	if err := second.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	second.waitRelay(t, "on", relayIs(server.RelayConnected))
	first.fake.DropTunnel()
	second.waitRelay(t, "dropped", relayIs(server.RelayReconnecting))
	if err := first.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	asked := tunnelRequests(first.fake)

	second.l.Wake()
	second.waitRelay(t, "refused", refusedByMac1)
	if n := tunnelRequests(first.fake) - asked; n != 0 {
		t.Errorf("%d new tunnel credentials asked for", n)
	}
	if n := len(first.fake.TunnelRefusals()); n != 1 {
		t.Errorf("%d refusals, want 1", n)
	}
	if st := first.sw.RelayStatus(); st.State != server.RelayConnected {
		t.Errorf("the first Mac's status: %+v", st)
	}

	if err := first.sw.SetRelay(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	second.waitRelay(t, "the first Mac let the hostname go", func(st server.RelayStatus) bool {
		second.l.Wake()
		return st.State == server.RelayConnected
	})
}

// Two Macs signed in from their consoles: the second's status names the first by the name its sign-in sent, on the Mac
// only.
func TestRelaySecondMacNamesTheFirst(t *testing.T) {
	testharness.Parallel(t)
	first := startRelay(t, relayAccount, "")
	second := startRelayAt(t, first.fake, "")
	first.fake.SignInAfter(0)
	for rig, name := range map[*relayRig]string{first: "Zoë's Mac mini", second: "Sam's MacBook"} {
		rig.srv.MacName = func(context.Context) string { return name }
		rig.signInFromConsole(t)
	}
	if err := first.sw.SetRelay(ctx(t), true); err != nil {
		t.Fatal(err)
	}
	if err := second.sw.SetRelay(ctx(t), true); !cloud.Is(err, cloud.CodeHostnameInUse) {
		t.Fatalf("turning it on at the second Mac: %v", err)
	}
	if st := second.sw.RelayStatus(); !strings.Contains(st.Error, "in use by Zoë's Mac mini:") {
		t.Errorf("the second Mac's status: %+v", st)
	}
}

// signInFromConsole signs rig's Mac in from its console, and waits until it is.
func (rig *relayRig) signInFromConsole(t *testing.T) {
	t.Helper()
	call := func(method, path string) (st server.CloudStatus) {
		r := httptestRequest(method, path, "127.0.0.1:7390")
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Origin", "http://127.0.0.1:7390")
		r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
		w := serve(rig.srv, r)
		if err := json.Unmarshal(w.Body.Bytes(), &st); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return st
	}
	call("POST", "/api/cloud/sign-in")
	for deadline := time.Now().Add(15 * time.Second); !call("GET", "/api/cloud").SignedIn; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not signed in")
		}
	}
}

// The same Mac dialing again replaces its own old tunnel, which the relay may not have noticed is dead.
func TestRelaySameMacReplacesItsTunnel(t *testing.T) {
	testharness.Parallel(t)
	fake := testharness.StartCloud(t, relayAccount)
	dir := t.TempDir()
	fake.SignInMac(t, dir)
	client := &cloud.Client{Address: fake.URL, Dir: dir}
	dial := func() *relay.Tunnel {
		t.Helper()
		creds, err := client.TunnelCredentials(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		tun, err := relay.Dial(ctx(t), creds, fake.CAPool())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tun.Close() })
		return tun
	}
	old := dial()
	tun := dial()
	select {
	case <-old.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the Mac's old tunnel is still open")
	}
	if err := tun.Ping(5 * time.Second); err != nil {
		t.Errorf("the new tunnel: %v", err)
	}
	if n := fake.Tunnels(); n != 1 {
		t.Errorf("%d tunnels open, want 1", n)
	}
}
