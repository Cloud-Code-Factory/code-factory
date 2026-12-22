package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
)

// The remote-access levels, one name each: what Remote.Level says, the Remote chip shows, and the menu bar sets (it shows
// its own labels for them). The Internet level alone is the console's settings' or the config file's: the menu bar
// never offers it.
const (
	LevelOff         = ""
	LevelLAN         = "LAN"
	LevelInternet    = "Internet"
	LevelLANInternet = "LAN and Internet"
	// The Relay level (ADR 0012), alone and with LAN. Never with the Internet level: they are alternatives.
	LevelRelay    = "Relay"
	LevelLANRelay = "LAN and Relay"
)

// ReachesInternet is whether level lets devices on the Internet in at the Internet level, not only the LAN's.
func ReachesInternet(level string) bool {
	return level == LevelInternet || level == LevelLANInternet
}

// ReachesRelay is whether level turns the Relay level on.
func ReachesRelay(level string) bool {
	return level == LevelRelay || level == LevelLANRelay
}

// RemoteLevels are the levels the menu bar offers: off and LAN, and LAN and Internet when the config has an Internet
// hostname.
func (c *Config) RemoteLevels() []string {
	levels := []string{LevelOff, LevelLAN}
	if c.RemoteAccess().hasInternet() {
		levels = append(levels, LevelLANInternet)
	}
	return levels
}

// SetRemoteLevel turns remote access to level (one of RemoteLevels, or a Relay level) in the config file. A Relay
// level isn't checked against the account here: server.RemoteSwitch.SetLevel does that first. Only the menu bar app calls
// it, from its own process; the page's API never reaches it, and Update still refuses any page edit to remote access
// (ADR 0003). It reads the file again and changes only which levels are on, so a hand edit not yet loaded is kept;
// one that doesn't load (or doesn't exist) is never overwritten. In memory too, only the levels change: the rest
// waits for a reload, as any hand edit does.
func (c *Config) SetRemoteLevel(level string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" {
		return Invalid{"remote access: no config file to change"}
	}
	unlock, err := c.lockFile()
	if err != nil {
		return err
	}
	defer unlock()
	onDisk, err := Load(c.path)
	if err != nil {
		return fmt.Errorf("remote access: the config file doesn't load, so it isn't changed: %w", err)
	}
	next := onDisk.Remote
	switch level {
	case LevelOff, LevelRelay:
		next.LAN.Enabled = false
		err = next.setInternet(false)
	case LevelLAN, LevelLANRelay:
		next.LAN.Enabled = true
		err = next.setInternet(false)
	case LevelLANInternet:
		next.LAN.Enabled = true
		err = next.setInternet(true)
	default:
		err = Invalid{fmt.Sprintf("remote access: no level %q", level)}
	}
	if err != nil {
		return err
	}
	next.Relay.Enabled = ReachesRelay(level)
	if err := next.normalize(); err != nil {
		return err
	}
	onDisk.Remote = next
	if err := writeFile(c.path, onDisk); err != nil {
		return err
	}
	c.Remote.LAN.Enabled, c.Remote.Internet.Enabled, c.Remote.Relay.Enabled = next.LAN.Enabled, next.Internet.Enabled, next.Relay.Enabled
	return nil
}

// hasInternet is whether the config names an Internet hostname, so the Internet level can be turned on.
func (r Remote) hasInternet() bool { return r.Internet.Hostname != "" }

// setInternet turns the Internet level on or off; on needs an Internet hostname.
func (r *Remote) setInternet(on bool) error {
	if on && !r.hasInternet() {
		return Invalid{"remote access: the config file has no Internet hostname"}
	}
	r.Internet.Enabled = on
	return nil
}

// SetRemote writes next as the whole remote block (the levels, the Internet fields and allowTerminal), on disk and in
// memory (ADR 0006). Only this machine's own processes call it: the menu bar app or the CLI once a pending
// remote change is confirmed, the CLI's `remote setup` and `remote terminal`, and the console's narrowing changes;
// Update still refuses any page edit to remote access. Like SetRemoteLevel it reads the file again, so the rest of a
// hand edit not yet loaded is kept, and one that doesn't load is never overwritten.
func (c *Config) SetRemote(next Remote) error {
	return c.EditRemote(func(Remote) (Remote, bool, error) { return next, true, nil })
}

// EditRemote hands edit the config file's remote block, read again, and writes the block edit returns when it says
// write; edit's error is returned and nothing is written. The read, edit and write hold a lock that every other
// EditRemote, SetRemote and SetRemoteLevel waits on, in this process and in others (the app, the CLI), so a change
// worked out from the block can't land on a newer one another writer put in between. edit runs under c's lock: it
// must not call c's methods. Afterwards c holds the file's block (the written one when edit wrote), so the caller
// applies c.RemoteAccess() to the remote listener either way. A file that doesn't load is never overwritten.
func (c *Config) EditRemote(edit func(cur Remote) (next Remote, write bool, err error)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" {
		return Invalid{"remote access: no config file to change"}
	}
	unlock, err := c.lockFile()
	if err != nil {
		return err
	}
	defer unlock()
	onDisk, err := Load(c.path)
	if err != nil {
		return fmt.Errorf("remote access: the config file doesn't load, so it isn't changed: %w", err)
	}
	c.Remote = onDisk.Remote
	next, write, err := edit(onDisk.Remote)
	if err != nil || !write {
		return err
	}
	if err := next.normalize(); err != nil {
		return err
	}
	onDisk.Remote = next
	if err := writeFile(c.path, onDisk); err != nil {
		return err
	}
	c.Remote = next
	return nil
}

// lockFile takes the lock on the config file's folder that writers of the remote block hold across processes, and
// returns its release.
func (c *Config) lockFile() (func(), error) {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".config.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// ReloadRemote takes the config file's remote block into memory when it differs from the one held (another process,
// such as the CLI, wrote it), and says whether it did. A file that doesn't load changes nothing.
func (c *Config) ReloadRemote() (bool, error) {
	// The file is read under the lock, so a SetRemote between the read and the compare can't be undone by a stale copy.
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" {
		return false, nil
	}
	onDisk, err := Load(c.path)
	if err != nil {
		return false, err
	}
	if reflect.DeepEqual(c.Remote, onDisk.Remote) {
		return false, nil
	}
	c.Remote = onDisk.Remote
	return true, nil
}
