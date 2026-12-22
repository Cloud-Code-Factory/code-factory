package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func runCloud(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runCloudOn(t, "", dir, args...)
}

// runCloudOn is runCloud on a Mac called name; "": one whose name can't be read.
func runCloudOn(t *testing.T, name, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cloudCommand(args, dir, func(context.Context) string { return name }, &out, &errOut)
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

// A sign-in sends the Mac's name and prints it with the code; with no name to read, it sends none and says nothing
// of one.
func TestCloudCommandSignInName(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{"Zoë's Mac mini": `{"name":"Zoë's Mac mini"}`, "": "{}"} {
		fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1})
		fake.SignInAfter(0)
		code, out, errOut := runCloudOn(t, name, cloudDir(t, fake), "sign-in")
		if code != 0 {
			t.Fatalf("%q: %s", name, errOut)
		}
		if got := strings.TrimSpace(fake.Requests()[0].Body); got != body {
			t.Errorf("%q: it sent %s, want %s", name, got, body)
		}
		if says := strings.Contains(out, "Your account will list this Mac as "+name+".\nWaiting…\n"); says != (name != "") {
			t.Errorf("%q: it printed %q", name, out)
		}
		if name == "" && strings.Contains(out, "list this Mac") {
			t.Errorf("without a name it printed %q", out)
		}
	}
}

// The binary's own sign-in reads the name from the Mac (the harness's scutil).
func TestCloudCommandReadsTheMacsName(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1})
	fake.SignInAfter(0)
	bin := testharness.Binary(t)
	cmd := exec.Command(bin, "cloud", "sign-in", "-dir", cloudDir(t, fake))
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Your account will list this Mac as "+testharness.MacName+".") {
		t.Errorf("%v %s", err, out)
	}
	if body := fake.Requests()[0].Body; !strings.Contains(body, testharness.MacName) {
		t.Errorf("it sent %s", body)
	}
}
