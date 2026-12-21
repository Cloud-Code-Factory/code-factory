package push_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/push"
)

var b64 = base64.RawURLEncoding

// browser is a device's side of web push: its subscription keys, as the Push API makes them, and a fake push
// service that keeps what it was sent.
type browser struct {
	key  *ecdh.PrivateKey
	auth []byte
	srv  *httptest.Server

	mu     sync.Mutex
	got    []*http.Request
	bodies [][]byte
	status int // the push service's answer; 0: 201
	// hold, when not nil, keeps each request waiting until it is closed or the sender gives up. A request the
	// sender gave up on gets no answer, as from a push service that never answers, and isn't kept.
	hold        chan struct{}
	inflight    int
	maxInflight int
	abandoned   int // requests the sender gave up on while they were held
}

func newBrowser(t *testing.T) *browser {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	push.AllowHostForTest(t, "127.0.0.1")
	b := &browser{key: k, auth: make([]byte, 16)}
	_, _ = rand.Read(b.auth)
	b.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		hold := b.hold
		b.inflight++
		b.maxInflight = max(b.maxInflight, b.inflight)
		b.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				// The sender hung up. Answering now could still reach it: TLS sends its close_notify before the
				// connection closes, and net/http takes a response that races its own close. So no answer at all.
				b.mu.Lock()
				b.inflight--
				b.abandoned++
				b.mu.Unlock()
				panic(http.ErrAbortHandler)
			}
		}
		b.mu.Lock()
		b.inflight--
		b.got, b.bodies = append(b.got, r), append(b.bodies, body)
		status := b.status
		b.mu.Unlock()
		if status == 0 {
			status = http.StatusCreated
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *browser) subscription(path string) passkey.PushSubscription {
	return passkey.PushSubscription{Endpoint: b.srv.URL + path, P256dh: b64.EncodeToString(b.key.PublicKey().Bytes()),
		Auth: b64.EncodeToString(b.auth)}
}

// decrypt is RFC 8291 and RFC 8188 from the receiving side: the one record of an aes128gcm body.
func (b *browser) decrypt(t *testing.T, body []byte) []byte {
	t.Helper()
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if idlen != 65 {
		t.Fatalf("keyid length %d, want the sender's 65-byte public key", idlen)
	}
	sender, err := ecdh.P256().NewPublicKey(body[21 : 21+idlen])
	if err != nil {
		t.Fatal(err)
	}
	ct := body[21+idlen:]
	if uint32(len(ct)) > rs {
		t.Fatalf("one record of %d bytes over the record size %d", len(ct), rs)
	}
	shared, err := b.key.ECDH(sender)
	if err != nil {
		t.Fatal(err)
	}
	info := append(append([]byte("WebPush: info\x00"), b.key.PublicKey().Bytes()...), sender.Bytes()...)
	ikm := must(hkdf.Key(sha256.New, shared, b.auth, string(info), 32))
	cek := must(hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	nonce := must(hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12))
	block := must(aes.NewCipher(cek))
	gcm := must(cipher.NewGCM(block))
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		t.Fatalf("decrypting: %v", err)
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		t.Fatal("no last-record delimiter")
	}
	return plain[:len(plain)-1]
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// The VAPID key pair is made once and kept in the folder, owner-only; the same one comes back after.
func TestKeysAreMadeOnceAndKept(t *testing.T) {
	dir := t.TempDir()
	k1, err := push.LoadKeys(dir)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := push.LoadKeys(dir)
	if err != nil {
		t.Fatal(err)
	}
	if k1.Public() != k2.Public() {
		t.Error("a second load made new keys")
	}
	pub, err := b64.DecodeString(k1.Public())
	if err != nil || len(pub) != 65 || pub[0] != 4 {
		t.Errorf("public key %q isn't an uncompressed P-256 point in base64url", k1.Public())
	}
	fi, err := os.Stat(filepath.Join(dir, push.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("key file mode %v, want 0600", fi.Mode().Perm())
	}
}

// A push reaches the push service encrypted to the device's keys (aes128gcm), signed with the VAPID key for the push
// service's origin.
func TestSendEncryptsAndSigns(t *testing.T) {
	keys, err := push.LoadKeys(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	s := &push.Sender{Keys: keys, Client: b.srv.Client(), Subject: "https://cf.example.net", Now: func() time.Time { return now }}
	msg := []byte(`{"title":"code-factory: job-1 needs you"}`)
	if err := s.Send(context.Background(), b.subscription("/sub/1"), msg); err != nil {
		t.Fatal(err)
	}
	r, body := b.got[0], b.bodies[0]
	if r.Method != http.MethodPost || r.URL.Path != "/sub/1" {
		t.Errorf("%s %s", r.Method, r.URL.Path)
	}
	if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
		t.Errorf("headers %v", r.Header)
	}
	if got := b.decrypt(t, body); !bytes.Equal(got, msg) {
		t.Errorf("decrypted %q, want %q", got, msg)
	}
	checkVAPID(t, r.Header.Get("Authorization"), keys.Public(), b.srv.URL, now)
}

func checkVAPID(t *testing.T, header, public, aud string, now time.Time) {
	t.Helper()
	rest, ok := strings.CutPrefix(header, "vapid ")
	if !ok {
		t.Fatalf("Authorization %q isn't vapid", header)
	}
	var jwt, k string
	for _, part := range strings.Split(rest, ",") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "t="); ok {
			jwt = v
		}
		if v, ok := strings.CutPrefix(part, "k="); ok {
			k = v
		}
	}
	if k != public {
		t.Errorf("k=%q, want the public key", k)
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT %q", jwt)
	}
	raw := must(b64.DecodeString(k))
	x, y := elliptic.Unmarshal(elliptic.P256(), raw) //nolint:staticcheck // the test's own check of the point
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}
	sig := must(b64.DecodeString(parts[2]))
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the JWT's ES256 signature doesn't verify with the public key")
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	_ = json.Unmarshal(must(b64.DecodeString(parts[1])), &claims)
	if claims.Aud != aud || claims.Sub != "https://cf.example.net" {
		t.Errorf("claims %+v, want aud %s", claims, aud)
	}
	if exp := time.Unix(claims.Exp, 0); !exp.After(now) || exp.Sub(now) > 24*time.Hour {
		t.Errorf("exp %v: want within 24 hours of %v", exp, now)
	}
}

