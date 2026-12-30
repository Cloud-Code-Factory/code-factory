package cloud

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// A job's GitHub access on a cloud worker (ADR 0013):
//
//	POST   /api/v1/workers/{id}/grants        {repo, job} → {grant, exchangeAddress}: a secret that can only be
//	                                           exchanged for GitHub tokens for that repo alone, for that job, and
//	                                           the address the worker exchanges it at ("": Code Factory Cloud's own)
//	DELETE /api/v1/workers/{id}/grants/{job}  → 204: the job's grant revoked (it also lapses after a fixed maximum life)
//	POST   /api/v1/grants/exchange            with the grant as the bearer token, not the Code Factory Cloud token
//	                                           → {token, expiresAt (RFC 3339)}: a GitHub user access token from the
//	                                           Code Factory GitHub App, minted from the operator's refresh token
//	                                           and narrowed to the grant's repo: it reaches no other
//
// The worker makes the exchange itself (internal/grant), so a job's access lasts as long as it does, with no call back
// to the Mac. A grant revoked or lapsed answers CodeGrantLapsed; a repo without the App, CodeAppNotInstalled.

// The grants' error codes.
const (
	CodeAppNotInstalled = "app_not_installed"
	CodeGrantLapsed     = "grant_lapsed"
)

// grantPattern is a grant or a GitHub token: printable ASCII with no spaces, which goes in a header and a file.
var grantPattern = regexp.MustCompile(`^[\x21-\x7e]{16,1000}$`)

// JobGrant is a job's grant: the secret, and the address the worker exchanges it at.
type JobGrant struct {
	Secret          string
	ExchangeAddress string
}

// JobGrant asks Code Factory Cloud for a grant for job (its ID), on the cloud worker with this ID, for repo
// (owner/name). The grant is a secret: it goes onto the worker over stdin, and never into a log or a command line.
func (c *Client) JobGrant(ctx context.Context, workerID, repo, job string) (JobGrant, error) {
	tok, err := c.token()
	if err != nil {
		return JobGrant{}, err
	}
	var out struct {
		Grant           string `json:"grant"`
		ExchangeAddress string `json:"exchangeAddress"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/v1/workers/"+url.PathEscape(workerID)+"/grants", tok,
		map[string]string{"repo": repo, "job": job}, &out); err != nil {
		return JobGrant{}, err
	}
	if !grantPattern.MatchString(out.Grant) {
		return JobGrant{}, fmt.Errorf("Code Factory Cloud answered no usable grant")
	}
	g := JobGrant{Secret: out.Grant, ExchangeAddress: out.ExchangeAddress}
	if g.ExchangeAddress == "" {
		g.ExchangeAddress = c.Address
	}
	if !c.exchangeable(g.ExchangeAddress) {
		return JobGrant{}, fmt.Errorf("Code Factory Cloud answered no usable address to exchange the grant at")
	}
	return g, nil
}

// exchangeable is whether a grant may be sent to addr: an https address, as Code Factory Cloud's own must be. http only
// when this client's own address is http to this machine (config.CheckCloudAddress allows that for a test's fake), so
// the fake can hand a worker container an http address of its own; a Code Factory Cloud reached over https never can.
func (c *Client) exchangeable(addr string) bool {
	u, err := url.Parse(addr)
	if err != nil || u.Hostname() == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		base, err := url.Parse(c.Address)
		return err == nil && base.Scheme == "http" && config.CheckCloudAddress(c.Address) == nil
	}
	return false
}

// RevokeJobGrant revokes job's grant on the cloud worker with this ID. One already gone counts as revoked.
func (c *Client) RevokeJobGrant(ctx context.Context, workerID, job string) error {
	tok, err := c.token()
	if err != nil {
		return err
	}
	err = c.call(ctx, http.MethodDelete, "/api/v1/workers/"+url.PathEscape(workerID)+"/grants/"+url.PathEscape(job), tok, nil, nil)
	if Is(err, CodeNotFound) {
		return nil
	}
	return err
}

// GitHubToken is a GitHub user access token a grant was exchanged for, and when it expires.
type GitHubToken struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expiresAt"`
}

// Exchange exchanges grant at Code Factory Cloud's address for a GitHub token, as a job's worker does: hc makes the
// request (nil: one with a 30 s timeout).
func Exchange(ctx context.Context, hc *http.Client, address, grant string) (GitHubToken, error) {
	if !grantPattern.MatchString(grant) {
		return GitHubToken{}, &Error{Code: CodeGrantLapsed, Message: "This job's grant isn't one Code Factory Cloud gave."}
	}
	c := &Client{Address: address, HTTP: hc}
	var out GitHubToken
	if err := c.call(ctx, http.MethodPost, "/api/v1/grants/exchange", grant, struct{}{}, &out); err != nil {
		return GitHubToken{}, err
	}
	if !grantPattern.MatchString(out.Token) || out.Expires.IsZero() {
		return GitHubToken{}, fmt.Errorf("Code Factory Cloud answered no usable GitHub token")
	}
	return out, nil
}
