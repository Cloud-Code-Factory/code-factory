// Command fakedownloads stands in for the sites a worker's tools are downloaded from, on the bare test worker itself
// (packaging/worker): nodejs.org, claude.ai, Go's dl.google.com and the package repositories of gh and Docker, at cli.github.com and download.docker.com, over HTTPS with
// a certificate authority of its own that it adds to the machine's. Its Node and its Go are scripts that print a version, and its claude the test harness's fake.
//
// A test changes what it does with files in /run/fakedownloads: tamper gives a Node build, and tamper-go a Go one, other than the one
// the checksums are of; hang sends the first half of one and then nothing; hang-gh never answers for gh's package lists; no-claude answers
// claude.ai with an error.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	modes = "/run/fakedownloads"
	ready = "/run/fakedownloads.ready"
	trust = "/etc/ssl/certs/ca-certificates.crt"
	// repositories has what cli.github.com and download.docker.com serve, each in a folder of its name
	// (packaging/worker/bare-packages.sh).
	repositories = "/usr/local/lib/code-factory-stub/packages/"
	// installClaude is claude.ai/install.sh: like the real one it puts claude in ~/.local/bin, asking for no root.
	installClaude = `#!/bin/bash
set -e
echo "Setting up Claude Code..."
mkdir -p ~/.local/bin
cp /usr/local/lib/code-factory-stub/stub-claude.sh ~/.local/bin/claude
chmod 755 ~/.local/bin/claude
echo "Installation complete!"
`
)

func mode(name string) bool {
	_, err := os.Stat(path.Join(modes, name))
	return err == nil
}

func main() {
	must(os.MkdirAll(modes, 0o755))
	cert, ca := certificate("nodejs.org", "claude.ai", "cli.github.com", "download.docker.com", "dl.google.com")
	f, err := os.OpenFile(trust, os.O_APPEND|os.O_WRONLY, 0o644)
	must(err)
	_, err = f.Write(ca)
	must(err)
	must(f.Close())
	ln, err := net.Listen("tcp", "127.0.0.1:443")
	must(err)
	must(os.WriteFile(ready, nil, 0o644))
	srv := &http.Server{Handler: http.HandlerFunc(serve), TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}
	log.Fatal(srv.ServeTLS(ln, "", ""))
}

func serve(w http.ResponseWriter, r *http.Request) {
	log.Printf("fakedownloads: %s%s", r.Host, r.URL.Path)
	version, file := path.Split(strings.TrimPrefix(r.URL.Path, "/dist/"))
	version = strings.TrimSuffix(version, "/")
	switch {
	case r.Host == "claude.ai" && r.URL.Path == "/install.sh" && !mode("no-claude"):
		_, _ = w.Write([]byte(installClaude))
	case r.Host == "cli.github.com", r.Host == "download.docker.com":
		if mode("hang-gh") && r.Host == "cli.github.com" && strings.HasPrefix(r.URL.Path, "/packages/dists/") {
			<-r.Context().Done()
			return
		}
		http.FileServer(http.Dir(repositories+r.Host)).ServeHTTP(w, r)
	case r.Host == "nodejs.org" && file == "SHASUMS256.txt":
		for _, build := range []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64"} {
			name := "node-" + version + "-" + build
			fmt.Fprintf(w, "%x  %s.tar.gz\n", sha256.Sum256(node(name, version)), name)
		}
	case r.Host == "nodejs.org" && strings.HasPrefix(file, "node-"+version+"-") && strings.HasSuffix(file, ".tar.gz"):
		says := version
		if mode("tamper") {
			says = version + "-tampered"
		}
		b := node(strings.TrimSuffix(file, ".tar.gz"), says)
		w.Header().Set("Content-Length", fmt.Sprint(len(b)))
		if mode("hang") {
			_, _ = w.Write(b[:len(b)/2])
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(b)
	case r.Host == "dl.google.com" && goFile.MatchString(r.URL.Path):
		m := goFile.FindStringSubmatch(r.URL.Path)
		if m[3] != "" {
			fmt.Fprintf(w, "%x", sha256.Sum256(golang(m[1], m[2])))
			return
		}
		if mode("tamper-go") {
			m[1] += "-tampered"
		}
		_, _ = w.Write(golang(m[1], m[2]))
	default:
		http.NotFound(w, r)
	}
}

// goFile is the path of a Go build, or of the file with its SHA-256: its version, its OS and CPU.
var goFile = regexp.MustCompile(`^/go/(go1[0-9a-z.]*)\.((?:linux|darwin)-(?:amd64|arm64))\.tar\.gz(\.sha256)?$`)

// golang is a Go build's tarball, laid out as go.dev's are.
func golang(version, build string) []byte {
	says := "go version " + version + " " + strings.ReplaceAll(build, "-", "/")
	return tarball("go", says, "go", "gofmt")
}

// node is a Node build's tarball, laid out as nodejs.org's are.
func node(name, version string) []byte { return tarball(name, version, "node", "npm", "npx") }

// tarball has tools, in the folder top's bin, that each print says: always the same bytes for the same ones.
func tarball(top, says string, tools ...string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	for _, tool := range tools {
		body := "#!/bin/sh\necho " + says + "\n"
		must(t.WriteHeader(&tar.Header{Name: top + "/bin/" + tool, Mode: 0o755, Size: int64(len(body)), Uid: 1001, Gid: 1001}))
		_, err := t.Write([]byte(body))
		must(err)
	}
	must(t.Close())
	must(z.Close())
	return b.Bytes()
}

// certificate is one for hosts, and the authority that signed it, in PEM.
func certificate(hosts ...string) (tls.Certificate, []byte) {
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fakedownloads"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	must(err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: hosts[0]}, DNSNames: hosts, NotBefore: ca.NotBefore,
		NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	must(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
