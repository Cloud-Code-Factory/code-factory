package server

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
)

// The remote token's file, beside the local token: a remote device signs in with it (ADR 0003).
const remoteTokenFile = "remote-token"

// ReadRemoteToken is the remote token in dir, made the first time, as ReadToken makes the local one.
func ReadRemoteToken(dir string) ([]byte, error) {
	return readTokenFile(dir, remoteTokenFile)
}

// RotateRemoteToken replaces the remote token in dir with a new one: every remote device is signed out at once
// (RemoteGuard reads the file on each sign-in), its live terminals closed (terminalaccess.go). Only `code-factory remote rotate` and the menu bar's
// Rotate remote token… (RemoteSwitch) call it, never the page.
func RotateRemoteToken(dir string) ([]byte, error) {
	return writeTokenFile(dir, remoteTokenFile)
}

// The rate limit on bad tokens from one holder (an IPv4 address, or an IPv6 address's /64): this many within
// badTokenWindow block it for badTokenBlock.
const (
	badTokenLimit  = 5
	badTokenWindow = time.Minute
	badTokenBlock  = 15 * time.Minute
)

// RemoteGuard decides which requests reach the server through the remote listener, at the LAN level or, with
// Hostname, the Internet level. The loopback Guard is untouched by it; it admits a request only when all of these
// hold:
//   - at the LAN level, its peer is on a private network (RFC 1918, IPv6 ULA) or link-local; at the Internet level,
//     any peer;
//   - the address's holder (the address, or on IPv6 its /64) hasn't sent badTokenLimit wrong or missing tokens in
//     the last minute (else 429 for 15 minutes, which the right token doesn't end early);
//   - its Host is one of this machine's LAN addresses or its .local name, with the remote port (DNS rebinding), and
//     its Origin, when it has one, the same; at the Internet level, Hostname only (the port left out when it is
//     443), and an https Origin;
//   - it asks for the page, its assets or the API: never a job's hook or the remote link, which are this machine's;
//   - for the API, it has an Origin when it changes something or opens a terminal, and carries the remote token
//     (never the local one), as the loopback Guard takes the local token; at the Internet level, a passkey session
//     in its place (passkeys.go), never either token, and while no passkey exists only enrollment answers (404 for
//     the rest);
//   - or, for the wall display's summary alone, it carries the display token (display.go), at the LAN level only; that
//     token on any other route is refused, and not counted as a wrong one;
//   - the terminal (the live terminal, typing into a session, opening or closing a blank terminal) and Sign in only
//     when AllowTerminal, and never the folder picker or setup, which work this machine itself. Open in Claude's
//     Remote Control link (/api/remote-control) isn't the terminal: any admitted device gets it, and it works
//     only for someone signed in to claude.ai as that account.
//
// At the LAN level an address's first use of the current remote token posts a notification (lanAddresses). At the
// Internet and Relay levels a completed passkey sign-in does (loginFinish), and a session never: one used from an
// address not seen since start is only logged.
//
// "The address" in the lockout, the sign-in shares, the notification and a passkey's address is the client address
// (clientAddr): the peer, or with TrustForwardedFor at the Internet level, the one a tunnel forwarded. Which peers
// get in at all is never decided by it.
type RemoteGuard struct {
	Port int
	// Hostname is the Internet level's public name, the only one it may be addressed by, over TLS; any peer may use
	// it. "": the LAN level.
	Hostname string
	// Dir holds the remote token's file, read on each sign-in so that a rotate takes effect at once.
	Dir           string
	AllowTerminal bool
	// TrustForwardedFor takes the client address from the last X-Forwarded-For entry, at the Internet level only
	// (clientAddr): set when a tunnel on this machine passes requests on, and the listener then listens on loopback
	// only, so nobody else can send the header.
	TrustForwardedFor bool
	// Relay marks the Relay level's guard (remoterelay.go): Hostname is the relay hostname, admitted as the Internet
	// level's is (passkey sessions, never the remote token), and the client address comes only from the stream's
	// PROXY header (DeviceConn), never X-Forwarded-For.
	Relay bool
	// Hosts are the names a device may address this machine by, without the port: its LAN addresses (IPv6 ones in
	// brackets) and its .local name. Read on each request: the addresses change as the network does. nil: LANHosts.
	Hosts func() []string
	// Notify tells the operator a device signed in, or wants to add a passkey; nil: nobody is told.
	Notify notify.Notifier
	Now    func() time.Time // nil: time.Now
	// SignIns is what it remembers of addresses: shared by the guards a RemoteListener builds, so a change of level
	// keeps them. nil: its own.
	SignIns *SignIns

	once sync.Once
	// stopped is set once its level stops (levelServer): the live terminals it admitted close.
	stopped atomic.Bool
}

