package testharness

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Cloud is a fake Code Factory Cloud, in the test's own process: the control plane's half of its contract
// (start sign-in, finish sign-in, account, sign out), as the real one answers it. It records every request, so a test
// can check the app made none.
//
// The relay's half is on the same fake (relay.go): the relay certificate, signed with a test CA a test's device trusts
// (CAPool), the tunnel credentials, and the relay itself, routing devices by SNI over a yamux tunnel with PROXY v2
// headers. The first Mac to open a tunnel keeps the relay hostname from another. Knobs beside DenySignIn make it lapse
// the subscription, switch the hostname off, or drop and refuse the tunnel.
type Cloud struct {
	// URL is its address, http://127.0.0.1:<port>: the config's remote.relay.cloudAddress (CloudConfig).
	URL string

	t   *testing.T
	srv *httptest.Server
	mux *http.ServeMux

	mu       sync.Mutex
	account  CloudAccount
	requests []CloudRequest
	signIns  map[string]*cloudSignIn // by device code
	tokens   map[string]bool         // every token handed out: true while live, false once revoked
	macs     map[string]string       // every token handed out → the name of the Mac it signed in (newToken)
	// The test's knobs: how many polls answer pending before a sign-in finishes, and how it finishes.
	pending int
	deny    bool
	expire  bool
	// An outage: down answers every request 503; hang holds every request until it closes or the caller gives up.
	down bool
	hang chan struct{}
	// portal answers every request 401 with an HTML page and no contract error, as a proxy or captive portal does.
	portal bool

	relay *fakeRelay

	// Cloud workers: by ID, in the order made.
	workers      []*CloudWorker
	provision    func(name, publicKey string) (CloudWorkerHost, func(), error)
	holdCreating bool
	onDelete     func(id string) error
	// Keep-awake tokens minted, in order.
	keepAwake []KeepAwakeToken
	// SSH tokens given, in order, how long each lasts (0: 24 hours), and the error code that refuses them ("": none does).
	sshTokens    []CloudSSHToken
	sshTokenLife time.Duration
	sshRefusal   string
	// Spend: usage this month of workers since deleted, and the switch that says the cap is reached.
	usedGone   int64
	capReached bool
	// Job grants and the GitHub tokens exchanged for them (cloudgrant.go): the fake's clock runs clock ahead of
	// this machine's; ghDirs are the fake gh folders told of the tokens (ServeGitHub).
	grants    []*CloudGrant
	ghTokens  map[string]*fakeGitHubToken
	minted    []string
	clock     time.Duration
	tokenLife time.Duration
	lapsed    bool
	noGrants  string // why every grant is refused (RefuseGrants); empty: none is
	ghDirs    []string
	ghWriters []func([]byte) error
	// exchangeAt is the address grants are exchanged at, when not the fake's own (ListenForWorkers).
	exchangeAt string
}

// CloudWorker is a cloud worker the fake made: what the contract answers for it, and the public key it was sent.
type CloudWorker struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	User      string `json:"user"`
	Port      int    `json:"port,omitempty"`
	State     string `json:"state"`
	PublicKey string `json:"-"`
	// HostKeys are its host's public SSH keys, when the control plane names them.
	HostKeys []string `json:"hostKeys,omitempty"`
	// UsageCents is its usage this month, in US cents (SetWorkerUsage).
	UsageCents int64 `json:"usageCents,omitempty"`
	remove     func()
}

// CloudWorkerHost is how a cloud worker the fake made is reached over SSH.
type CloudWorkerHost struct {
	Host, User string
	Port       int
	HostKeys   []string // nil: not named
}

// CloudAccount is the account the fake signs in to: what the contract's account answers.
type CloudAccount struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
	// Relay is whether the account includes the relay; RelayHostname is its relay hostname when it does.
	Relay         bool   `json:"relay"`
	RelayHostname string `json:"relayHostname,omitempty"`
	// Workers is whether the account includes cloud workers; WorkerLimit is how many it may have at once.
	Workers     bool `json:"workers"`
	WorkerLimit int  `json:"workerLimit"`
	// SpendCapCents is the account's spend cap, in US cents. The account answers usage as its workers' usage
	// this month (SetWorkerUsage), and the cap reached at or past it, or while ReachSpendCap says so.
	SpendCapCents int64 `json:"spendCapCents"`
	// App is the Code Factory GitHub App: not installed, at CloudAppInstallURL, unless the test says
	// otherwise (InstallApp, UninstallApp).
	App CloudApp `json:"app"`
}

