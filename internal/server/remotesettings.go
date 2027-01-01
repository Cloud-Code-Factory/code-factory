package server

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
)

// Remote access settings in the console (ADR 0006): this machine's console proposes a change; one that narrows
// access applies at once, and any other becomes a pending remote change, which applies only once this machine
// confirms it outside the console (the menu bar app or `code-factory remote confirm`). No request through the page
// ever applies a pending change: nothing in the API confirms one.

// SettingsOf are r's settings as the console shows them.
func SettingsOf(r config.Remote) RemoteSettings {
	return RemoteSettings{Level: r.Level(), Hostname: r.Internet.Hostname, Port: r.Internet.Port,
		ListenPort: r.Internet.ListenPort, CertFile: r.Internet.CertFile, KeyFile: r.Internet.KeyFile, AllowTerminal: r.AllowTerminal,
		TrustForwardedFor: r.Internet.TrustForwardedFor}
}

// hostnamePattern is a hostname alone: dot-separated labels of letters, digits and hyphens, never one starting or
// ending with a hyphen. No scheme, port, path, @ or spaces, and no trailing dot: the name is matched as given against
// the TLS server name, the Let's Encrypt host policy and the passkeys' RP ID, none of which ends in one.
var hostnamePattern = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// CheckRemoteSettings checks what this machine can check alone, never DNS or whether the port is reachable: the
// level, the hostname's syntax, the port's range, and with own files, that both are set and the certificate and key
// load and match.
func CheckRemoteSettings(s RemoteSettings) error { return checkRemoteSettings(s, true) }

// checkRemoteSettings is CheckRemoteSettings, loading the certificate and key only with loadCert.
func checkRemoteSettings(s RemoteSettings, loadCert bool) error {
	switch s.Level {
	case config.LevelOff, config.LevelLAN, config.LevelInternet, config.LevelLANInternet, config.LevelRelay, config.LevelLANRelay:
	default:
		return config.Invalid{Msg: fmt.Sprintf("no remote access level %q", s.Level)}
	}
	if s.Hostname != "" && (len(s.Hostname) > 253 || !hostnamePattern.MatchString(s.Hostname)) {
		return config.Invalid{Msg: fmt.Sprintf("%q isn't a hostname: give the name alone, such as console.example.net, "+
			"with no https://, port or /", s.Hostname)}
	}
	if config.ReachesInternet(s.Level) && s.Hostname == "" {
		return config.Invalid{Msg: "the Internet level needs a hostname"}
	}
	for _, p := range []int{s.Port, s.ListenPort} {
		if p < 0 || p > 65535 {
			return config.Invalid{Msg: fmt.Sprintf("%d isn't a port (1 to 65535)", p)}
		}
	}
	if (s.CertFile == "") != (s.KeyFile == "") {
		return config.Invalid{Msg: "give both a certificate file and a key file, or neither for an automatic certificate"}
	}
	if s.CertFile != "" && loadCert {
		if _, err := tls.LoadX509KeyPair(s.CertFile, s.KeyFile); err != nil {
			return config.Invalid{Msg: fmt.Sprintf("the certificate %s and key %s don't load as a pair: %v", s.CertFile, s.KeyFile, err)}
		}
	}
	return nil
}

// PlanRemoteChange is the change from cur to the settings s, checked, at the level s names; passkeys (nil: none) count
// the ones that would stop signing in.
func PlanRemoteChange(cur config.Remote, s RemoteSettings, passkeys *passkey.Store) (RemoteChange, error) {
	s.Hostname = strings.TrimSpace(s.Hostname)
	if s.Port == 0 {
		s.Port = config.DefaultInternetPort
	}
	if s.ListenPort == s.Port {
		s.ListenPort = 0 // the same port: nothing to name apart
	}
	// The certificate and key load only when the Internet level will serve them or they change: turning remote access
	// down must work even when the files it served from are gone.
	sameFiles := s.CertFile == cur.Internet.CertFile && s.KeyFile == cur.Internet.KeyFile
	if err := checkRemoteSettings(s, config.ReachesInternet(s.Level) || !sameFiles); err != nil {
		return RemoteChange{}, err
	}
	ch := RemoteChange{From: SettingsOf(cur), Base: cur}
	next := cur
	next.Internet.Hostname, next.Internet.Port, next.Internet.ListenPort = s.Hostname, s.Port, s.ListenPort
	next.Internet.CertFile, next.Internet.KeyFile = s.CertFile, s.KeyFile
	next.Internet.TrustForwardedFor = s.TrustForwardedFor
	next.AllowTerminal = s.AllowTerminal
	next.LAN.Enabled = s.Level == config.LevelLAN || s.Level == config.LevelLANInternet || s.Level == config.LevelLANRelay
	next.Internet.Enabled = config.ReachesInternet(s.Level)
	next.Relay.Enabled = config.ReachesRelay(s.Level)
	ch.Remote, ch.To = next, SettingsOf(next)
	old := cur.Internet
	if old.Hostname != "" && (!strings.EqualFold(old.Hostname, next.Internet.Hostname) || old.Port != next.Internet.Port) {
		if n := passkeysFor(passkeys, old.Hostname); n > 0 {
			ch.PasskeyWarning = fmt.Sprintf("%d %s made for %s will stop signing in", n, plural(n, "passkey", "passkeys"),
				old.Hostname)
		}
	}
	return ch, nil
}

