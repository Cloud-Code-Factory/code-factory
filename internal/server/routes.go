package server

import (
	"fmt"
	"net/http"
)

// rule is who may call a route through the remote listener, at the LAN level and the Internet level (ADR 0003). Each
// route is registered with its rule (handle), and the RemoteGuard admits or refuses a request by the rule of the route
// that answers it. The loopback listener never reads it: the Mac may call every route.
type rule int

const (
	// noRoute is no route's rule: no route answers the request, and the mux answers 404 or 405. A request for it is
	// let through once signed in, as an API call is. handle refuses to register a route with it.
	noRoute rule = iota
	// anyDevice: the API, for any signed-in device.
	anyDevice
	// macOnly: the API, never from a remote device, once signed in ("only from the Mac"): what works this machine
	// itself (the folder picker on its screen, setup, the update), names a folder on it (adding an account, ADR 0009),
	// or manages remote access, passkeys (ADR 0005) and workers.
	macOnly
	// terminalOnly: the API that works a session's keyboard (the live terminal, typing into a session, opening or
	// closing a blank terminal), Sign in, which can switch an account to another Claude login whose owner then sees
	// its sessions, and the list of repos to add (ADR 0009): for a signed-in device only with remote.allowTerminal.
	terminalOnly
	// macForFolder: the API, for any signed-in device, but an edit that names a folder is the Mac's alone (ADR 0009).
	// The guard never reads a body: the handler refuses the folder (thisMachine).
	macForFolder
	// terminalMacForFolder: adding a repo, for a signed-in device only with remote.allowTerminal, and only by its GitHub
	// name: a request that names a folder is the Mac's alone, whatever is allowed (ADR 0009). The guard never reads a
	// body, so it lets the request through and the handler refuses both: the folder (thisMachine), then a device without
	// the terminal (terminalHere).
	terminalMacForFolder
	// consolePage is the page itself: at the LAN level before the token; at the Internet level with a passkey
	// session, a device without one sent to sign in.
	consolePage
	// consoleAsset is the page's built assets: at the LAN level before the token; at the Internet level with a
	// passkey session, but for the console's stylesheet, which the enroll and sign-in pages link: that one always.
	consoleAsset
	// installFile is the web app manifest and its icons (ADR 0008), which a browser fetches without the session's
	// cookie: at the LAN level before the token, as the page; at the Internet level once a passkey exists.
	installFile
	// serviceWorker is the console's service worker (ADR 0008), for the Mac's own console and the Internet level, there
	// with a passkey session; the Mac's only at the LAN level.
	serviceWorker
	// enrollPage is the enroll page and its script (ADR 0005): at the Internet level always, the enrollment link's
	// code being what admits it; the Mac's only at the LAN level.
	enrollPage
	// enrollCall is enrollment's API: at the Internet level always; at the LAN level, any device with the token,
	// where it answers 404.
	enrollCall
	// signInPage is the passkey sign-in page: at the Internet level once a passkey exists; the Mac's only at the LAN
	// level.
	signInPage
	// signInCall is the passkey sign-in's API: at the Internet level once a passkey exists; at the LAN level, any
	// device with the token, where it answers 404.
	signInCall
	// macPage is a page that is this machine's: a job's hook, the remote link and the answer
	// that proves who holds the address (addrproof.go). At the LAN level refused before
	// the token, at the Internet level once signed in.
	macPage
	// displayPage is the wall display's page (display.go), which holds nothing until its token admits it: at the LAN
	// level before the token, as the console's; never at a public level.
	displayPage
	// displaySummary is what the wall display shows: at the LAN level for the display token alone, which no other rule
	// takes; never at a public level.
	displaySummary
)

var ruleNames = map[rule]string{noRoute: "no route", anyDevice: "any device", macOnly: "the Mac only",
	terminalOnly: "only with the live terminal allowed", macForFolder: "the Mac only for a folder",
	terminalMacForFolder: "only with the live terminal allowed, the Mac only for a folder",
	consolePage:          "the console page", consoleAsset: "the console's assets", installFile: "the install files",
	serviceWorker: "the service worker", enrollPage: "the enroll page", enrollCall: "enrollment",
	signInPage: "the sign-in page", signInCall: "passkey sign-in", macPage: "the Mac's page",
	displayPage: "the wall display", displaySummary: "the wall display's summary"}

func (rl rule) String() string { return ruleNames[rl] }

// handle registers h for pattern with its rule. A route without a rule, or registered twice, is a bug: it panics.
func (s *Server) handle(pattern string, rl rule, h http.HandlerFunc) {
	if _, known := ruleNames[rl]; !known || rl == noRoute {
		panic(fmt.Sprintf("server: %s registered without a rule", pattern))
	}
	if _, dup := s.rules[pattern]; dup {
		panic(fmt.Sprintf("server: %s registered twice", pattern))
	}
	s.rules[pattern] = rl
	s.mux.HandleFunc(pattern, h)
}

// ruleOf is the rule of the route that answers r. For a method no route takes on r's path, the path's rule: its GET
// route's, else its POST route's, so a device is refused a wrong method as it is the right one. noRoute when no route
// has the path.
func (s *Server) ruleOf(r *http.Request) rule {
	if _, pattern := s.mux.Handler(r); pattern != "" {
		return s.rules[pattern]
	}
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if m == r.Method {
			continue
		}
		other := new(http.Request)
		*other = *r
		other.Method = m
		if _, pattern := s.mux.Handler(other); pattern != "" {
			return s.rules[pattern]
		}
	}
	return noRoute
}

// thisMachine refuses a request that came through the remote listener. Only the folder rules (macForFolder,
// terminalMacForFolder) use it, in the handler, as only the handler reads the body: every other rule is the guard's.
func thisMachine(w http.ResponseWriter, r *http.Request) bool {
	if remoteRequest(r) != nil {
		httpError(w, http.StatusForbidden, "only from the Mac")
		return false
	}
	return true
}

// noTerminal is why a remote device without the live terminal is refused what goes with it.
const noTerminal = "the live terminal isn't allowed from another device (remote.allowTerminal)"

// terminalHere refuses a request from a remote device that isn't allowed the live terminal. Only a handler whose rule is
// terminalMacForFolder uses it: for terminalOnly the guard does.
func terminalHere(w http.ResponseWriter, r *http.Request) bool {
	if g := remoteRequest(r); g != nil && !g.AllowTerminal {
		httpError(w, http.StatusForbidden, noTerminal)
		return false
	}
	return true
}
