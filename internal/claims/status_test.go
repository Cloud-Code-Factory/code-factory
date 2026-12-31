package claims

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

const statusesJSON = `"planningStatuses":{"nodes":[{"id":"ID_todo","name":"Todo"},{"id":"ID_doing","name":"In progress"},{"id":"ID_review","name":"In review"}]}`

// issueJSON is issue number 1 as GitHub answers for it, with merged, a time or "", when its pull request merged, and
// closed when it was last closed.
func issueJSON(state, status, merged, closed string) string {
	node := func(field, at string) string {
		if at == "" {
			return `{"nodes":[]}`
		}
		return `{"nodes":[{"` + field + `":"` + at + `"}]}`
	}
	s := "null"
	if status != "" {
		s = `{"name":"` + status + `"}`
	}
	return `"i1":{"id":"ISSUE_1","state":"` + state + `","status":` + s + `,"closedByPullRequestsReferences":` +
		node("mergedAt", merged) + `,"timelineItems":` + node("createdAt", closed) + `}`
}

// statusGh puts a gh on PATH that answers the statuses' query with answer (and exits with exit), and other calls with
// success but for those that match refuse. It returns what reads the mutations it got.
func statusGh(t *testing.T, answer, exit, refuse string) (mutations func() string, r config.Repo) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "mutations")
	script := "#!/bin/sh\ncase \" $* \" in\n" + refuse + "\n*'query=mutation'*) echo \"$*\" >>'" + log + "' ;;\n" +
		"*planningStatuses*) echo '" + answer + "'; exit " + exit + " ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	r = config.Repo{Name: "acme/widgets"}
	r.Labels.InProgress = "in-progress"
	return func() string { b, _ := os.ReadFile(log); return string(b) }, r
}

func repoJSON(fields ...string) string {
	return `{"data":{"repository":{` + strings.Join(fields, ",") + `}}}`
}

func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	return &b
}

// What a claim and a release set an issue's status to, by what it is then.
func TestAnIssuesStatusFollowsItsClaim(t *testing.T) {
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	before, after, longAgo, longBefore := ago(4*time.Second), ago(2*time.Second), ago(48*time.Hour), ago(72*time.Hour)
	for name, c := range map[string]struct {
		issue             string
		claimed, released string // the status id set; "" none
	}{
		"no status":               {issueJSON("OPEN", "", "", ""), "ID_doing", ""},
		"backlog":                 {issueJSON("OPEN", "Backlog", "", ""), "ID_doing", ""},
		"in progress":             {issueJSON("OPEN", "In progress", "", ""), "", "ID_todo"},
		"in review":               {issueJSON("OPEN", "In review", "", ""), "ID_doing", "ID_todo"},
		"closed":                  {issueJSON("CLOSED", "In progress", "", ""), "", ""},
		"merged, not yet closed":  {issueJSON("OPEN", "In progress", after, ""), "", ""},
		"in review, merged":       {issueJSON("OPEN", "In review", after, ""), "", ""},
		"in review, merged once":  {issueJSON("OPEN", "In review", longAgo, ""), "ID_doing", "ID_todo"},
		"merged again since":      {issueJSON("OPEN", "In progress", after, before), "", ""},
		"merged long ago":         {issueJSON("OPEN", "In progress", longAgo, ""), "", "ID_todo"},
		"closed, merged, opened":  {issueJSON("OPEN", "In progress", longAgo, longBefore), "", "ID_todo"},
		"opened again since then": {issueJSON("OPEN", "In progress", before, after), "", "ID_todo"},
	} {
		t.Run(name, func(t *testing.T) {
			check := func(what, want, got string) {
				t.Helper()
				if want == "" && got != "" || want != "" && !strings.Contains(got, `issueId: "ISSUE_1", statusId: "`+want+`"`) {
					t.Errorf("%s set %q, want %q", what, got, want)
				}
			}
			ctx := context.Background()
			got, r := statusGh(t, repoJSON(statusesJSON, c.issue), "0", "")
			if err := Claim(ctx, r, []int{1}, "x"); err != nil {
				t.Fatal(err)
			}
			check("claim", c.claimed, got())
			got, r = statusGh(t, repoJSON(statusesJSON, c.issue), "0", "")
			if err := Release(ctx, r, []int{1}, "x", "was stopped"); err != nil {
				t.Fatal(err)
			}
			check("release", c.released, got())
			got, r = statusGh(t, repoJSON(statusesJSON, c.issue), "0", "")
			if err := ReleaseEach(ctx, r, []int{1}, "x", "ended", func(int) {}); err != nil {
				t.Fatal(err)
			}
			check("release each", c.released, got())
		})
	}
}

// A claim taken back puts the status back too; one whose label stayed on is still claimed, so its status stays.
func TestAStatusFollowsTheLabel(t *testing.T) {
	doing := repoJSON(statusesJSON, issueJSON("OPEN", "In progress", "", ""))
	got, r := statusGh(t, doing, "0", `*" comment "*) exit 1 ;;`)
	if err := Claim(context.Background(), r, []int{1}, "x"); err == nil || !strings.Contains(got(), "ID_todo") {
		t.Errorf("Claim = %v, set %q, want an error and Todo", err, got())
	}
	got, r = statusGh(t, doing, "0", `*" comment "*) exit 1 ;;`)
	if err := ReleaseEach(context.Background(), r, []int{1}, "x", "ended", func(int) {}); err == nil || !strings.Contains(got(), "ID_todo") {
		t.Errorf("ReleaseEach with its comment refused = %v, set %q, want an error and Todo", err, got())
	}
	got, r = statusGh(t, doing, "0", `*--remove-label*) exit 1 ;;`)
	if err := Release(context.Background(), r, []int{1}, "x", "was stopped"); err == nil || got() != "" {
		t.Errorf("Release = %v, set %q, want an error and nothing set", err, got())
	}
}

// A status that can't be read or set leaves the claim and its release whole, and is logged.
func TestAFailedStatusIsOnlyLogged(t *testing.T) {
	open := issueJSON("OPEN", "In review", "", "")
	for name, c := range map[string]struct{ answer, exit, refuse, says string }{
		"no statuses":      {`{"data":{"repository":null},"errors":[{"message":"x"}]}`, "1", "", "exit status 1"},
		"no answer":        {"", "0", "", "unexpected end of JSON"},
		"other names":      {repoJSON(`"planningStatuses":{"nodes":[{"id":"a","name":"Doing"}]}`, open), "0", "", "no status named"},
		"mutation refused": {repoJSON(statusesJSON, open), "0", `*'query=mutation'*) echo no way >&2; exit 1 ;;`, "no way"},
	} {
		t.Run(name, func(t *testing.T) {
			log := logged(t)
			_, r := statusGh(t, c.answer, c.exit, c.refuse)
			if err := Claim(context.Background(), r, []int{1}, "x"); err != nil {
				t.Errorf("Claim = %v", err)
			}
			if err := Release(context.Background(), r, []int{1}, "x", "was stopped"); err != nil {
				t.Errorf("Release = %v", err)
			}
			if n := strings.Count(log.String(), c.says); n < 2 {
				t.Errorf("logged %d times, want both:\n%s", n, log)
			}
		})
	}
}
