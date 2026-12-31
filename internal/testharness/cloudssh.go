package testharness

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// The principal and the certificate extension the fake's SSH tokens are for.
const (
	CloudSSHPrincipal = "cloud-worker"
	CloudSSHExtension = "ssh-token@codefactory.cloud"
)

// CloudSSHToken is an SSH token the fake gave: for the key in PublicKey alone, until Expires.
type CloudSSHToken struct {
	Token, PublicKey string
	Expires          time.Time
	Revoked          bool // by RevokeSSHTokens
}

// ErrSSHTokenRevoked is CheckSSHCertificate's word on a certificate whose token was revoked. The real host lets such a
// key sign in, then closes the connection at once and runs nothing, so ssh says nothing of a refusal.
var ErrSSHTokenRevoked = errors.New("its token was revoked")

// SSHTokenLife makes the SSH tokens given from now on last d, in place of 24 hours.
func (c *Cloud) SSHTokenLife(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sshTokenLife = d
}

// RefuseSSHTokens refuses every SSH token from now on with this error code; "" gives them again.
func (c *Cloud) RefuseSSHTokens(code string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sshRefusal = code
}

// RevokeSSHTokens revokes every SSH token given so far, as happens when an account's access to cloud workers ends. Those
// given from now on, once it has access again, aren't.
func (c *Cloud) RevokeSSHTokens() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.sshTokens {
		c.sshTokens[i].Revoked = true
	}
}

// SSHTokens are the SSH tokens it gave, in order.
func (c *Cloud) SSHTokens() []CloudSSHToken {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]CloudSSHToken(nil), c.sshTokens...)
}

func (c *Cloud) sshToken(w http.ResponseWriter, r *http.Request, _ string) {
	var req struct {
		PublicKey string `json:"publicKey"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(req.PublicKey))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		cloudError(w, http.StatusBadRequest, "bad_request", "an SSH token needs a public key: one authorized_keys line with no options")
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.sshRefusal != "":
		cloudError(w, http.StatusForbidden, c.sshRefusal, "No SSH token: "+c.sshRefusal+".")
		return
	case !c.account.Workers:
		cloudError(w, http.StatusForbidden, "workers_not_included", "This Code Factory Cloud account doesn't include cloud workers: add them on the account page.")
		return
	}
	life := c.sshTokenLife
	if life == 0 {
		life = 24 * time.Hour
	}
	t := CloudSSHToken{Token: "cfssh_" + randomHex(32), PublicKey: publicLine(key), Expires: time.Now().Add(life)}
	c.sshTokens = append(c.sshTokens, t)
	cloudJSON(w, http.StatusOK, map[string]any{"token": t.Token, "expiresAt": t.Expires.UTC().Format(time.RFC3339Nano),
		"principal": CloudSSHPrincipal, "extension": CloudSSHExtension})
}

func publicLine(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

// CheckSSHCertificate is a cloud worker's host deciding whether to let key in: when it is a certificate as the contract
// has it, with a token the fake gave for its key that hasn't ended. It returns when the token ends, which is when the
// host closes the connection. With ErrSSHTokenRevoked the host lets the key in and closes the connection at once.
func (c *Cloud) CheckSSHCertificate(key ssh.PublicKey) (time.Time, error) {
	cert, ok := key.(*ssh.Certificate)
	if !ok {
		return time.Time{}, errors.New("a key with no certificate")
	}
	checker := ssh.CertChecker{IsUserAuthority: func(k ssh.PublicKey) bool { return publicLine(k) == publicLine(cert.Key) }}
	if cert.CertType != ssh.UserCert || len(cert.CriticalOptions) > 0 || len(cert.ValidPrincipals) != 1 {
		return time.Time{}, errors.New("not a user certificate with one principal and no critical options")
	}
	if !checker.IsUserAuthority(cert.SignatureKey) {
		return time.Time{}, errors.New("not signed by its own key")
	}
	if err := checker.CheckCert(CloudSSHPrincipal, cert); err != nil {
		return time.Time{}, err
	}
	for _, t := range c.SSHTokens() {
		if t.Token == cert.Extensions[CloudSSHExtension] && t.PublicKey == publicLine(cert.Key) && time.Now().Before(t.Expires) {
			if t.Revoked {
				return time.Time{}, ErrSSHTokenRevoked
			}
			return t.Expires, nil
		}
	}
	return time.Time{}, errors.New("no live token for that key")
}
