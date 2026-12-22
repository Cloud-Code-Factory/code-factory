package config

import (
	"fmt"
	"reflect"
)

// Remote is remote access (ADR 0003): opening the console from another device, on a listener of its own. It is
// off until it is turned on, and the page's config edits can't change it (Update refuses; ADR 0003, ADR 0006).
type Remote struct {
	LAN      LAN      `json:"lan"`
	Internet Internet `json:"internet"`
	// Relay is the Relay level's section (relay.go): whether it is on, and Code Factory Cloud's address.
	Relay Relay `json:"relay,omitzero"`

	// AllowTerminal lets a remote device use the terminal: the live terminal, typing into a job's session, and blank
	// terminals; off, it gets everything else.
	AllowTerminal bool `json:"allowTerminal"`
}

// LAN is the LAN level: devices on this machine's own network, over plain HTTP.
type LAN struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"` // 0 is DefaultLANPort
}

// Internet is the Internet level: a port forwarded from the router, any peer, over TLS only, addressed by Hostname
// only. With CertFile and KeyFile it serves them; without, a Let's Encrypt certificate for Hostname (TLS-ALPN-01), or with
// TrustForwardedFor one code-factory signs itself (ADR 0015).
type Internet struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname"` // the public name pointed at the router, such as a dynamic DNS name
	// Port is the public port: the one devices open (https://Hostname, with :Port unless it is 443), which the Host
	// and Origin checks and the passkeys hold to. 0 is DefaultInternetPort.
	Port int `json:"port"`
	// ListenPort is the port this machine listens on, when the router forwards Port to another one (443 → 8443, say,
	// when something else here has 443). 0 is Port.
	ListenPort int    `json:"listenPort,omitempty"`
	CertFile   string `json:"certFile,omitempty"`
	KeyFile    string `json:"keyFile,omitempty"`
	// TrustForwardedFor is for a tunnel or proxy on this machine (cloudflared, say): the Internet level then listens
	// on loopback only, and takes a request's client address from the last X-Forwarded-For entry, for the per-address
	// lockout, sign-in shares and the new-device notice only, never to decide who gets in.
	TrustForwardedFor bool `json:"trustForwardedFor,omitempty"`
}

// Listen is the port the Internet level listens on: ListenPort, or Port when it names none.
func (in Internet) Listen() int {
	if in.ListenPort != 0 {
		return in.ListenPort
	}
	return in.Port
}

// DefaultLANPort is the LAN level's port when the config names none.
const DefaultLANPort = 7391

// DefaultInternetPort is the Internet level's port when the config names none: the router forwards to it.
const DefaultInternetPort = 443

// On is whether any level of remote access is on.
func (r Remote) On() bool { return r.LAN.Enabled || r.Internet.Enabled || r.Relay.Enabled }

// Level names the levels that are on (LevelLAN, LevelInternet, LevelLANInternet, LevelRelay, LevelLANRelay); LevelOff
// ("") when remote access is off.
func (r Remote) Level() string {
	switch {
	case r.LAN.Enabled && r.Relay.Enabled:
		return LevelLANRelay
	case r.Relay.Enabled:
		return LevelRelay
	case r.LAN.Enabled && r.Internet.Enabled:
		return LevelLANInternet
	case r.LAN.Enabled:
		return LevelLAN
	case r.Internet.Enabled:
		return LevelInternet
	}
	return LevelOff
}

func (r *Remote) normalize() error {
	if r.LAN.Port == 0 {
		r.LAN.Port = DefaultLANPort
	}
	if r.LAN.Port < 1 || r.LAN.Port > 65535 {
		return Invalid{fmt.Sprintf("remote.lan.port is %d, not a port (1 to 65535)", r.LAN.Port)}
	}
	if r.Internet.Port == 0 {
		r.Internet.Port = DefaultInternetPort
	}
	if r.Internet.Port < 1 || r.Internet.Port > 65535 {
		return Invalid{fmt.Sprintf("remote.internet.port is %d, not a port (1 to 65535)", r.Internet.Port)}
	}
	if r.Internet.ListenPort < 0 || r.Internet.ListenPort > 65535 {
		return Invalid{fmt.Sprintf("remote.internet.listenPort is %d, not a port (1 to 65535)", r.Internet.ListenPort)}
	}
	if r.Internet.Enabled && r.Relay.Enabled {
		return Invalid{"remote access: the Internet level and the Relay level are alternatives: turn one off before turning the other on"}
	}
	return r.Relay.normalize()
}

// RemoteAccess is the remote access the config holds.
func (c *Config) RemoteAccess() Remote {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Remote
}

// remoteUnchanged refuses an Update that changes remote access: the page's config edits never touch it. Remote access
// changes go through SetRemoteLevel and SetRemote, from the menu bar, the CLI, or the console's Remote access settings,
// which apply only a narrowing change and leave any other for this machine to confirm (ADR 0006).
func remoteUnchanged(before, after Remote) error {
	if !reflect.DeepEqual(before, after) {
		return Invalid{"remote access can't be changed from here: use Remote access in Settings"}
	}
	return nil
}