// SignIns is what the remote guards remember of addresses: the bad tokens each holder sent within the window, the
// holders blocked for them until the block lapses, and the addresses that signed in. All but the LAN level's addresses
// are in memory only. The zero value is ready.
type SignIns struct {
	mu      sync.Mutex
	bad     map[netip.Prefix][]time.Time // the holder's bad tokens within the window
	blocked map[netip.Prefix]time.Time   // until when
	seen    map[netip.Addr]bool          // exact addresses a passkey session was used from since start
	pruned  time.Time                    // when prune last swept the tables
	// ceremonies are the passkey registrations and sign-ins begun and not yet answered (passkeys.go).
	ceremonies map[string]ceremonyEntry
	// lan are the addresses announced at the LAN level.
	lan lanAddresses
}

func (g *RemoteGuard) signIns() *SignIns {
	g.once.Do(func() {
		if g.SignIns == nil {
			g.SignIns = &SignIns{}
		}
	})
	return g.SignIns
}

// lanPeer is whether ip may reach the remote listener at the LAN level.
func lanPeer(ip netip.Addr) bool {
	return ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// admit is 0 for a request the server answers, or the status and reason it is refused, rl being the rule of the route
// that answers it (routes.go) and stylesheet the path of the console's built stylesheet ("": none; nil: never asked),
// the one asset the Internet level admits before sign-in.
func (g *RemoteGuard) admit(r *http.Request, rl rule, stylesheet func() string) (int, string) {
	ip, ok := g.peer(r)
	if !ok || (g.Hostname == "" && !lanPeer(ip)) {
		return http.StatusForbidden, "remote access is for devices on the Mac's local network only"
	}
	now := g.now()
	client := g.clientAddr(r)
	if g.signIns().isBlocked(client, now) {
		return http.StatusTooManyRequests, "too many wrong tokens from this address: try again in 15 minutes"
	}
	if !g.hostOK(r.Host) {
		if g.Hostname != "" {
			return http.StatusForbidden, "not addressed to this console's hostname"
		}
		return http.StatusForbidden, "not addressed to the Mac's LAN address or .local name"
	}
	if o := r.Header.Get("Origin"); o != "" && !g.originOK(o) {
		return http.StatusForbidden, "only Code Factory's own page may use this"
	}
	if g.Hostname != "" {
		return g.admitInternet(r, rl, client, stylesheet)
	}
	switch rl {
	case consolePage, consoleAsset, installFile, displayPage:
		return 0, ""
	case serviceWorker, enrollPage, signInPage, macPage:
		return http.StatusForbidden, "only from the Mac"
	}
	if (r.Method != http.MethodGet || opensTerminal(r)) && r.Header.Get("Origin") == "" {
		return http.StatusForbidden, "only Code Factory's own page may use this"
	}
	display, err := g.isDisplayToken(bearer(r))
	if err != nil {
		slog.Error("remote access: reading the display token", "error", err.Error())
	}
	if rl == displaySummary {
		switch {
		case err != nil:
			return http.StatusInternalServerError, "the display token can't be read"
		case display: // not a console's sign-in: the address's first one still posts the notice
			return 0, ""
		}
		g.signIns().badToken(client, now)
		return http.StatusUnauthorized, "no display token or the wrong one: open the display link the console on the Mac shows"
	}
	if display {
		return http.StatusForbidden, "the display token opens only the wall display" // a token that is good, so not a wrong one
	}
	token, err := ReadRemoteToken(g.Dir)
	if err != nil {
		slog.Error("remote access: reading the remote token", "error", err.Error())
		return http.StatusInternalServerError, "the remote token can't be read"
	}
	if subtle.ConstantTimeCompare([]byte(bearer(r)), token) != 1 {
		g.signIns().badToken(client, now)
		return http.StatusUnauthorized, "no remote token or the wrong one: open the remote link the console on the Mac shows"
	}
	if g.signIns().lan.first(g.Dir, token, client) {
		g.announceLAN(client)
	}
	return g.signedIn(rl)
}

// signedIn is admit for a signed-in device, at either level, by the route's rule.
func (g *RemoteGuard) signedIn(rl rule) (int, string) {
	switch rl {
	case macOnly, macPage:
		return http.StatusForbidden, "only from the Mac"
	case displayPage, displaySummary: // a public level: the LAN level answered them before
		return http.StatusForbidden, "the wall display is for the Mac's local network only"
	case terminalOnly:
		if !g.AllowTerminal {
			return http.StatusForbidden, "the live terminal isn't allowed from another device (remote.allowTerminal)"
		}
	}
	return 0, ""
}

// DeviceConn is a connection that names its device's address itself, such as a relay tunnel's stream whose PROXY
// header named it: the level that hands it over vouches for the address, so the guard takes it as the peer's and the
// client address (clientAddr), and never reads X-Forwarded-For for it.
type DeviceConn interface {
	net.Conn
	DeviceAddr() netip.Addr
}

// deviceAddrKey marks the device address a connection named (DeviceConn) in its requests' context.
type deviceAddrKey struct{}

// withDeviceAddr is a remote level's ConnContext: the device address c names, when it is a DeviceConn (under its TLS,
// when it has any), goes into the context of each request on it.
func withDeviceAddr(ctx context.Context, c net.Conn) context.Context {
	if tc, ok := c.(*tls.Conn); ok {
		c = tc.NetConn()
	}
	if dc, ok := c.(DeviceConn); ok {
		if a := dc.DeviceAddr(); a.IsValid() {
			return context.WithValue(ctx, deviceAddrKey{}, a.Unmap().WithZone(""))
		}
	}
	return ctx
}

// deviceAddr is the device address r's connection named (DeviceConn); false when it named none.
func deviceAddr(r *http.Request) (netip.Addr, bool) {
	a, ok := r.Context().Value(deviceAddrKey{}).(netip.Addr)
	return a, ok
}

// peer is r's peer address: the one its connection named, when it named one (DeviceConn), else the network peer's.
func (g *RemoteGuard) peer(r *http.Request) (netip.Addr, bool) {
	if a, ok := deviceAddr(r); ok {
		return a, true
	}
	return peerAddr(r.RemoteAddr)
}

// clientAddr is the address r counts against: the one its connection named (DeviceConn), whatever the headers say;
// else the peer's, or at the Internet level with TrustForwardedFor, the last X-Forwarded-For entry, the one the tunnel
// or proxy in front added (the entries before it are whatever the client sent), its IPv6 zone dropped so one device
// keys one way. With no header, or a last entry that isn't an address or is a loopback or unspecified one, the peer's.
// Cf-Connecting-IP, X-Real-IP and Forwarded are never read: one rule for every proxy. The header is read only from a
// loopback peer, the tunnel on this machine, whatever the listener binds. The zero Addr when the peer has none.
func (g *RemoteGuard) clientAddr(r *http.Request) netip.Addr {
	if a, ok := deviceAddr(r); ok {
		return a
	}
	peer, _ := peerAddr(r.RemoteAddr)
	if g.Hostname == "" || g.Relay || !g.TrustForwardedFor || !peer.IsLoopback() {
		return peer
	}
	lines := r.Header.Values("X-Forwarded-For")
	if len(lines) == 0 {
		return peer
	}
	last := lines[len(lines)-1]
	if i := strings.LastIndexByte(last, ','); i >= 0 {
		last = last[i+1:]
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(last))
	if err != nil {
		return peer
	}
	ip = ip.Unmap().WithZone("")
	if ip.IsLoopback() || ip.IsUnspecified() {
		return peer
	}
	return ip
}

func (g *RemoteGuard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// holder is who an address's failed sign-ins and passkey ceremonies count against: an IPv4 address, or an IPv6
// address's /64, since one network gets a whole /64 and could otherwise spread its attempts over addresses of its own.
func holder(a netip.Addr) netip.Prefix {
	bits := 32
	if a.Is6() {
		bits = 64
	}
	p, _ := a.Prefix(bits)
	return p
}

func (m *SignIns) isBlocked(ip netip.Addr, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := holder(ip)
	until, ok := m.blocked[h]
	if ok && now.Before(until) {
		return true
	}
	if ok {
		delete(m.blocked, h)
	}
	return false
}

func (m *SignIns) badToken(ip netip.Addr, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bad == nil {
		m.bad, m.blocked = map[netip.Prefix][]time.Time{}, map[netip.Prefix]time.Time{}
	}
	if now.Sub(m.pruned) >= badTokenWindow {
		m.prune(now)
	}
	h := holder(ip)
	recent := append(inWindow(m.bad[h], now), now)
	if len(recent) >= badTokenLimit {
		delete(m.bad, h)
		m.blocked[h] = now.Add(badTokenBlock)
		slog.Warn("remote access: an address sent too many wrong tokens, blocked for 15 minutes",
			"address", ip.String(), "holder", h.String())
		return
	}
	m.bad[h] = recent
}

// prune drops what no longer counts, at most once a window as records are added: bad tokens older than the window,
// a holder left with none, and blocks that have lapsed. The tables then hold only recent traffic, however long
// code-factory runs, and a run of wrong tokens doesn't sweep them each time.
func (m *SignIns) prune(now time.Time) {
	m.pruned = now
	for h, times := range m.bad {
		if kept := inWindow(times, now); len(kept) == 0 {
			delete(m.bad, h)
		} else {
			m.bad[h] = kept
		}
	}
	for h, until := range m.blocked {
		if !now.Before(until) {
			delete(m.blocked, h)
		}
	}
}

// inWindow is times with those older than the window dropped, in place.
func inWindow(times []time.Time, now time.Time) []time.Time {
	kept := times[:0]
	for _, t := range times {
		if now.Sub(t) < badTokenWindow {
			kept = append(kept, t)
		}
	}
	return kept
}

// firstSession notes a passkey session used from ip, and is whether it is the address's first since start.
func (m *SignIns) firstSession(ip netip.Addr) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = map[netip.Addr]bool{}
	}
	first := !m.seen[ip]
	m.seen[ip] = true
	return first
}

