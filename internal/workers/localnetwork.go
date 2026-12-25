package workers

import (
	"net/netip"
	"strings"
)

// noRoute is in what ssh says when macOS's Local Network permission keeps an app from the network, and when a host on
// the local network is off.
const noRoute = "No route to host"

// LocalNetworkNote is the advice on a worker on the local network that ssh found no route to, from a Mac: macOS may be
// refusing it to Code Factory alone (Monitor.LocalNetworkHint).
const LocalNetworkNote = "If the worker is on and you can reach it from a terminal, macOS may be blocking Code Factory: " +
	"check System Settings › Privacy & Security › Local Network › Code Factory."

// onLocalNetwork says whether host, as ssh -G gives it, is on the local network: a .local name, a name with no dots, or
// a private or link-local IP address.
func onLocalNetwork(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host != "" && (!strings.Contains(host, ".") || strings.HasSuffix(host, ".local"))
}
