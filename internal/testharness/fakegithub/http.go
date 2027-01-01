package fakegithub

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DefaultToken is the token gh on the Mac is signed in with, until World.MacToken gives another.
const DefaultToken = "gho_FakeTokenOfGhOnTheMac"

func (w World) macToken() string {
	if w.MacToken == "" {
		return DefaultToken
	}
	return w.MacToken
}

// apiURLFile has the address Handler is served at, which gh gives as its API's (gh api /).
const apiURLFile = "api-url"

// ServeAt has the fake gh in dir give url as the address of GitHub's API.
func ServeAt(dir, url string) error {
	return os.WriteFile(filepath.Join(dir, apiURLFile), []byte(url), 0o600)
}

// apiRoot answers gh api /: the API's own address, in the addresses of what it offers.
func apiRoot(w World) {
	b, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_GH_DIR"), apiURLFile))
	if err != nil {
		fail(err.Error())
	}
	_ = json.NewEncoder(w.out).Encode(map[string]string{"current_user_url": string(b) + "/user"})
}

// authToken answers gh auth token, on the Mac alone: nothing has a reason to ask a worker's gh for its token.
func authToken(w World, args []string) {
	if len(args) > 0 {
		fail("fake gh auth token doesn't know " + strings.Join(args, " "))
	}
	if os.Getenv("FAKE_ON_WORKER") != "" || os.Getenv("GH_TOKEN") != "" {
		fail("fake gh gives its token only on the Mac")
	}
	fmt.Fprintln(w.out, w.macToken())
}

// Handler is GitHub's API over HTTP for the world in dir. Each answer is the one the fake gh has for the same read: a page
// at a time, the next one in the Link header or by the query's cursor.
func Handler(dir string) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		answer := func(status int, body any) {
			rw.Header().Set("Content-Type", "application/json; charset=utf-8")
			rw.WriteHeader(status)
			if raw, ok := body.([]byte); ok {
				_, _ = rw.Write(raw)
				return
			}
			_ = json.NewEncoder(rw).Encode(body)
		}
		read, err := readOf(r)
		if err != nil {
			answer(http.StatusBadRequest, map[string]string{"message": err.Error()})
			return
		}
		if read.first {
			record(dir, "calls.jsonl", read.args)
		}
		for held(dir, "hold") {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
		if l := readWorld(dir).Limit; l != nil && strings.Contains(strings.Join(read.args, " "), l.On) {
			for k, v := range l.Headers {
				rw.Header().Set(k, v)
			}
			answer(cmp.Or(l.Status, http.StatusForbidden), map[string]string{"message": RateLimitSays + ". Please wait a few minutes before you try again."})
			return
		}
		out, msg := read.answer(dir, r)
		switch m := httpFailure.FindStringSubmatch(msg); {
		case msg == "" || len(out) > 0: // an answer can carry an error beside its data
		case m != nil:
			status, _ := strconv.Atoi(m[2])
			answer(status, map[string]string{"message": m[1]})
			return
		case read.graphql:
			answer(http.StatusOK, map[string]any{"errors": []map[string]string{{"message": strings.TrimPrefix(msg, "gh: ")}}})
			return
		case strings.HasPrefix(msg, "{"): // GitHub's own answer, as gh prints it
			answer(http.StatusNotFound, []byte(msg))
			return
		default:
			answer(http.StatusBadGateway, map[string]string{"message": strings.TrimPrefix(msg, "gh: ")})
			return
		}
		if read.graphql || !read.list {
			answer(http.StatusOK, out)
			return
		}
		var pages []json.RawMessage
		for d := json.NewDecoder(bytes.NewReader(out)); d.More(); {
			var page json.RawMessage
			if err := d.Decode(&page); err != nil {
				answer(http.StatusInternalServerError, map[string]string{"message": err.Error()})
				return
			}
			pages = append(pages, page)
		}
		if read.page > len(pages) {
			answer(http.StatusOK, []byte("[]"))
			return
		}
		if read.page < len(pages) {
			at := "http://" + r.Host + "/" + read.args[len(read.args)-1] + "&page="
			rw.Header().Set("Link", fmt.Sprintf(`<%s%d>; rel="next", <%[1]s%[3]d>; rel="last"`, at, read.page+1, len(pages)))
		}
		answer(http.StatusOK, []byte(pages[read.page-1]))
	})
}