// passkeysFor is how many passkeys, pending ones too, were made for hostname.
func passkeysFor(store *passkey.Store, hostname string) int {
	if store == nil || hostname == "" {
		return 0
	}
	list, err := store.List()
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range list {
		if strings.EqualFold(p.Hostname, hostname) {
			n++
		}
	}
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Narrows is whether going from cur to next only lets fewer in: no level turned on, the live terminal not turned on,
// and nothing else changed (the Internet hostname, ports and certificate, the LAN port, and whether X-Forwarded-For
// is trusted: on, it trusts a header; off, the Internet level listens on every interface again).
func Narrows(cur, next config.Remote) bool {
	return cur.Internet.Hostname == next.Internet.Hostname && cur.Internet.Port == next.Internet.Port &&
		cur.Internet.TrustForwardedFor == next.Internet.TrustForwardedFor &&
		cur.Internet.Listen() == next.Internet.Listen() &&
		cur.Internet.CertFile == next.Internet.CertFile && cur.Internet.KeyFile == next.Internet.KeyFile &&
		cur.LAN.Port == next.LAN.Port &&
		(!next.LAN.Enabled || cur.LAN.Enabled) && (!next.Internet.Enabled || cur.Internet.Enabled) &&
		(!next.Relay.Enabled || cur.Relay.Enabled) &&
		(!next.AllowTerminal || cur.AllowTerminal)
}

// levelName is a level as the console and the menu bar name it.
func levelName(level string) string {
	switch level {
	case config.LevelOff:
		return "Off"
	case config.LevelLANInternet:
		return "LAN + Internet"
	case config.LevelLANRelay:
		return "LAN + Relay"
	}
	return level
}

func onOff(b bool) string {
	if b {
		return "allowed"
	}
	return "not allowed"
}

// listenName is the port the Internet level listens on, as the confirmation lists it.
func listenName(s RemoteSettings) string {
	if s.ListenPort == 0 || s.ListenPort == s.Port {
		return fmt.Sprintf("%d (the same)", s.Port)
	}
	return fmt.Sprint(s.ListenPort)
}

func trusted(b bool) string {
	if b {
		return "trusted"
	}
	return "not trusted"
}

func certName(s RemoteSettings) string {
	if s.CertFile == "" && s.TrustForwardedFor {
		return "made by Code Factory"
	}
	if s.CertFile == "" {
		return "Let's Encrypt"
	}
	return s.CertFile + " and " + s.KeyFile
}

// LANTerminalWarning is the confirmation's line for a change that leaves the LAN level on with the live terminal
// allowed: the LAN level sends the remote token over plain HTTP.
const LANTerminalWarning = "The LAN level sends the remote token unencrypted: anyone on the network who takes the " +
	"remote token gets a shell on the Mac."

// lanTerminal is whether s has the LAN level on and the live terminal allowed.
func lanTerminal(s RemoteSettings) bool {
	return (s.Level == config.LevelLAN || s.Level == config.LevelLANInternet || s.Level == config.LevelLANRelay) && s.AllowTerminal
}

// Describe is the change as the confirmation lists it: each setting that changes, then the warnings.
func (c RemoteChange) Describe() string {
	var b strings.Builder
	line := func(what, from, to string) {
		if from != to {
			fmt.Fprintf(&b, "%s: %s → %s\n", what, from, to)
		}
	}
	if c.Display != "" {
		return c.describeDisplay()
	}
	none := func(s string) string {
		if s == "" {
			return "(none)"
		}
		return s
	}
	line("Level", levelName(c.From.Level), levelName(c.To.Level))
	line("Internet hostname", none(c.From.Hostname), none(c.To.Hostname))
	line("Port", fmt.Sprint(c.From.Port), fmt.Sprint(c.To.Port))
	line("Port on the Mac", listenName(c.From), listenName(c.To))
	line("Certificate", certName(c.From), certName(c.To))
	line("Live terminal from other devices", onOff(c.From.AllowTerminal), onOff(c.To.AllowTerminal))
	line("Client address from X-Forwarded-For", trusted(c.From.TrustForwardedFor), trusted(c.To.TrustForwardedFor))
	if b.Len() == 0 {
		b.WriteString("No change.\n")
	}
	if c.FirstSetup {
		b.WriteString("This turns on LAN + Internet.\n")
	}
	if c.PasskeyWarning != "" {
		b.WriteString(c.PasskeyWarning + ".\n")
	}
	if lanTerminal(c.To) {
		b.WriteString(LANTerminalWarning + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ErrRemoteChanged is a confirm of a change proposed against remote access that has changed since: applying its
// whole block would undo the newer change.
var ErrRemoteChanged = errors.New("remote access changed since this change was proposed: propose it again")

// StillCurrent says whether cur is still the whole remote block the change was proposed against (the LAN port too,
// which the settings don't show); ErrRemoteChanged when it isn't.
func (c RemoteChange) StillCurrent(cur config.Remote) error {
	if !reflect.DeepEqual(cur, c.Base) {
		return ErrRemoteChanged
	}
	return nil
}

// PendingRemoteTTL is how long a pending remote change waits for this machine to confirm it.
const PendingRemoteTTL = 5 * time.Minute

// pendingRemoteFile is the one pending remote change, in code-factory's folder: the menu bar app and the CLI read it.
const pendingRemoteFile = "remote-pending.json"

// ErrNoPendingChange is a confirm or decline of a change that isn't waiting: confirmed or declined already, replaced
// by a newer one, or lapsed.
var ErrNoPendingChange = errors.New("no such remote access change is waiting: it was confirmed, declined, replaced or it lapsed")

// PendingRemote is the single slot a pending remote change waits in, a file in Dir, so the menu bar app and the CLI
// (another process) both see it. A newer change replaces it, and it lapses after PendingRemoteTTL.
type PendingRemote struct {
	Dir string
	Now func() time.Time // nil: time.Now
}

func (p *PendingRemote) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *PendingRemote) path() string { return filepath.Join(p.Dir, pendingRemoteFile) }

// Put makes c the pending change, in place of any other, with a new ID and its expiry.
func (p *PendingRemote) Put(c RemoteChange) (RemoteChange, error) {
	id, err := randomID()
	if err != nil {
		return RemoteChange{}, err
	}
	c.ID, c.Expires = id, p.now().Add(PendingRemoteTTL)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return RemoteChange{}, err
	}
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return RemoteChange{}, err
	}
	tmp, err := os.CreateTemp(p.Dir, ".remote-pending-*.json")
	if err != nil {
		return RemoteChange{}, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return RemoteChange{}, err
	}
	if err := tmp.Close(); err != nil {
		return RemoteChange{}, err
	}
	return c, os.Rename(tmp.Name(), p.path())
}

// Get is the pending change, if one waits and hasn't lapsed; a lapsed one is dropped.
func (p *PendingRemote) Get() (RemoteChange, bool) {
	b, err := os.ReadFile(p.path())
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Error("remote access: reading the pending change", "error", err.Error())
		}
		return RemoteChange{}, false
	}
	var c RemoteChange
	if err := json.Unmarshal(b, &c); err != nil || c.ID == "" || !p.now().Before(c.Expires) {
		_ = os.Remove(p.path())
		return RemoteChange{}, false
	}
	return c, true
}

