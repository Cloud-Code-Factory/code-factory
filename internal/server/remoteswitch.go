package server

import (
	"context"
	"log/slog"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
)

// RemoteSwitch is remote access as this machine's own process turns it (ADR 0003, ADR 0006): the menu bar app reads
// and sets the level, rotates the remote token, and confirms or declines a pending remote change; the console's
// Remote access settings propose changes through it (remotesettings.go), which apply only when they narrow access.
type RemoteSwitch struct {
	Cfg      *config.Config
	Listener *RemoteListener
	// Passkeys count the passkeys a hostname change stops (nil: none); Pending is the pending remote change's slot
	// (nil: nothing can wait, so a widening change from the console is refused).
	Passkeys *passkey.Store
	Pending  *PendingRemote
	// Dir is code-factory's folder, which holds the Code Factory Cloud token the Relay level checks the account with;
	// "": Listener's.
	Dir string
}

// Level is the level listening now, such as LAN; "" when remote access is off.
func (s RemoteSwitch) Level() string { return s.Listener.Level() }

// Levels are the choices the menu offers (config.RemoteLevels), and the Relay levels while this Mac is signed in to
// Code Factory Cloud, which has an address. It asks Code Factory Cloud nothing: whether the account has the relay is checked on turning one on.
func (s RemoteSwitch) Levels() []string {
	levels := s.Cfg.RemoteLevels()
	if s.Cfg.RemoteAccess().Relay.CloudAvailable() && (&cloud.Client{Dir: s.dir()}).SignedIn() {
		levels = append(levels, config.LevelRelay, config.LevelLANRelay)
	}
	return levels
}

// SetLevel writes level to the config file's remote block, then starts or stops only the remote listener to match.
// The loopback listener and running jobs are never touched. When the listener can't start (its port taken) the
// file keeps the choice and the error says why remote access is off. A Relay level is refused first, with Code Factory
// Cloud's reason, while the account doesn't include the relay.
func (s RemoteSwitch) SetLevel(level string) error {
	// Only turning the Relay level on asks: one already on (LAN + Relay to Relay, say) changes nothing at the account.
	if config.ReachesRelay(level) && !s.Cfg.RemoteAccess().Relay.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), relaySetupTimeout)
		defer cancel()
		if err := s.relayAllowed(ctx); err != nil {
			return err
		}
	}
	if err := s.Cfg.SetRemoteLevel(level); err != nil {
		return err
	}
	slog.Info("remote access: set from the menu bar", "level", level)
	return s.Listener.Apply(s.Cfg.RemoteAccess())
}

// Rotate makes a new remote token, as `code-factory remote rotate` does: every remote device is signed out,
// its live terminals closed.
func (s RemoteSwitch) Rotate() error {
	if _, err := RotateRemoteToken(s.Listener.Dir); err != nil {
		return err
	}
	s.Listener.Server.endTerminals()
	slog.Info("remote access: the remote token was rotated from the menu bar")
	return nil
}

// Revoke removes a passkey and ends its sessions, as the menu bar's Passkeys and the console do, and closes its
// devices' live terminals.
func (s RemoteSwitch) Revoke(id string) error {
	if err := s.Passkeys.Revoke(id); err != nil {
		return err
	}
	s.Listener.Server.endTerminals()
	return nil
}

// Links are the remote links of the levels listening (RemoteListener.Links), the LAN one first, for the menu's copy
// items.
func (s RemoteSwitch) Links() ([]RemoteLink, error) {
	return s.Listener.Links()
}
