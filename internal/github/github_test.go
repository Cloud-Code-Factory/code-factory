package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub is a client of a GitHub that answers with h, and takes only the token gh has. gh hands out tokens in turn, and
// its last one from then on.
type fakeGitHub struct {
	*client
	mu       sync.Mutex
	takes    string // the token GitHub takes
	tokens   []string
	lookups  int // how often gh was asked for its sign-in
	requests int
	url      string
}

func start(t *testing.T, h http.HandlerFunc, tokens ...string) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{takes: tokens[len(tokens)-1], tokens: tokens}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		ok := r.Header.Get("Authorization") == "Bearer "+f.takes
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	f.client = newClient(func(context.Context) (signIn, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		token := f.tokens[min(f.lookups, len(f.tokens)-1)]
		f.lookups++
		return signIn{api: srv.URL, token: token}, nil
	})
	return f
}

// A REST list is read page after page, as its Link header leads.
func TestAListIsReadToItsLastPage(t *testing.T) {
	f := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "100" || r.URL.Query().Get("state") != "open" {
			t.Errorf("asked for %s", r.URL)
		}
		page := r.URL.Query().Get("page")
		if page != "3" {
			next := map[string]string{"": "2", "2": "3"}[page]
			w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?state=open&per_page=100&page=1>; rel="prev", <http://%[1]s%[2]s?state=open&per_page=100&page=%[3]s>; rel="next"`,
				r.Host, r.URL.Path, next))
		}
		fmt.Fprintf(w, `["%s"]`, page)
	}, "t")
	got, err := list[string](t.Context(), f.client, "repos/acme/widgets/issues?state=open")
	if err != nil || !slices.Equal(got, []string{"", "2", "3"}) {
		t.Errorf("%q, %v", got, err)
	}
}

// The token goes only to the API it is for: neither a list's next page nor a redirect takes it elsewhere.
func TestTheTokenGoesNowhereElse(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("a request elsewhere: %s %q", r.URL, r.Header.Get("Authorization"))
	}))
	defer elsewhere.Close()
	f := start(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			w.Header().Set("Link", "<"+elsewhere.URL+`/list?page=2>; rel="next"`)
			fmt.Fprint(w, `[1]`)
		case "/moved":
			http.Redirect(w, r, elsewhere.URL, http.StatusMovedPermanently)
		case "/renamed":
			http.Redirect(w, r, "/list", http.StatusMovedPermanently)
		}
	}, "t")
	if _, err := list[int](t.Context(), f.client, "list"); err == nil {
		t.Error("followed the next page elsewhere")
	}
	if _, _, err := get[[]int](t.Context(), f.client, "moved"); err == nil {
		t.Error("followed a redirect elsewhere")
	}
	if got, _, err := get[[]int](t.Context(), f.client, "renamed"); err != nil || len(got) != 1 {
		t.Errorf("a renamed repo's redirect: %v, %v", got, err)
	}
	for api, ok := range map[string]bool{"https://api.github.com": true, "https://ghe.example/api/v3": true, "http://127.0.0.1:80": true,
		"http://api.github.com": false, "http://localhost.example": false, "": false} {
		if safeAddress(api) != ok {
			t.Errorf("safeAddress(%q) = %v", api, !ok)
		}
	}
}

type numbers struct {
	N        int      `json:"n"`
	PageInfo PageInfo `json:"pageInfo"`
}

// A query is asked again from each page's cursor. An error beside the data fails it, on any page, unless it is under the
// field the query forgives.
func TestAQueryIsReadToItsLastPage(t *testing.T) {
	type vars = map[string]any
	pages := map[string]string{
		"":  `{"data":{"n":1,"pageInfo":{"hasNextPage":true,"endCursor":"a"}}}`,
		"a": `{"data":{"n":2,"pageInfo":{"hasNextPage":true,"endCursor":"b"}},"errors":[{"message":"no teams","path":["repository",0,"reviewer"]}]}`,
		"b": `{"data":{"n":3,"pageInfo":{"hasNextPage":false,"endCursor":"c"}}}`,
	}
	f := start(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Query     string
			Variables vars
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil || r.Method != "POST" || r.URL.Path != "/graphql" || q.Query != "query" || q.Variables["owner"] != "123" {
			t.Errorf("%s %s asked %+v, %v", r.Method, r.URL, q, err)
		}
		cursor, _ := q.Variables["endCursor"].(string)
		fmt.Fprint(w, pages[cursor])
	}, "t")
	read := func(forgive string) (ns []int, err error) {
		err = query(t.Context(), f.client, Question{Query: "query", Vars: vars{"owner": "123"}, Forgive: forgive},
			func(d numbers) PageInfo {
				ns = append(ns, d.N)
				return d.PageInfo
			})
		return ns, err
	}
	if ns, err := read("reviewer"); err != nil || !slices.Equal(ns, []int{1, 2, 3}) {
		t.Errorf("forgiving: %v, %v", ns, err)
	}
	if ns, err := read(""); err == nil || err.Error() != "gh api graphql: gh: no teams" || !slices.Equal(ns, []int{1}) {
		t.Errorf("not forgiving: %v, %v", ns, err)
	}
	pages[""] = `{"data":{"n":null},"errors":[{"message":"one"},{"message":"two"}]}`
	if _, err := read(""); err == nil || err.Error() != "gh api graphql: gh: one\ntwo" {
		t.Errorf("errors alone: %v", err)
	}
}

