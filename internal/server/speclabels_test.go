package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// spec1With is spec #1 with these labels over tickets.
func spec1With(labels []string, tickets ...testharness.Issue) []testharness.Issue {
	issues := spec1(tickets...)
	issues[0].Labels = labels
	return issues
}

// A spec's tickets decide whether it is queued, held out or left out of both, not its own ready label; its triage,
// human or waiting label keeps it out of both.
func TestASpecsTicketsDecideWhetherItIsQueued(t *testing.T) {
	testharness.Parallel(t)
	const blocked = "no ready ticket can start: #2 is blocked by #9, outside the spec"
	const noneReady = "has no ticket labelled ready-for-agent"
	outside := testharness.Issue{Number: 9, Title: "Issue 9"}
	canStart, waits, notReady := ticket(2), ticket(2, 9), testharness.Issue{Number: 2, Title: "Ticket 2"}
	for _, c := range []struct {
		name   string
		labels []string
		ticket testharness.Issue
		queued bool
		held   string // the reason, or "" when not held out
	}{
		{"ready, a ticket can start", []string{"ready-for-agent"}, canStart, true, ""},
		{"ready, no ready ticket can start", []string{"ready-for-agent"}, waits, false, blocked},
		{"ready, no ready ticket", []string{"ready-for-agent"}, notReady, false, noneReady},
		{"no label, a ticket can start", nil, canStart, true, ""},
		{"no label, no ready ticket can start", nil, waits, false, blocked},
		{"no label, no ready ticket", nil, notReady, false, ""},
		{"other labels, a ticket can start", []string{"needs-info"}, canStart, true, ""},
		{"human, a ticket can start", []string{"ready-for-human"}, canStart, false, ""},
		{"human and ready, no ready ticket can start", []string{"ready-for-human", "ready-for-agent"}, waits, false, ""},
		{"waiting, a ticket can start", []string{"waiting"}, canStart, false, ""},
		{"triage, a ticket can start", []string{"needs-triage"}, canStart, false, ""},
		{"triage and ready, a ticket can start", []string{"needs-triage", "ready-for-agent"}, canStart, false, ""},
		{"triage and ready, no ready ticket can start", []string{"needs-triage", "ready-for-agent"}, waits, false, ""},
		{"triage and ready, no ready ticket", []string{"needs-triage", "ready-for-agent"}, notReady, false, ""},
		{"in progress", []string{"in-progress"}, canStart, false, ""},
		{"skip label", []string{"blocked"}, canStart, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := issuesRepo(t, append(spec1With(c.labels, c.ticket), outside), testharness.Options{
				Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), SkipLabels: []string{"blocked"}}}})
			q, held := queueOf(t, s)
			// The spec is the only thing that can be queued: its ticket never goes in an issue group.
			if queued := len(q) == 1 && q[0].Kind == "spec" && q[0].Number == 1; queued != c.queued || !queued && len(q) != 0 {
				t.Errorf("queue %+v, want the spec in it: %v", q, c.queued)
			}
			var want []heldIssue
			if c.held != "" {
				want = []heldIssue{{1, "Issue 1", c.held}}
			}
			if !slices.Equal(held, want) {
				t.Errorf("held %+v, want %+v", held, want)
			}
		})
	}
}

// A spec without the ready label that is held is queued once the blocker closes, and can be started.
func TestAnUnlabelledSpecIsQueuedOnceItsBlockerCloses(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, append(spec1With(nil, ticket(2, 9)), testharness.Issue{Number: 9, Title: "Issue 9"}), testharness.Options{})
	if q, held := queueOf(t, s); len(q) != 0 || len(held) != 1 {
		t.Fatalf("queue %+v and held %+v, want the spec held", q, held)
	}
	s.CloseIssue("acme/widgets", 9)
	s.WaitFor("spec #1 to be queued", func() bool {
		q, held := queueOf(t, s)
		return len(q) == 1 && q[0].Number == 1 && len(held) == 0
	})
	if code, j, msg := start(t, s, `{"repo":"acme/widgets","number":1}`); code != http.StatusOK {
		t.Fatalf("start: %d %q (%+v)", code, msg, j)
	}
}

// The triage label that keeps a spec out is the repo's configured one, and the spec comes back without it. No blockers
// are read for a spec it keeps out.
func TestACustomTriageLabelKeepsASpecOut(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, spec1With([]string{"needs-triage", "ready-for-agent"}, ticket(2)), testharness.Options{})
	if q, _ := queueOf(t, s); len(q) != 0 {
		t.Fatalf("queue %+v, want none", q)
	}
	for _, c := range s.Calls() {
		if strings.Contains(strings.Join(c, " "), "issues/2/dependencies/blocked_by") {
			t.Errorf("read the blockers of a ticket of a spec that can't be picked: %q", c)
		}
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets",
		"labels": map[string]string{"triage": "triage-me"}})
	if q, _ := queueOf(t, s); len(q) != 1 || q[0].Number != 1 {
		t.Errorf("queue %+v, want spec #1: needs-triage isn't the repo's triage label now", q)
	}
	s.SetIssueLabels("acme/widgets", 1, "triage-me", "ready-for-agent")
	s.WaitFor("spec #1 to leave the queue", func() bool { q, _ := queueOf(t, s); return len(q) == 0 })
	s.SetIssueLabels("acme/widgets", 1)
	s.WaitFor("spec #1 to be queued without the label", func() bool { q, _ := queueOf(t, s); return len(q) == 1 })
}

// A skipped spec, one not assigned to you where only yours are taken, and a container stay out without the ready label
// too.
func TestAnUnlabelledSpecThatIsUnavailableStaysOut(t *testing.T) {
	testharness.Parallel(t)
	t.Run("skipped", func(t *testing.T) {
		s := issuesRepo(t, spec1With(nil, ticket(2)), testharness.Options{})
		if q, _ := queueOf(t, s); len(q) != 1 {
			t.Fatalf("queue %+v, want spec #1", q)
		}
		mustPost(t, s, "/api/skip", map[string]any{"repo": "acme/widgets", "number": 1})
		if q, held := queueOf(t, s); len(q) != 0 || len(held) != 0 {
			t.Errorf("queue %+v and held %+v, want neither", q, held)
		}
	})
	t.Run("not assigned", func(t *testing.T) {
		mine := spec1With(nil, ticket(2))
		mine[0].Assignees = []string{"me"}
		other := testharness.Issue{Number: 3, Title: "Issue 3", SubIssues: []int{4}}
		s := issuesRepo(t, append(mine, other, ticket(4)), testharness.Options{Me: "me",
			Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), OnlyAssignedToMe: true}}})
		if q, held := queueOf(t, s); len(q) != 1 || q[0].Number != 1 || len(held) != 0 {
			t.Errorf("queue %+v and held %+v, want spec #1 alone", q, held)
		}
	})
	t.Run("container", func(t *testing.T) {
		container := testharness.Issue{Number: 5, Title: "PRD", SubIssues: []int{1, 6}}
		s := issuesRepo(t, append(spec1With(nil, ticket(2)), container, ticket(6)), testharness.Options{})
		if q, held := queueOf(t, s); len(q) != 1 || q[0].Number != 1 || len(held) != 0 {
			t.Errorf("queue %+v and held %+v, want spec #1 alone", q, held)
		}
	})
}
