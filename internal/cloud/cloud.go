// Package cloud is Code Factory Cloud's client: the only code that knows the control plane's API. It signs
// this Mac in with GitHub's device flow, reads the account and what it includes, and signs out. The token it gets is
// an owner-only file in code-factory's folder, written to a temporary file and renamed, as the remote token is.
//
// Without that file it sends nothing: an operator who never signs in makes no call to Code Factory Cloud.
//
// The contract, all JSON, with the token as a bearer token once signed in:
//
//	POST /api/v1/sign-in         {name} → {deviceCode, userCode, verificationUri, interval, expiresIn} (seconds);
//	                               name, what the Mac is called, is optional
//	POST /api/v1/sign-in/finish  {deviceCode} → {status: pending | denied | expired}, or
//	                               {status: "signed-in", token, account}
//	GET  /api/v1/account         → {login, id, relay, relayHostname, workers, workerLimit, spendCapCents,
//	                               usageCents, spendCapReached, app: {installed, repos: [owner/name], installUrl}}
//	POST /api/v1/sign-out        → 204: this Mac's token revoked
//	POST /api/v1/relay/certificate {csr} (PEM, made from the Mac's own key) → {certificate (PEM chain), expires}
//	POST /api/v1/relay/tunnel    → {address (host:port of the relay), token, expiresIn (seconds)}
//
// Cloud workers: workers Code Factory Cloud runs for the operator, each reached over SSH (ADR 0007, ADR 0013).
//
//	POST   /api/v1/workers       {name, publicKey (authorized_keys line)} → Worker
//	GET    /api/v1/workers       → {workers: [Worker]}
//	GET    /api/v1/workers/{id}  → Worker
//	DELETE /api/v1/workers/{id}  → 204: the Sprite and its disk gone
//
//	POST   /api/v1/workers/ssh-token {publicKey} → {token, expiresAt, principal, extension} (sshtoken.go)
//
// A Worker is {id, name, host, user, port (0: 22), state: creating | ready | failed, usageCents, hostKeys}; it is
// reachable over SSH once ready, with a certificate that carries an SSH token, never with the public key alone. hostKeys, optional, are its host's public SSH keys, each an
// authorized_keys line with no options: named, by the time it is ready, the Mac connects to a host with one of them
// only; left out, the Mac takes the key of the first connection. Usage is this month's, in US cents, as the account's is.
//
// Any other answer is an error: {"error": {"code", "message"}}, the code stable and the message a sentence the
// console shows (Error).
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// TokenFile is the Code Factory Cloud token's file in code-factory's folder, beside the remote token.
const TokenFile = "cloud-token"

// The error codes the contract names, and the client's own for a sign-in that ends without a token.
const (
	CodeSignedOut   = "signed_out"
	CodeNoRelay     = "no_relay"
	CodeLapsed      = "subscription_lapsed"
	CodeHostnameOff = "hostname_off"
	// CodeHostnameInUse is the relay's own, for a tunnel: another Mac signed in to the account holds the relay hostname.
	CodeHostnameInUse = "hostname_in_use"
	CodeRateLimited   = "rate_limited"
	CodeDenied        = "sign_in_denied"
	CodeExpired       = "sign_in_expired"
	// Cloud workers'.
	CodeWorkersNotIncluded = "workers_not_included"
	CodeWorkerLimit        = "worker_limit_reached"
	CodeNotFound           = "not_found"
	CodeSpendCap           = "spend_cap_reached"
)

