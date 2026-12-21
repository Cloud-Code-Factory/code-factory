package cloud

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
)

// A cloud worker's keep-awake token (ADR 0013):
//
//	POST /api/v1/workers/{id}/keep-awake-token → {token}: a Sprites API token narrowed to that one worker's Sprite,
//	                                              new each time, for its keep-awake hold
//
// The hold loop on the worker uses it as the fly-minted one of a self-run Sprite; a refused hold asks for a new one.

// keepAwakePattern is a Sprites token: one line of printable ASCII, which may have a space ("FlyV1 fm2_…"), at most
// 8 KiB (usableKeepAwake).
var keepAwakePattern = regexp.MustCompile(`^[\x21-\x7e](?:[\x20-\x7e]*[\x21-\x7e])?$`)

func usableKeepAwake(t string) bool { return len(t) <= 8192 && keepAwakePattern.MatchString(t) }

// KeepAwakeToken is a new keep-awake token for the cloud worker with this ID; CodeNotFound when Code Factory Cloud has
// no such worker.
func (c *Client) KeepAwakeToken(ctx context.Context, id string) (string, error) {
	tok, err := c.token()
	if err != nil {
		return "", err
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/v1/workers/"+url.PathEscape(id)+"/keep-awake-token", tok, struct{}{}, &out); err != nil {
		return "", err
	}
	if !usableKeepAwake(out.Token) {
		return "", fmt.Errorf("Code Factory Cloud answered no usable keep-awake token")
	}
	return out.Token, nil
}
