package testharness

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Job grants and the token exchange on the fake Code Factory Cloud. The fake mints GitHub tokens that the
// harness's fake gh accepts (ServeGitHub) only for the granted repo, until they expire by the fake's clock (Now,
// Advance) or their grant is revoked. A test can make every grant lapse (LapseGrants) and shorten the tokens' life
// (TokenLife).

// CloudGrant is a job grant the fake gave: the cloud worker it is for, by name, the job, its repo, and whether it was
// revoked.
type CloudGrant struct {
	Worker, Job, Repo string
	Revoked           bool
	secret            string
}

// fakeGitHubToken is a GitHub token the fake minted: the repo it works for, when it expires by the fake's clock, and
// the grant it was exchanged from.
type fakeGitHubToken struct {
	Repo    string    `json:"repo"`
	Expires time.Time `json:"expires"`
	grant   string
}

// GitHubTokensFile is the file in the fake gh's folder that says which tokens it accepts: written by the fake Code
// Factory Cloud (ServeGitHub), read by fakegithub when GH_TOKEN is set.
const GitHubTokensFile = "tokens.json"

// Now is the fake's clock: this machine's, moved on by Advance.
func (c *Cloud) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.clock)
}

// Advance moves the fake's clock on by d: tokens minted before may now have expired.
func (c *Cloud) Advance(d time.Duration) {
	c.mu.Lock()
	c.clock += d
	c.mu.Unlock()
	c.writeGitHubTokens()
}

// TokenLife sets how long the GitHub tokens the fake mints from now on last (default an hour).
func (c *Cloud) TokenLife(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokenLife = d
}

// LapseGrants makes every grant given so far lapse, as its maximum life running out does: their exchange fails, and
// their tokens stop working.
func (c *Cloud) LapseGrants() {
	c.mu.Lock()
	for _, g := range c.grants {
		g.Revoked = true
		c.dropTokens(g.secret)
	}
	c.lapsed = true
	c.mu.Unlock()
	c.writeGitHubTokens()
}

// RefuseGrants makes the fake refuse every grant from now on, saying why, or, with "", give them again.
func (c *Cloud) RefuseGrants(why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.noGrants = why
}

// Grants are the grants the fake gave, in order.
func (c *Cloud) Grants() []CloudGrant {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]CloudGrant, 0, len(c.grants))
	for _, g := range c.grants {
		v := *g
		v.secret = ""
		out = append(out, v)
	}
	return out
}

// GrantSecrets are the grants' secrets, in order: for a test to look for them where they mustn't be.
func (c *Cloud) GrantSecrets() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, g := range c.grants {
		out = append(out, g.secret)
	}
	return out
}

// MintedTokens are every GitHub token the fake minted, in order: for a test to look for them where they mustn't be.
func (c *Cloud) MintedTokens() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.minted...)
}

// GitHubToken says whether tok is a GitHub token the fake minted that still works, by its clock, and for which repo.
func (c *Cloud) GitHubToken(tok string) (repo string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.ghTokens[tok]
	if !ok || !time.Now().Add(c.clock).Before(t.Expires) {
		return "", false
	}
	return t.Repo, true
}

// ServeGitHub makes the fake gh of s accept the fake's GitHub tokens (GH_TOKEN) for their repos, and no others.
func (c *Cloud) ServeGitHub(s *Server) {
	c.mu.Lock()
	c.ghDirs = append(c.ghDirs, s.ghDir)
	c.mu.Unlock()
	c.writeGitHubTokens()
}

// ServeGitHubWith has write given the fake's GitHub tokens file (GitHubTokensFile's content) each time it changes,
// for a fake gh the test reaches some other way, such as a worker container's.
func (c *Cloud) ServeGitHubWith(write func([]byte) error) {
	c.mu.Lock()
	c.ghWriters = append(c.ghWriters, write)
	c.mu.Unlock()
	c.writeGitHubTokens()
}

// ListenForWorkers has the fake answer on every interface of this machine too, on a port of its own, which it
// returns, for a worker container to reach it at; its grants name exchangeHost and that port as where to exchange
// them (http://exchangeHost:port), such as host.docker.internal.
func (c *Cloud) ListenForWorkers(exchangeHost string) int {
	c.t.Helper()
	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		c.t.Fatal(err)
	}
	srv := &http.Server{Handler: c.srv.Config.Handler}
	go func() { _ = srv.Serve(l) }()
	c.t.Cleanup(func() { _ = srv.Close() })
	port := l.Addr().(*net.TCPAddr).Port
	c.mu.Lock()
	c.exchangeAt = fmt.Sprintf("http://%s:%d", exchangeHost, port)
	c.mu.Unlock()
	return port
}

