package server

import (
	"net/netip"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// One IPv6 network holds one address's share of the ceremonies, however many of its /64's addresses it begins them
// from: it can't push out another address's ceremony.
func TestCeremonyShareIsPerIPv6Network(t *testing.T) {
	testharness.Parallel(t)
	var m SignIns
	now := time.Now()
	mine, err := m.ceremony(ceremonyEntry{address: netip.MustParseAddr("203.0.113.7")}, now)
	if err != nil {
		t.Fatal(err)
	}
	base := netip.MustParseAddr("2001:db8:1:2::").As16()
	for i := range maxCeremonies * 2 {
		a := base
		a[14], a[15] = byte(i>>8), byte(i)
		if _, err := m.ceremony(ceremonyEntry{address: netip.AddrFrom16(a)}, now.Add(time.Duration(i+1)*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := m.takeCeremony(mine, false, now.Add(time.Second)); !ok {
		t.Fatal("one /64's ceremonies pushed out another address's")
	}
	if n := len(m.ceremonies); n > maxCeremoniesPerAddress {
		t.Fatalf("the /64 holds %d ceremonies, want at most %d", n, maxCeremoniesPerAddress)
	}
}
