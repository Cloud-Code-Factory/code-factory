package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
)

// signIn is gh's sign-in on the Mac: its token, and the address of the API that takes it. The token is a secret, kept in
// memory only (ADR 0021): it goes in the Authorization header of a request to that address, and nowhere else.
type signIn struct {
	api    string // such as https://api.github.com
	token  string
	socket string // the Unix socket gh reaches GitHub through (its http_unix_socket setting), or ""
}

// String leaves the token out, should a signIn ever be printed or logged.
func (s signIn) String() string { return "gh's sign-in for " + s.api }

// GoString is String, for %#v.
func (s signIn) GoString() string { return s.String() }

// rootCall is the gh call that says which GitHub gh uses: the one its config or GH_HOST gives, as for any gh api call.
const rootCall = "/"

// readSignIn asks gh for its sign-in. gh may renew a token that expires as it is asked, so nothing cuts that short
// but lookupTimeout.
func readSignIn(ctx context.Context) (signIn, error) {
	out, err := runGh(ctx, "api", rootCall)
	if err != nil {
		return signIn{}, err
	}
	var root struct {
		User string `json:"current_user_url"`
	}
	if err := json.Unmarshal(out, &root); err != nil {
		return signIn{}, fmt.Errorf("gh api /: %w", err)
	}
	api, ok := strings.CutSuffix(root.User, "/user")
	if !ok || !safeAddress(api) {
		return signIn{}, fmt.Errorf("gh api /: GitHub's answer gives no address to read it at: %q", root.User)
	}
	token, err := ghToken(ctx)
	if err != nil {
		return signIn{}, err
	}
	return signIn{api: api, token: token, socket: unixSocket(ctx)}, nil
}

// ghToken is the token gh is signed in with now.
func ghToken(ctx context.Context) (string, error) {
	out, err := runGh(ctx, "auth", "token")
	if err != nil {
		// gh auth token has no exit code of its own for this.
		if e, ok := errors.AsType[*callError](err); ok &&
			(strings.Contains(e.says, "no oauth token") || strings.Contains(e.says, "has expired")) {
			e.signedOut, e.refused = true, true
		}
		return "", err
	}
	token := strings.TrimSpace(string(out))
	if token == "" || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", errors.New("gh auth token: gh's answer isn't a token")
	}
	return token, nil
}

// unixSocket is gh's http_unix_socket setting, "" without one: a gh that can't say has none.
func unixSocket(ctx context.Context) string {
	out, err := runGh(ctx, "config", "get", "http_unix_socket")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// safeAddress says whether the token may be sent to api: over HTTPS, or to this machine itself, as the tests' GitHub is.
func safeAddress(api string) bool {
	u, err := url.Parse(api)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()
}

func warnSignIn(err error, lastUsed bool) {
	if lastUsed { // without one, the reads that need it say so themselves
		slog.Warn("reading gh's sign-in; the last one known is used", "error", err)
	}
}

// login is who a sign-in is.
type login struct {
	name string
	by   signIn
}

func warnLogin(err error, lastUsed bool) {
	slog.Warn("reading gh's login, which says which issues are yours", "lastKnownUsed", lastUsed, "error", err)
}

// Login is the login gh is signed in as on the Mac, as remembered. It is looked up when none is known, an hour after the
// last lookup, after Refresh, after GitHub refused gh's sign-in, and when gh has another token than it was read with. When
// that fails for a reason other than the sign-in, it is the last login known for that token, and an error only with none. While
// GitHub limits requests it is a RateLimit, as any read is.
func Login(ctx context.Context) (string, error) { return mac.whoami(ctx) }

// LoginOfGh is the login that gh makes a change as now, which the one in memory may not be: gh is asked again. While GitHub
// limits requests it is the last one known, if gh still has the token that was read with; that asks GitHub nothing.
func LoginOfGh(ctx context.Context) (string, error) {
	Refresh()
	return mac.loginOfGh(ctx, ghToken)
}

func (c *client) loginOfGh(ctx context.Context, token func(context.Context) (string, error)) (string, error) {
	name, err := c.whoami(ctx)
	if !IsRateLimit(err) {
		return name, err
	}
	last := c.login.known()
	if last.name == "" {
		return "", err
	}
	if now, tokenErr := token(ctx); tokenErr != nil || now != last.by.token {
		return "", err
	}
	return last.name, nil
}

func (c *client) whoami(ctx context.Context) (string, error) {
	if _, err := c.limit.try(); err != nil {
		return "", err
	}
	s, err := c.signIn.get(ctx)
	if IsRateLimit(err) {
		return "", err
	}
	if err != nil {
		err = named(err, "api user")
		if ctx.Err() == nil {
			c.login.lost(err)
		}
		return "", err
	}
	c.login.keepIf(func(l login) bool { return l.by == s })
	l, err := c.login.get(ctx)
	return l.name, err
}

func (c *client) readLogin(ctx context.Context) (login, error) {
	u, s, err := get[struct {
		Login string `json:"login"`
	}](ctx, c, "user")
	if err != nil {
		return login{}, err
	}
	if u.Login == "" {
		return login{}, errors.New("gh api user: GitHub's answer names no login")
	}
	return login{u.Login, s}, nil
}

// Refresh has gh's sign-in and login looked up again by the next read: the console's Refresh, after which a change of
// sign-in in gh counts.
func Refresh() {
	mac.signIn.forgetLookup()
	mac.login.forgetLookup()
}