// A token GitHub refuses is asked of gh again, once, and what was refused is read again with the new one: no read fails.
func TestARefusedTokenIsReadAgainOnce(t *testing.T) {
	f := start(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[1]`) }, "old", "new")
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if got, err := list[int](t.Context(), f.client, "list"); err != nil || len(got) != 1 {
				t.Errorf("%v, %v", got, err)
			}
		})
	}
	wg.Wait()
	if f.lookups != 2 {
		t.Errorf("gh was asked %d times, want 2", f.lookups)
	}

	f.mu.Lock()
	f.takes, f.requests = "another", 0
	f.mu.Unlock()
	_, err := list[int](t.Context(), f.client, "repos/acme/widgets/issues?state=open")
	if want := "gh api repos/acme/widgets/issues: gh: Bad credentials (HTTP 401)"; err == nil || err.Error() != want {
		t.Errorf("%v, want %s", err, want)
	}
	if f.lookups != 3 || f.requests != 1 {
		t.Errorf("gh was asked %d times and GitHub %d, want 3 and 1", f.lookups, f.requests)
	}
}

// The login goes with the token it was read with: another token means another lookup, and the old login isn't used should
// that fail.
func TestTheLoginGoesWithTheToken(t *testing.T) {
	who, lookups := "alex", 0
	f := start(t, func(w http.ResponseWriter, _ *http.Request) {
		lookups++
		if who == "" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprintf(w, `{"login":%q}`, who)
	}, "t")
	is := func(want string, n int) {
		t.Helper()
		if got, err := f.whoami(t.Context()); got != want || (err != nil) != (want == "") || lookups != n {
			t.Errorf("%q, %v after %d lookups; want %q after %d", got, err, lookups, want, n)
		}
	}
	another := func(token string) {
		f.mu.Lock()
		f.takes, f.tokens = token, []string{token}
		f.mu.Unlock()
		f.signIn.expire()
	}
	is("alex", 1)
	f.signIn.expire()
	is("alex", 1) // the same token
	who = "robin"
	another("u")
	is("robin", 2)
	who = ""
	another("v")
	is("", 3)
}

// A failure is said as gh says it.
func TestFailuresAreSaidAsGhSaysThem(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		want   string
	}{
		{"a message", 404, nil, `{"message":"Not Found"}`, "gh: Not Found (HTTP 404)"},
		{"no JSON", 502, nil, `<html>`, "gh: HTTP 502"},
		{"a missing scope", 403, map[string]string{"X-Oauth-Scopes": "gist, repo", "X-Accepted-Oauth-Scopes": "public_repo, read:org"},
			`{"message":"No"}`, "gh: No (HTTP 403)\ngh: This API operation needs the \"read:org\" scope. To request it, run:  gh auth refresh -s read:org"},
		{"single sign-on", 403, map[string]string{"X-GitHub-SSO": "required; url=https://github.com/orgs/acme/sso?x=1"},
			`{"message":"SAML"}`, "gh: SAML (HTTP 403)\nAuthorize in your web browser: https://github.com/orgs/acme/sso?x=1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := start(t, func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range c.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			}, "t")
			_, _, err := get[struct{}](t.Context(), f.client, "repos/a/b?x=1")
			if want := "gh api repos/a/b: " + c.want; err == nil || err.Error() != want {
				t.Errorf("%v\nwant %s", err, want)
			}
		})
	}
}

// A control character in an answer is written out, as gh prints it, so that a title can't drive a terminal.
func TestControlCharactersAreWrittenOut(t *testing.T) {
	f := start(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `"a\u001b[31m \u009B1m `+"\u009b"+`2m \u001c \\u001b é\n\tb \u00e9"`)
	}, "t")
	got, _, err := get[string](t.Context(), f.client, "x")
	if want := `a^[[31m ^[1m ^[2m ^\ \u001b é` + "\n\tb é"; err != nil || got != want {
		t.Errorf("%q, %v; want %q", got, err, want)
	}
}

// However it is printed, a sign-in doesn't show its token, nor does a failed read.
func TestTheTokenIsNeverPrinted(t *testing.T) {
	const token = "gho_secret"
	s := signIn{api: "https://api.github.com", token: token}
	f := start(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, token)
	_, _, err := get[int](t.Context(), f.client, "x")
	if err == nil {
		t.Fatal("no error from a connection cut")
	}
	for _, printed := range []string{fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s", s, s, s, &s), fmt.Sprintf("%v %+v", err, err)} {
		if strings.Contains(printed, token) {
			t.Errorf("printed %s", printed)
		}
	}
}

// A failed gh call is named by its command and path, without flags or query string, so the panel says which repo's
// read failed.
func TestCallName(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"api", "--paginate", "repos/acme/widgets/issues?state=open&per_page=100"}, "api repos/acme/widgets/issues"},
		{[]string{"api", "graphql", "--paginate", "-f", "query=x"}, "api graphql"},
		{[]string{"issue", "edit", "3", "--repo", "acme/widgets"}, "issue edit"},
	} {
		if got := callName(c.args); got != c.want {
			t.Errorf("callName(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

// Where gh reaches GitHub through a Unix socket, so do the reads, in plain HTTP as gh speaks there.
func TestReadsGoThroughGhsUnixSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "cf") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[%q]`, r.Host+r.URL.Path+" "+r.Header.Get("Authorization"))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	c := newClient(func(context.Context) (signIn, error) {
		return signIn{api: "https://api.github.invalid", token: "t", socket: socket}, nil
	})
	got, err := list[string](t.Context(), c, "repos/acme/widgets/issues")
	if want := "api.github.invalid/repos/acme/widgets/issues Bearer t"; err != nil || !slices.Equal(got, []string{want}) {
		t.Errorf("%q, %v; want %q", got, err, want)
	}
}