// announceLAN tells the operator an address used the remote token for the first time.
func (g *RemoteGuard) announceLAN(ip netip.Addr) {
	slog.Info("remote access: a new address signed in", "address", ip.String())
	g.tell("Code Factory: a new device signed in", ip.String()+" opened the console with the remote token. Not you? "+
		"Choose Rotate remote token… in the menu bar, or run `code-factory remote rotate`.")
}

// tell posts a notification without waiting for it.
func (g *RemoteGuard) tell(title, body string) {
	if g.Notify == nil {
		return
	}
	go func() {
		if err := g.Notify.Notify(context.Background(), title, body, notify.Target{}); err != nil {
			slog.Warn("remote access: a notification", "title", title, "error", err.Error())
		}
	}()
}

func (g *RemoteGuard) hostOK(host string) bool {
	if g.Hostname != "" {
		return strings.EqualFold(host, g.Hostname+":"+strconv.Itoa(g.Port)) ||
			strings.EqualFold(host, publicHost(g.Hostname, g.Port))
	}
	port := ":" + strconv.Itoa(g.Port)
	name, ok := strings.CutSuffix(host, port)
	if !ok || name == "" {
		return false
	}
	hosts := g.Hosts
	if hosts == nil {
		hosts = LANHosts
	}
	for _, h := range hosts() {
		if strings.EqualFold(name, h) {
			return true
		}
	}
	return false
}

