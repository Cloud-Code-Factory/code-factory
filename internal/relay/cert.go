package relay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The relay hostname's key and certificate, in code-factory's folder, owner-only: `brew uninstall --zap` removes them
// with the rest.
const (
	KeyFile  = "relay-key.pem"
	CertFile = "relay-cert.pem"
)

// RenewBefore is how long before its expiry the relay certificate is asked for again.
const RenewBefore = 30 * 24 * time.Hour

// Key is the relay key in dir, made the first time (ECDSA P-256), readable by the owner only. It never leaves the Mac:
// only a certificate request made from it (CertificateRequest) does.
func Key(dir string) (*ecdsa.PrivateKey, error) {
	path := filepath.Join(dir, KeyFile)
	b, err := os.ReadFile(path)
	if err == nil {
		block, _ := pem.Decode(b)
		if block == nil {
			return nil, fmt.Errorf("%s isn't a PEM key: remove it and turn the Relay level on again", path)
		}
		k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		ek, ok := k.(*ecdsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("%s isn't an ECDSA key", path)
		}
		return ek, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	if err := writeFile(dir, KeyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		return nil, err
	}
	return k, nil
}

// CertificateRequest is a certificate request for hostname alone, made from key, PEM: what the Mac sends Code Factory
// Cloud for its certificate.
func CertificateRequest(key *ecdsa.PrivateKey, hostname string) ([]byte, error) {
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: hostname}, DNSNames: []string{hostname}}, key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}), nil
}

// CheckCertificate is chainPEM as a certificate the Mac serves with key, when it is for hostname alone: its leaf names
// hostname and nothing else (no other name, no wildcard, no address), holds key's public key, and is valid at now. Any
// other is refused, the error saying why.
func CheckCertificate(chainPEM []byte, key *ecdsa.PrivateKey, hostname string, now time.Time) (tls.Certificate, error) {
	var chain [][]byte
	for rest := chainPEM; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			chain = append(chain, block.Bytes)
		}
	}
	if len(chain) == 0 {
		return tls.Certificate{}, errors.New("the relay certificate holds no certificate")
	}
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("the relay certificate: %w", err)
	}
	if len(leaf.DNSNames) != 1 || !strings.EqualFold(leaf.DNSNames[0], hostname) || len(leaf.IPAddresses) != 0 ||
		len(leaf.EmailAddresses) != 0 || len(leaf.URIs) != 0 ||
		(leaf.Subject.CommonName != "" && !strings.EqualFold(leaf.Subject.CommonName, hostname)) {
		names := append([]string(nil), leaf.DNSNames...)
		if leaf.Subject.CommonName != "" {
			names = append(names, leaf.Subject.CommonName)
		}
		return tls.Certificate{}, fmt.Errorf("the relay certificate names %s, not the relay hostname %s alone: refused",
			strings.Join(names, ", "), hostname)
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(&key.PublicKey) {
		return tls.Certificate{}, errors.New("the relay certificate isn't for this Mac's relay key: refused")
	}
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return tls.Certificate{}, fmt.Errorf("the relay certificate is valid from %s to %s, not now: refused",
			leaf.NotBefore.Format(time.RFC3339), leaf.NotAfter.Format(time.RFC3339))
	}
	return tls.Certificate{Certificate: chain, PrivateKey: key, Leaf: leaf}, nil
}

// Certificate is the certificate kept in dir, when it passes CheckCertificate for hostname and isn't due for renewal
// (within RenewBefore of its expiry); ok false otherwise, and the Mac asks for a new one.
func Certificate(dir string, key *ecdsa.PrivateKey, hostname string, now time.Time) (tls.Certificate, bool) {
	b, err := os.ReadFile(filepath.Join(dir, CertFile))
	if err != nil {
		return tls.Certificate{}, false
	}
	c, err := CheckCertificate(b, key, hostname, now)
	if err != nil || !now.Before(c.Leaf.NotAfter.Add(-RenewBefore)) {
		return tls.Certificate{}, false
	}
	return c, true
}

// SaveCertificate keeps chainPEM in dir, owner-only. Only a certificate CheckCertificate passed is saved.
func SaveCertificate(dir string, chainPEM []byte) error { return writeFile(dir, CertFile, chainPEM) }

// writeFile writes b to dir/name, readable by the owner only: to a temporary file, then renamed, so a reader sees the
// old file or the new one, never part of one.
func writeFile(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}
