package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// An outcome is what the guards made of a request: let through to the route's handler, whatever it answered, or
// refused, and why.
type outcome string

const (
	admitted outcome = "admitted"
	macsOnly outcome = "only from the Mac"
	noTerm   outcome = "no live terminal"
	signIn   outcome = "sign in first"
	locked   outcome = "locked: no passkey yet"
	lanOnly  outcome = "the wall display is for the local network only"
	badDisp  outcome = "no display token"
	onlyDisp outcome = "the display token opens only the wall display"
)

// outcomeOf reads w as a guard's refusal, or else as the handler's answer.
func outcomeOf(w *httptest.ResponseRecorder) outcome {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	switch {
	case w.Code == http.StatusForbidden && body.Error == "only from the Mac":
		return macsOnly
	case w.Code == http.StatusForbidden && strings.Contains(body.Error, "remote.allowTerminal"):
		return noTerm
	case w.Code == http.StatusForbidden && strings.HasPrefix(body.Error, "the wall display is for"):
		return lanOnly
	case w.Code == http.StatusForbidden && body.Error == string(onlyDisp):
		return onlyDisp
	case w.Code == http.StatusUnauthorized && strings.HasPrefix(body.Error, "no display token"):
		return badDisp
	case w.Code == http.StatusUnauthorized && (strings.HasPrefix(body.Error, "no remote token") ||
		strings.HasPrefix(body.Error, "no passkey session")),
		w.Code == http.StatusSeeOther && w.Header().Get("Location") == "/login":
		return signIn
	case w.Code == http.StatusNotFound && body.Error == "404 page not found":
		return locked
	case w.Code == http.StatusTooManyRequests || strings.Contains(body.Error, "own page") ||
		strings.Contains(body.Error, "addressed to"):
		return outcome("refused: " + body.Error)
	}
	return admitted
}

// refusedByAGuard is whether o is a refusal the guards make, rather than the handler's answer.
func refusedByAGuard(o outcome) bool {
	return o != admitted
}

// The callers a route walk asks with: a device at the LAN level with the remote token, and without it; one at the
// Internet level with a passkey session, without one, and before any passkey exists. Those signed in ask once with
// the live terminal allowed and once without.
var callers = []string{"LAN", "LAN, terminal allowed", "LAN, no token",
	"Internet", "Internet, terminal allowed", "Internet, no session", "Internet, no passkey yet"}

// ruleOutcomes is each rule's answer for each caller, in callers' order; the Mac is admitted to every route.
var ruleOutcomes = map[string][]outcome{
	"any device":                          {admitted, admitted, signIn, admitted, admitted, signIn, locked},
	"the Mac only":                        {macsOnly, macsOnly, signIn, macsOnly, macsOnly, signIn, locked},
	"only with the live terminal allowed": {noTerm, admitted, signIn, noTerm, admitted, signIn, locked},
	"the Mac only for a folder":           {admitted, admitted, signIn, admitted, admitted, signIn, locked},
	"the live terminal, never a folder":   {noTerm, admitted, signIn, noTerm, admitted, signIn, locked},
	"the console page":                    {admitted, admitted, admitted, admitted, admitted, signIn, locked},
	"the console's assets":                {admitted, admitted, admitted, admitted, admitted, signIn, locked},
	"the install files":                   {admitted, admitted, admitted, admitted, admitted, admitted, locked},
	"the service worker":                  {macsOnly, macsOnly, macsOnly, admitted, admitted, signIn, locked},
	"the enroll page":                     {macsOnly, macsOnly, macsOnly, admitted, admitted, admitted, admitted},
	"enrollment":                          {admitted, admitted, signIn, admitted, admitted, admitted, admitted},
	"the sign-in page":                    {macsOnly, macsOnly, macsOnly, admitted, admitted, admitted, locked},
	"passkey sign-in":                     {admitted, admitted, signIn, admitted, admitted, admitted, locked},
	"the Mac's page":                      {macsOnly, macsOnly, macsOnly, macsOnly, macsOnly, signIn, locked},
	"the wall display":                    {admitted, admitted, admitted, lanOnly, lanOnly, signIn, locked},
	"the wall display's summary":          {badDisp, badDisp, badDisp, lanOnly, lanOnly, signIn, locked},
}

