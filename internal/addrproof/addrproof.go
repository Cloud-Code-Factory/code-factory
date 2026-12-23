// Package addrproof is how a code-factory proves it holds the console's address, to another started with the same folder:
// the menu bar app, finding the address in use, asks before it sends the folder's token there. The question is a fresh
// random challenge; the answer is a keyed hash of it under the folder's token, which only a code-factory with that
// folder can make, and which tells anyone else nothing about the token. The hash covers the address too, so a program
// holding this address can't pass the challenge on to a code-factory at another and use its answer.
package addrproof

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Path is where the loopback listener answers a challenge: GET <Path>?challenge=<64 hex digits> → {"proof": hex}.
const Path = "/address-proof"

// ErrNotProven is that whatever holds the address didn't prove it is a code-factory with this folder.
var ErrNotProven = errors.New("the program at this address didn't prove it is Code Factory with this folder")

// timeout bounds a whole question: the holder is on this machine, and the menu waits for it.
const timeout = 5 * time.Second

// maxAnswer is the longest answer read.
const maxAnswer = 4 << 10

var challengeText = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Proof answers challenge for the listener at addr (ip:port); false for one that isn't a challenge.
func Proof(token []byte, addr, challenge string) (string, bool) {
	if len(token) == 0 || !challengeText.MatchString(challenge) {
		return "", false
	}
	return hex.EncodeToString(sum(token, addr, challenge)), true
}

func sum(token []byte, addr, challenge string) []byte {
	m := hmac.New(sha256.New, token)
	fmt.Fprintf(m, "code-factory address\n%s\n%s", addr, challenge)
	return m.Sum(nil)
}

// client goes straight to the address: no proxy, and no redirect to another.
var client = &http.Client{Timeout: timeout, Transport: &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Check asks what holds base (http://ip:port, a loopback address as -listen takes) to prove it is a code-factory with the folder whose token this is. nil
// when it did; the token itself is never sent.
func Check(ctx context.Context, base string, token []byte) error {
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	addr, err := netip.ParseAddrPort(u.Host)
	if err != nil {
		return err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	challenge := hex.EncodeToString(raw)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+Path+"?challenge="+challenge, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotProven, err)
	}
	defer resp.Body.Close()
	var out struct {
		Proof string `json:"proof"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&out); err != nil {
		return ErrNotProven
	}
	proof, err := hex.DecodeString(out.Proof)
	if err != nil || len(token) == 0 || !hmac.Equal(proof, sum(token, addr.String(), challenge)) {
		return ErrNotProven
	}
	return nil
}
