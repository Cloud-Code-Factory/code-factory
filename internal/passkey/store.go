// Package passkey keeps the Internet level's passkeys (ADR 0005): the enrollment link, the passkeys added through
// it (pending until this machine approves them outside the console), and the passkey sessions they sign in to. It
// all lives in one file in code-factory's folder, readable by the owner only, so the server, the menu bar app and
// the CLI (`code-factory remote approve`, another process) share it; each change holds a lock on the folder.
package passkey

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	storeFile = "passkeys.json"
	lockFile  = ".passkeys.lock"

	// EnrollmentTTL is how long an enrollment link works.
	EnrollmentTTL = 5 * time.Minute
	// SessionTTL is how long a passkey session lasts from sign-in.
	SessionTTL = 7 * 24 * time.Hour
)

var (
	// ErrEnrollment is an enrollment code that isn't the pending link's: made up, used, lapsed or replaced.
	ErrEnrollment = errors.New("the enrollment link is used, has lapsed or was replaced: make a new one on the Mac")
	// ErrNoPasskey is an ID that names no passkey (or, for Approve and Deny, no pending one).
	ErrNoPasskey = errors.New("no such passkey")
)

// Passkey is a passkey a device added through an enrollment link.
type Passkey struct {
	ID       string    `json:"id"`       // short, for the CLI and the menus
	Name     string    `json:"name"`     // its device's short name (DeviceName); before that was kept, its user agent
	Address  string    `json:"address"`  // the address it enrolled from
	Hostname string    `json:"hostname"` // the Internet hostname (the RP ID) it was made for
	Added    time.Time `json:"added"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
	Approved bool      `json:"approved"` // false: pending, waiting for Approve or Deny
	// Push is its devices' push notifications (ADR 0008): the web push subscription of each device that turned them
	// on through a session of this passkey, one per endpoint; none: off. They go when the passkey does.
	Push PushSubscriptions `json:"push,omitempty"`

	Credential webauthn.Credential `json:"credential"`
}

type session struct {
	Hash    string    `json:"hash"` // sha256 of the cookie's token
	Passkey string    `json:"passkey"`
	Created time.Time `json:"created"`
}

type enrollment struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

type data struct {
	UserID     []byte      `json:"userId,omitempty"` // the WebAuthn user handle: one owner, this machine's
	Passkeys   []Passkey   `json:"passkeys"`
	Sessions   []session   `json:"sessions"`
	Enrollment *enrollment `json:"enrollment,omitempty"`
}

// Store is the passkeys in Dir. The zero Now is time.Now.
type Store struct {
	Dir string
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// NewEnrollment makes the enrollment link's code (128 random bits, hex), in place of any pending one.
func (s *Store) NewEnrollment() (string, error) {
	code, err := randomHex(16)
	if err != nil {
		return "", err
	}
	err = s.update(func(d *data) error {
		d.Enrollment = &enrollment{Hash: hash(code), Expires: s.now().Add(EnrollmentTTL)}
		return nil
	})
	return code, err
}

// CheckEnrollment is nil when code is the pending enrollment link's, unused and not lapsed.
func (s *Store) CheckEnrollment(code string) error {
	d, err := s.read()
	if err != nil {
		return err
	}
	return s.enrollmentOK(d, code)
}

func (s *Store) enrollmentOK(d *data, code string) error {
	e := d.Enrollment
	if e == nil || code == "" || !s.now().Before(e.Expires) ||
		subtle.ConstantTimeCompare([]byte(hash(code)), []byte(e.Hash)) != 1 {
		return ErrEnrollment
	}
	return nil
}

// AddPending uses up the enrollment link code to hold c, made on hostname by a device (its short name and address),
// as a pending passkey: it signs nothing in until Approve.
func (s *Store) AddPending(code, hostname string, c webauthn.Credential, name, address string) (Passkey, error) {
	id, err := randomHex(4)
	if err != nil {
		return Passkey{}, err
	}
	p := Passkey{ID: id, Name: name, Address: address, Hostname: hostname, Added: s.now(), Credential: c}
	err = s.update(func(d *data) error {
		if err := s.enrollmentOK(d, code); err != nil {
			return err
		}
		d.Enrollment = nil
		d.Passkeys = append(d.Passkeys, p)
		return nil
	})
	return p, err
}

// Approve lets the pending passkey id sign in. Only the menu bar app and the CLI call it, never the page.
func (s *Store) Approve(id string) error {
	return s.update(func(d *data) error {
		for i := range d.Passkeys {
			if d.Passkeys[i].ID == id && !d.Passkeys[i].Approved {
				d.Passkeys[i].Approved = true
				return nil
			}
		}
		return fmt.Errorf("%w waiting for approval: %s", ErrNoPasskey, id)
	})
}

// Deny discards the pending passkey id.
func (s *Store) Deny(id string) error {
	return s.update(func(d *data) error {
		for i, p := range d.Passkeys {
			if p.ID == id && !p.Approved {
				d.Passkeys = append(d.Passkeys[:i], d.Passkeys[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("%w waiting for approval: %s", ErrNoPasskey, id)
	})
}

// Revoke removes the passkey id, pending or approved, and ends its sessions at once.
func (s *Store) Revoke(id string) error {
	return s.update(func(d *data) error {
		for i, p := range d.Passkeys {
			if p.ID == id {
				d.Passkeys = append(d.Passkeys[:i], d.Passkeys[i+1:]...)
				d.dropSessions(func(x session) bool { return x.Passkey == id })
				return nil
			}
		}
		return fmt.Errorf("%w: %s", ErrNoPasskey, id)
	})
}

// SignOut ends the passkey session token (a device's Sign out): its passkey stays, and its other sessions with it.
func (s *Store) SignOut(token string) error {
	if token == "" {
		return nil
	}
	h := hash(token)
	return s.update(func(d *data) error {
		d.dropSessions(func(x session) bool { return subtle.ConstantTimeCompare([]byte(x.Hash), []byte(h)) == 1 })
		return nil
	})
}

// SignOutDevices ends every session of the passkey id and drops its devices' push notifications (Sign out its
// devices); the passkey stays approved and signs in again.
func (s *Store) SignOutDevices(id string) error {
	return s.update(func(d *data) error {
		for i := range d.Passkeys {
			if p := &d.Passkeys[i]; p.ID == id {
				p.Push = nil
				d.dropSessions(func(x session) bool { return x.Passkey == id })
				return nil
			}
		}
		return fmt.Errorf("%w: %s", ErrNoPasskey, id)
	})
}

// List is every passkey, pending ones too, in the order they were added.
func (s *Store) List() ([]Passkey, error) {
	d, err := s.read()
	if err != nil {
		return nil, err
	}
	return slices.Clone(d.Passkeys), nil
}

// Pending is the passkeys waiting for Approve or Deny.
func (s *Store) Pending() []Passkey {
	list, _ := s.List()
	var out []Passkey
	for _, p := range list {
		if !p.Approved {
			out = append(out, p)
		}
	}
	return out
}

// Credentials are the approved passkeys made for hostname: the ones that may sign in there.
func (s *Store) Credentials(hostname string) []webauthn.Credential {
	d, err := s.read()
	if err != nil {
		return nil
	}
	var out []webauthn.Credential
	for _, p := range d.Passkeys {
		if p.usable(hostname) {
			out = append(out, p.Credential)
		}
	}
	return out
}

// HasPasskey is whether any approved passkey may sign in on hostname: without one, the Internet level is locked.
func (s *Store) HasPasskey(hostname string) bool { return len(s.Credentials(hostname)) > 0 }

func (p Passkey) usable(hostname string) bool {
	return p.Approved && strings.EqualFold(p.Hostname, hostname)
}

// SignIn starts a passkey session for the approved passkey whose credential is credID, on hostname, after a
// verified assertion that left the authenticator's counter at signCount: the token, which is the session cookie's
// value, and the passkey.
func (s *Store) SignIn(hostname string, credID []byte, signCount uint32) (string, Passkey, error) {
	tok, err := randomHex(32)
	if err != nil {
		return "", Passkey{}, err
	}
	var used Passkey
	err = s.update(func(d *data) error {
		for i := range d.Passkeys {
			p := &d.Passkeys[i]
			if p.usable(hostname) && bytes.Equal(p.Credential.ID, credID) {
				now := s.now()
				p.LastUsed = now
				p.Credential.Authenticator.SignCount = signCount
				d.Sessions = append(d.Sessions, session{Hash: hash(tok), Passkey: p.ID, Created: now})
				used = *p
				return nil
			}
		}
		return ErrNoPasskey
	})
	if err != nil {
		return "", Passkey{}, err
	}
	return tok, used, nil
}

// Session is whether token is a live passkey session on hostname: under SessionTTL old, its passkey still there.
func (s *Store) Session(hostname, token string) bool {
	_, ok := s.SessionPasskey(hostname, token)
	return ok
}

// SessionPasskey is the ID of the passkey whose live session on hostname token is, and whether it is one.
func (s *Store) SessionPasskey(hostname, token string) (string, bool) {
	if token == "" {
		return "", false
	}
	d, err := s.read()
	if err != nil {
		return "", false
	}
	h := hash(token)
	for _, x := range d.Sessions {
		if subtle.ConstantTimeCompare([]byte(x.Hash), []byte(h)) != 1 {
			continue
		}
		if s.now().Sub(x.Created) >= SessionTTL {
			return "", false
		}
		for _, p := range d.Passkeys {
			if p.ID == x.Passkey {
				return p.ID, p.usable(hostname)
			}
		}
		return "", false
	}
	return "", false
}

// UserID is the WebAuthn user handle (32 random bytes), made the first time.
func (s *Store) UserID() ([]byte, error) {
	if d, err := s.read(); err == nil && len(d.UserID) > 0 {
		return slices.Clone(d.UserID), nil
	}
	var id []byte
	err := s.update(func(d *data) error {
		if len(d.UserID) == 0 {
			d.UserID = make([]byte, 32)
			if _, err := rand.Read(d.UserID); err != nil {
				return err
			}
		}
		id = d.UserID
		return nil
	})
	return id, err
}

func (d *data) dropSessions(drop func(session) bool) {
	kept := d.Sessions[:0]
	for _, x := range d.Sessions {
		if !drop(x) {
			kept = append(kept, x)
		}
	}
	d.Sessions = kept
}

// read is the file as it is now; none yet is empty. The parse is cached by the file's identity, mtime and size, so
// the Internet level's requests don't each read and parse it again; the caller must not change what it returns.
func (s *Store) read() (*data, error) {
	path := filepath.Join(s.Dir, storeFile)
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return &data{}, nil
	}
	if err != nil {
		return nil, err
	}
	parsed.mu.Lock()
	c, ok := parsed.files[path]
	parsed.mu.Unlock()
	if ok && os.SameFile(c.info, fi) && c.info.ModTime().Equal(fi.ModTime()) && c.info.Size() == fi.Size() {
		return c.d, nil
	}
	d, err := s.load()
	if err != nil || d == nil {
		return &data{}, err
	}
	parsed.mu.Lock()
	parsed.files[path] = cached{info: fi, d: d}
	parsed.mu.Unlock()
	return d, nil
}

// parsed is each passkeys file's last parse (read), shared by every Store on it: the server makes one per request.
var parsed = struct {
	mu    sync.Mutex
	files map[string]cached
}{files: map[string]cached{}}

type cached struct {
	info os.FileInfo // the file when it was parsed
	d    *data
}

// load reads and parses the file, uncached, for update to change; nil when there is none.
func (s *Store) load() (*data, error) {
	path := filepath.Join(s.Dir, storeFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d data
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &d, nil
}

// update changes the file under the folder's lock, dropping lapsed sessions, and writes it (owner-only) by rename,
// so a reader sees the old file or the new one.
func (s *Store) update(change func(*data) error) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.Dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) //nolint:errcheck
	d, err := s.load()
	if err != nil {
		return err
	}
	if d == nil {
		d = &data{}
	}
	if err := change(d); err != nil {
		return err
	}
	now := s.now()
	d.dropSessions(func(x session) bool { return now.Sub(x.Created) >= SessionTTL })
	if d.Enrollment != nil && !now.Before(d.Enrollment.Expires) {
		d.Enrollment = nil
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, "."+storeFile+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.Dir, storeFile))
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
