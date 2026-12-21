package server_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// loginCheck is GET /api/login/check for configDir: whether claude is signed in there, with claude.ai.
func loginCheck(t *testing.T, s *testharness.Server, configDir string) bool {
	t.Helper()
	var out struct {
		SignedIn *bool `json:"signedIn"`
	}
	s.GetJSON("/api/login/check?configDir="+configDir, &out)
	if out.SignedIn == nil {
		t.Fatalf("GET /api/login/check?configDir=%s gave no signedIn", configDir)
	}
	return *out.SignedIn
}

// checksOf counts the claude auth status runs the server made with CLAUDE_CONFIG_DIR dir.
func checksOf(s *testharness.Server, dir string) int {
	n := 0
	for _, c := range s.AccountChecks() {
		if c.Env["CLAUDE_CONFIG_DIR"] == dir {
			n++
		}
	}
	return n
}

// Add account checks a new account's folder before it signs it in: a folder claude is already signed in to
// needs no claude auth login. The check runs claude auth status once with that CLAUDE_CONFIG_DIR, and needs no
// config, as the setup wizard adds accounts before there is one. A folder that isn't there isn't signed in, and
// claude isn't asked.
func TestLoginCheckSaysWhetherAFolderIsSignedIn(t *testing.T) {
	testharness.Parallel(t)
	for _, opts := range []testharness.Options{{}, {NoConfig: true}} {
		s := testharness.Start(t, opts)
		work := filepath.Join(t.TempDir(), ".claude-work")
		if err := os.Mkdir(work, 0o700); err != nil {
			t.Fatal(err)
		}
		if !loginCheck(t, s, work) {
			t.Errorf("no config %v: a signed-in folder checks as signed out", opts.NoConfig)
		}
		if n := checksOf(s, work); n != 1 {
			t.Errorf("no config %v: claude auth status ran %d times with CLAUDE_CONFIG_DIR %s, want once", opts.NoConfig, n, work)
		}
		if len(s.LoginRuns()) != 0 {
			t.Errorf("no config %v: the check ran claude auth login", opts.NoConfig)
		}

		missing := filepath.Join(t.TempDir(), ".claude-missing")
		if loginCheck(t, s, missing) {
			t.Errorf("no config %v: a missing folder checks as signed in", opts.NoConfig)
		}
		if checksOf(s, missing) != 0 {
			t.Errorf("no config %v: a missing folder ran claude auth status", opts.NoConfig)
		}
	}

	s := testharness.Start(t, testharness.Options{NoConfig: true, Auth: signedOut})
	if loginCheck(t, s, t.TempDir()) {
		t.Error("a signed-out folder checks as signed in")
	}
}
