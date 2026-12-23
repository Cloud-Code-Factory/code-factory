package testworker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The worker image negotiates current algorithms: they are read from real ssh, and nothing is warned of.
func TestTheWorkerImagesAlgorithmsAreCurrent(t *testing.T) {
	w := Start(t)
	dir := t.TempDir()
	log, bin := filepath.Join(dir, "verbose"), filepath.Join(dir, "ssh")
	// ssh, keeping what ssh -v says, to tell algorithms that are current from ones that weren't read.
	script := `#!/bin/sh
[ "$1" = -v ] || exec ssh "$@"
ssh "$@" 2>"` + log + `"
rc=$?
cat "` + log + `" >&2
exit $rc
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &workers.Monitor{SSH: workers.SSH{Bin: bin, Config: w.Config, ControlDir: t.TempDir()}}
	r := m.Test(context.Background(), w.Alias)
	if r.Status != workers.Ready || len(r.Warnings) != 0 {
		t.Errorf("readiness %+v, want ready with no warnings", r)
	}
	out, _ := os.ReadFile(log)
	for _, want := range []string{"debug1: kex: algorithm: ", "debug1: kex: host key algorithm: ",
		"debug1: kex: server->client cipher: ", "debug1: kex: client->server cipher: "} {
		if !strings.Contains(string(out), want) {
			t.Errorf("ssh -v didn't say %q:\n%s", want, out)
		}
	}
}