// httpFailure is a failure that gives GitHub's HTTP status, as gh prints it.
var httpFailure = regexp.MustCompile(`^(?:gh: )?([^\n]*) \(HTTP (\d+)\)`)

// apiRead is one HTTP request as the gh call that makes the same read.
type apiRead struct {
	args    []string
	graphql bool
	list    bool // a REST list, which comes a page at a time
	page    int  // the list's page asked for, from 1
	first   bool // the read's first request: the later pages are the same call of gh's
}

func readOf(r *http.Request) (apiRead, error) {
	if r.URL.Path != "/graphql" {
		if r.Method != http.MethodGet {
			return apiRead{}, fmt.Errorf("fake GitHub only takes reads, not %s %s", r.Method, r.URL.Path)
		}
		// The query as it was asked for, without the page: what the fake gh and the tests know the read by.
		path, query, _ := strings.Cut(strings.TrimPrefix(r.URL.RequestURI(), "/"), "?")
		page := 1
		var rest []string
		for kv := range strings.SplitSeq(query, "&") {
			if v, ok := strings.CutPrefix(kv, "page="); ok {
				page, _ = strconv.Atoi(v)
			} else if kv != "" {
				rest = append(rest, kv)
			}
		}
		if len(rest) > 0 {
			path += "?" + strings.Join(rest, "&")
		}
		if r.URL.Query().Has("per_page") {
			return apiRead{args: []string{"api", "--paginate", path}, list: true, page: page, first: page == 1}, nil
		}
		return apiRead{args: []string{"api", path}, first: true}, nil
	}
	var body struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	b, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.Unmarshal(b, &body)
	}
	if err != nil {
		return apiRead{}, fmt.Errorf("fake GitHub can't read the query: %w", err)
	}
	args := []string{"api", "graphql"}
	if strings.Contains(body.Query, "$endCursor") {
		args = append(args, "--paginate")
	}
	args = append(args, "-f", "query="+body.Query)
	names := []string{}
	for k := range body.Variables {
		names = append(names, k)
	}
	slices.Sort(names)
	slices.SortStableFunc(names, func(a, b string) int { // owner and name first, as every call gives them
		at := func(s string) int { return (slices.Index([]string{"owner", "name"}, s) + 3) % 3 }
		return at(a) - at(b)
	})
	for _, k := range names {
		args = append(args, "-F", fmt.Sprintf("%s=%v", k, body.Variables[k]))
	}
	_, later := body.Variables["endCursor"]
	return apiRead{args: args, graphql: true, first: !later}, nil
}

// answer is what the fake gh prints for the read, and what it fails with.
func (a apiRead) answer(dir string, r *http.Request) (out []byte, msg string) {
	var b bytes.Buffer
	defer func() {
		if p := recover(); p != nil {
			f, ok := p.(failure)
			if !ok {
				panic(p)
			}
			out, msg = b.Bytes(), string(f)
		}
	}()
	w := readWorld(dir)
	w.out = &b
	time.Sleep(time.Duration(w.DelayMs) * time.Millisecond)
	if w.SignInRefused || r.Header.Get("Authorization") != "Bearer "+w.macToken() {
		fail("gh: Bad credentials (HTTP 401)")
	}
	if a.graphql { // a page at a time: the client asks for each
		graphql(w, w.Me, slices.DeleteFunc(slices.Clone(a.args[2:]), func(s string) bool { return s == "--paginate" }))
	} else {
		api(w, w.Me, a.args[1:])
	}
	return b.Bytes(), ""
}

// held says whether the test holds every call (testharness.HoldGh) or every clone (HoldClones), by the file it makes.
func held(dir, file string) bool {
	_, err := os.Stat(filepath.Join(dir, file))
	return err == nil
}
