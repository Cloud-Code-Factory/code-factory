// Package push sends push notifications (ADR 0008): web push, from code-factory itself to each subscribed device's
// push service, with no third-party service between. Each message is encrypted to the device's keys (RFC 8291,
// aes128gcm) and signed with code-factory's own VAPID key (RFC 8292), made once and kept in its folder. Only the public
// key ever leaves this machine: the page subscribes with it.
package push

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
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
)

// KeyFile is the VAPID private key's file in code-factory's folder: PKCS #8 PEM, owner-only. It is never served.
const KeyFile = "push-key.pem"

// ErrGone is a push service's 404 or 410: the subscription is no more, and is dropped.
var ErrGone = errors.New("the push service says this subscription is gone")

// Keys is the VAPID key pair code-factory signs its pushes with.
type Keys struct {
	priv *ecdsa.PrivateKey
	pub  []byte // the uncompressed P-256 point
}

// LoadKeys is the key pair in dir, made (once) when there is none.
func LoadKeys(dir string) (*Keys, error) {
	path := filepath.Join(dir, KeyFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := create(dir, path); err != nil {
			return nil, err
		}
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("%s: no PEM key", path)
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	priv, ok := k.(*ecdsa.PrivateKey)
	if !ok || priv.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%s: not a P-256 key", path)
	}
	e, err := priv.PublicKey.ECDH()
	if err != nil {
		return nil, err
	}
	return &Keys{priv: priv, pub: e.Bytes()}, nil
}

// create writes a new key to path, unless another process got there first.
func create(dir, path string) error {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// pushServices are the browsers' push services, the only hosts a push goes to: a subscription comes from a passkey
// session, and an endpoint anywhere else would have this machine post to hosts on its own network. A name starting
// with "." takes its subdomains, any other only itself.
var pushServices = []string{
	"fcm.googleapis.com",                // Chrome, Edge and other Chromium browsers
	"android.googleapis.com",            // Chrome's older endpoints
	"updates.push.services.mozilla.com", // Firefox
	".push.services.mozilla.com",
	".notify.windows.com", // Edge's on Windows (WNS)
	"web.push.apple.com",  // Safari
	".push.apple.com",
}

// testHosts are hosts a test's fake push service listens on (export_test.go); nothing else adds to them.
var testHosts sync.Map

// AllowedEndpoint is whether endpoint is a push service's: https, on its default port, at one of pushServices.
func AllowedEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if _, ok := testHosts.Load(host); ok {
		return true
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	for _, s := range pushServices {
		if host == s || strings.HasPrefix(s, ".") && strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

// Public is the public key as the Push API's applicationServerKey takes it: base64url, no padding.
func (k *Keys) Public() string { return base64.RawURLEncoding.EncodeToString(k.pub) }

// Sender sends pushes to push services, only theirs (AllowedEndpoint), following no redirect. Subject is the VAPID
// contact (a https: or mailto: URL); the zero Client is http.DefaultClient's with a timeout, the zero Now time.Now.
type Sender struct {
	Keys    *Keys
	Client  *http.Client
	Subject string
	Now     func() time.Time
}

// recordSize is the one record's size: a payload of up to 4 KiB, as push services take.
const recordSize = 4096

// MaxPayload is the most a payload may hold: push services take 4 KiB in all, less the header (86 bytes), the
// AEAD tag (16) and the record's delimiter (1).
const MaxPayload = recordSize - 86 - 16 - 1

// Send pushes payload to sub, encrypted to its keys. ErrGone when the push service says sub is gone.
func (s *Sender) Send(ctx context.Context, sub passkey.PushSubscription, payload []byte) error {
	if len(payload) > MaxPayload {
		return fmt.Errorf("a push payload of %d bytes is over %d", len(payload), MaxPayload)
	}
	if !AllowedEndpoint(sub.Endpoint) {
		return fmt.Errorf("the push endpoint %q isn't a browser push service's", sub.Endpoint)
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil {
		return err
	}
	body, err := encrypt(sub, payload)
	if err != nil {
		return err
	}
	jwt, err := s.vapid(u.Scheme + "://" + u.Host)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+s.Keys.Public())
	c := http.Client{Timeout: 30 * time.Second}
	if s.Client != nil {
		c = *s.Client
	}
	// A redirect isn't followed: it could take the push anywhere. It is answered as the refusal it is.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("the push service answered %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

// vapid is the JWT (ES256) for the push service at aud, for 12 hours.
func (s *Sender) vapid(aud string) (string, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	enc := base64.RawURLEncoding
	claims, err := json.Marshal(map[string]any{"aud": aud, "exp": now().Add(12 * time.Hour).Unix(), "sub": s.Subject})
	if err != nil {
		return "", err
	}
	signing := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signing))
	r, ss, err := ecdsa.Sign(rand.Reader, s.Keys.priv, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return signing + "." + enc.EncodeToString(sig), nil
}

// decodeKey takes a key as browsers give it: base64url, unpadded or padded.
func decodeKey(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// encrypt is RFC 8291's message encryption: one aes128gcm record (RFC 8188), keyed by an ephemeral ECDH with the
// subscription's p256dh and its auth secret.
func encrypt(sub passkey.PushSubscription, payload []byte) ([]byte, error) {
	uaRaw, err := decodeKey(sub.P256dh)
	if err != nil {
		return nil, fmt.Errorf("the subscription's p256dh: %w", err)
	}
	ua, err := ecdh.P256().NewPublicKey(uaRaw)
	if err != nil {
		return nil, fmt.Errorf("the subscription's p256dh: %w", err)
	}
	auth, err := decodeKey(sub.Auth)
	if err != nil || len(auth) == 0 {
		return nil, fmt.Errorf("the subscription's auth secret isn't base64url")
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	info := append(append([]byte("WebPush: info\x00"), uaRaw...), asPub...)
	ikm, err := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 0, 21+len(asPub))
	header = append(header, salt...)
	header = binary.BigEndian.AppendUint32(header, recordSize)
	header = append(header, byte(len(asPub)))
	header = append(header, asPub...)
	plain := append(append([]byte{}, payload...), 2) // the last record's delimiter
	return gcm.Seal(header, nonce, plain, nil), nil
}