// Take removes the pending change id and returns it; ErrNoPendingChange if it isn't the one waiting.
func (p *PendingRemote) Take(id string) (RemoteChange, error) {
	c, ok := p.Get()
	if !ok || id == "" || c.ID != id {
		return RemoteChange{}, ErrNoPendingChange
	}
	if err := os.Remove(p.path()); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return RemoteChange{}, ErrNoPendingChange // taken by another process meanwhile
		}
		return RemoteChange{}, err
	}
	return c, nil
}

func randomID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Server) remoteAccess(w http.ResponseWriter, r *http.Request) {
	sw := s.RemoteAccess
	if sw == nil {
		httpError(w, http.StatusNotFound, "no remote access here")
		return
	}
	cur := sw.Cfg.RemoteAccess()
	local := remoteRequest(r) == nil
	v := RemoteAccess{Settings: SettingsOf(cur), OwnCert: cur.Internet.CertFile != "", CanEdit: local,
		Error: sw.Listener.Err(), Notice: sw.Listener.Notice(), Internet: sw.Listener.PublicHost() != "",
		Passkeys: passkeysFor(sw.Passkeys, cur.Internet.Hostname), Relay: sw.Listener.RelayStatus()}
	if v.Relay.State != "" && v.Relay.Hostname != "" {
		if svg, err := qrSVG("https://"+v.Relay.Hostname, "QR code of the relay link"); err == nil {
			v.RelayQR = svg
		}
	}
	v.DisplayTokenMade = displayTokenMade(sw.dir())
	// The approved passkeys that sign in at the public level: the relay hostname's while the Relay level is up.
	public := sw.Listener.PublicHostname()
	if public == "" {
		public = cur.Internet.Hostname
	}
	if sw.Passkeys != nil && public != "" {
		v.ApprovedPasskeys = len(sw.Passkeys.Credentials(public))
	}
	if c, ok := sw.PendingChange(); ok {
		c.Remote, c.Base = config.Remote{}, config.Remote{} // the settings say it; the blocks are for whoever confirms
		v.Pending = &c
		if !local {
			v.Pending = &PendingElsewhere{Expires: c.Expires}
		}
	}
	if local {
		v.TunnelIngress = tunnelIngressTemplate(sw.Listener.Dir)
		v.OldDisplays = s.oldDisplays()
		v.NightHours = s.cfg.WallDisplayNightHours()
		v.DisplayTheme = s.displayTheme()
	}
	if !local {
		// Read-only: the file paths on this machine, why a level didn't start (which names them), and the addresses
		// it listens on stay here.
		v.Settings.CertFile, v.Settings.KeyFile, v.Error, v.Notice = "", "", "", ""
		v.Relay.Error = "" // the last error may name addresses; the state and the reason's code say enough
	}
	writeJSON(w, http.StatusOK, v)
}

