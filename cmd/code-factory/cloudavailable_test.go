package main

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

const (
	noAddress   = `{"repos": []}`
	withAddress = `{"repos": [], "remote": {"relay": {"cloudAddress": "https://cloud.example.net"}}}`
)

func TestCloudUsageWithAnAddress(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, withAddress)
	for _, args := range [][]string{nil, {"nonsense"}, {"status", "extra"}} {
		if code, _, errOut := runCloud(t, dir, args...); code != 2 || !strings.Contains(errOut, "sign-in") {
			t.Errorf("cloud %v: %d %q", args, code, errOut)
		}
	}
}

// `code-factory remote relay on` refuses a config it can't read, and off turns the Relay level off without an account.
func TestRemoteRelayAndTheConfig(t *testing.T) {
	dir := t.TempDir()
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

// The remote usage has the Relay level, and so has enroll's refusal, with the config's address or the default one.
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
	check("the default address", noAddress, true)
}
