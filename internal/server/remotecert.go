package server

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/acme/autocert"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The Internet level's Let's Encrypt certificates, in code-factory's folder (owner-only: autocert makes it 0700 and
// its files 0600).
const acmeCacheDir = "acme"

// ACMEManager gets and renews the Internet level's certificate from Let's Encrypt with the TLS-ALPN-01 challenge on
// the forwarded port, for hostname only: its host policy refuses every other name before asking Let's Encrypt
// anything. It caches the certificate in dir.
func ACMEManager(dir, hostname string) *autocert.Manager {
	return &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(hostname),
		Cache:      autocert.DirCache(filepath.Join(dir, acmeCacheDir)),
	}
}

// internetTLS is the Internet level's TLS: its cert files, reloaded when they change, or else tunnel's (nil: no tunnel)
// or ACMEManager's. An error says what the config lacks: the Internet level doesn't start without a hostname and a
// certificate.
func internetTLS(dir string, in config.Internet, tunnel *tunnelCert) (*tls.Config, error) {
	if in.Hostname == "" {
		return nil, errors.New("remote.internet.hostname is empty: set it to the public name your router's port is reached by")
	}
	if strings.ContainsAny(in.Hostname, "/:@ ") {
		return nil, fmt.Errorf("remote.internet.hostname %q isn't a hostname: give the name alone, such as console.example.net", in.Hostname)
	}
	if tunnel != nil {
		if err := tunnel.refresh(); err != nil {
			return nil, err
		}
		return &tls.Config{GetCertificate: tunnel.get, MinVersion: tls.VersionTLS12}, nil
	}
	if in.CertFile == "" && in.KeyFile == "" {
		return ACMEManager(dir, in.Hostname).TLSConfig(), nil
	}
	if in.CertFile == "" || in.KeyFile == "" {
		return nil, errors.New("remote.internet needs both certFile and keyFile, or neither for an automatic certificate")
	}
	c := &certFiles{certFile: in.CertFile, keyFile: in.KeyFile}
	if err := c.load(); err != nil {
		return nil, err
	}
	return &tls.Config{GetCertificate: c.get, MinVersion: tls.VersionTLS12}, nil
}

// certFiles is a certificate and key read from files, read again when either changes on disk (a renewal), with no
// restart.
type certFiles struct {
	certFile, keyFile string

	mu    sync.Mutex
	cert  *tls.Certificate
	stamp string // the files' sizes and modification times when read
}

func (c *certFiles) stampNow() (string, error) {
	var b strings.Builder
	for _, p := range []string{c.certFile, c.keyFile} {
		fi, err := os.Stat(p)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%d %d;", fi.Size(), fi.ModTime().UnixNano())
	}
	return b.String(), nil
}

func (c *certFiles) load() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loadLocked()
}

func (c *certFiles) loadLocked() error {
	stamp, err := c.stampNow()
	if err != nil {
		return fmt.Errorf("reading the certificate: %w", err)
	}
	cert, err := tls.LoadX509KeyPair(c.certFile, c.keyFile)
	if err != nil {
		return fmt.Errorf("reading the certificate %s and key %s: %w", c.certFile, c.keyFile, err)
	}
	c.cert, c.stamp = &cert, stamp
	return nil
}

// get is the certificate for a handshake: the files as they are now, or the last good ones while they can't be read
// (half written, say).
func (c *certFiles) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if stamp, err := c.stampNow(); err == nil && stamp != c.stamp {
		if err := c.loadLocked(); err != nil {
			slog.Warn("remote access: the certificate files changed but can't be read, keeping the last ones", "error", err.Error())
		}
	}
	return c.cert, nil
}