// Error is Code Factory Cloud's answer when it does no more: a stable Code, and a Message the console shows.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Is is whether err is Code Factory Cloud's Error with code.
func Is(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

var (
	errSignedOut = &Error{Code: CodeSignedOut, Message: "This Mac isn't signed in to Code Factory Cloud."}
	errDenied    = &Error{Code: CodeDenied, Message: "The sign-in to Code Factory Cloud was denied on GitHub."}
	errExpired   = &Error{Code: CodeExpired, Message: "The sign-in to Code Factory Cloud expired before the code was entered: sign in again."}
	errNoRelay   = &Error{Code: CodeNoRelay, Message: "This Code Factory Cloud account doesn't include the relay: subscribe on the account page."}
)

// Account is the Code Factory Cloud account this Mac is signed in to.
type Account struct {
	// Login and ID are its GitHub user's.
	Login string `json:"login"`
	ID    int64  `json:"id"`
	// Relay is whether the account includes the relay; RelayHostname is its relay hostname when it does, assigned
	// from the GitHub login when the account first gets the relay (not at sign-up) and kept after a rename on GitHub.
	Relay         bool   `json:"relay"`
	RelayHostname string `json:"relayHostname,omitempty"`
	// Workers is whether the account includes cloud workers, and WorkerLimit how many it may have at once.
	Workers     bool `json:"workers"`
	WorkerLimit int  `json:"workerLimit"`
	// SpendCapCents is the monthly limit on cloud worker charges, changed on the account page; UsageCents is what they
	// have used this month; both in US cents. SpendCapReached says the control plane starts nothing more on
	// them this month, as usage at or past a cap does.
	SpendCapCents   int64 `json:"spendCapCents"`
	UsageCents      int64 `json:"usageCents"`
	SpendCapReached bool  `json:"spendCapReached,omitempty"`
	// App is the Code Factory GitHub App: cloud workers' jobs reach GitHub only through it.
	App GitHubApp `json:"app"`
}

// AtSpendCap is whether the account's cloud workers have reached the spend cap this month.
func (a Account) AtSpendCap() bool {
	return a.SpendCapReached || (a.SpendCapCents > 0 && a.UsageCents >= a.SpendCapCents)
}

// GitHubApp is the Code Factory GitHub App as the account answers it: whether it is installed, on which repos
// (owner/name), and the address that installs it, or adds repos to it, on GitHub. A repo runs on cloud workers only
// where it is installed.
type GitHubApp struct {
	Installed  bool     `json:"installed"`
	Repos      []string `json:"repos,omitempty"`
	InstallURL string   `json:"installUrl,omitempty"`
}

// InstalledOn says whether the App is installed on repo (owner/name), matched whatever its case, as GitHub does.
func (g GitHubApp) InstalledOn(repo string) bool {
	if !g.Installed {
		return false
	}
	for _, r := range g.Repos {
		if strings.EqualFold(r, repo) {
			return true
		}
	}
	return false
}

// checked is a as the console may use it: an install address that isn't https is dropped, never offered as a link.
func (a Account) checked() Account {
	if !strings.HasPrefix(a.App.InstallURL, "https://") {
		a.App.InstallURL = ""
	}
	return a
}

// SignIn is a device-flow sign-in started: the operator enters UserCode at VerificationURI, on GitHub.
type SignIn struct {
	DeviceCode      string
	UserCode        string
	VerificationURI string
	// MacName is the name the sign-in sent, which the account lists this Mac as; "" when it sent none.
	MacName string
	// Interval is how often FinishSignIn asks whether it is done; Expires is when it stops.
	Interval time.Duration
	Expires  time.Time
}

// Client is Code Factory Cloud's client for the Mac whose folder is Dir.
type Client struct {
	// Address is Code Factory Cloud's base address (config.Relay.Cloud).
	Address string
	// Dir is code-factory's folder, which holds TokenFile.
	Dir string
	// MacName is what this Mac is called (MacName), read as a sign-in starts and sent with it; nil, or "": none is sent.
	MacName func(context.Context) string
	// HTTP makes the requests; nil: one with a 30 s timeout.
	HTTP *http.Client
}

// SignedIn is whether this Mac holds a Code Factory Cloud token. It asks nothing of Code Factory Cloud.
func (c *Client) SignedIn() bool {
	_, err := c.token()
	return err == nil
}

// AccountPage is the account's page on Code Factory Cloud, where the operator subscribes, changes plan or cancels.
func (c *Client) AccountPage() string {
	return strings.TrimRight(c.Address, "/") + "/account"
}

// StartSignIn starts a device-flow sign-in, sending the Mac's name when it has one.
func (c *Client) StartSignIn(ctx context.Context) (SignIn, error) {
	var out struct {
		DeviceCode      string `json:"deviceCode"`
		UserCode        string `json:"userCode"`
		VerificationURI string `json:"verificationUri"`
		Interval        int    `json:"interval"`
		ExpiresIn       int    `json:"expiresIn"`
	}
	var in struct {
		Name string `json:"name,omitempty"`
	}
	if c.MacName != nil {
		in.Name = c.MacName(ctx)
	}
	if err := c.call(ctx, http.MethodPost, "/api/v1/sign-in", "", in, &out); err != nil {
		return SignIn{}, err
	}
	if out.DeviceCode == "" || out.UserCode == "" || !strings.HasPrefix(out.VerificationURI, "https://") {
		return SignIn{}, fmt.Errorf("Code Factory Cloud's sign-in answer is missing its code or its https address")
	}
	interval := time.Duration(out.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	expiresIn := time.Duration(out.ExpiresIn) * time.Second
	if expiresIn <= 0 {
		expiresIn = 15 * time.Minute
	}
	return SignIn{DeviceCode: out.DeviceCode, UserCode: out.UserCode, VerificationURI: out.VerificationURI,
		MacName: in.Name, Interval: interval, Expires: time.Now().Add(expiresIn)}, nil
}

// FinishSignIn waits for s to finish, asking every s.Interval, until it is signed in (the token saved, the account
// returned), denied (CodeDenied) or expired (CodeExpired), or ctx ends. Only a sign-in that finishes saves a token.
func (c *Client) FinishSignIn(ctx context.Context, s SignIn) (Account, error) {
	for {
		wait := time.NewTimer(s.Interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return Account{}, ctx.Err()
		case <-wait.C:
		}
		var out struct {
			Status  string  `json:"status"`
			Token   string  `json:"token"`
			Account Account `json:"account"`
		}
		if err := c.call(ctx, http.MethodPost, "/api/v1/sign-in/finish", "", map[string]string{"deviceCode": s.DeviceCode}, &out); err != nil {
			return Account{}, err
		}
		switch out.Status {
		case "pending":
			if time.Now().After(s.Expires) {
				return Account{}, errExpired
			}
		case "denied":
			return Account{}, errDenied
		case "expired":
			return Account{}, errExpired
		case "signed-in":
			if !tokenPattern.MatchString(out.Token) {
				return Account{}, fmt.Errorf("Code Factory Cloud's sign-in answered no usable token")
			}
			if err := c.saveToken(out.Token); err != nil {
				return Account{}, err
			}
			return out.Account.checked(), nil
		default:
			return Account{}, fmt.Errorf("Code Factory Cloud's sign-in answered %q", out.Status)
		}
	}
}

// Account is the account this Mac is signed in to. Signed out (no token) it answers CodeSignedOut without a request;
// a token Code Factory Cloud no longer takes (revoked from the account page, say) is removed, and it answers the same.
func (c *Client) Account(ctx context.Context) (Account, error) {
	tok, err := c.token()
	if err != nil {
		return Account{}, err
	}
	var a Account
	if err := c.call(ctx, http.MethodGet, "/api/v1/account", tok, nil, &a); err != nil {
		if Is(err, CodeSignedOut) {
			_ = c.removeToken()
		}
		return Account{}, err
	}
	return a.checked(), nil
}

// RelayAccount is Account when it includes the relay and names its relay hostname; otherwise CodeNoRelay. The Relay
// level asks it before it turns on.
func (c *Client) RelayAccount(ctx context.Context) (Account, error) {
	a, err := c.Account(ctx)
	if err != nil {
		return Account{}, err
	}
	if !a.Relay || a.RelayHostname == "" {
		return Account{}, errNoRelay
	}
	return a, nil
}

// RelayCertificate asks Code Factory Cloud for the relay hostname's certificate, sending csrPEM, a certificate request
// made from the Mac's own key: never the key. It returns the certificate chain, PEM, as Code Factory Cloud answered
// it; the caller checks it (relay.CheckCertificate) before it uses it.
func (c *Client) RelayCertificate(ctx context.Context, csrPEM []byte) ([]byte, error) {
	tok, err := c.token()
	if err != nil {
		return nil, err
	}
	var out struct {
		Certificate string `json:"certificate"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/v1/relay/certificate", tok, map[string]string{"csr": string(csrPEM)}, &out); err != nil {
		return nil, err
	}
	if out.Certificate == "" {
		return nil, fmt.Errorf("Code Factory Cloud answered no relay certificate")
	}
	return []byte(out.Certificate), nil
}

// Tunnel is what the Mac dials the relay with: the relay's Address (host:port) and a short-lived Token, which it
// presents there until Expires.
type Tunnel struct {
	Address string
	Token   string
	Expires time.Time
}

// TunnelCredentials are the relay tunnel's credentials for this Mac.
func (c *Client) TunnelCredentials(ctx context.Context) (Tunnel, error) {
	tok, err := c.token()
	if err != nil {
		return Tunnel{}, err
	}
	var out struct {
		Address   string `json:"address"`
		Token     string `json:"token"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/v1/relay/tunnel", tok, struct{}{}, &out); err != nil {
		return Tunnel{}, err
	}
	if out.Address == "" || !tokenPattern.MatchString(out.Token) {
		return Tunnel{}, fmt.Errorf("Code Factory Cloud's tunnel credentials are missing the relay's address or a usable token")
	}
	expires := time.Duration(out.ExpiresIn) * time.Second
	if expires <= 0 {
		expires = 5 * time.Minute
	}
	return Tunnel{Address: out.Address, Token: out.Token, Expires: time.Now().Add(expires)}, nil
}

// Worker is a cloud worker as Code Factory Cloud answers it: its ID there, the name it was made with (its
// alias here), and how it is reached over SSH, once its State is WorkerReady.
type Worker struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Host  string `json:"host"`
	User  string `json:"user"`
	Port  int    `json:"port,omitempty"` // 0: 22
	State string `json:"state"`
	// HostKeys are its host's public SSH keys, when Code Factory Cloud names them, each as config.HostKey gives it.
	HostKeys []string `json:"hostKeys,omitempty"`
	// UsageCents is what it has used this month, in US cents.
	UsageCents int64 `json:"usageCents,omitempty"`
}

// A cloud worker's states.
const (
	WorkerCreating = "creating"
	WorkerReady    = "ready"
	WorkerFailed   = "failed"
)

// sshWord is a host or user that goes in an ssh config file as itself: no spaces, quotes or line breaks.
var sshWord = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)