// CloudApp is the Code Factory GitHub App as the fake's account answers it.
type CloudApp struct {
	Installed  bool     `json:"installed"`
	Repos      []string `json:"repos,omitempty"`
	InstallURL string   `json:"installUrl,omitempty"`
}

// CloudAppInstallURL is the App's install address the fake answers when the account names none.
const CloudAppInstallURL = "https://github.com/apps/code-factory-cloud/installations/new"

// CloudRequest is one request the fake got.
type CloudRequest struct {
	Method, Path string
	// Token is the bearer token it carried; "" none.
	Token string
	// Body is what it sent, as text.
	Body string
}

type cloudSignIn struct {
	name     string // the Mac's, as the sign-in sent it; "" none
	polls    int
	finished bool
}

// StartCloud starts a fake Code Factory Cloud for account, until the test ends. A sign-in answers pending once, then
// signs in, unless the test says otherwise (SignInAfter, DenySignIn, ExpireSignIn).
func StartCloud(t *testing.T, account CloudAccount) *Cloud {
	t.Helper()
	c := &Cloud{t: t, account: account, mux: http.NewServeMux(), signIns: map[string]*cloudSignIn{}, tokens: map[string]bool{},
		macs: map[string]string{}, pending: 1}
	c.mux.HandleFunc("POST /api/v1/sign-in", c.startSignIn)
	c.mux.HandleFunc("POST /api/v1/sign-in/finish", c.finishSignIn)
	c.mux.HandleFunc("GET /api/v1/account", c.signedIn(c.accountInfo))
	c.mux.HandleFunc("POST /api/v1/sign-out", c.signedIn(c.signOut))
	c.mux.HandleFunc("POST /api/v1/relay/certificate", c.signedIn(c.relayCertificate))
	c.mux.HandleFunc("POST /api/v1/relay/tunnel", c.signedIn(c.tunnelCredentials))
	c.mux.HandleFunc("POST /api/v1/workers", c.signedIn(c.createWorker))
	c.mux.HandleFunc("POST /api/v1/workers/ssh-token", c.signedIn(c.sshToken))
	c.mux.HandleFunc("GET /api/v1/workers", c.signedIn(c.listWorkers))
	c.mux.HandleFunc("GET /api/v1/workers/{id}", c.signedIn(c.getWorker))
	c.mux.HandleFunc("DELETE /api/v1/workers/{id}", c.signedIn(c.deleteWorker))
	c.mux.HandleFunc("POST /api/v1/workers/{id}/keep-awake-token", c.signedIn(c.keepAwakeToken))
	c.mux.HandleFunc("POST /api/v1/workers/{id}/grants", c.signedIn(c.jobGrant))
	c.mux.HandleFunc("DELETE /api/v1/workers/{id}/grants/{job}", c.signedIn(c.revokeJobGrant))
	c.mux.HandleFunc("POST /api/v1/grants/exchange", c.exchange)
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		r.Body = io.NopCloser(bytes.NewReader(body))
		c.mu.Lock()
		c.requests = append(c.requests, CloudRequest{Method: r.Method, Path: r.URL.Path, Token: bearer(r), Body: string(body)})
		down, hang, portal := c.down, c.hang, c.portal
		c.mu.Unlock()
		if hang != nil {
			select {
			case <-hang:
			case <-r.Context().Done():
			}
			return
		}
		if portal {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, "<html><body>Sign in to the Wi-Fi</body></html>")
			return
		}
		if down {
			cloudError(w, http.StatusServiceUnavailable, "unavailable", "Code Factory Cloud is down.")
			return
		}
		c.mux.ServeHTTP(w, r)
	}))
	c.URL = c.srv.URL
	t.Cleanup(c.srv.Close)
	startRelay(t, c)
	return c
}

