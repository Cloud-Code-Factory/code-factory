package server

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
)

// Passkeys at the Internet level (ADR 0005). A device adds one through an enrollment link this machine's console
// (or `code-factory remote enroll`) makes; it stays pending until the menu bar app or the CLI approves it, which the
// page's API can't do. A passkey sign-in sets the session cookie, which the RemoteGuard takes there in place of the
// remote token.

// SessionCookie is the passkey session's cookie: HttpOnly, Secure, SameSite=Strict, for the whole host only.
const SessionCookie = "__Host-code-factory-session"

// ceremonyTTL is how long a passkey ceremony's challenge waits for its answer; maxCeremonies how many may wait, and
// maxCeremoniesPerAddress how many of them one address may hold, so one address can't push out everyone else's.
const (
	ceremonyTTL             = 5 * time.Minute
	maxCeremonies           = 64
	maxCeremoniesPerAddress = 4
)

// ceremonyEntry is a registration or sign-in begun and not yet finished.
type ceremonyEntry struct {
	login   bool
	address netip.Addr // the address that began it
	code    string     // a registration's enrollment code
	session webauthn.SessionData
	expires time.Time
}

// ceremony keeps c, and is its ID. An address (an IPv6 /64) at its share gives up its own oldest; else, when all are
// taken, the oldest of all goes.
func (m *SignIns) ceremony(c ceremonyEntry, now time.Time) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ceremonies == nil {
		m.ceremonies = map[string]ceremonyEntry{}
	}
	var oldest, oldestOwn string
	own := 0
	for k, e := range m.ceremonies {
		if !now.Before(e.expires) {
			delete(m.ceremonies, k)
			continue
		}
		if oldest == "" || e.expires.Before(m.ceremonies[oldest].expires) {
			oldest = k
		}
		if holder(e.address) == holder(c.address) {
			own++
			if oldestOwn == "" || e.expires.Before(m.ceremonies[oldestOwn].expires) {
				oldestOwn = k
			}
		}
	}
	if own >= maxCeremoniesPerAddress {
		delete(m.ceremonies, oldestOwn)
	} else if len(m.ceremonies) >= maxCeremonies {
		delete(m.ceremonies, oldest)
	}
	c.expires = now.Add(ceremonyTTL)
	m.ceremonies[id] = c
	return id, nil
}

// takeCeremony is the ceremony id, which it forgets: each is answered once.
func (m *SignIns) takeCeremony(id string, login bool, now time.Time) (ceremonyEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.ceremonies[id]
	delete(m.ceremonies, id)
	return c, ok && c.login == login && now.Before(c.expires)
}

// passkeys is the guard's passkey store, in its folder, on its clock.
func (g *RemoteGuard) passkeys() *passkey.Store {
	return &passkey.Store{Dir: g.Dir, Now: g.Now}
}

// admitInternet is admit at the Internet level, once the peer, the Host and the Origin passed: a passkey session in
// place of the remote token, and while no passkey exists, nothing but enrollment and the console's stylesheet, which
// the enroll and sign-in pages link.
func (g *RemoteGuard) admitInternet(r *http.Request, rl rule, ip netip.Addr, stylesheet func() string) (int, string) {
	if (r.Method != http.MethodGet || opensTerminal(r)) && r.Header.Get("Origin") == "" {
		return http.StatusForbidden, "only Code Factory's own page may use this"
	}
	if rl == enrollPage || rl == enrollCall || (rl == consoleAsset && isConsoleStylesheet(r, stylesheet)) {
		return 0, ""
	}
	store := g.passkeys()
	if !store.HasPasskey(g.Hostname) {
		return http.StatusNotFound, "404 page not found"
	}
	switch rl {
	case installFile, signInPage, signInCall:
		return 0, ""
	}
	if !store.Session(g.Hostname, sessionToken(r)) {
		if rl == consolePage {
			return http.StatusSeeOther, "/login"
		}
		return http.StatusUnauthorized, "no passkey session, or it ended: sign in with your passkey at /login"
	}
	if g.signIns().firstSession(ip) {
		slog.Info("remote access: a passkey session at a new address", "address", ip.String())
	}
	return g.signedIn(rl)
}

