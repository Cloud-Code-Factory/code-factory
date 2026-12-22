package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// DefaultCloudAddress is Code Factory Cloud's address when the config names none. A placeholder: the production
// address isn't chosen yet, and .invalid never resolves, so nothing is sent anywhere until it is. Changing it to a real
// address is all it takes to show Code Factory Cloud to everyone (Relay.CloudAvailable).
const DefaultCloudAddress = "https://cloud.code-factory.invalid"

// placeholderCloudAddress is what DefaultCloudAddress is while there is no production address: leave it as it is.
const placeholderCloudAddress = "https://cloud.code-factory.invalid"

// ErrCloudUnavailable refuses what needs Code Factory Cloud while it has no address (Relay.CloudAvailable).
var ErrCloudUnavailable = Invalid{"Code Factory Cloud isn't available yet"}

// Relay is the Relay level's section of remote access: whether it is on, and Code Factory Cloud's address, which a
// test or a staging control plane sets. The Relay level and the Internet level are alternatives: a block with both on
// is refused. Like the rest of remote access, the page's config edits can't change it, so a page can't point the
// Code Factory Cloud token somewhere else.
type Relay struct {
	// Enabled turns the Relay level on: the console reached at the account's relay hostname through Code Factory's
	// relay, over the relay tunnel the Mac dials out (ADR 0012). Turning it on checks the account first
	// (server.RemoteSwitch.SetRelay); the config file alone doesn't.
	Enabled bool `json:"enabled,omitempty"`
	// CloudAddress is Code Factory Cloud's base address, such as https://cloud.example.net: https, or http to this
	// machine only (a test's fake). "": DefaultCloudAddress.
	CloudAddress string `json:"cloudAddress,omitempty"`
}

// Cloud is Code Factory Cloud's address: CloudAddress without a trailing slash, or DefaultCloudAddress.
func (r Relay) Cloud() string {
	if r.CloudAddress == "" {
		return DefaultCloudAddress
	}
	return strings.TrimRight(r.CloudAddress, "/")
}

// CloudAvailable is whether Code Factory Cloud has an address: the config names one, or DefaultCloudAddress is no longer
// the placeholder. Until it has, the console, the CLI and the menu bar don't mention it. It is decided here only: the
// page is told (server.RemoteStatus).
func (r Relay) CloudAvailable() bool { return r.cloudAvailable(DefaultCloudAddress) }

func (r Relay) cloudAvailable(def string) bool {
	return r.CloudAddress != "" || def != placeholderCloudAddress
}

func (r *Relay) normalize() error {
	if r.CloudAddress == "" {
		return nil
	}
	if err := CheckCloudAddress(r.CloudAddress); err != nil {
		return Invalid{"remote.relay.cloudAddress: " + err.Error()}
	}
	return nil
}

// CheckCloudAddress allows an https address, or an http one to this machine (loopback): the Code Factory Cloud token
// is sent there.
func CheckCloudAddress(addr string) error {
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return fmt.Errorf("%q isn't an address such as https://cloud.example.net", addr)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if h := u.Hostname(); h == "localhost" || net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback() {
			return nil
		}
		return fmt.Errorf("%q: http only to this machine (127.0.0.1, ::1 or localhost); https otherwise", addr)
	}
	return fmt.Errorf("%q isn't an https address", addr)
}
