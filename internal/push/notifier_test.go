package push_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/push"
)

const host = "cf.example.net"

// device adds an approved passkey with push notifications on at b.
func device(t *testing.T, s *passkey.Store, cred string, b *browser) string {
	t.Helper()
	code, _ := s.NewEnrollment()
	p, err := s.AddPending(code, host, webauthn.Credential{ID: []byte(cred)}, "phone", "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPush(p.ID, b.subscription("/"+cred)); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func notifier(t *testing.T, s *passkey.Store, b *browser, hostname string) *push.Notifier {
	t.Helper()
	keys, err := push.LoadKeys(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &push.Notifier{Sender: &push.Sender{Keys: keys, Client: b.srv.Client()}, Devices: s,
		Hostname: func() string { return hostname }}
}

type message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
}

// Each device with push notifications on gets the notification, its tap target the job's window or the console.
func TestNotifierSendsToEveryDevice(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	b := newBrowser(t)
	device(t, s, "phone", b)
	device(t, s, "tablet", b)
	n := notifier(t, s, b, host)
	if err := n.Notify(context.Background(), "code-factory: j1 failed", "its window closed", notify.Target{Job: "j1"}); err != nil {
		t.Fatal(err)
	}
	if err := n.Notify(context.Background(), "code-factory: a new device signed in", "203.0.113.9", notify.Target{}); err != nil {
		t.Fatal(err)
	}
	if len(b.bodies) != 4 {
		t.Fatalf("%d pushes, want 4", len(b.bodies))
	}
	var first, last message
	_ = json.Unmarshal(b.decrypt(t, b.bodies[0]), &first)
	_ = json.Unmarshal(b.decrypt(t, b.bodies[3]), &last)
	if first != (message{"code-factory: j1 failed", "its window closed", "/#/job/j1"}) {
		t.Errorf("job push %+v", first)
	}
	if last.URL != "/" {
		t.Errorf("sign-in push goes to %q, want the console", last.URL)
	}
}

// A subscription the push service says is gone is dropped; with the Internet level off, nothing is sent.
func TestNotifierDropsGoneAndNeedsTheInternetLevel(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	b := newBrowser(t)
	device(t, s, "phone", b)
	if err := notifier(t, s, b, "").Notify(context.Background(), "t", "b", notify.Target{}); err != nil {
		t.Fatal(err)
	}
	if len(b.bodies) != 0 {
		t.Fatal("pushed with the Internet level off")
	}
	b.status = http.StatusGone
	_ = notifier(t, s, b, host).Notify(context.Background(), "t", "b", notify.Target{})
	if got := s.PushDevices(host); len(got) != 0 {
		t.Errorf("the gone subscription stayed: %+v", got)
	}
}

type mac struct {
	mu  sync.Mutex
	got []string
}

func (m *mac) Notify(_ context.Context, title, _ string, _ notify.Target) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.got = append(m.got, title)
	return nil
}

