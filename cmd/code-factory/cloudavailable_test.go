package main

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

const (
	noAddress   = `{"repos": []}`
	withAddress = `{"repos": [], "remote": {"relay": {"cloudAddress": "https://cloud.example.net"}}}`
	unavailable = "Code Factory Cloud isn't available yet"
)

// needsPlaceholder skips a test of Code Factory Cloud without an address once config.DefaultCloudAddress is a real one:
// it then always has one.
func needsPlaceholder(t *testing.T) {
	t.Helper()
	if (config.Relay{}).CloudAvailable() {
		t.Skip("config.DefaultCloudAddress is a real address")
	}
}

// Without an address, every `code-factory cloud` command says Code Factory Cloud isn't available yet, with a config
// file or without one.
func TestCloudCommandWithoutAnAddress(t *testing.T) {
	needsPlaceholder(t)
	dir := t.TempDir()
	writeConfig(t, dir, noAddress)
	for _, d := range []string{dir, t.TempDir()} {
		for _, args := range [][]string{nil, {"sign-in"}, {"status"}, {"sign-out"}, {"nonsense"}, {"status", "extra"}} {
			code, out, errOut := runCloud(t, d, args...)
			if code != 1 || out != "" || errOut != "code-factory: "+unavailable+"\n" {
				t.Errorf("cloud %v: %d %q %q", args, code, out, errOut)
			}
		}
	}
}

func TestCloudUsageWithAnAddress(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, withAddress)
	for _, args := range [][]string{nil, {"nonsense"}, {"status", "extra"}} {
		if code, _, errOut := runCloud(t, dir, args...); code != 2 || !strings.Contains(errOut, "sign-in") {
			t.Errorf("cloud %v: %d %q", args, code, errOut)
		}
	}
}

// `code-factory remote relay on` says the same, and changes nothing; off still works.
func TestRemoteRelayWithoutAnAddress(t *testing.T) {
	needsPlaceholder(t)
	dir := t.TempDir()
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 1 || errOut != "code-factory: "+unavailable+"\n" {
		t.Errorf("relay on, no config file: %d %q", code, errOut)
	}
	writeConfig(t, dir, noAddress)
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 1 || errOut != "code-factory: "+unavailable+"\n" {
		t.Errorf("relay on: %d %q", code, errOut)
	}
	writeConfig(t, dir, `{"repos": [`)
	if code, _, errOut := runRemote(t, dir, "relay", "on"); code != 1 || !strings.Contains(errOut, "reading the config") {
		t.Errorf("relay on, a config that can't be read: %d %q", code, errOut)
	}
	writeConfig(t, dir, `{"repos": [], "remote": {"relay": {"enabled": true}}}`)
	if code, _, errOut := runRemote(t, dir, "relay", "off"); code != 0 {
		t.Errorf("relay off: %d %q", code, errOut)
	}
	if c, err := config.Load(dir + "/config.json"); err != nil || c.RemoteAccess().Relay.Enabled {
		t.Errorf("the Relay level is still on (%v)", err)
	}
}

// The remote usage has the Relay level only with an address, and so has enroll's refusal.
func TestRemoteUsageAndTheRelay(t *testing.T) {
	check := func(name, config string, want bool) {
		t.Helper()
		dir := t.TempDir()
		writeConfig(t, dir, config)
		for _, args := range [][]string{nil, {"nonsense"}, {"terminal"}, {"status", "-nonsense"}, {"enroll"}} {
			code, _, errOut := runRemote(t, dir, args...)
			if code == 0 || errOut == "" {
				t.Errorf("%s: remote %v: %d %q", name, args, code, errOut)
			}
			mentions := strings.Contains(errOut, "relay on") && strings.Contains(errOut, "Relay level")
			none := !strings.Contains(strings.ToLower(errOut), "relay") && !strings.Contains(errOut, "Code Factory Cloud")
			if want && !mentions || !want && !none {
				t.Errorf("%s: remote %v: %s", name, args, errOut)
			}
		}
	}
	check("with an address", withAddress, true)
	needsPlaceholder(t)
	check("without one", noAddress, false)
}
