// Package github reads GitHub for the Mac's code-factory: over HTTPS, with gh's own sign-in, so that a read starts no gh
// (Get, List, Query). What changes GitHub goes through gh itself (Gh). A read fails in the words gh has for it, but for one
// that GitHub's rate limit stops (RateLimit), after which every read waits.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// client reads one GitHub, with one sign-in.
type client struct {
	signIn memory[signIn]
	login  memory[login]
	http   *http.Client
	limit  rateLimit
}

// mac is the Mac's own: every read goes through it.
var mac = newClient(readSignIn)

func newClient(readSignIn func(context.Context) (signIn, error)) *client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A connection that died while the Mac slept isn't used for a later pass, nor waited on for long.
	transport.IdleConnTimeout = 15 * time.Second
	// Over HTTP/1, as some servers and proxies speak, each read of a pass side by side has a connection to use again.
	transport.MaxIdleConnsPerHost = 32
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: 15 * time.Second, PingTimeout: 15 * time.Second}
	c := &client{http: &http.Client{Transport: transport, CheckRedirect: sameHost}}
	lookUp := func(ctx context.Context) (signIn, error) {
		try, err := c.limit.try()
		if err != nil {
			return signIn{}, err
		}
		s, err := readSignIn(ctx)
		if e, ok := errors.AsType[*callError](err); ok && limitWords.MatchString(e.says) {
			return signIn{}, c.limit.refused(try, e.name, e.says, nil)
		}
		return s, err
	}
	c.signIn = memory[signIn]{read: lookUp, warn: warnSignIn, finish: true}
	c.login = memory[login]{read: c.readLogin, warn: warnLogin}
	return c
}

// over is the HTTP client that reaches GitHub as gh does with s: through its Unix socket, when it has one. What listens
// there is spoken to in plain HTTP, whatever the address, as gh does.
func (c *client) over(s signIn) *http.Client {
	if s.socket == "" {
		return c.http
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", s.socket)
	}
	return &http.Client{
		Transport:     &http.Transport{DialContext: dial, DialTLSContext: dial, DisableKeepAlives: true},
		CheckRedirect: sameHost,
	}
}

