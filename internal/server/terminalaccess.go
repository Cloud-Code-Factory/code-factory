package server

import (
	"crypto/subtle"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/term"
)

// A live terminal opened from another device is one long request, which the remote guard judged once. So each keeps how
// it was admitted, and closes when that ends: its passkey session signed out, expired or its passkey revoked; the
// remote token rotated; or the level it came through stopped, which is also how a change of level, or of the live
// terminal being allowed on other devices, reaches it (closeChangedLocked). The Mac's own terminals keep none.

// admission is how a remote device's terminal was let in (term.Admission): the level's guard, and on it the passkey
// session (Internet and Relay), or the remote token (LAN).
type admission struct {
	guard *RemoteGuard
	// session is the passkey session's token and passkey the passkey it is of; "" at the LAN level.
	session, passkey string
	// token is the remote token it opened with; nil at the Internet and Relay levels.
	token []byte
}

// terminalAdmission is how r, a terminal the guard admitted, was let in; nil on the loopback listener.
func terminalAdmission(r *http.Request) term.Admission {
	g := remoteRequest(r)
	if g == nil {
		return nil
	}
	if g.Hostname == "" {
		return admission{guard: g, token: []byte(bearer(r))}
	}
	a := admission{guard: g, session: sessionToken(r)}
	a.passkey, _ = g.passkeys().SessionPasskey(g.Hostname, a.session)
	return a
}

// Over is whether what let the terminal in has ended. What can't be read has, as for a new request.
func (a admission) Over() bool {
	if a.guard.stopped.Load() || !a.guard.AllowTerminal {
		return true
	}
	if a.token != nil {
		now, err := ReadRemoteToken(a.guard.Dir)
		return err != nil || subtle.ConstantTimeCompare(a.token, now) != 1
	}
	id, ok := a.guard.passkeys().SessionPasskey(a.guard.Hostname, a.session)
	return !ok || id != a.passkey
}

// endTerminals closes the live terminals of devices whose access has ended. Whatever ends access calls it once it has:
// a terminal would find out by itself a moment later, but the operator who revoked a passkey should see it gone.
func (s *Server) endTerminals() {
	if s.Terms != nil {
		s.Terms.CloseOver()
	}
}

// levelServer is a remote level's server. Closing it closes the level's live terminals too, which an http.Server
// leaves open: a WebSocket is no longer its connection.
type levelServer struct {
	*http.Server
	guard *RemoteGuard
	s     *Server
}

// Close stops the level: its terminals first, so that a device still hears why. As code-factory quits, no device's
// access has ended, so its terminals are only cut off, as the Mac's own are.
func (l *levelServer) Close() error {
	if l.s.quitting.Load() {
		return l.Server.Close()
	}
	l.guard.stopped.Store(true)
	l.s.endTerminals()
	return l.Server.Close()
}
