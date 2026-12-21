package relay_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/relay"
)

// selfSigned is a certificate for key naming dnsNames and cn, PEM.
func selfSigned(t *testing.T, key *ecdsa.PrivateKey, cn string, dnsNames ...string) []byte {
	t.Helper()
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, DNSNames: dnsNames,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(90 * 24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// A certificate for another name is refused, naming what it names: no stray separator for an empty common name.
func TestCheckCertificateNamesWhatItRefuses(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for cn, want := range map[string]string{
		"":              "names other.example, not the relay hostname",
		"other.example": "names other.example, other.example, not the relay hostname",
	} {
		_, err := relay.CheckCertificate(selfSigned(t, key, cn, "other.example"), key, "alice.relay.test", time.Now())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("common name %q: %v, want %q", cn, err, want)
		}
	}
}