// CloudConfig is the config's remote block pointing at the fake: Options.Remote.
func (c *Cloud) CloudConfig() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"relay": map[string]string{"cloudAddress": c.URL}})
	return b
}

// SignInAfter makes a sign-in answer pending to this many polls before it finishes.
func (c *Cloud) SignInAfter(polls int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = polls
}

// DenySignIn makes a sign-in finish denied, as when the operator declines on GitHub's page.
func (c *Cloud) DenySignIn() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deny = true
}

// ExpireSignIn makes a sign-in finish expired, as when the code wasn't entered in time.
func (c *Cloud) ExpireSignIn() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire = true
}

// GoDown makes the control plane answer every request 503, as in an outage; the relay itself carries on.
func (c *Cloud) GoDown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down = true
}

// AnswerLikeAPortal makes every request answer 401 with an HTML page, not the contract's error, as a proxy or a
// captive portal between the Mac and Code Factory Cloud does.
func (c *Cloud) AnswerLikeAPortal() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.portal = true
}

// Hang makes the control plane hold every request, unanswered, until the caller gives up or the test ends, as an
// outage that times out does.
func (c *Cloud) Hang() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hang == nil {
		ch := make(chan struct{})
		c.hang = ch
		c.t.Cleanup(func() { close(ch) })
	}
}

// SetAccount changes the account, as a subscription or a plan change does.
func (c *Cloud) SetAccount(a CloudAccount) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.account = a
}

// InstallApp installs the Code Factory GitHub App on repos (owner/name), as the operator does on GitHub: the
// account then says it is installed on those, and no others.
func (c *Cloud) InstallApp(repos ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.account.App.Installed = true
	c.account.App.Repos = append([]string(nil), repos...)
}

// UninstallApp uninstalls the Code Factory GitHub App, as revoking it from GitHub's settings does.
func (c *Cloud) UninstallApp() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.account.App.Installed = false
	c.account.App.Repos = nil
}

// Requests are the requests it got, in order.
func (c *Cloud) Requests() []CloudRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]CloudRequest(nil), c.requests...)
}

// LiveTokens are the tokens it handed out and hasn't revoked.
func (c *Cloud) LiveTokens() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for tok, live := range c.tokens {
		if live {
			out = append(out, tok)
		}
	}
	return out
}

// Revoke revokes token at the fake, as signing out from the account page or another Mac does.
func (c *Cloud) Revoke(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokens[token] = false
}

// Provision makes each cloud worker's "Sprite" with f, given its name and the Mac's public key: f answers how it is
// reached, and what removes it when the worker is deleted (nil: nothing). By default a worker is a Sprite's address
// that reaches nothing: <name>--default--cfc-<login>@sprites.dev.
func (c *Cloud) Provision(f func(name, publicKey string) (CloudWorkerHost, func(), error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.provision = f
}

// HoldWorkersCreating keeps every cloud worker answering creating while hold is true, as the control plane does
// while it provisions one; false, they answer ready.
func (c *Cloud) HoldWorkersCreating(hold bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.holdCreating = hold
}

// NameHostKeys has the cloud worker called name answer with these host keys from now on.
func (c *Cloud) NameHostKeys(name string, keys []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, w := range c.workers {
		if w.Name == name {
			w.HostKeys = keys
		}
	}
}

// OnDeleteWorker has the fake call f as each delete of a cloud worker arrives, before it deletes anything: an error
// from f fails the delete (500), and the worker stays.
func (c *Cloud) OnDeleteWorker(f func(id string) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onDelete = f
}

// CloudWorkers are the cloud workers the fake has now (copies).
func (c *Cloud) CloudWorkers() []CloudWorker {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]CloudWorker, 0, len(c.workers))
	for _, w := range c.workers {
		v := *w
		v.State = c.workerState()
		out = append(out, v)
	}
	return out
}

func (c *Cloud) workerState() string {
	if c.holdCreating {
		return "creating"
	}
	return "ready"
}

