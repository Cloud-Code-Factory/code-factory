package server

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Behind a tunnel on this machine Let's Encrypt can't reach the Internet level, so without certificate files
// code-factory signs its certificate itself, with a local CA of its own (ADR 0015). Only the tunnel sees it, and it
// trusts the CA by its file (cloudflared's caPool). These are the CA's and the certificate's files, in code-factory's
// folder, owner-only; the CA is never added to the keychain.
const (
	tunnelCAFile      = "tunnel-ca.pem"
	tunnelCAKeyFile   = "tunnel-ca-key.pem"
	tunnelCertFile    = "tunnel-cert.pem"
	tunnelCertKeyFile = "tunnel-key.pem"
)

const (
	// The CA is long-lived because a tunnel reads its file only as it starts: a renewal must not change it.
	tunnelCAYears = 20
	// The certificate's life, and how long before its end it is renewed.
	tunnelCertLife    = 90 * 24 * time.Hour
	tunnelRenewBefore = 30 * 24 * time.Hour
)

// madeByCodeFactory is whether in's certificate is the one code-factory signs itself: behind a tunnel, with no files.
func madeByCodeFactory(in config.Internet) bool {
	return in.TrustForwardedFor && in.CertFile == "" && in.KeyFile == ""
}

// TunnelCAFile is the full path of the local CA's certificate in dir, which the tunnel's config names.
func TunnelCAFile(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Join(dir, tunnelCAFile)
}

// plainYAMLPath is a path YAML reads as it stands, without quotes.
var plainYAMLPath = regexp.MustCompile(`^/[A-Za-z0-9_./ @+~-]*$`)

// TunnelIngress is the entry for cloudflared's ingress list that reaches the Internet level in, indented to go under
// `ingress:`, dir being code-factory's folder; "" unless code-factory makes the certificate for a tunnel.
func TunnelIngress(dir string, in config.Internet) string {
	if !madeByCodeFactory(in) || in.Hostname == "" {
		return ""
	}
	return tunnelIngressEntry(dir, in.Hostname, strconv.Itoa(in.Listen()))
}

// tunnelIngressTemplate is the entry with {hostname} and {port} (the port on the Mac) in place of the values, which the
// console fills in as they are typed, before they are saved.
func tunnelIngressTemplate(dir string) string { return tunnelIngressEntry(dir, "{hostname}", "{port}") }

func tunnelIngressEntry(dir, hostname, port string) string {
	ca := TunnelCAFile(dir)
	if !plainYAMLPath.MatchString(ca) {
		ca = strconv.Quote(ca)
	}
	return fmt.Sprintf(`  - hostname: %s
    service: https://localhost:%s
    originRequest:
      originServerName: %s
      caPool: %s
`, hostname, port, hostname, ca)
}

// tunnelCert is the certificate for hostname code-factory signs with its local CA, both kept in dir: made when first
// needed, and again when a file is missing or can't be used, the certificate also near its expiry. refresh looks, at
// each handshake and on each RemoteSwitch.Sync.
type tunnelCert struct {
	dir, hostname string
	now           func() time.Time
	onNewCA       func() // the CA was made in place of an earlier one: the tunnel trusts it only once restarted

	mu     sync.Mutex
	cert   *tls.Certificate
	stamp  string // the files as they were when cert was read or made
	failed string // the last failure logged while cert is served, so one that lasts is logged once
}

// get is the certificate for a handshake: the last good one while a new one can't be made.
func (t *tunnelCert) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	err := t.refresh()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cert == nil {
		return nil, err
	}
	return t.cert, nil
}

// refresh reads or makes the files again if they changed on disk or the certificate is due for renewal.
func (t *tunnelCert) refresh() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cert != nil && t.stampNow() == t.stamp && t.now().Before(t.cert.Leaf.NotAfter.Add(-tunnelRenewBefore)) {
		return nil
	}
	err := t.loadLocked()
	if err == nil {
		t.failed = ""
		return nil
	}
	err = fmt.Errorf("making the tunnel's certificate: %w", err)
	// With no certificate yet the level doesn't start, and what starts it logs why: Retry makes a new tunnelCert each
	// time, so logging here would repeat on every try.
	if t.cert != nil && err.Error() != t.failed {
		t.failed = err.Error()
		slog.Error("remote access: the Internet level", "error", t.failed)
	}
	return err
}

// stampNow tells the files as they are now from another time: each one's size, mode and modification time.
func (t *tunnelCert) stampNow() string {
	var b strings.Builder
	for _, name := range []string{tunnelCAFile, tunnelCAKeyFile, tunnelCertFile, tunnelCertKeyFile} {
		if fi, err := os.Stat(filepath.Join(t.dir, name)); err == nil {
			fmt.Fprintf(&b, "%d %v %d", fi.Size(), fi.Mode(), fi.ModTime().UnixNano())
		}
		b.WriteByte(';')
	}
	return b.String()
}

