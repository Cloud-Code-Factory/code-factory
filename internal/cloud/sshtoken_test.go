package cloud_test

import (
	"context"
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

const macKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl code-factory cloud workers"

// The Mac sends its public key and gets a token for it, with what the certificate must name. Refused, it gets the
// contract's error; once Code Factory Cloud no longer takes its sign-in, that is removed.
func TestSSHToken(t *testing.T) {
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.SignInAfter(0)
	c := &cloud.Client{Address: fake.URL, Dir: t.TempDir()}
	ctx := context.Background()
	if _, err := c.SSHToken(ctx, macKey); !cloud.Is(err, cloud.CodeSignedOut) || len(fake.Requests()) != 0 {
		t.Fatalf("signed out: %v, %d requests", err, len(fake.Requests()))
	}
	if id := c.SignInID(); id != "" {
		t.Errorf("signed out, the sign-in is %q", id)
	}
	s, err := c.StartSignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.FinishSignIn(ctx, s); err != nil {
		t.Fatal(err)
	}
	if id := c.SignInID(); id == "" || strings.Contains(fake.LiveTokens()[0], id) {
		t.Errorf("the sign-in is %q", id)
	}
	tok, err := c.SSHToken(ctx, macKey)
	if err != nil {
		t.Fatal(err)
	}
	if gave := fake.SSHTokens(); len(gave) != 1 || tok.Token != gave[0].Token || !strings.HasPrefix(macKey, gave[0].PublicKey) ||
		tok.Principal != testharness.CloudSSHPrincipal || tok.Extension != testharness.CloudSSHExtension {
		t.Errorf("got %+v, gave %+v", tok, gave)
	}
	if left := time.Until(tok.Expires); left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("it lasts %v", left)
	}
	fake.RefuseSSHTokens(cloud.CodeWorkersNotIncluded)
	if _, err := c.SSHToken(ctx, macKey); !cloud.Is(err, cloud.CodeWorkersNotIncluded) || !c.SignedIn() {
		t.Errorf("not included: %v, signed in %v", err, c.SignedIn())
	}
	fake.Revoke(fake.LiveTokens()[0])
	if _, err := c.SSHToken(ctx, macKey); !cloud.Is(err, cloud.CodeSignedOut) || c.SignedIn() {
		t.Errorf("revoked: %v, signed in %v", err, c.SignedIn())
	}
}

// An answer that can't go in a certificate is refused, without its token in the error.
func TestSSHTokenRefusesAnAnswerItCantUse(t *testing.T) {
	for name, answer := range map[string]string{
		"a token with a line break": `{"token":"secret\nsecret","expiresAt":"2030-01-01T00:00:00Z","principal":"p","extension":"e"}`,
		"no principal":              `{"token":"secretsecret","expiresAt":"2030-01-01T00:00:00Z","extension":"e"}`,
		"no extension":              `{"token":"secretsecret","expiresAt":"2030-01-01T00:00:00Z","principal":"p"}`,
		"no end":                    `{"token":"secretsecret","principal":"p","extension":"e"}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(answer)) }))
			defer srv.Close()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, cloud.TokenFile), []byte("cfc_0123456789abcdef\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := (&cloud.Client{Address: srv.URL, Dir: dir}).SSHToken(context.Background(), macKey)
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Errorf("%v", err)
			}
		})
	}
}

// Signed in again while a token was being asked for, the answer that the old sign-in is dead leaves the new one alone.
func TestSSHTokenLeavesANewerSignIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), cloud.TokenFile)
	const newer = "cfc_fedcba9876543210"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := os.WriteFile(path, []byte(newer+"\n"), 0o600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"signed_out","message":"signed out"}}`))
	}))
	defer srv.Close()
	if err := os.WriteFile(path, []byte("cfc_0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &cloud.Client{Address: srv.URL, Dir: filepath.Dir(path)}
	if _, err := c.SSHToken(context.Background(), macKey); !cloud.Is(err, cloud.CodeSignedOut) || !c.SignedIn() {
		t.Errorf("%v, signed in %v", err, c.SignedIn())
	}
}
