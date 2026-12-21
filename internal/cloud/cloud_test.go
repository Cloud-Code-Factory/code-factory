package cloud_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

var alice = testharness.CloudAccount{Login: "alice", ID: 1234, Relay: true, RelayHostname: "alice.relay.example"}

func signIn(t *testing.T, c *cloud.Client) (cloud.Account, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := c.StartSignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserCode != "WDJB-MJHT" || s.VerificationURI != "https://github.com/login/device" {
		t.Errorf("sign-in %+v", s)
	}
	return c.FinishSignIn(ctx, s)
}

// The device flow: pending, then signed in, with the account; the token is an owner-only file, and Account reads the
// account with it.
func TestSignIn(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	dir := t.TempDir()
	c := &cloud.Client{Address: fake.URL, Dir: dir}
	if c.SignedIn() {
		t.Fatal("signed in before signing in")
	}
	a, err := signIn(t, c)
	if err != nil {
		t.Fatal(err)
	}
	want := cloud.Account{Login: "alice", ID: 1234, Relay: true, RelayHostname: "alice.relay.example",
		App: cloud.GitHubApp{InstallURL: testharness.CloudAppInstallURL}}
	if !reflect.DeepEqual(a, want) {
		t.Errorf("account %+v", a)
	}
	fi, err := os.Stat(filepath.Join(dir, cloud.TokenFile))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v", fi.Mode())
	}
	if !c.SignedIn() {
		t.Error("not signed in after signing in")
	}
	got, err := c.Account(context.Background())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("account %+v, %v", got, err)
	}
	if c.AccountPage() != fake.URL+"/account" {
		t.Errorf("account page %q", c.AccountPage())
	}
	var pending int
	for _, r := range fake.Requests() {
		if r.Path == "/api/v1/sign-in/finish" {
			pending++
		}
	}
	if pending != 2 {
		t.Errorf("%d polls, want a pending one and the last", pending)
	}
}

// Denied and expired sign-ins say so, and leave no token.
func TestSignInDeniedOrExpired(t *testing.T) {
	t.Parallel()
	for code, knob := range map[string]func(*testharness.Cloud){
		cloud.CodeDenied:  (*testharness.Cloud).DenySignIn,
		cloud.CodeExpired: (*testharness.Cloud).ExpireSignIn,
	} {
		fake := testharness.StartCloud(t, alice)
		knob(fake)
		dir := t.TempDir()
		c := &cloud.Client{Address: fake.URL, Dir: dir}
		_, err := signIn(t, c)
		if !cloud.Is(err, code) {
			t.Errorf("%s: %v", code, err)
		}
		if c.SignedIn() {
			t.Errorf("%s: signed in", code)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s: left %v", code, entries)
		}
	}
}