func (t *tunnelCert) loadLocked() error {
	stamp := t.stampNow()
	// Any trace of an earlier CA: a tunnel may trust it. With none, this is the first setup.
	before := t.cert != nil || strings.Trim(stamp, ";") != ""
	now := t.now()
	ca, err := t.read(tunnelCAFile, tunnelCAKeyFile)
	if err != nil || !ca.Leaf.IsCA || now.Before(ca.Leaf.NotBefore) || !now.Before(ca.Leaf.NotAfter.Add(-tunnelRenewBefore)) {
		if ca, err = t.newCA(now); err != nil {
			return err
		}
		if before {
			slog.Warn("remote access: made a new local CA for the tunnel, the earlier one's files being missing, unreadable "+
				"or expired: restart the tunnel, so it trusts the new one", "file", TunnelCAFile(t.dir))
			t.onNewCA()
		} else {
			slog.Info("remote access: made a local CA for the tunnel", "file", TunnelCAFile(t.dir))
		}
	}
	cert, err := t.read(tunnelCertFile, tunnelCertKeyFile)
	if err != nil || !t.good(cert.Leaf, ca.Leaf, now) {
		if cert, err = t.newCert(ca, now); err != nil {
			return err
		}
		slog.Info("remote access: made the tunnel's certificate", "hostname", t.hostname, "expires", cert.Leaf.NotAfter)
	}
	t.cert, t.stamp = &cert, t.stampNow()
	return nil
}

// good is whether leaf is ca's certificate for the hostname alone, and not yet due for renewal.
func (t *tunnelCert) good(leaf, ca *x509.Certificate, now time.Time) bool {
	return leaf.CheckSignatureFrom(ca) == nil && len(leaf.DNSNames) == 1 && strings.EqualFold(leaf.DNSNames[0], t.hostname) &&
		!now.Before(leaf.NotBefore) && now.Before(leaf.NotAfter.Add(-tunnelRenewBefore))
}

func (t *tunnelCert) read(certFile, keyFile string) (tls.Certificate, error) {
	return tls.LoadX509KeyPair(filepath.Join(t.dir, certFile), filepath.Join(t.dir, keyFile))
}

// newCA makes the local CA. It can sign server certificates only, and no further CA.
func (t *tunnelCert) newCA(now time.Time) (tls.Certificate, error) {
	return t.make(tunnelCAFile, tunnelCAKeyFile, &x509.Certificate{Subject: pkix.Name{CommonName: "Code Factory tunnel CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(tunnelCAYears, 0, 0), BasicConstraintsValid: true, IsCA: true,
		MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, nil)
}

// newCert makes the certificate for the hostname, signed by ca, which outlives it (loadLocked).
func (t *tunnelCert) newCert(ca tls.Certificate, now time.Time) (tls.Certificate, error) {
	notAfter := now.Add(tunnelCertLife)
	if notAfter.After(ca.Leaf.NotAfter) {
		notAfter = ca.Leaf.NotAfter
	}
	return t.make(tunnelCertFile, tunnelCertKeyFile, &x509.Certificate{Subject: pkix.Name{CommonName: "Code Factory"},
		DNSNames: []string{t.hostname}, NotBefore: now.Add(-time.Hour), NotAfter: notAfter, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, &ca)
}

// make signs tmpl for a new key, by parent or (nil) by itself, and keeps both files.
func (t *tunnelCert) make(certFile, keyFile string, tmpl *x509.Certificate, parent *tls.Certificate) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	if tmpl.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)); err != nil {
		return tls.Certificate{}, err
	}
	issuer, signer := tmpl, crypto.Signer(key)
	if parent != nil {
		var ok bool
		if signer, ok = parent.PrivateKey.(crypto.Signer); !ok {
			return tls.Certificate{}, errors.New("the CA's key can't sign")
		}
		issuer = parent.Leaf
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, issuer, &key.PublicKey, signer)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := writeOwnerOnly(t.dir, keyFile, keyPEM); err != nil {
		return tls.Certificate{}, err
	}
	if err := writeOwnerOnly(t.dir, certFile, certPEM); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(certPEM, keyPEM)
}

// CheckTunnelCertificate renews or makes again the tunnel's certificate files when they need it. A handshake does too,
// but a tunnel that is starting reads the CA file before it makes one.
func (l *RemoteListener) CheckTunnelCertificate() {
	l.mu.Lock()
	t := l.tunnel
	l.mu.Unlock()
	if t != nil {
		_ = t.refresh() // logged; the last good certificate is still served
	}
}

// newTunnelCA keeps the notice that the tunnel must be restarted, for as long as code-factory runs: it can't tell when
// the tunnel was.
func (l *RemoteListener) newTunnelCA() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tunnelNotice = fmt.Sprintf("Code Factory made a new CA for the tunnel on %s, as the files of the one before were "+
		"missing, unreadable or expired: restart the tunnel (cloudflared, say) if you haven't since",
		l.now().Format("2 January at 3:04 PM"))
}