// ErrHostKey is that Code Factory Cloud named a host key for a cloud worker that isn't one.
var ErrHostKey = errors.New("Code Factory Cloud's answer names no usable host key")

// check refuses a worker whose ID, host, user or port can't be used as is, or that names a host key that isn't one: left
// out, its host would go unchecked. It puts the host keys in config.HostKey's form.
func (w *Worker) check() error {
	if w.ID == "" || strings.ContainsAny(w.ID, "/?#% \t\r\n") || !sshWord.MatchString(w.Host) || !sshWord.MatchString(w.User) ||
		w.Port < 0 || w.Port > 65535 {
		return fmt.Errorf("Code Factory Cloud's answer names no usable cloud worker (id %q, host %q, user %q, port %d)", w.ID, w.Host, w.User, w.Port)
	}
	for i, k := range w.HostKeys {
		key, err := config.HostKey(k)
		if err != nil {
			return fmt.Errorf("%w for cloud worker %q: %w", ErrHostKey, w.ID, err)
		}
		w.HostKeys[i] = key
	}
	return nil
}

// CreateWorker asks Code Factory Cloud for a cloud worker named name, sending publicKey, the public half of this
// Mac's cloud-worker key (one authorized_keys line): never the key. It doesn't let the Mac in: SSHToken does. It answers as soon as the worker is made, often
// still WorkerCreating; Worker says when it is ready. CodeWorkersNotIncluded and CodeWorkerLimit refuse it.
func (c *Client) CreateWorker(ctx context.Context, name, publicKey string) (Worker, error) {
	tok, err := c.token()
	if err != nil {
		return Worker{}, err
	}
	var w Worker
	if err := c.call(ctx, http.MethodPost, "/api/v1/workers", tok, map[string]string{"name": name, "publicKey": publicKey}, &w); err != nil {
		return Worker{}, err
	}
	if err := w.check(); err != nil {
		// Made there but not usable here: deleted, so the operator isn't billed for a worker the Mac never keeps.
		if w.ID != "" {
			if derr := c.DeleteWorker(context.WithoutCancel(ctx), w.ID); derr != nil {
				err = errors.Join(err, fmt.Errorf("deleting it at Code Factory Cloud: %w", derr))
			}
		}
		return Worker{}, err
	}
	return w, nil
}