// proposeRemoteAccess is POST /api/remote-access on this machine's console: a narrowing change applies now, any other
// becomes the pending remote change. Nothing here ever applies a widening one.
func (s *Server) proposeRemoteAccess(w http.ResponseWriter, r *http.Request) {
	sw := s.RemoteAccess
	if sw == nil {
		httpError(w, http.StatusNotFound, "no remote access here")
		return
	}
	var req RemoteSettings
	if !decode(w, r, &req) {
		return
	}
	ch, applied, err := sw.Propose(req)
	var invalid config.Invalid
	var refused *cloud.Error
	switch {
	case errors.As(err, &invalid):
		httpError(w, http.StatusBadRequest, invalid.Msg)
		return
	case errors.As(err, &refused):
		httpError(w, http.StatusConflict, refused.Error())
		return
	case err != nil && !applied:
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{"applied": applied}
	if err != nil {
		out["error"] = err.Error() // applied, but a level didn't start
	}
	if !applied {
		ch.Remote, ch.Base = config.Remote{}, config.Remote{}
		out["pending"] = ch
	}
	writeJSON(w, http.StatusOK, out)
}

// Propose is a change asked for in this machine's console: one that narrows access is applied now (applied true),
// any other becomes the pending remote change, returned. The file's remote block is read, the change worked out from
// it and written under the config file's lock (config.EditRemote), so a change another process makes meanwhile is
// never judged against a stale copy, nor undone by one. A change that turns the Relay level on is refused first, with
// Code Factory Cloud's reason (a *cloud.Error), while the Mac is signed out or its account lacks the relay.
func (s RemoteSwitch) Propose(req RemoteSettings) (RemoteChange, bool, error) {
	if config.ReachesRelay(req.Level) && !s.Cfg.RemoteAccess().Relay.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), relaySetupTimeout)
		err := s.relayAllowed(ctx)
		cancel()
		if err != nil {
			return RemoteChange{}, false, err
		}
	}
	var ch RemoteChange
	var applied bool
	err := s.Cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
		var err error
		ch, err = PlanRemoteChange(cur, req, s.Passkeys)
		if err != nil {
			return cur, false, err
		}
		if Narrows(cur, ch.Remote) {
			applied = true
			return ch.Remote, true, nil
		}
		if s.Pending == nil {
			return cur, false, errors.New("remote access: no place for a pending change")
		}
		ch, err = s.Pending.Put(ch)
		return cur, false, err
	})
	if err != nil {
		return RemoteChange{}, false, err
	}
	// The listener takes the file's block now: the narrowing change, or one another process wrote.
	aerr := s.apply()
	if applied {
		slog.Info("remote access: a narrowing change from the console, applied", "level", ch.Remote.Level(),
			"allowTerminal", ch.Remote.AllowTerminal)
		return ch, true, aerr // written: a level that didn't start still counts as applied
	}
	if aerr != nil {
		slog.Error("remote access", "error", cloud.LogText(aerr))
	}
	slog.Info("remote access: a change from the console waits for confirmation in the menu bar or the CLI", "id", ch.ID)
	return ch, false, nil
}

