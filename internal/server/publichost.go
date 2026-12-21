package server

import (
	"net"
	"strconv"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The public level is the one passkeys sign in at (ADR 0005): its hostname is the passkeys' RP ID, the one push
// subscriptions are bound to, the one its guard admits, and the one its remote link names. Everything that needs that
// hostname asks here. The Internet level and the Relay level (ADR 0012) are alternatives, so there is one at a time:
// the Relay level's hostname is the account's, known once it is up (RemoteListener.PublicHost), so publicLevel and
// PublicAddress, which read only the config, know the Internet level's.

// publicLevel is r's public level: its hostname and the port in a device's address; ok false when r turns none on.
func publicLevel(r config.Remote) (hostname string, port int, ok bool) {
	if in := r.Internet; in.Enabled && in.Hostname != "" {
		return in.Hostname, in.Port, true
	}
	return "", 0, false
}

// PublicAddress is where passkeys sign in for r, as a browser writes it (publicHost); "" when r turns no public level
// on. `code-factory remote enroll` makes its link for it.
func PublicAddress(r config.Remote) string {
	hostname, port, ok := publicLevel(r)
	if !ok {
		return ""
	}
	return publicHost(hostname, port)
}

// publicHost is a public level's address as a browser writes it: hostname, with the port unless it is 443.
func publicHost(hostname string, port int) string {
	if port == 443 {
		return hostname
	}
	return net.JoinHostPort(hostname, strconv.Itoa(port))
}

// HostnameOf is addr (an address as a browser writes it: a hostname, and a port unless 443) without its port.
func HostnameOf(addr string) string {
	if name, _, err := net.SplitHostPort(addr); err == nil {
		return name
	}
	return addr
}
