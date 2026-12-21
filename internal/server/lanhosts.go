package server

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// LANHosts are the names a device on the LAN may address this machine by: its private and link-local addresses
// now (IPv6 ones in brackets, without link-local IPv6, which a URL can't carry without its zone) and its .local
// name. Found from the interfaces, never from the config.
func LANHosts() []string {
	var out []string
	for _, ip := range LANAddrs() {
		if ip.Is4() {
			out = append(out, ip.String())
		} else if !ip.IsLinkLocalUnicast() {
			out = append(out, "["+ip.String()+"]")
		}
	}
	if n := LocalHostName(); n != "" {
		out = append(out, n+".local")
	}
	return out
}

// LANAddrs are this machine's private and link-local interface addresses, IPv4 first.
func LANAddrs() []netip.Addr {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var v4, v6 []netip.Addr
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		switch {
		case !lanPeer(ip):
		case ip.Is4():
			v4 = append(v4, ip)
		default:
			v6 = append(v6, ip)
		}
	}
	return append(v4, v6...)
}

var (
	hostNameOnce sync.Once
	hostName     string
)

// LocalHostName is this machine's Bonjour name, without .local: macOS's LocalHostName, else the host name's first
// label. Read once.
func LocalHostName() string {
	hostNameOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "scutil", "--get", "LocalHostName").Output(); err == nil {
			hostName = strings.TrimSpace(string(out))
		}
		if hostName == "" {
			h, _ := os.Hostname()
			hostName, _, _ = strings.Cut(h, ".")
		}
	})
	return hostName
}
