package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// With no remote block, remote access is off, and the LAN level's port defaults to 7391.
func TestRemoteIsOffByDefault(t *testing.T) {
	c, err := config.Load(writeConfig(t, `{"repos": []}`))
	if err != nil {
		t.Fatal(err)
	}
	r := c.RemoteAccess()
	if r.On() || r.LAN.Enabled || r.LAN.Port != 7391 || r.AllowTerminal {
		t.Errorf("remote %+v", r)
	}
}

func TestRemoteLANFromTheFile(t *testing.T) {
	c, err := config.Load(writeConfig(t, `{"repos": [], "remote": {"lan": {"enabled": true, "port": 8000}, "allowTerminal": true}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := c.RemoteAccess()
	if !r.On() || !r.LAN.Enabled || r.LAN.Port != 8000 || !r.AllowTerminal || r.Level() != "LAN" {
		t.Errorf("remote %+v", r)
	}
	for _, bad := range []string{`{"remote": {"lan": {"enabled": true, "port": 70000}}}`, `{"remote": {"lan": {"enabled": true, "port": -1}}}`} {
		if _, err := config.Load(writeConfig(t, bad)); err == nil {
			t.Errorf("%s loaded", bad)
		}
	}
}

// The page edits the config through Update; an edit that touches remote access is refused and nothing is written.
func TestUpdateRefusesAChangeToRemote(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	for name, change := range map[string]func(*config.Config) error{
		"turn the LAN level on": func(n *config.Config) error { n.Remote.LAN.Enabled = true; return nil },
		"change its port":       func(n *config.Config) error { n.Remote.LAN.Port = 9000; return nil },
		"allow the terminal":    func(n *config.Config) error { n.Remote.AllowTerminal = true; return nil },
	} {
		err := c.Update(change)
		if _, ok := err.(config.Invalid); !ok || !strings.Contains(err.Error(), "remote access") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the file changed:\n%s", after)
	}
	if c.RemoteAccess().On() {
		t.Error("remote access is on")
	}
}

// A page edit of anything else keeps the remote block the file has.
func TestUpdateKeepsTheRemoteBlock(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "remote": {"lan": {"enabled": true, "port": 8000}}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddAccount(config.Account{Name: "work", ConfigDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := again.RemoteAccess(); !r.LAN.Enabled || r.LAN.Port != 8000 {
		t.Errorf("remote after an edit %+v", r)
	}
}

// Reload picks up remote access turned on in the file by hand.
func TestReloadReadsRemote(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"repos": [], "remote": {"lan": {"enabled": true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	if r := c.RemoteAccess(); !r.LAN.Enabled || r.LAN.Port != 7391 {
		t.Errorf("remote after reload %+v", r)
	}
}

// The Internet level is off by default, its port 443; on, it names the level, alone or beside the LAN level.
func TestRemoteInternetFromTheFile(t *testing.T) {
	c, err := config.Load(writeConfig(t, `{"repos": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if r := c.RemoteAccess(); r.Internet.Enabled || r.Internet.Port != 443 || r.On() {
		t.Errorf("remote %+v", r)
	}
	c, err = config.Load(writeConfig(t, `{"repos": [], "remote": {"internet": {"enabled": true, "hostname": "cf.example.net", "port": 8443, "certFile": "/c.pem", "keyFile": "/k.pem"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := c.RemoteAccess()
	want := config.Internet{Enabled: true, Hostname: "cf.example.net", Port: 8443, CertFile: "/c.pem", KeyFile: "/k.pem"}
	if !r.On() || r.Internet != want || r.Level() != "Internet" {
		t.Errorf("remote %+v level %q", r, r.Level())
	}
	r.LAN.Enabled = true
	if r.Level() != "LAN and Internet" {
		t.Errorf("both: %q", r.Level())
	}
	if _, err := config.Load(writeConfig(t, `{"remote": {"internet": {"enabled": true, "port": 70000}}}`)); err == nil {
		t.Error("port 70000 loaded")
	}
}

// The page can't turn the Internet level on or change it.
func TestUpdateRefusesAChangeToInternet(t *testing.T) {
	c, err := config.Load(writeConfig(t, `{"repos": []}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*config.Config) error{
		"turn it on":            func(n *config.Config) error { n.Remote.Internet.Enabled = true; return nil },
		"change the name":       func(n *config.Config) error { n.Remote.Internet.Hostname = "evil.example"; return nil },
		"change the cert":       func(n *config.Config) error { n.Remote.Internet.CertFile = "/tmp/c.pem"; return nil },
		"change its port":       func(n *config.Config) error { n.Remote.Internet.Port = 8443; return nil },
		"trust X-Forwarded-For": func(n *config.Config) error { n.Remote.Internet.TrustForwardedFor = true; return nil },
	} {
		if err := c.Update(change); err == nil || !strings.Contains(err.Error(), "remote access") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
