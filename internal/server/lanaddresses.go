package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// lanAddressesFile is the record of the addresses announced at the LAN level, beside the remote token's file.
const lanAddressesFile = "remote-addresses.json"

// maxLANAddresses is how many addresses the record holds; past it the oldest go, and would be announced again.
const maxLANAddresses = 1000

// lanAddresses are the addresses that used the remote token, each announced once per token. They are saved, so a restart
// doesn't announce them again. They go by exact address, not an IPv6 /64, which on a LAN is usually the whole network.
// The zero value is ready: it reads the saved record at its first use.
type lanAddresses struct {
	mu     sync.Mutex // apart from SignIns', so that no lockout check waits for the disk
	loaded bool
	rec    lanAddressRecord
}

// lanAddressRecord is the saved record.
type lanAddressRecord struct {
	// Token is the SHA-256 of the remote token the addresses used, in hex: with any other token they are all new.
	Token     string       `json:"token"`
	Addresses []netip.Addr `json:"addresses"` // oldest first
}

// first notes that ip used the remote token token, and is whether it is the address's first use of it. The record is in
// dir. A record that can't be read or saved is only logged: what is in memory counts, and at worst an address is
// announced once more.
func (l *lanAddresses) first(dir string, token []byte, ip netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.loaded {
		l.loaded = true
		rec, err := readLANAddresses(dir)
		if err != nil {
			slog.Warn("remote access: reading the announced addresses", "error", err.Error())
		}
		l.rec = rec
	}
	sum := sha256.Sum256(token)
	if h := hex.EncodeToString(sum[:]); l.rec.Token != h {
		l.rec = lanAddressRecord{Token: h}
	}
	if slices.Contains(l.rec.Addresses, ip) {
		return false
	}
	l.rec.Addresses = append(l.rec.Addresses, ip)
	if over := len(l.rec.Addresses) - maxLANAddresses; over > 0 {
		l.rec.Addresses = slices.Delete(l.rec.Addresses, 0, over)
	}
	b, err := json.Marshal(l.rec)
	if err == nil {
		err = writeOwnerOnly(dir, lanAddressesFile, append(b, '\n'))
	}
	if err != nil {
		slog.Warn("remote access: saving the announced addresses", "error", err.Error())
	}
	return true
}

// readLANAddresses is the record saved in dir; an empty one when there is none, or with the error.
func readLANAddresses(dir string) (lanAddressRecord, error) {
	path := filepath.Join(dir, lanAddressesFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return lanAddressRecord{}, nil
	}
	if err != nil {
		return lanAddressRecord{}, err
	}
	var rec lanAddressRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return lanAddressRecord{}, &fs.PathError{Op: "parse", Path: path, Err: err}
	}
	return rec, nil
}