func (g *RemoteGuard) originOK(origin string) bool {
	scheme := "http://"
	if g.Hostname != "" {
		scheme = "https://"
	}
	h, ok := strings.CutPrefix(origin, scheme)
	return ok && g.hostOK(h)
}

// remoteKey marks a request that came through the remote listener.
type remoteKey struct{}

// remoteRequest is the remote guard a request came through; nil for the loopback listener.
func remoteRequest(r *http.Request) *RemoteGuard {
	g, _ := r.Context().Value(remoteKey{}).(*RemoteGuard)
	return g
}

// relayHSTS has a browser that has opened the console at the relay hostname once use only HTTPS there for a year. Only
// the Relay level sends it: the local console and the LAN level are plain HTTP, and the Internet level's hostname is
// the operator's own, where HSTS would also cover whatever else they serve on it, on any port.
const relayHSTS = "max-age=31536000"

// RemoteHandler is the server behind g instead of the loopback Guard: what the remote listener serves.
func (s *Server) RemoteHandler(g *RemoteGuard) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		if g.Relay {
			w.Header().Set("Strict-Transport-Security", relayHSTS)
		}
		if code, why := g.admit(r, s.ruleOf(r), s.consoleStylesheet); code == http.StatusSeeOther {
			http.Redirect(w, r, why, code)
			return
		} else if code == http.StatusUnauthorized && g.Hostname != "" {
			writeJSON(w, code, map[string]string{"error": why, "signIn": "/login"})
			return
		} else if code != 0 {
			httpError(w, code, why)
			return
		}
		s.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), remoteKey{}, g)))
	})
}

func (s *Server) remoteStatus(r *http.Request) RemoteStatus {
	st := RemoteStatus{Level: s.remoteLevel(), Terminal: true, Internet: s.publicHostname() != "",
		CloudAvailable: s.cfg.RemoteAccess().Relay.CloudAvailable()}
	if g := remoteRequest(r); g != nil {
		st.Internet = false
		st.Remote, st.Terminal, st.Push = true, g.AllowTerminal, g.Hostname != ""
		if c := s.cloudClient(); c != nil && c.SignedIn() {
			st.CloudAccountPage = c.AccountPage()
		}
	}
	return st
}

// canChooseFolder is whether the page may offer the folder picker: it shows on this machine's screen, so not to a
// remote device.
func (s *Server) canChooseFolder(r *http.Request) bool {
	return s.Chooser != nil && remoteRequest(r) == nil
}

func (s *Server) remoteLevel() string {
	if s.RemoteLevel == nil {
		return ""
	}
	return s.RemoteLevel()
}