func (c *Cloud) createWorker(w http.ResponseWriter, r *http.Request, _ string) {
	var req struct {
		Name      string `json:"name"`
		PublicKey string `json:"publicKey"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" || !strings.HasPrefix(req.PublicKey, "ssh-") {
		cloudError(w, http.StatusBadRequest, "bad_request", "a cloud worker needs a name and a public key")
		return
	}
	capReached := c.accountAnswer().SpendCapReached
	c.mu.Lock()
	a, provision := c.account, c.provision
	switch {
	case !a.Workers:
		c.mu.Unlock()
		cloudError(w, http.StatusForbidden, "workers_not_included", "This Code Factory Cloud account doesn't include cloud workers: add them on the account page.")
		return
	case capReached:
		c.mu.Unlock()
		cloudError(w, http.StatusConflict, "spend_cap_reached", "Your spend cap for cloud workers is reached this month: raise it on the account page.")
		return
	case len(c.workers) >= a.WorkerLimit:
		c.mu.Unlock()
		cloudError(w, http.StatusConflict, "worker_limit_reached", fmt.Sprintf("This Code Factory Cloud account has its limit of %d cloud workers: remove one first.", a.WorkerLimit))
		return
	}
	c.mu.Unlock()
	host := CloudWorkerHost{Host: "sprites.dev", User: req.Name + "--default--cfc-" + a.Login}
	var remove func()
	if provision != nil {
		var err error
		if host, remove, err = provision(req.Name, req.PublicKey); err != nil {
			cloudError(w, http.StatusInternalServerError, "provision_failed", err.Error())
			return
		}
	}
	cw := &CloudWorker{ID: "cw_" + randomHex(8), Name: req.Name, Host: host.Host, User: host.User, Port: host.Port, HostKeys: host.HostKeys,
		PublicKey: strings.TrimSpace(req.PublicKey), remove: remove}
	c.mu.Lock()
	c.workers = append(c.workers, cw)
	v := *cw
	v.State = c.workerState()
	c.mu.Unlock()
	cloudJSON(w, http.StatusOK, v)
}

func (c *Cloud) listWorkers(w http.ResponseWriter, _ *http.Request, _ string) {
	cloudJSON(w, http.StatusOK, map[string]any{"workers": c.CloudWorkers()})
}

func (c *Cloud) getWorker(w http.ResponseWriter, r *http.Request, _ string) {
	for _, cw := range c.CloudWorkers() {
		if cw.ID == r.PathValue("id") {
			cloudJSON(w, http.StatusOK, cw)
			return
		}
	}
	cloudError(w, http.StatusNotFound, "not_found", "No cloud worker has that ID.")
}

func (c *Cloud) deleteWorker(w http.ResponseWriter, r *http.Request, _ string) {
	c.mu.Lock()
	onDelete := c.onDelete
	c.mu.Unlock()
	if onDelete != nil {
		if err := onDelete(r.PathValue("id")); err != nil {
			cloudError(w, http.StatusInternalServerError, "delete_failed", err.Error())
			return
		}
	}
	c.mu.Lock()
	var gone *CloudWorker
	for i, cw := range c.workers {
		if cw.ID == r.PathValue("id") {
			gone = cw
			c.usedGone += cw.UsageCents
			c.workers = append(c.workers[:i], c.workers[i+1:]...)
			break
		}
	}
	c.mu.Unlock()
	if gone == nil {
		cloudError(w, http.StatusNotFound, "not_found", "No cloud worker has that ID.")
		return
	}
	if gone.remove != nil {
		gone.remove()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *Cloud) startSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		cloudError(w, http.StatusBadRequest, "bad_request", "the request isn't JSON")
		return
	}
	c.mu.Lock()
	code := randomHex(16)
	c.signIns[code] = &cloudSignIn{name: req.Name}
	c.mu.Unlock()
	cloudJSON(w, http.StatusOK, map[string]any{"deviceCode": code, "userCode": "WDJB-MJHT",
		"verificationUri": "https://github.com/login/device", "interval": 1, "expiresIn": 900})
}

func (c *Cloud) finishSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceCode string `json:"deviceCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		cloudError(w, http.StatusBadRequest, "bad_request", "the request isn't JSON")
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.signIns[req.DeviceCode]
	switch {
	case s == nil || s.finished:
		cloudError(w, http.StatusBadRequest, "bad_request", "no sign-in has that device code")
	case c.deny:
		s.finished = true
		cloudJSON(w, http.StatusOK, map[string]string{"status": "denied"})
	case c.expire:
		s.finished = true
		cloudJSON(w, http.StatusOK, map[string]string{"status": "expired"})
	case s.polls < c.pending:
		s.polls++
		cloudJSON(w, http.StatusOK, map[string]string{"status": "pending"})
	default:
		s.finished = true
		tok := c.newToken(s.name)
		a := c.account
		if a.App.InstallURL == "" {
			a.App.InstallURL = CloudAppInstallURL
		}
		cloudJSON(w, http.StatusOK, map[string]any{"status": "signed-in", "token": tok, "account": a})
	}
}

// newToken is a live token for a Mac signing in, c.mu held: the Mac is called name, or, when it sent none, by the order
// they signed in ("Mac 1", "Mac 2").
func (c *Cloud) newToken(name string) string {
	tok := "cfc_" + randomHex(20)
	c.tokens[tok] = true
	if name == "" {
		name = fmt.Sprintf("Mac %d", len(c.macs)+1)
	}
	c.macs[tok] = name
	return tok
}

// signedIn admits a request with a live token, and answers signed_out to any other.
func (c *Cloud) signedIn(h func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := bearer(r)
		c.mu.Lock()
		live := c.tokens[tok]
		c.mu.Unlock()
		if !live {
			cloudError(w, http.StatusUnauthorized, "signed_out", "This Mac isn't signed in to Code Factory Cloud.")
			return
		}
		h(w, r, tok)
	}
}

