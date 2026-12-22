package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The real binary: `remote setup --tunnel on` with no certificate files has the running Code Factory serve one a client
// connects to trusting only the CA file the printed entry names; own files replace it, and --auto-cert goes back to it.
func TestRemoteSetupBehindATunnelEndToEnd(t *testing.T) {
	s := testharness.Start(t, testharness.Options{Remote: json.RawMessage(fmt.Sprintf(`{"lan": {"port": %d}}`, freePort(t)))})
	port := freePort(t)
	setup := func(flags ...string) string {
		t.Helper()
		args := append([]string{"remote", "setup", "-dir", s.Dir, "-config", s.ConfigPath, "--hostname", internetName}, flags...)
		out, err := exec.Command(testharness.Binary(t), args...).CombinedOutput()
		if err != nil {
			t.Fatalf("remote setup %v: %v\n%s", flags, err, out)
		}
		return string(out)
	}
	caFile := filepath.Join(s.Dir, "tunnel-ca.pem")
	// serves is whether a client that trusts only file connects.
	serves := func(file string) bool {
		ca, err := os.ReadFile(file)
		if err != nil {
			return false
		}
		_, err = asCloudflared(t, port, ca, internetName, time.Now())
		return err == nil
	}

	out := setup("--tunnel", "on", "--listen-port", strconv.Itoa(port))
	if !strings.Contains(out, "caPool: "+caFile) || !strings.Contains(out, fmt.Sprintf("service: https://localhost:%d", port)) {
		t.Errorf("the entry for the tunnel: %s", out)
	}
	s.WaitFor("the certificate Code Factory makes", func() bool { return serves(caFile) })

	own := t.TempDir()
	writeCert(t, own, 1)
	setup("--cert", filepath.Join(own, "cert.pem"), "--key", filepath.Join(own, "key.pem"))
	s.WaitFor("the operator's own certificate", func() bool { return serves(filepath.Join(own, "cert.pem")) })
	setup("--auto-cert")
	s.WaitFor("the certificate Code Factory makes again", func() bool { return serves(caFile) })
}