// sameHost follows a redirect, as a renamed repo answers with, only within the API it came from: the token goes nowhere else.
func sameHost(r *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !sameOrigin(r.URL, via[0].URL) {
		return errors.New("GitHub redirected to another address")
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool { return a.Scheme == b.Scheme && a.Host == b.Host }

// Get is what GitHub's REST API answers for path, such as repos/acme/widgets/labels/bug.
func Get[T any](ctx context.Context, path string) (T, error) {
	v, _, err := get[T](ctx, mac, path)
	return v, err
}

func get[T any](ctx context.Context, c *client, path string) (T, signIn, error) {
	var v T
	a, err := c.do(ctx, "api "+withoutQuery(path), restRequest(path))
	if err != nil {
		return v, a.by, err
	}
	if err := json.Unmarshal(a.body, &v); err != nil {
		return v, a.by, fmt.Errorf("gh api %s: %w", withoutQuery(path), err)
	}
	return v, a.by, nil
}

// List is every item of the REST list at path, page after page, 100 at a time.
func List[T any](ctx context.Context, path string) ([]T, error) { return list[T](ctx, mac, path) }

func list[T any](ctx context.Context, c *client, path string) ([]T, error) {
	name := withoutQuery(path)
	next := path + "?per_page=100"
	if name != path {
		next = path + "&per_page=100"
	}
	var all []T
	for next != "" {
		a, err := c.do(ctx, "api "+name, restRequest(next))
		if err != nil {
			return nil, err
		}
		var page []T
		if err := json.Unmarshal(a.body, &page); err != nil {
			return nil, fmt.Errorf("gh api %s: %w", name, err)
		}
		all = append(all, page...)
		next = nextPage(a.header)
	}
	return all, nil
}

func withoutQuery(path string) string {
	name, _, _ := strings.Cut(path, "?")
	return name
}

var linkNext = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// nextPage is the address of a REST list's next page, or "" on its last.
func nextPage(h http.Header) string {
	if m := linkNext.FindStringSubmatch(h.Get("Link")); m != nil {
		return m[1]
	}
	return ""
}

// restRequest asks for path under the API's address, or for the whole address that a list gave for its next page.
func restRequest(path string) func(context.Context, signIn) (*http.Request, error) {
	return func(ctx context.Context, s signIn) (*http.Request, error) {
		if !strings.Contains(path, "://") {
			return http.NewRequestWithContext(ctx, http.MethodGet, s.api+"/"+path, nil)
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		if api, err := url.Parse(s.api); err != nil || !sameOrigin(r.URL, api) {
			return nil, errors.New("GitHub gave another address for the list's next page")
		}
		return r, nil
	}
}

// Question is a GraphQL query and its variables. One that reads a list page after page takes the page to start after as
// $endCursor, which Query sets.
type Question struct {
	Query string
	Vars  map[string]any
	// Forgive is a field whose errors don't fail the read: what an error under it is about is null in the data. "" for none.
	Forgive string
}

// PageInfo is GraphQL's pageInfo { hasNextPage endCursor }. The zero PageInfo is the last page's.
type PageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

// Query asks q and hands each page's data to each, which returns where the next page starts. An error GitHub answers with,
// beside data or not, fails the read, unless it is one that q forgives.
func Query[T any](ctx context.Context, q Question, each func(data T) PageInfo) error {
	return query(ctx, mac, q, each)
}

// graphqlCall is how errors name every GraphQL query.
const graphqlCall = "api graphql"

func query[T any](ctx context.Context, c *client, q Question, each func(data T) PageInfo) error {
	const name = graphqlCall
	vars := maps.Clone(q.Vars)
	if vars == nil {
		vars = map[string]any{}
	}
	for {
		body, err := json.Marshal(map[string]any{"query": q.Query, "variables": vars})
		if err != nil {
			return fmt.Errorf("gh %s: %w", name, err)
		}
		a, err := c.do(ctx, name, func(ctx context.Context, s signIn) (*http.Request, error) {
			at := s.api + "/graphql"
			if server, ok := strings.CutSuffix(s.api, "/api/v3"); ok { // GitHub Enterprise Server
				at = server + "/api/graphql"
			}
			return http.NewRequestWithContext(ctx, http.MethodPost, at, bytes.NewReader(body))
		})
		if err != nil {
			return err
		}
		var page struct {
			Data   T `json:"data"`
			Errors []struct {
				Message string `json:"message"`
				Path    []any  `json:"path"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(a.body, &page); err != nil {
			return fmt.Errorf("gh %s: %w", name, err)
		}
		var msgs []string
		for _, e := range page.Errors {
			if q.Forgive == "" || !slices.Contains(e.Path, any(q.Forgive)) {
				msgs = append(msgs, e.Message)
			}
		}
		if len(msgs) > 0 {
			return &callError{name: name, says: "gh: " + strings.Join(msgs, "\n")}
		}
		next := each(page.Data)
		if !next.HasNextPage || next.EndCursor == "" {
			return nil
		}
		vars["endCursor"] = next.EndCursor
	}
}

type answer struct {
	status int
	header http.Header
	body   []byte
	by     signIn // whose it is
}

// do makes one request, which errors name as the gh call name. When GitHub refuses the sign-in, gh is asked for it again,
// once, and the request made again if gh has another now. While GitHub limits requests neither is asked anything (RateLimit).
func (c *client) do(ctx context.Context, name string, request func(context.Context, signIn) (*http.Request, error)) (answer, error) {
	if _, err := c.limit.try(); err != nil {
		return answer{}, err
	}
	s, from, err := c.signIn.getFrom(ctx)
	if err != nil {
		return answer{}, named(err, name)
	}
	a, err := c.send(ctx, s, name, request)
	if err == nil && a.status == http.StatusUnauthorized {
		again, _, readErr := c.signIn.again(ctx, from)
		if e, ok := errors.AsType[*callError](readErr); ok && e.signedOut {
			return a, readErr
		}
		if readErr == nil && again != s {
			a, err = c.send(ctx, again, name, request)
		} else if _, limited := c.limit.try(); limited != nil { // gh couldn't be asked: it may have another token
			return a, limited
		}
	}
	if err != nil {
		return a, err
	}
	if a.status > 299 {
		refused := a.status == http.StatusUnauthorized
		if refused {
			c.login.expire()
		}
		return a, &callError{name: name, says: failureSays(a), refused: refused}
	}
	return a, nil
}

func (c *client) send(ctx context.Context, s signIn, name string, request func(context.Context, signIn) (*http.Request, error)) (answer, error) {
	a := answer{by: s}
	r, err := request(ctx, s)
	if err != nil {
		return a, &callError{name: name, says: err.Error(), cause: err}
	}
	try, err := c.limit.try()
	if err != nil {
		return a, err
	}
	r.Header.Set("Authorization", "Bearer "+s.token)
	r.Header.Set("Accept", "application/vnd.github+json")
	r.Header.Set("User-Agent", "code-factory")
	if r.Body != nil {
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := c.over(s).Do(r)
	if err == nil {
		a.status, a.header = resp.StatusCode, resp.Header
		a.body, err = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
	}
	if err != nil {
		return a, &callError{name: name, says: unreachableSays(err), cause: err}
	}
	a.body = printable(a.body)
	if says := rateLimitSays(a, name == graphqlCall); says != "" {
		return a, c.limit.refused(try, name, says, a.header)
	}
	if a.status <= 299 {
		c.limit.worked(try)
	}
	return a, nil
}

// named is err, from asking gh for its sign-in, as the failure of the call that needed it: what gh says of GitHub then is
// what it would have said of that call.
func named(err error, name string) error {
	if e, ok := errors.AsType[*callError](err); ok && e.name == "api "+rootCall {
		n := *e
		n.name = name
		return &n
	}
	return err
}