// The route walk: every route the server registers has a rule, and answers each caller as its rule says, the Mac
// always. A route the walk doesn't know the rule of fails it.
func TestEveryRouteAnswersByItsRule(t *testing.T) {
	testharness.Parallel(t)
	routes := server.Routes(walkers(t, false).rm.server)
	if len(routes) == 0 {
		t.Fatal("the server registers no routes with a rule")
	}
	for pattern, rl := range routes {
		want, ok := ruleOutcomes[rl]
		if !ok {
			t.Errorf("%s: rule %q isn't one the walk knows", pattern, rl)
			continue
		}
		// Fresh servers for each route: the bad tokens of one don't block the address for the next.
		off, on := walkers(t, false), walkers(t, true)
		method, path := routeRequest(pattern)
		body := "{}"
		got := []outcome{off.lan(method, path, body), on.lan(method, path, body), off.lanNoToken(method, path, body),
			off.internet(method, path, body), on.internet(method, path, body), off.noSession(method, path, body),
			off.noPasskey(method, path, body)}
		for i, caller := range callers {
			if got[i] != want[i] {
				t.Errorf("%s (%s), %s: %s, want %s", pattern, rl, caller, got[i], want[i])
			}
		}
		if got := off.mac(method, path, body); refusedByAGuard(got) {
			t.Errorf("%s (%s), the Mac: %s", pattern, rl, got)
		}
	}
}

// The folder rule (ADR 0009): an edit of a repo or an account that names a folder is refused from a remote device at
// both levels, and the same edit without one is let through; the Mac's is let through either way.
func TestTheFolderRoutesRefuseOnlyAFolderRemotely(t *testing.T) {
	testharness.Parallel(t)
	w := walkers(t, true)
	routes := server.Routes(w.rm.server)
	for pattern, folder := range map[string]string{
		"POST /api/repo":    `{"name":"r","folder":"/tmp/x"}`,
		"POST /api/account": `{"name":"r","configDir":"/tmp/x"}`,
	} {
		if routes[pattern] != "the Mac only for a folder" {
			t.Errorf("%s: rule %q", pattern, routes[pattern])
		}
		method, path := routeRequest(pattern)
		for body, remote := range map[string]outcome{folder: macsOnly, `{"name":"r"}`: admitted} {
			for level, got := range map[string]outcome{"LAN": w.lan(method, path, body),
				"Internet": w.internet(method, path, body)} {
				if got != remote {
					t.Errorf("%s %s at the %s level: %s, want %s", pattern, body, level, got, remote)
				}
			}
			if got := w.mac(method, path, body); refusedByAGuard(got) {
				t.Errorf("%s %s from the Mac: %s", pattern, body, got)
			}
		}
	}
}

// routeRequest is a request for pattern: its method, and its path with each wildcard filled.
func routeRequest(pattern string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	return method, strings.NewReplacer("{id}", "x", "{file}", "x.css", "{$}", "").Replace(path)
}

// walker asks a server's routes as each caller: the Mac, the LAN level and the Internet level, the live terminal
// allowed or not.
type walker struct {
	rm      *remote
	in, in0 *inet // in has a passkey signed in with session; in0 none yet
	session string
}

func walkers(t *testing.T, allowTerminal bool) walker {
	t.Helper()
	w := walker{rm: startRemote(t, allowTerminal), in: startInternet(t, 443, allowTerminal),
		in0: startInternet(t, 443, allowTerminal)}
	w.in.enroll(t, "phone")
	w.session = w.in.signIn(t, "phone")
	return w
}

func jsonBody(r *http.Request, body string) *http.Request {
	r.Body = ioNopCloser(body)
	r.Header.Set("Content-Type", "application/json")
	return r
}

func (w walker) lan(method, path, body string) outcome {
	return outcomeOf(serve(w.rm.lan, jsonBody(w.rm.request(method, path), body)))
}

func (w walker) lanNoToken(method, path, body string) outcome {
	r := jsonBody(w.rm.request(method, path), body)
	r.Header.Del("Authorization")
	return outcomeOf(serve(w.rm.lan, r))
}

func (w walker) internet(method, path, body string) outcome {
	return outcomeOf(serve(w.in.h, jsonBody(w.in.request(method, path, w.session), body)))
}

func (w walker) noSession(method, path, body string) outcome {
	return outcomeOf(serve(w.in.h, jsonBody(w.in.request(method, path, ""), body)))
}

func (w walker) noPasskey(method, path, body string) outcome {
	return outcomeOf(serve(w.in0.h, jsonBody(w.in0.request(method, path, ""), body)))
}

// mac is the request from the Mac's own console, on the loopback listener with the local token (and the remote link's
// token in its query, which only that page reads).
func (w walker) mac(method, path, body string) outcome {
	r := jsonBody(httptestRequest(method, path+"?token="+w.rm.localToken, "127.0.0.1:7390"), body)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+w.rm.localToken)
	return outcomeOf(serve(w.rm.local, r))
}
