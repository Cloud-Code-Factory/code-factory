package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func httptestRequest(method, path, host string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.Host = host
	return r
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func ioNopCloser(s string) io.ReadCloser { return io.NopCloser(strings.NewReader(s)) }

// withTickets makes each open issue titled "Spec…" a spec, as GitHub has one: an open sub-issue (a ready ticket,
// numbered 1000 more, which no group takes as it is the spec's) is added under it. No label says an issue is a spec.
func withTickets(issues ...testharness.Issue) []testharness.Issue {
	var out []testharness.Issue
	for _, is := range issues {
		if strings.HasPrefix(is.Title, "Spec") && is.State != "CLOSED" {
			is.SubIssues = append(is.SubIssues, is.Number+1000)
			out = append(out, is, testharness.Issue{Number: is.Number + 1000, Title: fmt.Sprintf("Ticket of #%d", is.Number),
				Labels: []string{"ready-for-agent", "agent-ready"}}) // ready under the default and a custom ready label
			continue
		}
		out = append(out, is)
	}
	return out
}

// errorBody is the body the server refuses with, {"error": msg}, for a refusal a helper has decoded already.
func errorBody(t *testing.T, msg string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]string{"error": msg})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// renamed is the refusals.Check pairs that show a test's temp folder as the fixed folder as, in a recording: the
// folder as given and with its symlinks resolved (macOS's /var is /private/var), as the server may name either.
func renamed(folder, as string) []string {
	pairs := []string{}
	if real, err := filepath.EvalSymlinks(folder); err == nil && real != folder {
		pairs = append(pairs, real, as)
	}
	return append(pairs, folder, as)
}