// writeGitHubTokens writes the live tokens and the fake's clock to each fake gh's GitHubTokensFile.
func (c *Cloud) writeGitHubTokens() {
	c.mu.Lock()
	b, err := json.Marshal(map[string]any{"now": time.Now().Add(c.clock), "tokens": c.ghTokens})
	dirs := append([]string(nil), c.ghDirs...)
	writers := append([]func([]byte) error(nil), c.ghWriters...)
	c.mu.Unlock()
	if err != nil {
		c.t.Error(err)
		return
	}
	for _, w := range writers {
		if err := w(b); err != nil {
			c.t.Errorf("the fake's GitHub tokens: %v", err)
		}
	}
	for _, d := range dirs {
		f := filepath.Join(d, GitHubTokensFile)
		if err := os.WriteFile(f+".tmp", b, 0o600); err != nil {
			c.t.Error(err)
			continue
		}
		if err := os.Rename(f+".tmp", f); err != nil {
			c.t.Error(err)
		}
	}
}

// dropTokens forgets the tokens minted from grant; c.mu is held.
func (c *Cloud) dropTokens(grant string) {
	for k, t := range c.ghTokens {
		if t.grant == grant {
			delete(c.ghTokens, k)
		}
	}
}

func (c *Cloud) jobGrant(w http.ResponseWriter, r *http.Request, _ string) {
	var req struct {
		Repo string `json:"repo"`
		Job  string `json:"job"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Repo == "" || req.Job == "" {
		cloudError(w, http.StatusBadRequest, "bad_request", "a grant needs a repo and a job")
		return
	}
	a := c.accountNow()
	c.mu.Lock()
	defer c.mu.Unlock()
	var cw *CloudWorker
	for _, x := range c.workers {
		if x.ID == r.PathValue("id") {
			cw = x
		}
	}
	switch {
	case cw == nil:
		cloudError(w, http.StatusNotFound, "not_found", "No cloud worker has that ID.")
		return
	case !appOn(a.App, req.Repo):
		cloudError(w, http.StatusForbidden, "app_not_installed", "The Code Factory GitHub App isn't installed on "+req.Repo+": install it from Settings.")
		return
	case c.noGrants != "":
		cloudError(w, http.StatusServiceUnavailable, "unavailable", c.noGrants)
		return
	}
	g := &CloudGrant{Worker: cw.Name, Job: req.Job, Repo: req.Repo, secret: "cfg_" + randomHex(24), Revoked: c.lapsed}
	c.grants = append(c.grants, g)
	cloudJSON(w, http.StatusOK, map[string]string{"grant": g.secret, "exchangeAddress": c.exchangeAt})
}

func appOn(app CloudApp, repo string) bool {
	if !app.Installed {
		return false
	}
	for _, r := range app.Repos {
		if strings.EqualFold(r, repo) {
			return true
		}
	}
	return false
}

func (c *Cloud) revokeJobGrant(w http.ResponseWriter, r *http.Request, _ string) {
	c.mu.Lock()
	var name string
	for _, x := range c.workers {
		if x.ID == r.PathValue("id") {
			name = x.Name
		}
	}
	found := false
	for _, g := range c.grants {
		if g.Worker == name && g.Job == r.PathValue("job") {
			g.Revoked, found = true, true
			c.dropTokens(g.secret)
		}
	}
	c.mu.Unlock()
	if !found {
		cloudError(w, http.StatusNotFound, "not_found", "That job has no grant.")
		return
	}
	c.writeGitHubTokens()
	w.WriteHeader(http.StatusNoContent)
}

// exchange is the token exchange: the worker's grant, as the bearer token, for a GitHub token for its repo.
func (c *Cloud) exchange(w http.ResponseWriter, r *http.Request) {
	secret := bearer(r)
	a := c.accountNow()
	c.mu.Lock()
	var g *CloudGrant
	for _, x := range c.grants {
		if x.secret == secret {
			g = x
		}
	}
	switch {
	case g == nil:
		c.mu.Unlock()
		cloudError(w, http.StatusUnauthorized, "grant_lapsed", "This job's grant isn't one Code Factory Cloud gave.")
		return
	case g.Revoked:
		c.mu.Unlock()
		cloudError(w, http.StatusUnauthorized, "grant_lapsed", "This job's grant was revoked or has lapsed: the job has ended, or ran past its longest life.")
		return
	case !appOn(a.App, g.Repo):
		c.mu.Unlock()
		cloudError(w, http.StatusForbidden, "app_not_installed", "The Code Factory GitHub App isn't installed on "+g.Repo+" any more: install it from Settings.")
		return
	}
	life := c.tokenLife
	if life == 0 {
		life = time.Hour
	}
	tok := "ghu_" + randomHex(18)
	t := &fakeGitHubToken{Repo: g.Repo, Expires: time.Now().Add(c.clock + life).UTC().Truncate(time.Second), grant: secret}
	if c.ghTokens == nil {
		c.ghTokens = map[string]*fakeGitHubToken{}
	}
	c.ghTokens[tok] = t
	c.minted = append(c.minted, tok)
	c.mu.Unlock()
	c.writeGitHubTokens()
	cloudJSON(w, http.StatusOK, map[string]any{"token": tok, "expiresAt": t.Expires})
}
