package cloud_test

import (
	"context"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// usageRig is a Mac signed in to an account with the cloud worker forge, whose usage is read by a clock the test moves.
type usageRig struct {
	fake  *testharness.Cloud
	c     *cloud.Client
	id    string // forge's
	now   time.Time
	usage *cloud.Usage
}

func startUsage(t *testing.T, cents int64) *usageRig {
	t.Helper()
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1234, Workers: true, WorkerLimit: 2})
	fake.SignInAfter(0)
	r := &usageRig{fake: fake, c: &cloud.Client{Address: fake.URL, Dir: t.TempDir()}, now: time.Now()}
	r.usage = &cloud.Usage{Client: func() *cloud.Client { return r.c }, Now: func() time.Time { return r.now }}
	r.signIn(t)
	w, err := r.c.CreateWorker(context.Background(), "forge", "ssh-ed25519 AAAA code-factory")
	if err != nil {
		t.Fatal(err)
	}
	r.id = w.ID
	fake.SetWorkerUsage("forge", cents)
	return r
}

func (r *usageRig) signIn(t *testing.T) {
	t.Helper()
	if _, err := signIn(t, r.c); err != nil {
		t.Fatal(err)
	}
}

func (r *usageRig) read(t *testing.T) {
	t.Helper()
	if err := r.usage.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (r *usageRig) want(t *testing.T, when string, want map[string]int64) {
	t.Helper()
	if got := r.usage.Cents(); !maps.Equal(got, want) {
		t.Errorf("%s: %v, want %v", when, got, want)
	}
}

// Asking for the usage never reads it, and a worker that has used nothing is known to.
func TestUsageIsTheLastRead(t *testing.T) {
	r := startUsage(t, 0)
	before := len(r.fake.Requests())
	r.want(t, "before a read", nil)
	if n := len(r.fake.Requests()) - before; n != 0 {
		t.Errorf("asking made %d requests", n)
	}
	r.read(t)
	r.want(t, "after a read", map[string]int64{r.id: 0})
}

// A failed read keeps the last value, for an hour after it was read.
func TestUsageOutlivesAFailedReadForAnHour(t *testing.T) {
	r := startUsage(t, 1840)
	r.read(t)
	r.fake.GoDown()
	r.now = r.now.Add(time.Hour)
	if err := r.usage.Read(context.Background()); err == nil {
		t.Fatal("a read while Code Factory Cloud is down didn't fail")
	}
	r.want(t, "an hour on", map[string]int64{r.id: 1840})
	r.now = r.now.Add(time.Second)
	r.want(t, "over an hour on", nil)
}

// Signing out drops the values at once, and signing in again doesn't bring them back.
func TestUsageEndsWithTheSignIn(t *testing.T) {
	r := startUsage(t, 1840)
	r.read(t)
	if err := r.c.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.want(t, "signed out", nil)
	r.signIn(t)
	r.want(t, "signed in again", nil)
	r.read(t)
	r.want(t, "read again", map[string]int64{r.id: 1840})
	// Another sign-in, with no look in between, as the CLI in another process does it.
	r.signIn(t)
	r.want(t, "signed in over it", nil)
	r.read(t)
	for _, tok := range r.fake.LiveTokens() {
		r.fake.Revoke(tok)
	}
	_ = r.usage.Read(context.Background())
	r.want(t, "refused as signed out", nil)
}

// A read is due at the start, then five minutes after the last one, failed or not, and at once after a sign-in; never
// while signed out.
func TestWhenAUsageReadIsDue(t *testing.T) {
	r := startUsage(t, 1840)
	due := func(when string, want bool) {
		t.Helper()
		if got := r.usage.Due(); got != want {
			t.Errorf("%s: due %t, want %t", when, got, want)
		}
	}
	due("at the start", true)
	r.read(t)
	due("just read", false)
	r.now = r.now.Add(5 * time.Minute)
	due("five minutes on", true)
	r.fake.GoDown()
	_ = r.usage.Read(context.Background())
	due("just failed", false)
	r.now = r.now.Add(-time.Hour)
	due("once the clock was set back", true)
	if err := os.Remove(filepath.Join(r.c.Dir, cloud.TokenFile)); err != nil {
		t.Fatal(err)
	}
	due("signed out", false)
}

// A slow read that ends after a newer one doesn't replace what that one found.
func TestASlowUsageReadIsNotTheLastWord(t *testing.T) {
	r := startUsage(t, 1840)
	slow, release := make(chan struct{}), make(chan struct{})
	held := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		resp, err := http.DefaultTransport.RoundTrip(req) // answered with the usage as it is now
		close(slow)
		<-release
		return resp, err
	})}
	fast := r.c
	r.c = &cloud.Client{Address: fast.Address, Dir: fast.Dir, HTTP: held}
	done := make(chan error)
	go func() { done <- r.usage.Read(context.Background()) }()
	<-slow
	r.want(t, "with a read under way", nil) // and it doesn't wait for it
	r.c = fast
	r.fake.SetWorkerUsage("forge", 1900)
	r.read(t)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r.want(t, "after the slow read ended", map[string]int64{r.id: 1900})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A sign-in that couldn't be read for a moment has the usage read again at once, not usageEvery later; one still gone, or
// a read that fails since, doesn't have it read over and over.
func TestUsageIsReadAgainAfterATokenThatCouldNotBeRead(t *testing.T) {
	r := startUsage(t, 1840)
	r.read(t)
	file := filepath.Join(r.c.Dir, cloud.TokenFile)
	tok, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	r.want(t, "without the token", nil)
	if err := os.WriteFile(file, tok, 0o600); err != nil {
		t.Fatal(err)
	}
	if r.want(t, "with it back", nil); !r.usage.Due() {
		t.Error("no read is due with the token back")
	}
	r.fake.GoDown()
	if err := r.usage.Read(context.Background()); err == nil {
		t.Fatal("the read didn't fail")
	}
	if r.want(t, "after a failed read", nil); r.usage.Due() {
		t.Error("a read is due right after one that failed")
	}
}
