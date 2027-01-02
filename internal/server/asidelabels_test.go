package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// asideView is a repo's human and waiting labels as GET /api/state shows them.
type asideView struct {
	Human   string `json:"human"`
	Waiting string `json:"waiting"`
}

func asideLabels(t *testing.T, s *testharness.Server) asideView {
	t.Helper()
	var st struct {
		Repos []struct {
			Labels asideView `json:"labels"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos %+v", st.Repos)
	}
	return st.Repos[0].Labels
}

// An issue with the human or the waiting label isn't picked, ready or not, and what it blocks is held out with a reason
// that names the label, wherever the blocker is among sub-issues. GitHub takes two cases of a name for one label.
func TestHumanAndWaitingIssuesArentPicked(t *testing.T) {
	testharness.Parallel(t)
	blockedBy := func(n, by int) testharness.Issue { is := ready(n); is.BlockedBy = []int{by}; return is }
	s := issuesRepo(t, []testharness.Issue{
		ready(1, "ready-for-human"), blockedBy(2, 1),
		ready(3, "Waiting"), blockedBy(4, 3),
		{Number: 5, Title: "Issue 5", Labels: []string{"ready-for-human"}}, blockedBy(6, 5),
		ready(7, "waiting", "ready-for-human"), blockedBy(8, 7),
		{Number: 9, Title: "Issue 9", Labels: []string{"waiting"}, SubIssues: []int{10}}, ready(10), blockedBy(11, 9),
		ready(12),
	}, testharness.Options{})
	q, held := queueOf(t, s)
	if len(q) != 1 || !equalGroups(groups(q), [][]int{{12}}) {
		t.Errorf("queue %+v, want #12 alone", q)
	}
	want := []heldIssue{
		{2, "Issue 2", "blocked by #1, which has the human label ready-for-human"},
		{4, "Issue 4", "blocked by #3, which has the waiting label waiting"},
		{6, "Issue 6", "blocked by #5, which has the human label ready-for-human"},
		{8, "Issue 8", "blocked by #7, which has the waiting label waiting"},
		{11, "Issue 11", "blocked by #9, which has the waiting label waiting"},
	}
	if !slices.Equal(held, want) {
		t.Errorf("held:\n%+v\nwant\n%+v", held, want)
	}
}

// A spec's ticket with either label can't start, nor can one that waits on it; the spec is queued for its other tickets,
// and held, with why, when none is left.
func TestHumanAndWaitingTicketsCantStart(t *testing.T) {
	testharness.Parallel(t)
	labelled := func(n int, label string) testharness.Issue {
		is := ticket(n)
		is.Labels = append(is.Labels, label)
		return is
	}
	for _, c := range []struct {
		name   string
		issues []testharness.Issue
		held   string // "" when the spec is queued
	}{
		{"another can start", spec1(labelled(2, "ready-for-human"), ticket(3, 2), ticket(4)), ""},
		{"human", spec1(labelled(2, "ready-for-human")), "#2 has the human label ready-for-human"},
		{"waiting", spec1(labelled(2, "waiting")), "#2 has the waiting label waiting"},
		{"waits on one", spec1(ticket(2, 3), labelled(3, "waiting")), "#2 is blocked by #3, which has the waiting label waiting"},
		{"waits on one that isn't ready", spec1(ticket(2, 3), testharness.Issue{Number: 3, Title: "Ticket 3", Labels: []string{"ready-for-human"}}),
			"#2 is blocked by #3, which has the human label ready-for-human"},
		{"waits on one outside the spec", append(spec1(ticket(2, 9)), testharness.Issue{Number: 9, Title: "Issue 9", Labels: []string{"waiting"}}),
			"#2 is blocked by #9, which has the waiting label waiting, outside the spec"},
	} {
		t.Run(c.name, func(t *testing.T) {
			q, held := queueOf(t, issuesRepo(t, c.issues, testharness.Options{}))
			if c.held == "" {
				if len(q) != 1 || q[0].Number != 1 || len(held) != 0 {
					t.Errorf("queue %+v and held %+v, want spec #1 queued", q, held)
				}
				return
			}
			if want := []heldIssue{{1, "Issue 1", "no ready ticket can start: " + c.held}}; len(q) != 0 || !slices.Equal(held, want) {
				t.Errorf("queue %+v and held %+v, want %+v held", q, held, want)
			}
		})
	}
}

// Both labels can be renamed, an empty one is its default again, and the queue and a spec job's prompt go by the names set.
func TestRenamedHumanAndWaitingLabels(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, append(spec1(ticket(2), ticket(3)), ready(4, "by hand"), ready(5, "ready-for-human", "waiting")), testharness.Options{})
	if got := asideLabels(t, s); got != (asideView{"ready-for-human", "waiting"}) {
		t.Errorf("labels %+v, want the defaults", got)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "labels": map[string]string{"human": " by hand ", "waiting": "on-hold"}})
	if got := asideLabels(t, s); got != (asideView{"by hand", "on-hold"}) {
		t.Errorf("labels %+v after the edit", got)
	}
	if q, _ := queueOf(t, s); !equalGroups(groups(q), [][]int{{5}}) {
		t.Errorf("queue %+v, want #5 in a group and not #4", q)
	}
	// waiting is no more than a skip label now, when the repo has it among those.
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "skipLabels": []string{"waiting"}})
	if q, _ := queueOf(t, s); len(groups(q)) != 0 {
		t.Errorf("queue %+v, want no group: #5 has a skip label", q)
	}
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":1}`); code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	a := s.ClaudeRuns()[0].Args
	if got := a[len(a)-1]; got != `/code-factory:implement-spec 1 --ready ready-for-agent --human "by hand" --waiting on-hold --implementers 5` {
		t.Errorf("first prompt %q", got)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "labels": map[string]string{"human": "", "waiting": " "}})
	if got := asideLabels(t, s); got != (asideView{"ready-for-human", "waiting"}) {
		t.Errorf("labels %+v, want the defaults again", got)
	}
}

