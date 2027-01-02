package server_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// asideLists is a repo with its human and waiting issues, and the lists beside them, as GET /api/state shows them.
type asideLists struct {
	Human    []triageIssue `json:"human"`
	Waiting  []triageIssue `json:"waiting"`
	Triage   []triageIssue `json:"triage"`
	Held     []heldIssue   `json:"held"`
	Error    string        `json:"error"`
	Estimate *struct {
		WorkLeft int `json:"workLeft"`
	} `json:"estimate"`
}

func asideListsNow(t *testing.T, s *testharness.Server) asideLists {
	t.Helper()
	var st struct {
		Repos []asideLists `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos %+v", st.Repos)
	}
	return st.Repos[0]
}

func wantNumbers(t *testing.T, list string, is []triageIssue, want ...int) {
	t.Helper()
	if got := numbersOf(is); !slices.Equal(got, want) {
		t.Errorf("%s lists %v, want %v", list, got, want)
	}
}

// Human and Waiting have every open issue with their label, oldest first, whatever other labels it has and wherever it is
// among sub-issues; one with both is in Waiting alone, and one with the triage label in Triage too. None is itself
// held out, and a read asks GitHub nothing more about one.
func TestHumanAndWaitingIssuesAreListed(t *testing.T) {
	testharness.Parallel(t)
	labelled := func(n int, labels ...string) testharness.Issue {
		return testharness.Issue{Number: n, Title: "Aside", Labels: labels}
	}
	container, spec := labelled(20, "waiting"), labelled(21, "ready-for-human")
	container.SubIssues, spec.SubIssues = []int{21}, []int{22, 23}
	closed := labelled(30, "ready-for-human")
	closed.State = "CLOSED"
	blocked := ready(40)
	blocked.BlockedBy = []int{9}
	s := issuesRepo(t, []testharness.Issue{
		labelled(9, "ready-for-human"), labelled(3, "ready-for-human", "ready-for-agent"), labelled(5, "Ready-For-Human", "needs-triage"),
		labelled(8, "waiting", "in-progress"), labelled(4, "waiting", "ready-for-human"),
		container, spec, labelled(22, "ready-for-human"), labelled(23, "waiting", "ready-for-agent"),
		closed, blocked, ready(41),
	}, testharness.Options{Refresh: time.Hour})
	r := asideListsNow(t, s)
	wantNumbers(t, "Human", r.Human, 3, 5, 9, 21, 22)
	wantNumbers(t, "Waiting", r.Waiting, 4, 8, 20, 23)
	wantNumbers(t, "Triage", r.Triage, 5)
	if want := []heldIssue{{40, "Issue 40", "blocked by #9, which has the human label ready-for-human"}}; !slices.Equal(r.Held, want) {
		t.Errorf("held %+v, want %+v", r.Held, want)
	}
	if r.Human[0].Title != "Aside" {
		t.Errorf("first human issue %+v, want its title", r.Human[0])
	}
	for _, part := range []string{"/issues/3/", "/issues/4/", "/issues/8/", "/issues/9/", "/issues/23/"} {
		if n := ghCalls(s, part); n != 0 {
			t.Errorf("%d calls to GitHub about %s, want none", n, part)
		}
	}
}

// Neither list counts towards the work left.
func TestHumanAndWaitingIssuesArentWorkLeft(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{ready(1), ready(2, "ready-for-human"), ready(3, "waiting")}, testharness.Options{})
	setAuto(t, s, true)
	// #1 is in neither the queue nor a job for a moment as Auto starts it. Were the others counted, it would never be 1.
	s.WaitFor("#1 alone to be the work left", func() bool {
		e := asideListsNow(t, s).Estimate
		return e != nil && e.WorkLeft == 1
	})
}

// An issue leaves its list, or moves to the other, at the next read after its labels change, and the lists go by the
// names the repo's settings have.
func TestHumanAndWaitingListsFollowTheLabels(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{ready(1, "ready-for-human"), ready(2, "waiting"), ready(3, "ready-for-human"), ready(4, "by hand")},
		testharness.Options{Refresh: time.Hour})
	s.SetIssueLabels("acme/widgets", 1, "ready-for-agent")
	s.SetIssueLabels("acme/widgets", 2, "ready-for-human")
	refreshNow(t, s)
	r := asideListsNow(t, s)
	wantNumbers(t, "Human", r.Human, 2, 3)
	wantNumbers(t, "Waiting", r.Waiting)
	if r.Waiting == nil {
		t.Error("waiting is null, want an empty list")
	}

	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "labels": map[string]string{"human": "by hand", "waiting": "ready-for-human"}})
	r = asideListsNow(t, s)
	wantNumbers(t, "Human after the rename", r.Human, 4)
	wantNumbers(t, "Waiting after the rename", r.Waiting, 2, 3)
}

// Mine is the one the triage queue has: yours are those the Mac's gh login opened or is assigned to.
func TestMineOfHumanAndWaitingIssues(t *testing.T) {
	testharness.Parallel(t)
	var issues []testharness.Issue
	for i, label := range []string{"ready-for-human", "waiting"} {
		issues = append(issues,
			testharness.Issue{Number: 10*i + 1, Title: "Opened by you", Author: "alex", Labels: []string{label}},
			testharness.Issue{Number: 10*i + 2, Title: "Assigned to you", Author: "sam", Assignees: []string{"alex"}, Labels: []string{label}},
			testharness.Issue{Number: 10*i + 3, Title: "Neither", Author: "sam", Body: "@alex, look", Labels: []string{label}})
	}
	r := asideListsNow(t, issuesRepo(t, issues, testharness.Options{Me: "alex"}))
	wantNumbers(t, "Human", r.Human, 1, 2, 3)
	if got := triageMine(r.Human); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("Mine of Human %v, want [1 2]", got)
	}
	wantNumbers(t, "Waiting", r.Waiting, 11, 12, 13)
	if got := triageMine(r.Waiting); !slices.Equal(got, []int{11, 12}) {
		t.Errorf("Mine of Waiting %v, want [11 12]", got)
	}
}

// Each human issue says when it was opened, from the same read, so that the console can put those of every repo in one
// order.
func TestHumanIssuesSayWhenTheyWereOpened(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{
		{Number: 1, Title: "Aside", Labels: []string{"ready-for-human"}, Created: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)},
	}, testharness.Options{})
	var st struct {
		Repos []struct {
			Human []struct {
				CreatedAt string `json:"createdAt"`
			} `json:"human"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if got := st.Repos[0].Human[0].CreatedAt; got != "2026-03-04T05:06:07Z" {
		t.Errorf("opened at %q, want 2026-03-04T05:06:07Z", got)
	}
}
