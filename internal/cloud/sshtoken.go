package cloud

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"
)

// The SSH token cloud workers let this Mac in with (ADR 0013):
//
//	POST /api/v1/workers/ssh-token {publicKey} → {token, expiresAt (RFC 3339), principal, extension}
//
// publicKey is the public half of the Mac's cloud-worker key, one authorized_keys line with no options. The token works
// only with that key, on all of the account's cloud workers, ones added later included, until expiresAt (24 hours). The
// Mac puts it in an OpenSSH certificate it makes itself, for principal, as the value of the extension named extension
// (workers.CloudCerts). signed_out and workers_not_included refuse it.

// SSHToken is a token for cloud workers' SSH certificate, and what the certificate must name. Token is a secret: never
// in a log, an error or a command line.
type SSHToken struct {
	Token     string
	Expires   time.Time
	Principal string
	Extension string
}

var (
	// sshTokenPattern is a token as a certificate carries it: printable ASCII with no spaces, at most 16 KiB (SSHToken).
	sshTokenPattern = regexp.MustCompile(`^[\x21-\x7e]+$`)
	// certName is a principal's or an extension's name.
	certName = regexp.MustCompile(`^[\x21-\x7e]{1,255}$`)
)

// SSHToken is a new SSH token for publicKey, the public half of this Mac's cloud-worker key: never the key. When Code
// Factory Cloud no longer takes this Mac's sign-in, that is removed, as Account does.
func (c *Client) SSHToken(ctx context.Context, publicKey string) (SSHToken, error) {
	tok, err := c.token()
	if err != nil {
		return SSHToken{}, err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expiresAt"`
		Principal string    `json:"principal"`
		Extension string    `json:"extension"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/v1/workers/ssh-token", tok, map[string]string{"publicKey": publicKey}, &out); err != nil {
		if Is(err, CodeSignedOut) {
			// Unless it was signed in again meanwhile: this is asked for in the background, and says nothing of that token.
			if now, terr := c.token(); terr == nil && now == tok {
				_ = c.removeToken()
			}
		}
		return SSHToken{}, err
	}
	if len(out.Token) > 16<<10 || !sshTokenPattern.MatchString(out.Token) || !certName.MatchString(out.Principal) ||
		!certName.MatchString(out.Extension) || out.ExpiresAt.IsZero() {
		return SSHToken{}, errors.New("Code Factory Cloud answered no usable SSH token for cloud workers")
	}
	return SSHToken{Token: out.Token, Expires: out.ExpiresAt, Principal: out.Principal, Extension: out.Extension}, nil
}

// SignInID names this Mac's sign-in, "" when it is signed out: another sign-in, to the same account or not, has another.
// It gives nothing of the token away.
func (c *Client) SignInID() string {
	tok, err := c.token()
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("sign-in "+tok)))[:16]
}