func (c *Cloud) accountInfo(w http.ResponseWriter, _ *http.Request, _ string) {
	cloudJSON(w, http.StatusOK, c.accountAnswer())
}

// accountNow is the account as the contract answers it: the App's install address filled in when the test set none.
func (c *Cloud) accountNow() CloudAccount {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.account
	a.App.Repos = append([]string(nil), a.App.Repos...)
	if a.App.InstallURL == "" {
		a.App.InstallURL = CloudAppInstallURL
	}
	return a
}

// accountAnswer is the account as GET /api/v1/account answers it: with its usage this month and whether the spend cap
// is reached.
type accountAnswer struct {
	CloudAccount
	UsageCents      int64 `json:"usageCents"`
	SpendCapReached bool  `json:"spendCapReached"`
}

func (c *Cloud) accountAnswer() accountAnswer {
	a := c.accountNow()
	c.mu.Lock()
	defer c.mu.Unlock()
	usage := c.usedGone
	for _, cw := range c.workers {
		usage += cw.UsageCents
	}
	return accountAnswer{a, usage, c.capReached || (a.SpendCapCents > 0 && usage >= a.SpendCapCents)}
}

// SetWorkerUsage sets the usage this month of the cloud worker named name, in US cents, as metering does.
func (c *Cloud) SetWorkerUsage(name string, cents int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cw := range c.workers {
		if cw.Name == name {
			cw.UsageCents = cents
			return
		}
	}
	c.t.Fatalf("the fake Code Factory Cloud has no cloud worker %s", name)
}

// ReachSpendCap makes the account say its spend cap is reached (true) whatever its usage, or go back to comparing
// usage with the cap (false), as raising the cap on the account page does.
func (c *Cloud) ReachSpendCap(reached bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.capReached = reached
}

func (c *Cloud) signOut(w http.ResponseWriter, _ *http.Request, tok string) {
	c.Revoke(tok)
	w.WriteHeader(http.StatusNoContent)
}

func bearer(r *http.Request) string {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return tok
}

func cloudJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// cloudError is the contract's error: a stable code and a sentence the console can show.
func cloudError(w http.ResponseWriter, status int, code, message string) {
	cloudJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
