package cloud_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Availability keeps the account's last answer while this Mac stays signed in with the same token: signing out says
// so at once, and signing in again (a new token) forgets the old answer, though the token file is only looked at, not
// read, while it stays the same.
func TestAvailabilityFollowsTheSignIn(t *testing.T) {
	t.Parallel()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1})
	fake.SignInAfter(0)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	a := &cloud.Availability{Client: func() *cloud.Client { return c }}
	ctx := context.Background()
	if why := a.Why(ctx, false); why != cloud.WhySignedOut {
		t.Errorf("signed out: %q", why)
	}
	if _, err := signIn(t, c); err != nil {
		t.Fatal(err)
	}
	if why := a.Why(ctx, false); why != "" {
		t.Errorf("signed in, the account not read yet: %q", why)
	}
	if why := a.Why(ctx, true); why != cloud.WhyNotIncluded {
		t.Errorf("read: %q", why)
	}
	for range 3 {
		if why := a.Why(ctx, false); why != cloud.WhyNotIncluded {
			t.Errorf("the last answer: %q", why)
		}
	}
	tokenFile := filepath.Join(c.Dir, cloud.TokenFile)
	tok, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tokenFile); err != nil {
		t.Fatal(err)
	}
	if why := a.Why(ctx, false); why != cloud.WhySignedOut {
		t.Errorf("signed out again: %q", why)
	}
	if err := os.WriteFile(tokenFile, tok, 0o600); err != nil {
		t.Fatal(err)
	}
	if why := a.Why(ctx, false); why != "" {
		t.Errorf("signed in again: %q", why)
	}
	if why := a.Why(ctx, true); why != cloud.WhyNotIncluded {
		t.Errorf("read again: %q", why)
	}
	// Another sign-in replaces the file with a new token: the answer read with the old one is no longer its.
	other := filepath.Join(c.Dir, "new-token")
	if err := os.WriteFile(other, []byte("another-token-0123456789\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, tokenFile); err != nil {
		t.Fatal(err)
	}
	if why := a.Why(ctx, false); why != "" {
		t.Errorf("signed in with another token: %q", why)
	}
}
