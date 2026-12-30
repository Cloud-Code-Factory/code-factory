package config_test

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The Code Factory Cloud address comes from the config's Relay section, with the production default when it names
// none; a test or a staging control plane names its own.
func TestCodeFactoryCloudAddress(t *testing.T) {
	c, err := config.Load(writeConfig(t, `{"repos": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RemoteAccess().Relay.Cloud(); got != "https://app.codefactory.cloud" {
		t.Errorf("no address: %q", got)
	}
	c, err = config.Load(writeConfig(t, `{"repos": [], "remote": {"relay": {"cloudAddress": "https://staging.example.net/"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RemoteAccess().Relay.Cloud(); got != "https://staging.example.net" {
		t.Errorf("staging: %q", got)
	}
}

// The token goes to the address, so it is https, or http only to this machine (a test's fake).
func TestCodeFactoryCloudAddressMustBeHTTPS(t *testing.T) {
	for addr, ok := range map[string]bool{
		"https://cloud.example.net":  true,
		"http://127.0.0.1:8080":      true,
		"http://localhost:8080":      true,
		"http://cloud.example.net":   false,
		"ftp://cloud.example.net":    false,
		"https://":                   false,
		"cloud.example.net":          false,
		"https://cloud.example.net?": true,
	} {
		_, err := config.Load(writeConfig(t, `{"repos": [], "remote": {"relay": {"cloudAddress": "`+addr+`"}}}`))
		if ok != (err == nil) {
			t.Errorf("%s: %v", addr, err)
		}
		if err != nil && !strings.Contains(err.Error(), "remote.relay.cloudAddress") {
			t.Errorf("%s: %v doesn't name the setting", addr, err)
		}
	}
}

// The page's config edits can't point the token somewhere else.
func TestPageCantChangeTheCloudAddress(t *testing.T) {
	c, err := config.Load(writeConfig(t, `{"repos": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Update(func(next *config.Config) error {
		next.Remote.Relay.CloudAddress = "https://evil.example.net"
		return nil
	}); err == nil {
		t.Error("the page changed the Code Factory Cloud address")
	}
}

// The Relay section says whether the Relay level is on, and the level names grow to include it, alone and with LAN.
func TestRelayLevelNames(t *testing.T) {
	for body, want := range map[string]string{
		`{"relay": {"enabled": true}}`:                                  config.LevelRelay,
		`{"lan": {"enabled": true}, "relay": {"enabled": true}}`:        config.LevelLANRelay,
		`{"lan": {"enabled": true}, "relay": {"enabled": false}}`:       config.LevelLAN,
		`{"internet": {"enabled": true, "hostname": "cf.example.net"}}`: config.LevelInternet,
	} {
		c, err := config.Load(writeConfig(t, `{"repos": [], "remote": `+body+`}`))
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		r := c.RemoteAccess()
		if got := r.Level(); got != want {
			t.Errorf("%s: level %q, want %q", body, got, want)
		}
		if !r.On() {
			t.Errorf("%s: not on", body)
		}
	}
}

// The Relay level and the Internet level are alternatives: a config with both on is refused, and so is setting both.
func TestInternetAndRelayAreRefused(t *testing.T) {
	_, err := config.Load(writeConfig(t, `{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net"}, "relay": {"enabled": true}}}`))
	if err == nil || !strings.Contains(err.Error(), "Relay") {
		t.Errorf("both on: %v", err)
	}
	path := writeConfig(t, `{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net"}}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
		cur.Relay.Enabled = true
		return cur, true, nil
	}); err == nil {
		t.Error("EditRemote turned the Relay level on beside the Internet level")
	}
	if again, _ := config.Load(path); again.RemoteAccess().Relay.Enabled {
		t.Error("the file has the Relay level on")
	}
}

// SetRemoteLevel takes the Relay levels; every other level turns the Relay level off.
func TestSetRemoteLevelRelay(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, level := range []string{config.LevelLANRelay, config.LevelRelay, config.LevelLAN, config.LevelRelay, config.LevelOff} {
		if err := c.SetRemoteLevel(level); err != nil {
			t.Fatalf("%q: %v", level, err)
		}
		again, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := again.RemoteAccess().Level(); got != level {
			t.Errorf("set %q: the file says %q", level, got)
		}
	}
}