// PendingChange is the change waiting for confirmation, if one is.
func (s RemoteSwitch) PendingChange() (RemoteChange, bool) {
	if s.Pending == nil {
		return RemoteChange{}, false
	}
	return s.Pending.Get()
}

// Confirm applies the pending change id: the menu bar app's and the CLI's Confirm, never the page's API. A change
// remote access moved on from since it was proposed is refused with ErrRemoteChanged and still waits: nothing is
// applied, and nothing is lost. The check, the take and the write hold the config file's lock.
func (s RemoteSwitch) Confirm(id string) error {
	if s.Pending == nil {
		return ErrNoPendingChange
	}
	// A change that turns the Relay level on checks the account again: it may have lost the relay since it was proposed.
	if waiting, ok := s.Pending.Get(); ok && waiting.ID == id && waiting.Remote.Relay.Enabled && !waiting.Base.Relay.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), relaySetupTimeout)
		err := s.relayAllowed(ctx)
		cancel()
		if err != nil {
			return err
		}
	}
	var ch RemoteChange
	err := s.Cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
		waiting, ok := s.Pending.Get()
		if !ok || id == "" || waiting.ID != id {
			return cur, false, ErrNoPendingChange
		}
		if err := waiting.StillCurrent(cur); err != nil {
			return cur, false, err
		}
		var err error
		if waiting.Display != "" {
			if err := s.displayStillCurrent(waiting); err != nil {
				return cur, false, err
			}
		}
		if ch, err = s.Pending.Take(id); err != nil {
			return cur, false, err
		}
		if ch.Display != "" {
			_, err := writeTokenFile(s.dir(), displayTokenFile)
			return cur, false, err // the remote block stays as it is
		}
		return ch.Remote, true, nil
	})
	if err != nil {
		if errors.Is(err, ErrRemoteChanged) {
			_ = s.apply() // the newer block another process wrote
		}
		return err
	}
	if ch.Display != "" {
		s.applyRead()
		slog.Info("remote access: a display token was confirmed on the Mac", "id", id, "change", ch.Display)
		return nil
	}
	slog.Info("remote access: a change was confirmed on the Mac", "id", id, "level", ch.Remote.Level())
	return s.apply()
}

// Decline drops the pending change id.
func (s RemoteSwitch) Decline(id string) error {
	if s.Pending == nil {
		return ErrNoPendingChange
	}
	_, err := s.Pending.Take(id)
	if err == nil {
		slog.Info("remote access: a change was declined on the Mac", "id", id)
	}
	return err
}

// SetRemote writes next as the whole remote block and applies it to the remote listener, without a restart; the
// loopback listener and running jobs are never touched. A level that can't start leaves the file as written, the
// error (and Listener.Err) saying why.
func (s RemoteSwitch) SetRemote(next config.Remote) error {
	if err := s.Cfg.SetRemote(next); err != nil {
		return err
	}
	return s.apply()
}

// apply has the remote listener serve the remote block held; without a listener (the CLI, whose changes a running
// code-factory takes from the file) it does nothing.
func (s RemoteSwitch) apply() error {
	if s.Listener == nil {
		return nil
	}
	return s.Listener.Apply(s.Cfg.RemoteAccess())
}

// Sync takes a remote block another process wrote to the config file (the CLI's remote setup, terminal or confirm)
// and applies it. With the block unchanged, a level that didn't start (its port taken) is tried again, and the tunnel's
// certificate is looked after.
func (s RemoteSwitch) Sync() {
	changed, err := s.Cfg.ReloadRemote()
	if err != nil {
		return
	}
	if !changed {
		if s.Listener.Err() != "" {
			s.Listener.Retry()
		}
		s.Listener.CheckTunnelCertificate()
		return
	}
	slog.Info("remote access: the config file's remote block changed, applying it")
	if err := s.Listener.Apply(s.Cfg.RemoteAccess()); err != nil {
		slog.Error("remote access", "error", cloud.LogText(err))
	}
}

// Watch runs Sync every every until ctx ends: a changed remote block is applied, a level that didn't start is tried
// again.
func (s RemoteSwitch) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sync()
		}
	}
}