// Worker is the cloud worker with this ID; CodeNotFound when Code Factory Cloud has none.
func (c *Client) Worker(ctx context.Context, id string) (Worker, error) {
	tok, err := c.token()
	if err != nil {
		return Worker{}, err
	}
	var w Worker
	if err := c.call(ctx, http.MethodGet, "/api/v1/workers/"+url.PathEscape(id), tok, nil, &w); err != nil {
		return Worker{}, err
	}
	err = w.check()
	return w, err
}

// Workers are the account's cloud workers.
func (c *Client) Workers(ctx context.Context) ([]Worker, error) {
	tok, err := c.token()
	if err != nil {
		return nil, err
	}
	return c.workersOf(ctx, tok)
}

// workersOf is Workers with the token tok.
func (c *Client) workersOf(ctx context.Context, tok string) ([]Worker, error) {
	var out struct {
		Workers []Worker `json:"workers"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/v1/workers", tok, nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Workers {
		if err := out.Workers[i].check(); err != nil {
			return nil, err
		}
	}
	return out.Workers, nil
}

// DeleteWorker deletes the cloud worker with this ID, the Sprite and its disk. One Code Factory Cloud no longer has
// counts as deleted.
func (c *Client) DeleteWorker(ctx context.Context, id string) error {
	tok, err := c.token()
	if err != nil {
		return err
	}
	err = c.call(ctx, http.MethodDelete, "/api/v1/workers/"+url.PathEscape(id), tok, nil, nil)
	if Is(err, CodeNotFound) {
		return nil
	}
	return err
}

// SignOut revokes this Mac's token at Code Factory Cloud and removes its file. Signed out already, it does nothing.
// The file goes even when the revoke fails, which the error then says.
func (c *Client) SignOut(ctx context.Context) error {
	tok, err := c.token()
	if err != nil {
		return nil
	}
	revoke := c.call(ctx, http.MethodPost, "/api/v1/sign-out", tok, struct{}{}, nil)
	if err := c.removeToken(); err != nil {
		return err
	}
	if revoke != nil && !Is(revoke, CodeSignedOut) {
		return fmt.Errorf("signed out on this Mac, but Code Factory Cloud couldn't be told, so the token may still work until it expires: %w", revoke)
	}
	return nil
}

// call sends body (nil: none) to path, with tok as the bearer token unless "", and decodes a 2xx answer into out
// (nil: ignored). Any other answer is the contract's Error, or an error saying what came back.
func (c *Client) call(ctx context.Context, method, path, tok string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Address, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("Code Factory Cloud didn't answer: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("Code Factory Cloud's answer: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error Error `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error.Code != "" {
			if e.Error.Message == "" {
				e.Error.Message = "Code Factory Cloud answered " + e.Error.Code
			}
			return &e.Error
		}
		// A 401 without the contract's error (a proxy's or captive portal's page) is no word on the token: only the
		// signed_out code says it is dead.
		return fmt.Errorf("Code Factory Cloud answered %s", resp.Status)
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("Code Factory Cloud's answer isn't JSON: %w", err)
	}
	return nil
}

// A token is printable ASCII, no spaces: it goes in a header and a file of one line.
var tokenPattern = regexp.MustCompile(`^[\x21-\x7e]{16,512}$`)

func (c *Client) path() string { return filepath.Join(c.Dir, TokenFile) }

// token is the saved token; errSignedOut when there is none.
func (c *Client) token() (string, error) {
	b, err := os.ReadFile(c.path())
	if err != nil {
		return "", errSignedOut
	}
	t := strings.TrimSpace(string(b))
	if !tokenPattern.MatchString(t) {
		return "", errSignedOut
	}
	return t, nil
}

// saveToken writes tok to TokenFile, readable by the owner only: to a temporary file, then renamed, so a reader sees
// the old token or the new one, never part of one.
func (c *Client) saveToken(tok string) error {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.Dir, "."+TokenFile+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(tok + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), c.path())
}

func (c *Client) removeToken() error {
	if err := os.Remove(c.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