// A human or waiting label that is the repo's ready or in-progress label, or the other of the two, is refused, a default
// too, and nothing is saved.
func TestAHumanOrWaitingLabelThatClashesIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, nil, testharness.Options{})
	for _, c := range []struct {
		name   string
		labels map[string]string
		says   []string
	}{
		{"human is ready", map[string]string{"human": "ready-for-agent"}, []string{"human label", "ready label", "ready-for-agent"}},
		{"waiting is ready", map[string]string{"ready": "go", "waiting": "Go"}, []string{"waiting label", "ready label"}},
		{"human is in progress", map[string]string{"human": "in-progress"}, []string{"human label", "in-progress label"}},
		{"waiting is in progress", map[string]string{"inProgress": "doing", "waiting": "doing"}, []string{"waiting label", "in-progress label"}},
		{"one another", map[string]string{"human": "later", "waiting": "later"}, []string{"human label", "waiting label", "later"}},
		{"ready is waiting's default", map[string]string{"ready": "waiting"}, []string{"waiting label", "ready label"}},
	} {
		b, _ := json.Marshal(map[string]any{"name": "acme/widgets", "sessionsAtOnce": 3, "labels": c.labels})
		code, out := s.Post("/api/repo", string(b))
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", c.name, code, out)
		}
		for _, w := range c.says {
			if !strings.Contains(string(out), w) {
				t.Errorf("%s: %s doesn't say %q", c.name, out, w)
			}
		}
	}
	if r := repoOf(t, s, "acme/widgets"); r.Labels.Ready != "ready-for-agent" || r.SessionsAtOnce != 1 {
		t.Errorf("a refused edit was saved: %+v", r)
	}
}

// A config saved before the two labels still loads when its ready label is one of their defaults, and its ready issues
// are still picked.
func TestAnOldConfigWhoseReadyLabelIsADefaultGoesOn(t *testing.T) {
	testharness.Parallel(t)
	config, _ := json.Marshal(map[string]any{"repos": []map[string]any{{"name": "acme/widgets", "folder": testharness.GitRepo(t),
		"labels": map[string]string{"ready": "ready-for-human", "inProgress": "in-progress", "triage": "needs-triage"}}}})
	s := testharness.Start(t, testharness.Options{ConfigBytes: config, Issues: map[string][]testharness.Issue{"acme/widgets": {
		{Number: 1, Title: "Issue 1", Labels: []string{"ready-for-human"}},
		{Number: 2, Title: "Issue 2", Labels: []string{"ready-for-human", "waiting"}},
	}}})
	if q, held := queueOf(t, s); !equalGroups(groups(q), [][]int{{1}}) || len(held) != 0 {
		t.Errorf("queue %+v and held %+v, want #1 picked", q, held)
	}
}

// Neither label is looked for on GitHub: one that isn't there gives no warning, can't be created, and stops nothing.
func TestAMissingHumanOrWaitingLabelStopsNothing(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{ready(1)}, testharness.Options{
		Labels: map[string][]string{"acme/widgets": {"ready-for-agent", "in-progress", "needs-triage"}}})
	if got := missingOf(t, s); len(got) != 0 {
		t.Errorf("missing labels %+v, want none", got)
	}
	if code, out := s.Post("/api/labels", `{"repo":"acme/widgets","name":"waiting"}`); code != http.StatusBadRequest {
		t.Errorf("create: %d %s, want 400", code, out)
	}
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[1]}`); code != http.StatusOK {
		t.Errorf("start: %d %q", code, msg)
	}
}

// A running job goes on when its issue gets one of the labels.
func TestARunningJobWhoseIssueGetsTheLabelGoesOn(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{ready(1), ready(2)}, testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("Auto to start the group", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
	writes := len(ghWrites(s))
	s.SetIssueLabels("acme/widgets", 1, "ready-for-agent", "in-progress", "ready-for-human")
	s.SetIssueLabels("acme/widgets", 2, "ready-for-agent", "in-progress", "waiting")
	time.Sleep(5 * testharness.Refresh)
	if st := autoNow(t, s); len(st.Jobs) != 1 || len(jobsWith(st, "working")) != 1 {
		t.Errorf("jobs %+v, want the one working on", st.Jobs)
	}
	if w := ghWrites(s); len(w) != writes {
		t.Errorf("wrote to GitHub: %q", w[writes:])
	}
}
