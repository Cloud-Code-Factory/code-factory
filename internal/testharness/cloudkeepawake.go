package testharness

import (
	"net/http"
)

// KeepAwakeToken is a keep-awake token the fake Code Factory Cloud minted: the cloud worker it is narrowed to,
// by name, and the token.
type KeepAwakeToken struct {
	Worker string
	Token  string
}

// KeepAwakeTokens are the keep-awake tokens the fake minted, in order.
func (c *Cloud) KeepAwakeTokens() []KeepAwakeToken {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]KeepAwakeToken(nil), c.keepAwake...)
}

// keepAwakeToken mints a new keep-awake token for a cloud worker the fake has, shaped as fly prints a Sprites token.
func (c *Cloud) keepAwakeToken(w http.ResponseWriter, r *http.Request, _ string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cw := range c.workers {
		if cw.ID == r.PathValue("id") {
			t := KeepAwakeToken{Worker: cw.Name, Token: "FlyV1 fm2_cfc_" + randomHex(12)}
			c.keepAwake = append(c.keepAwake, t)
			cloudJSON(w, http.StatusOK, map[string]string{"token": t.Token})
			return
		}
	}
	cloudError(w, http.StatusNotFound, "not_found", "No cloud worker has that ID.")
}