// The Mac and every device get the same notification through the one fan-out; a push service that fails doesn't
// stop the Mac's.
func TestFanoutToTheMacAndTheDevices(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	ok, down := newBrowser(t), newBrowser(t)
	down.status = http.StatusInternalServerError
	device(t, s, "phone", ok)
	device(t, s, "tablet", down)
	keys, _ := push.LoadKeys(t.TempDir())
	client := ok.srv.Client()
	client.Transport.(*http.Transport).TLSClientConfig.RootCAs.AddCert(down.srv.Certificate())
	m := &mac{}
	n := notify.Fanout{Primary: m, Others: []notify.Notifier{&push.Notifier{
		Sender: &push.Sender{Keys: keys, Client: client}, Devices: s, Hostname: func() string { return host }}}}
	if err := n.Notify(context.Background(), "code-factory: j1 needs you", "a question", notify.Target{Job: "j1"}); err != nil {
		t.Fatal(err)
	}
	if len(m.got) != 1 {
		t.Fatalf("the Mac got %v", m.got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ok.mu.Lock()
		n := len(ok.bodies)
		ok.mu.Unlock()
		down.mu.Lock()
		d := len(down.bodies)
		down.mu.Unlock()
		if n == 1 && d == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ok.mu.Lock()
	defer ok.mu.Unlock()
	if len(ok.bodies) != 1 {
		t.Fatalf("the phone got %d pushes", len(ok.bodies))
	}
	var msg message
	_ = json.Unmarshal(ok.decrypt(t, ok.bodies[0]), &msg)
	if msg.Title != "code-factory: j1 needs you" || msg.URL != "/#/job/j1" {
		t.Errorf("the phone got %+v", msg)
	}
	if len(s.PushDevices(host)) != 2 {
		t.Error("a 500 dropped a subscription: only 404 and 410 do")
	}
}

// A revoked passkey's device gets nothing more.
func TestRevokedDeviceGetsNothing(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	b := newBrowser(t)
	id := device(t, s, "phone", b)
	if err := s.Revoke(id); err != nil {
		t.Fatal(err)
	}
	if err := notifier(t, s, b, host).Notify(context.Background(), "t", "b", notify.Target{Job: "j"}); err != nil {
		t.Fatal(err)
	}
	if len(b.bodies) != 0 {
		t.Errorf("a revoked device got %d pushes", len(b.bodies))
	}
}

// Two devices on one synced passkey both get each notification; the push service saying one is gone drops that one
// only.
func TestTwoDevicesOnOnePasskeyBothGetPushes(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	iphone, ipad := newBrowser(t), newBrowser(t)
	id := device(t, s, "phone", iphone)
	if err := s.SetPush(id, ipad.subscription("/ipad")); err != nil {
		t.Fatal(err)
	}
	keys, _ := push.LoadKeys(t.TempDir())
	client := iphone.srv.Client()
	client.Transport.(*http.Transport).TLSClientConfig.RootCAs.AddCert(ipad.srv.Certificate())
	n := &push.Notifier{Sender: &push.Sender{Keys: keys, Client: client}, Devices: s, Hostname: func() string { return host }}
	if err := n.Notify(context.Background(), "code-factory: j1 failed", "b", notify.Target{Job: "j1"}); err != nil {
		t.Fatal(err)
	}
	if len(iphone.bodies) != 1 || len(ipad.bodies) != 1 {
		t.Fatalf("the iPhone got %d pushes, the iPad %d; want 1 each", len(iphone.bodies), len(ipad.bodies))
	}
	iphone.status = http.StatusGone
	_ = n.Notify(context.Background(), "t", "b", notify.Target{})
	got := s.PushDevices(host)
	if len(got) != 1 || got[0].Subscription.Endpoint != ipad.subscription("/ipad").Endpoint {
		t.Errorf("after the iPhone's was gone: %+v, want the iPad's only", got)
	}
}

func (b *browser) setHold(c chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hold = c
}

// pushes is how many pushes b has been sent.
func (b *browser) pushes() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.bodies)
}

// held is how many requests b's push service is holding.
func (b *browser) held() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.inflight
}

// gaveUp is how many held requests their sender gave up on.
func (b *browser) gaveUp() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.abandoned
}

