package grant_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/grant"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// granted is a job's grant file on a "worker" (a folder of the test's own), for a grant from a fake Code Factory
// Cloud for acme/widgets.
func granted(t *testing.T) (*testharness.Cloud, string) {
	t.Helper()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.InstallApp("acme/widgets")
	fake.SignInAfter(0)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	ctx := context.Background()
	s, err := c.StartSignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.FinishSignIn(ctx, s); err != nil {
		t.Fatal(err)
	}
	w, err := c.CreateWorker(ctx, "forge", "ssh-ed25519 AAAA test")
	if err != nil {
		t.Fatal(err)
	}
	g, err := c.JobGrant(ctx, w.ID, "acme/widgets", "job1")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "job1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, grant.FileName)
	b, err := grant.File{Address: g.ExchangeAddress, Grant: g.Secret, Repo: "acme/widgets"}.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return fake, file
}

// The shim's token: from the token exchange the first time, then from its cache while it has 10 minutes or
// more left; with the clock moved on to under that, a new one, straight from Code Factory Cloud, with no Mac.
// Once the grant lapses, the next exchange fails with the reason.
func TestTheShimGetsANewTokenAsItsTokenNearsItsExpiry(t *testing.T) {
	t.Parallel()
	fake, file := granted(t)
	ctx := context.Background()
	first, err := grant.Token(ctx, file, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	if repo, ok := fake.GitHubToken(first); !ok || repo != "acme/widgets" {
		t.Fatalf("the token works for %q (%t)", repo, ok)
	}
	if fi, err := os.Stat(filepath.Join(filepath.Dir(file), grant.CacheName)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the token's cache: %v %v", fi, err)
	}
	fake.Advance(45 * time.Minute)
	again, err := grant.Token(ctx, file, fake.Now())
	if err != nil || again != first || len(fake.MintedTokens()) != 1 {
		t.Errorf("with 15 minutes left: %q %v, minted %d", again, err, len(fake.MintedTokens()))
	}
	fake.Advance(6 * time.Minute)
	second, err := grant.Token(ctx, file, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	if second == first || len(fake.MintedTokens()) != 2 {
		t.Errorf("with 9 minutes left: %q, minted %d", second, len(fake.MintedTokens()))
	}
	fake.Advance(2 * time.Hour)
	if _, ok := fake.GitHubToken(second); ok {
		t.Fatal("the second token outlived its expiry")
	}
	third, err := grant.Token(ctx, file, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.GitHubToken(third); !ok {
		t.Error("past the expiry, the shim's token doesn't work")
	}

	fake.LapseGrants()
	fake.Advance(2 * time.Hour)
	_, err = grant.Token(ctx, file, fake.Now())
	if err == nil || !strings.Contains(err.Error(), "revoked or has lapsed") {
		t.Errorf("a lapsed grant: %v", err)
	}
}

// The git credential helper gives git a token for github.com, and nothing for any other host; erase drops the cached
// token, as git asks once a token is turned down, so the next get exchanges again.
func TestTheGitCredentialHelperGivesGitHubATokenFromTheGrant(t *testing.T) {
	t.Parallel()
	fake, file := granted(t)
	var out, errw bytes.Buffer
	if code := grant.Credential(file, "get", strings.NewReader("protocol=https\nhost=github.com\npath=acme/widgets.git\n\n"), &out, &errw, fake.Now); code != 0 {
		t.Fatalf("get: %d %s", code, errw.String())
	}
	toks := fake.MintedTokens()
	if len(toks) != 1 || out.String() != "username=x-access-token\npassword="+toks[0]+"\n" {
		t.Errorf("get said %q", out.String())
	}
	out.Reset()
	if code := grant.Credential(file, "get", strings.NewReader("protocol=https\nhost=example.com\n\n"), &out, &errw, fake.Now); code != 0 || out.Len() != 0 {
		t.Errorf("another host: %d %q", code, out.String())
	}
	if code := grant.Credential(file, "erase", strings.NewReader("protocol=https\nhost=github.com\n\n"), &out, &errw, fake.Now); code != 0 {
		t.Errorf("erase: %d", code)
	}
	out.Reset()
	if code := grant.Credential(file, "get", strings.NewReader("protocol=https\nhost=github.com\n\n"), &out, &errw, fake.Now); code != 0 {
		t.Fatal(code)
	}
	if toks := fake.MintedTokens(); len(toks) != 2 || !strings.Contains(out.String(), toks[1]) {
		t.Errorf("after erase: %q, minted %d", out.String(), len(toks))
	}

	fake.LapseGrants()
	if code := grant.Credential(file, "erase", strings.NewReader("protocol=https\nhost=github.com\n\n"), &out, &errw, fake.Now); code != 0 {
		t.Fatal(code)
	}
	out.Reset()
	errw.Reset()
	grant.Credential(file, "get", strings.NewReader("protocol=https\nhost=github.com\n\n"), &out, &errw, fake.Now)
	if strings.Contains(out.String(), "password=") || !strings.Contains(out.String(), "quit=1") || !strings.Contains(errw.String(), "revoked or has lapsed") {
		t.Errorf("a lapsed grant: out %q, err %q", out.String(), errw.String())
	}
}

// code-factory git-credential with no grant (CODE_FACTORY_GRANT empty, as outside a job on a cloud worker) answers
// nothing at all: no token, no quit, and no file read from the current folder, so git asks its next helper.
func TestTheGitCredentialHelperAnswersNothingWithoutAGrant(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A grant file in the current folder, under the names an empty path could reach, must be left alone.
	for _, name := range []string{grant.FileName, "token.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"get", "erase", "store"} {
		cmd := exec.Command(testharness.Binary(t), "git-credential", op)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), grant.Env+"=")
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\npath=acme/widgets.git\n\n")
		var out, errw bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errw
		if err := cmd.Run(); err != nil || out.Len() != 0 || errw.Len() != 0 {
			t.Errorf("%s with no grant: %v, said %q, %q", op, err, out.String(), errw.String())
		}
	}
	for _, name := range []string{grant.FileName, "token.json"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != "{}" {
			t.Errorf("%s in the current folder: %q %v", name, b, err)
		}
	}
}