// isConsoleStylesheet is whether r is a GET of exactly the console's built stylesheet (stylesheet's path), which the
// enroll and sign-in pages link, so it is admitted before sign-in. It is the app's shipped CSS and holds nothing
// secret; every other asset stays behind the session. Only a GET of an /assets/ .css path looks the stylesheet up,
// so other requests before sign-in don't read the built page.
func isConsoleStylesheet(r *http.Request, stylesheet func() string) bool {
	p := r.URL.Path
	if r.Method != http.MethodGet || stylesheet == nil || !strings.HasPrefix(p, "/assets/") || !strings.HasSuffix(p, ".css") {
		return false
	}
	href := stylesheet()
	return href != "" && p == href
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// owner is the one WebAuthn user: this machine's operator, with the passkeys that may sign in.
type owner struct {
	id    []byte
	creds []webauthn.Credential
}

func (o owner) WebAuthnID() []byte                         { return o.id }
func (o owner) WebAuthnName() string                       { return "Code Factory" }
func (o owner) WebAuthnDisplayName() string                { return "Code Factory" }
func (o owner) WebAuthnCredentials() []webauthn.Credential { return o.creds }

// find is a discoverable sign-in's user: the owner, holding only the approved passkey made for this hostname whose
// credential ID the answer carries, once its user handle is the owner's. Any other answer finds no one.
func (o owner) find(rawID, userHandle []byte) (webauthn.User, error) {
	if !bytes.Equal(userHandle, o.id) {
		return nil, errors.New("not the owner's user handle")
	}
	for _, c := range o.creds {
		if bytes.Equal(c.ID, rawID) {
			return owner{id: o.id, creds: []webauthn.Credential{c}}, nil
		}
	}
	return nil, errors.New("no approved passkey with that credential here")
}

// relyingParty is WebAuthn for the guard's hostname: the RP ID is the hostname, the origin https by it.
func (g *RemoteGuard) relyingParty() (*webauthn.WebAuthn, owner, error) {
	store := g.passkeys()
	id, err := store.UserID()
	if err != nil {
		return nil, owner{}, err
	}
	w, err := webauthn.New(&webauthn.Config{RPID: g.Hostname, RPDisplayName: "Code Factory on " + g.Hostname,
		RPOrigins: []string{"https://" + publicHost(g.Hostname, g.Port)}})
	return w, owner{id: id, creds: store.Credentials(g.Hostname)}, err
}

// internetGuard is the Internet level's guard a request came through; nil (and a 404) for any other.
func internetGuard(w http.ResponseWriter, r *http.Request) *RemoteGuard {
	g := remoteRequest(r)
	if g == nil || g.Hostname == "" {
		http.NotFound(w, r)
		return nil
	}
	return g
}

// refuse counts a failed sign-in or enrollment attempt against the address, as a bad remote token is counted.
func (g *RemoteGuard) refuse(w http.ResponseWriter, r *http.Request, code int, why string) {
	if ip := g.clientAddr(r); ip.IsValid() {
		g.signIns().badToken(ip, g.now())
	}
	httpError(w, code, why)
}

// enrollBegin is POST /api/passkey/enroll/begin {code}: the registration options, for the enrollment link's code.
func (s *Server) enrollBegin(w http.ResponseWriter, r *http.Request) {
	g := internetGuard(w, r)
	if g == nil {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	if err := g.passkeys().CheckEnrollment(req.Code); err != nil {
		g.refuse(w, r, http.StatusForbidden, enrollmentRefusal(err))
		return
	}
	rp, user, err := g.relyingParty()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var exclude []protocol.CredentialDescriptor
	for _, c := range user.creds {
		exclude = append(exclude, c.Descriptor())
	}
	// A passkey proves who holds the device (a fingerprint, a face, a PIN), and the device keeps it so it can find
	// it again at sign-in, which names none.
	opts, session, err := rp.BeginRegistration(user, webauthn.WithExclusions(exclude),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired}),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ip := g.clientAddr(r)
	id, err := g.signIns().ceremony(ceremonyEntry{code: req.Code, address: ip, session: *session}, g.now())
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": opts})
}

// enrollFinish is POST /api/passkey/enroll/finish?ceremony=<id>: the new credential, held as a pending passkey (the
// link used up) until this machine approves it.
func (s *Server) enrollFinish(w http.ResponseWriter, r *http.Request) {
	g := internetGuard(w, r)
	if g == nil {
		return
	}
	c, ok := g.signIns().takeCeremony(r.URL.Query().Get("ceremony"), false, g.now())
	if !ok {
		g.refuse(w, r, http.StatusForbidden, "this enrollment lapsed: open the enrollment link again")
		return
	}
	rp, user, err := g.relyingParty()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	cred, err := rp.FinishRegistration(user, c.session, r)
	if err != nil {
		slog.Warn("passkeys: a registration failed", "error", err.Error())
		g.refuse(w, r, http.StatusBadRequest, "the passkey couldn't be checked: try again")
		return
	}
	ip := g.clientAddr(r)
	// The passkey is named by its device's short name, never the user agent: the approval question shows it, and a
	// device chooses no text of it.
	p, err := g.passkeys().AddPending(c.code, g.Hostname, *cred, passkey.DeviceName(r.UserAgent()), ip.String())
	if errors.Is(err, passkey.ErrEnrollment) {
		// The code was right at begin: the link was replaced or lapsed since, which is no strike against the address.
		httpError(w, http.StatusForbidden, enrollmentRefusal(err))
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Info("passkeys: a device added a passkey, waiting for approval", "id", p.ID, "address", p.Address)
	g.askApproval(p)
	writeJSON(w, http.StatusOK, map[string]string{"id": p.ID})
}

// enrollmentRefusal is what a device is told when err refuses its enrollment link: one that is used, lapsed or
// replaced adds that a passkey waiting on the Mac is someone else's if the device didn't use the link.
func enrollmentRefusal(err error) string {
	if errors.Is(err, passkey.ErrEnrollment) {
		return err.Error() + ". If you didn't use it, deny any passkey waiting on the Mac: someone else made it."
	}
	return err.Error()
}

// askApproval tells the operator a passkey waits for Approve or Deny, which only the menu bar or the CLI gives: by its
// ID, which the device shows too, and its device's short name.
func (g *RemoteGuard) askApproval(p passkey.Passkey) {
	g.tell("Code Factory: a device wants to add a passkey",
		fmt.Sprintf("Passkey %s, %s at %s. Approve it only when the device shows the ID %s: in the menu bar's "+
			"Passkeys, or run `code-factory remote approve %s`.", p.ID, p.Device(), p.Address, p.ID, p.ID))
}

// announcePasskey tells the operator a passkey sign-in completed at ip, by the passkey's ID and its device's short name.
func (g *RemoteGuard) announcePasskey(p passkey.Passkey, ip netip.Addr) {
	slog.Info("passkeys: a device signed in", "id", p.ID, "address", ip.String())
	g.tell("Code Factory: a device signed in",
		fmt.Sprintf("Passkey %s, %s, signed in at %s. Not you? Revoke the passkey in the console, the menu bar's "+
			"Passkeys, or with `code-factory remote revoke %s`.", p.ID, p.Device(), ip, p.ID))
}

// loginBegin is POST /api/passkey/login/begin: the sign-in options. They name no passkey, so a stranger learns
// neither how many there are nor what they are: the device finds its own, and verifies its user.
func (s *Server) loginBegin(w http.ResponseWriter, r *http.Request) {
	g := internetGuard(w, r)
	if g == nil {
		return
	}
	rp, _, err := g.relyingParty()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	opts, session, err := rp.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ip := g.clientAddr(r)
	id, err := g.signIns().ceremony(ceremonyEntry{login: true, address: ip, session: *session}, g.now())
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": opts})
}

// loginFinish is POST /api/passkey/login/finish?ceremony=<id>: a verified assertion starts a passkey session, its
// cookie lasting as long as it does, and tells the operator.
func (s *Server) loginFinish(w http.ResponseWriter, r *http.Request) {
	g := internetGuard(w, r)
	if g == nil {
		return
	}
	c, ok := g.signIns().takeCeremony(r.URL.Query().Get("ceremony"), true, g.now())
	if !ok {
		g.refuse(w, r, http.StatusUnauthorized, "this sign-in lapsed: try again")
		return
	}
	rp, user, err := g.relyingParty()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	cred, err := rp.FinishDiscoverableLogin(user.find, c.session, r)
	if err != nil {
		g.refuse(w, r, http.StatusUnauthorized, "that passkey can't sign in here")
		return
	}
	// A counter that went backwards is a copy of the authenticator: it signs nothing in, and its counter isn't kept.
	if cred.Authenticator.CloneWarning {
		slog.Warn("passkeys: a sign-in's counter went backwards, refused as a cloned authenticator")
		g.refuse(w, r, http.StatusUnauthorized, "that passkey can't sign in here")
		return
	}
	tok, p, err := g.passkeys().SignIn(g.Hostname, cred.ID, cred.Authenticator.SignCount)
	if err != nil {
		g.refuse(w, r, http.StatusUnauthorized, "that passkey can't sign in here")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: tok, Path: "/", MaxAge: int(passkey.SessionTTL / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	g.announcePasskey(p, g.clientAddr(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// signOut is POST /api/passkey/signout at the Internet level (Sign out): this device's passkey session ends and its
// cookie is cleared; the passkey, and its other devices' sessions, stay. The guard admitted only a live session.
func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	g := internetGuard(w, r)
	if g == nil {
		return
	}
	if err := g.passkeys().SignOut(sessionToken(r)); err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	s.endTerminals()
	slog.Info("passkeys: a device signed out")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// publicHost is the public level's address (publichost.go) while it listens, as a browser writes it; "" when none
// does.
func (s *Server) publicHost() string {
	if s.InternetHost == nil {
		return ""
	}
	return s.InternetHost()
}

// publicHostname is publicHost without the port.
func (s *Server) publicHostname() string { return HostnameOf(s.publicHost()) }

// listPasskeys is GET /api/passkeys on this machine's console: every passkey, pending ones too.
func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	out := Passkeys{Hostname: s.publicHostname(), Passkeys: []Passkey{}}
	if s.Passkeys != nil {
		list, err := s.Passkeys.List()
		if err != nil {
			httpError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, p := range list {
			push := []PushDevice{}
			for _, sub := range p.Push {
				push = append(push, PushDevice{Device: sub.Device, Added: sub.Added})
			}
			out.Passkeys = append(out.Passkeys, Passkey{ID: p.ID, Name: p.Device(), Address: p.Address, Hostname: p.Hostname,
				Added: p.Added, LastUsed: p.LastUsed, Approved: p.Approved, Push: push,
				Current: out.Hostname != "" && strings.EqualFold(p.Hostname, out.Hostname)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// EnrollmentLink makes a new enrollment link for host (the Internet level's, as a browser writes it), in place of
// any pending one: what Add a passkey shows and `code-factory remote enroll` prints.
func EnrollmentLink(store *passkey.Store, host string) (string, error) {
	code, err := store.NewEnrollment()
	if err != nil {
		return "", err
	}
	return "https://" + host + "/enroll#" + code, nil
}

// newEnrollment is POST /api/passkeys/enroll on this machine's console (Add a passkey): the enrollment link and its
// QR code. 409 while the Internet level is off.
func (s *Server) newEnrollment(w http.ResponseWriter, r *http.Request) {
	host := s.publicHost()
	if host == "" || s.Passkeys == nil {
		httpError(w, http.StatusConflict, "neither the Internet level nor the Relay level of remote access is on: turn one on in Settings or the menu bar first")
		return
	}
	link, err := EnrollmentLink(s.Passkeys, host)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	svg, err := qrSVG(link, "QR code of the enrollment link")
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Info("passkeys: an enrollment link was made on the console")
	writeJSON(w, http.StatusOK, Enrollment{Link: link, QR: svg, Expires: time.Now().Add(passkey.EnrollmentTTL)})
}

// revokePasskey is POST /api/passkeys/revoke {id} on this machine's console: the passkey goes, its sessions end.
// Revoking lets fewer in, so the console may do it (ADR 0005); approving is the menu bar's and the CLI's.
func (s *Server) revokePasskey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.ID == "" {
		httpError(w, http.StatusBadRequest, "which passkey?")
		return
	}
	if s.Passkeys == nil {
		httpError(w, http.StatusNotFound, "no such passkey")
		return
	}
	if err := s.Passkeys.Revoke(req.ID); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, passkey.ErrNoPasskey) {
			code = http.StatusNotFound
		}
		httpError(w, code, err.Error())
		return
	}
	s.endTerminals()
	slog.Info("passkeys: revoked from the console", "id", req.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// signOutPasskey is POST /api/passkeys/signout {id} on this machine's console (Sign out its devices): every session
// of the passkey ends and its devices' push notifications go, as a device's own Sign out does for its browser; the
// passkey stays approved. Like Revoke it lets fewer in, so the console may do it (ADR 0005); one device can't sign
// the others out.
func (s *Server) signOutPasskey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.ID == "" {
		httpError(w, http.StatusBadRequest, "which passkey?")
		return
	}
	if s.Passkeys == nil {
		httpError(w, http.StatusNotFound, "no such passkey")
		return
	}
	if err := s.Passkeys.SignOutDevices(req.ID); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, passkey.ErrNoPasskey) {
			code = http.StatusNotFound
		}
		httpError(w, code, err.Error())
		return
	}
	s.endTerminals()
	slog.Info("passkeys: its devices signed out from the console", "id", req.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

//go:embed passkey.js
var passkeyJS []byte

// passkeyScript is GET /passkey.js at the Internet level: the enroll and sign-in pages' script (the CSP allows no
// inline script).
func (s *Server) passkeyScript(w http.ResponseWriter, r *http.Request) {
	if internetGuard(w, r) == nil {
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write(passkeyJS)
}

// enrollPage is GET /enroll at the Internet level: the enrollment link's page, its code in the fragment.
func (s *Server) enrollPage(w http.ResponseWriter, r *http.Request) {
	g := internetGuard(w, r)
	if g == nil {
		return
	}
	s.passkeyPage(w, "enroll", "Add a passkey", `<p>This adds a passkey for <b>`+html.EscapeString(g.Hostname)+`</b> on this
device. Once you've made it, approve it on the computer that runs Code Factory: in the menu bar's Passkeys, or with
<code>code-factory remote approve</code>.</p>`, "Make a passkey")
}

// signInFailed is what the sign-in page adds when a sign-in fails: a passkey must verify its user, which a security
// key with no PIN can't.
const signInFailed = "A passkey here must check it's you (a fingerprint, a face or a PIN). If yours is a security key " +
	"without one, set a PIN on your security key, or add a passkey on another device."

// loginPage is GET /login at the Internet level, once a passkey exists.
func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if internetGuard(w, r) == nil {
		return
	}
	s.passkeyPage(w, "login", "Sign in", `<p>Sign in to Code Factory with the passkey you added on this device.</p>`, "Sign in with a passkey")
}

// passkeyPage is the enroll or sign-in page. It links the console's built stylesheet when there is one (the guard
// admits it before sign-in), and takes its look from the stylesheet's .passkey-page rules, light or dark with the
// console; unbuilt, it is plain but works.
func (s *Server) passkeyPage(w http.ResponseWriter, mode, title, intro, button string) {
	var style string
	if href := s.consoleStylesheet(); href != "" {
		style = fmt.Sprintf(`<link rel="stylesheet" href="%s">`+"\n", html.EscapeString(href))
	}
	var failed string
	if mode == "login" {
		failed = fmt.Sprintf(` data-failed="%s"`, html.EscapeString(signInFailed))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Code Factory: %s</title>
%s<body class="passkey-page" data-mode="%s"%s>
<h1>Code Factory: %s</h1>
%s
<p><button type="button" id="go">%s</button></p>
<div id="status" role="status" aria-live="polite"></div>
<script src="/passkey.js"></script>
</body>`, title, style, mode, failed, title, intro, button)
}