// Sign out revokes the token at Code Factory Cloud and removes the file.
func TestSignOut(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	fake.SignInAfter(0)
	dir := t.TempDir()
	c := &cloud.Client{Address: fake.URL, Dir: dir}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	if err := c.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if live := fake.LiveTokens(); len(live) != 0 {
		t.Errorf("live tokens %v", live)
	}
	if _, err := os.Stat(filepath.Join(dir, cloud.TokenFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("token file: %v", err)
	}
	if _, err := c.Account(context.Background()); !cloud.Is(err, cloud.CodeSignedOut) {
		t.Errorf("account after sign out: %v", err)
	}
}

// With no token, the client makes no request.
func TestNoTokenNoRequest(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	if _, err := c.Account(context.Background()); !cloud.Is(err, cloud.CodeSignedOut) {
		t.Errorf("account: %v", err)
	}
	if err := c.SignOut(context.Background()); err != nil {
		t.Errorf("sign out: %v", err)
	}
	if r := fake.Requests(); len(r) != 0 {
		t.Errorf("requests %+v", r)
	}
}

// A token revoked elsewhere (the account page, say) reads as signed out, and the dead token goes.
func TestRevokedTokenIsSignedOut(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	fake.SignInAfter(0)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	for _, tok := range fake.LiveTokens() {
		fake.Revoke(tok)
	}
	_, err := c.Account(context.Background())
	var e *cloud.Error
	if !errors.As(err, &e) || e.Code != cloud.CodeSignedOut || e.Message == "" {
		t.Errorf("account: %v", err)
	}
	if c.SignedIn() {
		t.Error("still signed in")
	}
}

// A 401 without the contract's signed_out code (a proxy or captive portal's page, say) is an ordinary error: the
// token stays, and the Mac stays signed in.
func TestBare401KeepsToken(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	fake.SignInAfter(0)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	fake.AnswerLikeAPortal()
	_, err := c.Account(context.Background())
	if err == nil || cloud.Is(err, cloud.CodeSignedOut) {
		t.Errorf("account: %v, want an ordinary error", err)
	}
	if !c.SignedIn() {
		t.Error("signed out by a 401 with no contract error")
	}
}

// A reader never sees part of a token: it is written to a temporary file and renamed.
func TestTokenWrittenWhole(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	fake.SignInAfter(0)
	dir := t.TempDir()
	c := &cloud.Client{Address: fake.URL, Dir: dir}
	stop, done := make(chan struct{}), make(chan struct{})
	seen := map[string]bool{}
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if b, err := os.ReadFile(filepath.Join(dir, cloud.TokenFile)); err == nil {
				seen[string(b)] = true
			}
		}
	}()
	for i := 0; i < 3; i++ {
		if _, err := signIn(t, c); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	<-done
	if len(seen) == 0 {
		t.Error("the reader never saw a token")
	}
	for s := range seen {
		if len(s) != len("cfc_")+40+1 {
			t.Errorf("a reader saw %q", s)
		}
	}
}

// The account says whether the Code Factory GitHub App is installed, on which repos, and where to install it.
// The fake's switch installs it on some repos; a repo is matched whatever its case, as GitHub matches it.
func TestAccountSaysWhereTheGitHubAppIsInstalled(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, alice)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	a, err := c.Account(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if a.App.Installed || a.App.InstalledOn("acme/widgets") || a.App.InstallURL != testharness.CloudAppInstallURL {
		t.Errorf("before installing: %+v", a.App)
	}
	fake.InstallApp("acme/widgets")
	if a, err = c.Account(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !a.App.Installed || !a.App.InstalledOn("Acme/Widgets") || a.App.InstalledOn("acme/gadgets") {
		t.Errorf("installed on acme/widgets: %+v", a.App)
	}
	fake.UninstallApp()
	if a, err = c.Account(context.Background()); err != nil || a.App.Installed || a.App.InstalledOn("acme/widgets") {
		t.Errorf("uninstalled: %+v %v", a.App, err)
	}
}

// An install address that isn't https is never offered as a link.
func TestAccountDropsAnInstallAddressThatIsntHTTPS(t *testing.T) {
	t.Parallel()
	acct := alice
	acct.App = testharness.CloudApp{InstallURL: "javascript:alert(1)"}
	fake := testharness.StartCloud(t, acct)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	a, err := c.Account(context.Background())
	if err != nil || a.App.InstallURL != "" {
		t.Errorf("install address %q, %v", a.App.InstallURL, err)
	}
}

// A cloud worker Code Factory Cloud made but answered unusably (a host no ssh can be pointed at) is refused, and
// deleted there, so the operator isn't billed for a worker the Mac never keeps.
func TestCreateWorkerDeletesAWorkerItCantUse(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.SignInAfter(0)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
		return testharness.CloudWorkerHost{Host: "bad host -oProxyCommand=x", User: name}, nil, nil
	})
	ctx := context.Background()
	if w, err := c.CreateWorker(ctx, "forge", "ssh-ed25519 AAAA test"); err == nil || !strings.Contains(err.Error(), "no usable cloud worker") {
		t.Fatalf("an unusable answer: %+v, %v", w, err)
	}
	if got := fake.CloudWorkers(); len(got) != 0 {
		t.Errorf("left at Code Factory Cloud: %+v", got)
	}
	deletes := 0
	for _, r := range fake.Requests() {
		if r.Method == "DELETE" && strings.HasPrefix(r.Path, "/api/v1/workers/") {
			deletes++
		}
	}
	if deletes != 1 {
		t.Errorf("%d deletes, want 1", deletes)
	}
}