// A push service that says the subscription is gone (404, 410) answers ErrGone; any other refusal is an error.
func TestSendGone(t *testing.T) {
	keys, _ := push.LoadKeys(t.TempDir())
	b := newBrowser(t)
	s := &push.Sender{Keys: keys, Client: b.srv.Client(), Subject: "https://cf.example.net"}
	for status, gone := range map[int]bool{http.StatusGone: true, http.StatusNotFound: true, http.StatusTooManyRequests: false} {
		b.status = status
		err := s.Send(context.Background(), b.subscription("/x"), []byte("{}"))
		if errors.Is(err, push.ErrGone) != gone || err == nil {
			t.Errorf("%d: %v", status, err)
		}
	}
}

// Only the browsers' push services are endpoints: a session can't point the Mac at a host on its network, or
// anywhere else.
func TestOnlyPushServicesAreEndpoints(t *testing.T) {
	for endpoint, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                 true,
		"https://android.googleapis.com/gcm/send/abc":             true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":  true,
		"https://push.services.mozilla.com/x":                     false,
		"https://autopush.push.services.mozilla.com/wpush/v2/abc": true,
		"https://wns2-bl2p.notify.windows.com/w/?token=abc":       true,
		"https://web.push.apple.com/QGx":                          true,
		"https://api.push.apple.com/3/device/abc":                 true,
		"https://fcm.googleapis.com:443/fcm/send/abc":             true,
		"https://fcm.googleapis.com:8443/fcm/send/abc":            false,
		"http://fcm.googleapis.com/fcm/send/abc":                  false,
		"https://fcm.googleapis.com.example.net/fcm/send/abc":     false,
		"https://evilfcm.googleapis.com/x":                        false,
		"https://evilpush.apple.com/x":                            false,
		"https://example.net/?fcm.googleapis.com":                 false,
		"https://user@192.168.1.1/fcm.googleapis.com":             false,
		"https://192.168.1.1/x":                                   false,
		"https://localhost/x":                                     false,
		"https://[::1]/x":                                         false,
		"not a url":                                               false,
		"":                                                        false,
	} {
		if got := push.AllowedEndpoint(endpoint); got != want {
			t.Errorf("AllowedEndpoint(%q) = %v, want %v", endpoint, got, want)
		}
	}
}

// Send refuses an endpoint that isn't a push service's, before connecting anywhere.
func TestSendRefusesAnEndpointNotAPushService(t *testing.T) {
	keys, _ := push.LoadKeys(t.TempDir())
	b := newBrowser(t)
	sub := b.subscription("/x")
	sub.Endpoint = strings.Replace(sub.Endpoint, "127.0.0.1", "localhost", 1)
	s := &push.Sender{Keys: keys, Client: b.srv.Client(), Subject: "https://cf.example.net"}
	if err := s.Send(context.Background(), sub, []byte("{}")); err == nil {
		t.Fatal("sent to localhost")
	}
	if len(b.bodies) != 0 {
		t.Fatal("the request reached the host")
	}
}

// A push service's redirect isn't followed: it would take the push, and its keys' VAPID token, anywhere.
func TestSendDoesNotFollowRedirects(t *testing.T) {
	keys, _ := push.LoadKeys(t.TempDir())
	target := newBrowser(t)
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.srv.URL+"/elsewhere", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	client := redirect.Client()
	client.Transport.(*http.Transport).TLSClientConfig.RootCAs.AddCert(target.srv.Certificate())
	sub := target.subscription("/x")
	sub.Endpoint = redirect.URL + "/x"
	s := &push.Sender{Keys: keys, Client: client, Subject: "https://cf.example.net"}
	if err := s.Send(context.Background(), sub, []byte("{}")); err == nil {
		t.Error("a redirect counted as delivered")
	}
	if len(target.bodies) != 0 {
		t.Error("the redirect was followed")
	}
}