// waitFor waits until cond holds, failing the test after a few seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A device whose push service is slow doesn't hold up the others': each device is sent to at once, and each send
// gives up after its own timeout.
func TestASlowDeviceDoesNotHoldUpTheOthers(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	slow, ok := newBrowser(t), newBrowser(t)
	slow.setHold(make(chan struct{}))
	device(t, s, "slow", slow)
	device(t, s, "phone", ok)
	keys, _ := push.LoadKeys(t.TempDir())
	client := ok.srv.Client()
	client.Transport.(*http.Transport).TLSClientConfig.RootCAs.AddCert(slow.srv.Certificate())
	n := &push.Notifier{Sender: &push.Sender{Keys: keys, Client: client}, Devices: s,
		Hostname: func() string { return host }, SendTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() { done <- n.Notify(context.Background(), "t", "b", notify.Target{}) }()
	// The phone gets its push while the slow device's push service is still holding the other.
	waitFor(t, "the phone has its push and the slow device's is held",
		func() bool { return ok.pushes() == 1 && slow.held() == 1 })
	close(slow.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if slow.pushes() != 1 {
		t.Fatalf("the slow device got %d pushes once let go, want 1", slow.pushes())
	}

	// A push service that never answers is given up on after SendTimeout.
	stuck := make(chan struct{})
	defer close(stuck)
	slow.setHold(stuck)
	n.SendTimeout = 200 * time.Millisecond
	start := time.Now()
	if err := n.Notify(context.Background(), "t", "b", notify.Target{}); err == nil {
		t.Error("a push service that never answered counted as delivered")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Notify took %v with a 200ms send timeout", d)
	}
	// The error is the held send's: the slow device was sent to, and its push service saw the sender give up.
	waitFor(t, "the slow device's push service sees the sender give up", func() bool { return slow.gaveUp() == 1 })
	if slow.pushes() != 1 || ok.pushes() != 2 {
		t.Errorf("the slow device has %d pushes and the phone %d, want 1 and 2", slow.pushes(), ok.pushes())
	}
}

// At most 4 devices are sent to at once.
func TestSendsToAtMostFourDevicesAtOnce(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	b := newBrowser(t)
	b.hold = make(chan struct{})
	id := device(t, s, "phone", b)
	for i := range 7 {
		if err := s.SetPush(id, b.subscription(fmt.Sprintf("/d%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	n := notifier(t, s, b, host)
	done := make(chan error, 1)
	go func() { done <- n.Notify(context.Background(), "t", "b", notify.Target{}) }()
	inflight := func() int {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.inflight
	}
	deadline := time.Now().Add(3 * time.Second)
	for inflight() < 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	most := b.maxInflight
	b.mu.Unlock()
	close(b.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if most != 4 {
		t.Errorf("%d sends at once, want 4", most)
	}
	if b.pushes() != 8 {
		t.Errorf("%d pushes, want 8", b.pushes())
	}
}

// A long title, and a body that grows when JSON-escaped, are cut so the push still fits: every device gets it.
func TestALongNotificationIsCutToFit(t *testing.T) {
	s := &passkey.Store{Dir: t.TempDir()}
	b := newBrowser(t)
	device(t, s, "phone", b)
	n := notifier(t, s, b, host)
	title := strings.Repeat("t", 5000)
	if err := n.Notify(context.Background(), title, "b", notify.Target{Job: "j1"}); err != nil {
		t.Fatalf("a long title: %v", err)
	}
	body := strings.Repeat("<", 1000) + strings.Repeat("\x01", 800)
	if err := n.Notify(context.Background(), "code-factory: j1 failed", body, notify.Target{Job: "j1"}); err != nil {
		t.Fatalf("a body that grows when escaped: %v", err)
	}
	if len(b.bodies) != 2 {
		t.Fatalf("%d pushes, want 2", len(b.bodies))
	}
	var long, escaped message
	_ = json.Unmarshal(b.decrypt(t, b.bodies[0]), &long)
	_ = json.Unmarshal(b.decrypt(t, b.bodies[1]), &escaped)
	if !strings.HasPrefix(long.Title, "tttt") || !strings.HasSuffix(long.Title, "…") || len(long.Title) >= len(title) {
		t.Errorf("long title cut to %d bytes: %.20q…", len(long.Title), long.Title)
	}
	if long.Body != "b" || long.URL != "/#/job/j1" {
		t.Errorf("long title's push %+v", long)
	}
	if escaped.Title != "code-factory: j1 failed" || !strings.HasPrefix(escaped.Body, "<<<<") ||
		!strings.HasSuffix(escaped.Body, "…") || escaped.URL != "/#/job/j1" {
		t.Errorf("escaped body's push: title %q, body %.20q…, url %q", escaped.Title, escaped.Body, escaped.URL)
	}
}
