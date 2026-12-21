package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func runCloud(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cloudCommand(args, dir, &out, &errOut)
	return code, out.String(), errOut.String()
}

func cloudDir(t *testing.T, fake *testharness.Cloud) string {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir, `{"repos": [], "remote": `+string(fake.CloudConfig())+`}`)
	return dir
}

// The CLI signs in (printing the code and the address), shows the account, and signs out.
func TestCloudCommandSignInStatusSignOut(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1234, Relay: true, RelayHostname: "alice.relay.example"})
	dir := cloudDir(t, fake)
	if code, out, _ := runCloud(t, dir, "status"); code != 0 || !strings.Contains(out, "not signed in") {
		t.Errorf("status before: %d %q", code, out)
	}
	code, out, errOut := runCloud(t, dir, "sign-in")
	if code != 0 {
		t.Fatalf("sign-in: %d %s", code, errOut)
	}
	for _, want := range []string{"WDJB-MJHT", "https://github.com/login/device", "Signed in to Code Factory Cloud as alice"} {
		if !strings.Contains(out, want) {
			t.Errorf("sign-in printed %q, without %q", out, want)
		}
	}
	code, out, _ = runCloud(t, dir, "status")
	for _, want := range []string{"alice", "relay: included", "alice.relay.example", fake.URL + "/account"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("status %d %q, without %q", code, out, want)
		}
	}
	if code, out, errOut := runCloud(t, dir, "sign-out"); code != 0 || !strings.Contains(out, "Signed out") {
		t.Errorf("sign-out: %d %q %q", code, out, errOut)
	}
	if live := fake.LiveTokens(); len(live) != 0 {
		t.Errorf("live tokens %v", live)
	}
	if _, err := os.Stat(filepath.Join(dir, cloud.TokenFile)); err == nil {
		t.Error("token file kept")
	}
}

// A denied sign-in says so, fails, and keeps no token.
func TestCloudCommandDenied(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1})
	fake.DenySignIn()
	dir := cloudDir(t, fake)
	code, _, errOut := runCloud(t, dir, "sign-in")
	if code != 1 || !strings.Contains(errOut, "denied") {
		t.Errorf("sign-in: %d %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, cloud.TokenFile)); err == nil {
		t.Error("token file kept")
	}
}

// An account without the relay says so.
func TestCloudCommandStatusWithoutRelay(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "bob", ID: 2})
	fake.SignInAfter(0)
	dir := cloudDir(t, fake)
	if code, _, errOut := runCloud(t, dir, "sign-in"); code != 0 {
		t.Fatal(errOut)
	}
	if code, out, _ := runCloud(t, dir, "status"); code != 0 || !strings.Contains(out, "relay: not included") {
		t.Errorf("status %d %q", code, out)
	}
}
