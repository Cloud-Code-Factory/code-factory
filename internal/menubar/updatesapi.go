package menubar

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/addrproof"
)

// UpdatesThrough is another code-factory's update check and upgrade, asked through its API with the token in its
// console link (http://host:port/#token=…): POST /api/version/check, GET /api/version and POST /api/update. version
// is this binary's, what Last says until that code-factory first answers. A failed read leaves the last answer. Last
// never waits on that code-factory (the menu reads it on its click loop): it says what it last knew, and reads again
// in the background.
func UpdatesThrough(console, version string) *Updates {
	base, frag, _ := strings.Cut(console, "#")
	base = strings.TrimSuffix(base, "/")
	var token string
	for _, p := range strings.Split(frag, "&") {
		if t, ok := strings.CutPrefix(p, "token="); ok {
			token = t
		}
	}
	c := &apiUpdates{base: base, token: token, client: &http.Client{Timeout: 45 * time.Second},
		last: UpdateInfo{Current: version}}
	return &Updates{Check: c.check, Last: c.lastNow, Upgrade: c.upgrade}
}

// maxAnswer is the longest answer read from another code-factory: brew's output is the most of it.
const maxAnswer = 1 << 20

type apiUpdates struct {
	base, token string
	client      *http.Client

	mu      sync.Mutex
	last    UpdateInfo
	reading bool // a background read runs
}

// call sends one request with the token, once what holds the address has proved it is that code-factory (package addrproof), and the page's own Origin, which the server asks of a request that changes
// something; a 2xx answer is decoded into out, any other is an error with the server's reason.
func (c *apiUpdates) call(method, path string, out any) error {
	var body io.Reader
	if method != http.MethodGet {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return err
	}
	// Asked each time: the code-factory there may have quit, and another program taken the address since.
	if err := addrproof.Check(req.Context(), c.base, []byte(c.token)); err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Origin", c.base)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return err
	}
	if len(b) > maxAnswer {
		return fmt.Errorf("%s %s: the answer is too long", method, path)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("%s %s: %s", method, path, resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

func (c *apiUpdates) keep(info UpdateInfo) UpdateInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last = info
	return info
}

func (c *apiUpdates) cached() UpdateInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

func (c *apiUpdates) check() (UpdateInfo, error) {
	var info UpdateInfo
	if err := c.call(http.MethodPost, "/api/version/check", &info); err != nil {
		return c.read(), err
	}
	return c.keep(info), nil
}

// lastNow is the last answer, at once; it starts a background read unless one runs.
func (c *apiUpdates) lastNow() UpdateInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.reading {
		c.reading = true
		go func() {
			c.read()
			c.mu.Lock()
			c.reading = false
			c.mu.Unlock()
		}()
	}
	return c.last
}

func (c *apiUpdates) read() UpdateInfo {
	var info UpdateInfo
	if err := c.call(http.MethodGet, "/api/version", &info); err != nil {
		return c.cached()
	}
	return c.keep(info)
}

func (c *apiUpdates) upgrade() error {
	return c.call(http.MethodPost, "/api/update", nil)
}
