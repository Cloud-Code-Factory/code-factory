package cloud_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A job grant: the Mac asks for one for a cloud worker, a job and its repo; the worker exchanges it, with no
// Code Factory Cloud token, for a GitHub token for that repo and its expiry. Once revoked, the exchange fails with the
// reason, and the tokens minted from it no longer work.
func TestAJobGrantIsExchangedForGitHubTokensUntilRevoked(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.InstallApp("acme/widgets")
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	ctx := context.Background()
	if _, err := c.JobGrant(ctx, "cw_x", "acme/widgets", "job1"); !cloud.Is(err, cloud.CodeSignedOut) {
		t.Errorf("signed out: %v", err)
	}
	fake.SignInAfter(0)
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	w, err := c.CreateWorker(ctx, "forge", "ssh-ed25519 AAAA test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.JobGrant(ctx, w.ID, "acme/gadgets", "job0"); !cloud.Is(err, cloud.CodeAppNotInstalled) {
		t.Errorf("a repo without the App: %v", err)
	}
	jg, err := c.JobGrant(ctx, w.ID, "acme/widgets", "job1")
	if err != nil {
		t.Fatal(err)
	}
	g := jg.Secret
	if jg.ExchangeAddress != fake.URL {
		t.Errorf("exchanged at %q", jg.ExchangeAddress)
	}
	if g == "" || strings.ContainsAny(g, " \r\n") {
		t.Fatalf("grant %q", g)
	}
	tok, err := cloud.Exchange(ctx, nil, fake.URL, g)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Token == "" || !tok.Expires.After(fake.Now().Add(30*time.Minute)) {
		t.Errorf("token %+v", tok)
	}
	if repo, ok := fake.GitHubToken(tok.Token); !ok || repo != "acme/widgets" {
		t.Errorf("the token is for %q (%t)", repo, ok)
	}
	if _, err := cloud.Exchange(ctx, nil, fake.URL, "not-a-grant-at-all"); !cloud.Is(err, cloud.CodeGrantLapsed) {
		t.Errorf("an unknown grant: %v", err)
	}

	if err := c.RevokeJobGrant(ctx, w.ID, "job1"); err != nil {
		t.Fatal(err)
	}
	if got := fake.Grants(); len(got) != 1 || !got[0].Revoked || got[0].Job != "job1" || got[0].Repo != "acme/widgets" || got[0].Worker != "forge" {
		t.Errorf("the fake's grants %+v", got)
	}
	_, err = cloud.Exchange(ctx, nil, fake.URL, g)
	if !cloud.Is(err, cloud.CodeGrantLapsed) || !strings.Contains(err.Error(), "revoked") {
		t.Errorf("a revoked grant: %v", err)
	}
	if _, ok := fake.GitHubToken(tok.Token); ok {
		t.Error("a token from a revoked grant still works")
	}
	if err := c.RevokeJobGrant(ctx, w.ID, "job1"); err != nil {
		t.Errorf("revoked again: %v", err)
	}
	for _, r := range fake.Requests() {
		if strings.Contains(r.Path, g) || strings.Contains(r.Body, g) {
			t.Errorf("the grant went in %s %s", r.Method, r.Path)
		}
	}
}

// A grant's exchange address carries the grant, a secret: from a Code Factory Cloud reached over https, an http one
// is refused, and so is one with no host. Only a client whose own address is http to this machine (a test's fake)
// accepts an http one.
func TestAJobGrantIsExchangedOnlyOverHTTPS(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		at string
		ok bool
	}{
		{"http://cloud.example.net", false},
		{"http://127.0.0.1:9", false},
		{"ftp://cloud.example.net", false},
		{"https://", false},
		{"https://grants.example.net", true},
		{"", true},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"grant": "grant-0123456789abcdef", "exchangeAddress": tc.at})
		}))
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, cloud.TokenFile), []byte("token-0123456789abcdef\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		c := &cloud.Client{Address: srv.URL, Dir: dir, HTTP: srv.Client()}
		jg, err := c.JobGrant(context.Background(), "cw_x", "acme/widgets", "job1")
		srv.Close()
		if (err == nil) != tc.ok {
			t.Errorf("exchange address %q: %+v, %v", tc.at, jg, err)
		}
	}
}
