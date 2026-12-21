package config_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The menu bar sets the level from its own process: the config file's remote block changes, and a restart (Load)
// reads the same choice back. The rest of the file is kept.
func TestSetRemoteLevelWritesTheFile(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "remote": {"lan": {"port": 8000}, "allowTerminal": true}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetRemoteLevel(config.LevelLAN); err != nil {
		t.Fatal(err)
	}
	if r := c.RemoteAccess(); r.Level() != "LAN" {
		t.Errorf("after LAN: %+v", r)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := again.RemoteAccess(); !r.LAN.Enabled || r.LAN.Port != 8000 || !r.AllowTerminal {
		t.Errorf("after a restart: %+v", r)
	}
	if err := c.SetRemoteLevel(config.LevelOff); err != nil {
		t.Fatal(err)
	}
	again, _ = config.Load(path)
	if r := again.RemoteAccess(); r.On() || r.LAN.Port != 8000 {
		t.Errorf("after Off and a restart: %+v", r)
	}
}

// Without an Internet hostname in the config, the menu offers Off and LAN only, and LAN + Internet is refused.
func TestRemoteLevelsWithoutAnInternetHostname(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RemoteLevels(); len(got) != 2 || got[0] != config.LevelOff || got[1] != config.LevelLAN {
		t.Errorf("levels %q", got)
	}
	before, _ := os.ReadFile(path)
	if err := c.SetRemoteLevel(config.LevelLANInternet); err == nil {
		t.Error("LAN + Internet without an Internet hostname")
	}
	if err := c.SetRemoteLevel("Everywhere"); err == nil {
		t.Error("an unknown level")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) || c.RemoteAccess().On() {
		t.Errorf("a refused level changed the config:\n%s", after)
	}
}

// A config that didn't load (config.Empty) has no file of its own to change: the menu can't set a level then, so a
// broken file is never overwritten.
func TestSetRemoteLevelNeedsALoadedConfig(t *testing.T) {
	path := writeConfig(t, `{"repos": [`)
	c := config.Empty(path)
	if err := c.SetRemoteLevel(config.LevelLAN); err == nil {
		t.Error("set a level on an empty config")
	}
	if b, _ := os.ReadFile(path); string(b) != `{"repos": [` {
		t.Errorf("the file changed: %s", b)
	}
}

// With an Internet hostname, the menu offers LAN + Internet too: it turns both levels on, and LAN or Off turns the
// Internet level off again. The hostname and the rest of the block are kept.
func TestRemoteLevelsWithAnInternetHostname(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "remote": {"internet": {"hostname": "cf.example.com", "port": 8443}}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RemoteLevels(); len(got) != 3 || got[2] != config.LevelLANInternet {
		t.Errorf("levels %q", got)
	}
	if err := c.SetRemoteLevel(config.LevelLANInternet); err != nil {
		t.Fatal(err)
	}
	again, _ := config.Load(path)
	if r := again.RemoteAccess(); !r.LAN.Enabled || !r.Internet.Enabled || r.Internet.Hostname != "cf.example.com" || r.Internet.Port != 8443 {
		t.Errorf("after LAN + Internet and a restart: %+v", r)
	}
	if err := c.SetRemoteLevel(config.LevelLAN); err != nil {
		t.Fatal(err)
	}
	again, _ = config.Load(path)
	if r := again.RemoteAccess(); !r.LAN.Enabled || r.Internet.Enabled || r.Internet.Hostname != "cf.example.com" {
		t.Errorf("after LAN and a restart: %+v", r)
	}
}

// A hand edit not yet loaded survives the menu's level: only the remote block's level changes in the file.
func TestSetRemoteLevelKeepsHandEdits(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "remote": {"lan": {"port": 8000}}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := `{"repos": [], "accounts": [{"name": "work", "configDir": "~/.claude-work"}], "remote": {"lan": {"port": 8100}, "allowTerminal": true}}`
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.SetRemoteLevel(config.LevelLAN); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r := again.RemoteAccess()
	if !r.LAN.Enabled || r.LAN.Port != 8100 || !r.AllowTerminal {
		t.Errorf("the remote block after the level: %+v", r)
	}
	if accts := again.AccountList(); len(accts) != 1 || accts[0].Name != "work" {
		t.Errorf("the hand-edited accounts: %+v", accts)
	}
}

// SetRemote writes the whole remote block: the Internet fields and allowTerminal, on disk and in memory, and
// keeps the rest of the file.
func TestSetRemoteWritesTheWholeBlock(t *testing.T) {
	path := writeConfig(t, `{"repos": [{"name": "acme/widgets", "folder": "/code/widgets"}], "remote": {"lan": {"enabled": true, "port": 8000}}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	next := c.RemoteAccess()
	next.Internet = config.Internet{Enabled: true, Hostname: "cf.example.net", Port: 8443}
	next.AllowTerminal = true
	if err := c.SetRemote(next); err != nil {
		t.Fatal(err)
	}
	if r := c.RemoteAccess(); r.Internet.Hostname != "cf.example.net" || !r.AllowTerminal || r.Level() != config.LevelLANInternet {
		t.Errorf("in memory: %+v", r)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := again.RemoteAccess(); r.Internet.Port != 8443 || r.LAN.Port != 8000 || !r.AllowTerminal || len(again.RepoList()) != 1 {
		t.Errorf("on disk: %+v, %d repos", r, len(again.RepoList()))
	}
}

// ReloadRemote takes the file's remote block when it changed there (the CLI wrote it), and says whether it did.
func TestReloadRemote(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := c.ReloadRemote(); err != nil || changed {
		t.Fatalf("unchanged file: %v %v", changed, err)
	}
	other, _ := config.Load(path)
	if err := other.SetRemoteLevel(config.LevelLAN); err != nil {
		t.Fatal(err)
	}
	if changed, err := c.ReloadRemote(); err != nil || !changed || c.RemoteAccess().Level() != config.LevelLAN {
		t.Fatalf("after another process's change: %v %v %+v", changed, err, c.RemoteAccess())
	}
}

// A page edit (Update) right after another process (the CLI) wrote the remote block, before the server's sync took
// it in, keeps the file's remote block rather than writing back the stale one held in memory. The sync still
// sees the change and applies it.
func TestUpdateKeepsARemoteBlockWrittenElsewhere(t *testing.T) {
	path := writeConfig(t, `{"repos": [{"name": "acme/widgets", "folder": "/code/widgets"}], "remote": {"lan": {"enabled": true}, "allowTerminal": true}}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cli, _ := config.Load(path)
	off := cli.RemoteAccess()
	off.AllowTerminal = false
	if err := cli.SetRemote(off); err != nil {
		t.Fatal(err)
	}
	if err := c.Update(func(next *config.Config) error {
		next.Claude = "/usr/local/bin/claude"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := again.RemoteAccess(); r.AllowTerminal || !r.LAN.Enabled {
		t.Errorf("the CLI's remote block was overwritten: %+v", r)
	}
	if again.ClaudeBin() != "/usr/local/bin/claude" {
		t.Errorf("the page's edit was lost: %q", again.ClaudeBin())
	}
	if changed, err := c.ReloadRemote(); err != nil || !changed || c.RemoteAccess().AllowTerminal {
		t.Errorf("the sync after the edit: %v %v %+v", changed, err, c.RemoteAccess())
	}
}

// EditRemote reads, changes and writes the remote block under a lock other processes wait on too: edits from
// separate Configs (as from the CLI and the app) never undo one another, and each sees the file's block, not a stale
// copy.
func TestEditRemoteIsAtomicAcrossConfigs(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "remote": {"lan": {"port": 1000}}}`)
	const n = 20
	done := make(chan error, n)
	for range n {
		go func() {
			c, err := config.Load(path)
			if err != nil {
				done <- err
				return
			}
			done <- c.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
				cur.LAN.Port++
				return cur, true, nil
			})
		}()
	}
	for range n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	again, _ := config.Load(path)
	if p := again.RemoteAccess().LAN.Port; p != 1000+n {
		t.Errorf("port %d after %d edits from 1000", p, n)
	}
}

// The console's edits (Update) hold the config file's lock as the CLI's do: a console edit and CLI edits of the
// remote block and the workers, made at the same moment from separate Configs, all land in the file.
func TestUpdateHoldsTheFileLock(t *testing.T) {
	path := writeConfig(t, `{"repos": [], "remote": {"lan": {"port": 1000}}}`)
	console, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	const n = 20
	done := make(chan error, 3*n)
	for i := range n {
		go func() {
			done <- console.Update(func(next *config.Config) error {
				next.DefaultAccountUsageCap++
				return nil
			})
		}()
		go func() {
			cli, err := config.Load(path)
			if err != nil {
				done <- err
				return
			}
			done <- cli.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
				cur.LAN.Port++
				return cur, true, nil
			})
		}()
		go func() {
			cli, err := config.Load(path)
			if err != nil {
				done <- err
				return
			}
			done <- cli.AddWorker(config.Worker{Alias: fmt.Sprintf("w%d", i), SessionsAtOnce: 1})
		}()
	}
	for range 3 * n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p := again.RemoteAccess().LAN.Port; p != 1000+n {
		t.Errorf("port %d after %d CLI edits from 1000: a console edit undid some", p, n)
	}
	if w := len(again.WorkerList()); w != n {
		t.Errorf("%d workers after %d CLI adds: a console edit undid some", w, n)
	}
	if c := again.DefaultAccountUsageCap; c != n {
		t.Errorf("usage cap %d after %d console edits: a CLI edit undid some", c, n)
	}
}
