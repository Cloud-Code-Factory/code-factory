package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type groupIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

type groupItem struct {
	Kind   string       `json:"kind"`
	Number int          `json:"number"`
	Title  string       `json:"title"`
	Issues []groupIssue `json:"issues"`
}

type heldIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

type groupsState struct {
	Repos []struct {
		Name    string      `json:"name"`
		Queue   []groupItem `json:"queue"`
		Held    []heldIssue `json:"held"`
		Skipped []groupItem `json:"skipped"`
		Error   string      `json:"error"`
	} `json:"repos"`
}

func ready(n int, extra ...string) testharness.Issue {
	return testharness.Issue{Number: n, Title: fmt.Sprintf("Issue %d", n), Labels: append([]string{"ready-for-agent"}, extra...)}
}

// specOf makes is a spec: an open sub-issue, ticket, ready (it is the spec's, so no group takes it), comes after it.
func specOf(is testharness.Issue, ticket int) []testharness.Issue {
	is.SubIssues = append(is.SubIssues, ticket)
	return []testharness.Issue{is, {Number: ticket, Title: fmt.Sprintf("Ticket %d", ticket), Labels: []string{"ready-for-agent"}}}
}

func queueOf(t *testing.T, s *testharness.Server) (queue []groupItem, held []heldIssue) {
	t.Helper()
	var st groupsState
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 || st.Repos[0].Error != "" {
		t.Fatalf("repos: %+v", st.Repos)
	}
	return st.Repos[0].Queue, st.Repos[0].Held
}

func groupNumbers(it groupItem) []int {
	var ns []int
	for _, is := range it.Issues {
		ns = append(ns, is.Number)
	}
	return ns
}

// groups is the queue's issue groups, each as its numbers in order.
func groups(q []groupItem) [][]int {
	var gs [][]int
	for _, it := range q {
		if it.Kind == "issues" {
			gs = append(gs, groupNumbers(it))
		}
	}
	return gs
}

func issuesRepo(t *testing.T, issues []testharness.Issue, o testharness.Options) *testharness.Server {
	t.Helper()
	if o.Repos == nil {
		o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}
	}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": issues}
	return testharness.Start(t, o)
}

// The queue lists its specs first, then issue groups of the 5 oldest available issues each.
func TestIssueGroupsTakeTheOldestFive(t *testing.T) {
	testharness.Parallel(t)
	var issues []testharness.Issue
	for n := 20; n >= 10; n-- {
		issues = append(issues, ready(n))
	}
	issues = append(issues, ready(9)) // #9 isn't ready below
	issues[len(issues)-1].Labels = nil
	issues = append(issues, specOf(ready(30), 31)...)
	s := issuesRepo(t, issues, testharness.Options{})
	q, held := queueOf(t, s)
	if len(q) == 0 || q[0].Kind != "spec" || q[0].Number != 30 {
		t.Fatalf("queue %+v: want the spec first", q)
	}
	want := [][]int{{10, 11, 12, 13, 14}, {15, 16, 17, 18, 19}, {20}}
	if got := groups(q); !equalGroups(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
	if q[1].Issues[0].Title != "Issue 10" {
		t.Errorf("group titles: %+v", q[1].Issues)
	}
	if len(held) != 0 {
		t.Errorf("held: %+v", held)
	}
}

func equalGroups(a, b [][]int) bool {
	return slices.EqualFunc(a, b, func(x, y []int) bool { return slices.Equal(x, y) })
}

// A group takes its issues' blockers with them, from GitHub's native dependencies and `Blocked by` lines, each
// before the issues it blocks; a closed blocker is done and needs nothing.
func TestIssueGroupsIncludeBlockers(t *testing.T) {
	testharness.Parallel(t)
	issues := []testharness.Issue{ready(10), ready(11), ready(12), ready(13), ready(14), ready(40), ready(41), ready(42)}
	issues[0].BlockedBy = []int{41}                                                 // native
	issues[1].Body = "Some text.\n\nBlocked by #40, and acme/widgets#99 (closed)\n" // a line
	issues[2].Body = "- Blocked by: https://github.com/acme/widgets/issues/42"
	issues[3].BlockedBy = []int{5} // closed
	issues = append(issues, testharness.Issue{Number: 5, Title: "done", State: "CLOSED"})
	s := issuesRepo(t, issues, testharness.Options{})
	q, held := queueOf(t, s)
	want := [][]int{{41, 10, 40, 11, 42, 12, 13, 14}}
	if got := groups(q); !equalGroups(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
	if len(held) != 0 {
		t.Errorf("held: %+v", held)
	}
}

// A group holds at most 10 issues; a chain longer than that is cut in dependency order, and the rest waits for a
// later group.
func TestIssueGroupsCapAtTenAndCutAChain(t *testing.T) {
	testharness.Parallel(t)
	// #1 is blocked by #2, #2 by #3, ... #12 by nothing: a chain of 12.
	var issues []testharness.Issue
	for n := 1; n <= 12; n++ {
		is := ready(n)
		if n < 12 {
			is.BlockedBy = []int{n + 1}
		}
		issues = append(issues, is)
	}
	s := issuesRepo(t, issues, testharness.Options{})
	q, held := queueOf(t, s)
	want := [][]int{{12, 11, 10, 9, 8, 7, 6, 5, 4, 3}}
	if got := groups(q); !equalGroups(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
	if len(held) != 2 || held[0].Number != 1 || held[1].Number != 2 || held[1].Reason != "waits for #3, in an earlier group" {
		t.Errorf("held: %+v", held)
	}
}

// Five oldest issues with blockers that together pass 10: the group stops at 10, the rest go in the next.
func TestIssueGroupsCapAtTen(t *testing.T) {
	testharness.Parallel(t)
	var issues []testharness.Issue
	for n := 1; n <= 5; n++ { // each of #1..#5 is blocked by #(n+20) and #(n+30)
		is := ready(n)
		is.BlockedBy = []int{n + 20, n + 30}
		issues = append(issues, is, ready(n+20), ready(n+30))
	}
	s := issuesRepo(t, issues, testharness.Options{})
	q, _ := queueOf(t, s)
	got := groups(q)
	if len(got) == 0 || len(got[0]) != 10 {
		t.Fatalf("groups %v: want the first to hold 10", got)
	}
	want := []int{21, 31, 1, 22, 32, 2, 23, 33, 3, 24}
	if !slices.Equal(got[0], want) {
		t.Errorf("first group %v, want %v", got[0], want)
	}
}

// Spec sub-issues, claimed issues, skip labels and issues not ready stay out of groups; an issue whose blocker is one
// of them is held out, and says why.
func TestIssueGroupsLeaveOutWhatIsntAvailable(t *testing.T) {
	testharness.Parallel(t)
	spec := ready(1)
	spec.SubIssues = []int{2, 3}
	issues := []testharness.Issue{spec, ready(2), ready(3), ready(4, "in-progress"), ready(5, "waiting"),
		{Number: 6, Title: "Issue 6"}, ready(7), ready(8), ready(9), ready(10), ready(11), ready(12)}
	issues[6].BlockedBy = []int{2}   // #7: blocked by a sub-issue
	issues[7].BlockedBy = []int{4}   // #8: by a claimed issue
	issues[8].Body = "Blocked by #5" // #9: by a skip label
	issues[9].BlockedBy = []int{6}   // #10: by one not ready
	issues[10].BlockedBy = []int{10} // #11: by #10, held itself
	s := issuesRepo(t, issues, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets",
		Folder: testharness.GitRepo(t), SkipLabels: []string{"waiting"}}}})
	q, held := queueOf(t, s)
	if got := groups(q); !equalGroups(got, [][]int{{12}}) {
		t.Errorf("groups %v, want [[12]]", got)
	}
	want := []heldIssue{
		{7, "Issue 7", "blocked by #2, which is a sub-issue of spec #1"},
		{8, "Issue 8", "blocked by #4, which is in progress"},
		{9, "Issue 9", "blocked by #5, which has the skip label waiting"},
		{10, "Issue 10", "blocked by #6, which isn't labelled ready-for-agent"},
		{11, "Issue 11", "blocked by #10, which is held out: blocked by #6, which isn't labelled ready-for-agent"},
	}
	if !slices.Equal(held, want) {
		t.Errorf("held:\n%+v\nwant\n%+v", held, want)
	}
}

// With "only assigned to me" on, only my issues and specs are picked; a blocker assigned to someone else holds its
// issue out.
func TestIssueGroupsOnlyAssignedToMe(t *testing.T) {
	testharness.Parallel(t)
	mine := func(is testharness.Issue) testharness.Issue { is.Assignees = []string{"me"}; return is }
	issues := []testharness.Issue{mine(ready(1)), ready(2), mine(ready(3)), ready(4), mine(ready(5))}
	issues[4].BlockedBy = []int{4}
	issues[0].SubIssues, issues[1].SubIssues = []int{6}, []int{7}
	issues = append(issues, ready(6), ready(7))
	s := issuesRepo(t, issues, testharness.Options{Me: "me", Repos: []testharness.Repo{{Name: "acme/widgets",
		Folder: testharness.GitRepo(t), OnlyAssignedToMe: true}}})
	q, held := queueOf(t, s)
	if len(q) != 2 || q[0].Kind != "spec" || q[0].Number != 1 || !slices.Equal(groupNumbers(q[1]), []int{3}) {
		t.Errorf("queue %+v", q)
	}
	if len(held) != 1 || held[0].Number != 5 || held[0].Reason != "blocked by #4, which isn't assigned to you" {
		t.Errorf("held: %+v", held)
	}
}

// Start on a group claims every issue in it and starts its session with /code-factory:implement-issues and their
// numbers; the group leaves the queue. A group that isn't in the queue as named is refused.
func TestStartAGroupClaimsEachIssue(t *testing.T) {
	testharness.Parallel(t)
	issues := []testharness.Issue{ready(10), ready(11), ready(12)}
	issues[0].BlockedBy = []int{12}
	s := issuesRepo(t, issues, testharness.Options{})
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[10,11,12]}`); code != http.StatusConflict {
		t.Errorf("a group out of order: %d %q", code, msg)
	}
	code, j, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[12,10,11]}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	if j.Kind != "issues" || !slices.Equal(j.Numbers, []int{12, 10, 11}) || j.Status != "working" {
		t.Errorf("job %+v", j)
	}
	var labelled, commented []string
	for _, w := range ghWrites(s) {
		if w[1] == "edit" && flagValue(w, "--add-label") == "in-progress" {
			labelled = append(labelled, w[2])
		}
		if w[1] == "comment" && strings.Contains(flagValue(w, "--body"), j.Worktree) {
			commented = append(commented, w[2])
		}
	}
	if !slices.Equal(labelled, []string{"12", "10", "11"}) || !slices.Equal(commented, []string{"12", "10", "11"}) {
		t.Errorf("claims: labelled %v, commented %v", labelled, commented)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	a := s.ClaudeRuns()[0].Args
	if got := a[len(a)-1]; got != "/code-factory:implement-issues 12 10 11 --implementers 5" {
		t.Errorf("first prompt %q", got)
	}
	if q, _ := queueOf(t, s); len(groups(q)) != 0 {
		t.Errorf("queue after start: %+v", q)
	}
}

func skipState(t *testing.T, s *testharness.Server) groupsState {
	t.Helper()
	var st groupsState
	s.GetJSON("/api/state", &st)
	return st
}

// Skip holds an item back in the state file only (nothing reaches GitHub), survives a restart, and Unskip brings it
// back.
func TestSkipSurvivesARestartAndUnskipBringsItBack(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, append(specOf(ready(1), 2), ready(10), ready(11)), testharness.Options{})

	for _, body := range []string{`{"repo":"acme/widgets","number":1}`, `{"repo":"acme/widgets","kind":"issues","numbers":[10,11]}`} {
		if code, b := s.Post("/api/skip", body); code != http.StatusOK {
			t.Fatalf("skip %s: %d %s", body, code, b)
		}
	}
	if code, _ := s.Post("/api/skip", `{"repo":"acme/widgets","number":99}`); code != http.StatusConflict {
		t.Errorf("skipping what isn't queued: %d", code)
	}
	if w := ghWrites(s); len(w) != 0 {
		t.Errorf("skip reached GitHub: %q", w)
	}
	if code, _, _ := start(t, s, `{"repo":"acme/widgets","number":1}`); code != http.StatusConflict {
		t.Errorf("start on a skipped spec: %d", code)
	}

	s.Restart()
	st := skipState(t, s).Repos[0]
	if len(st.Queue) != 0 {
		t.Errorf("queue after restart: %+v", st.Queue)
	}
	if len(st.Skipped) != 2 || st.Skipped[0].Kind != "spec" || st.Skipped[0].Number != 1 || st.Skipped[0].Title != "Issue 1" ||
		!slices.Equal(groupNumbers(st.Skipped[1]), []int{10, 11}) || st.Skipped[1].Issues[1].Title != "Issue 11" {
		t.Errorf("skipped after restart: %+v", st.Skipped)
	}

	if code, b := s.Post("/api/unskip", `{"repo":"acme/widgets","kind":"issues","numbers":[10,11]}`); code != http.StatusOK {
		t.Fatalf("unskip: %d %s", code, b)
	}
	if code, _ := s.Post("/api/unskip", `{"repo":"acme/widgets","kind":"issues","numbers":[10,11]}`); code != http.StatusNotFound {
		t.Errorf("unskip twice: %d", code)
	}
	st = skipState(t, s).Repos[0]
	if got := groups(st.Queue); !equalGroups(got, [][]int{{10, 11}}) || len(st.Skipped) != 1 {
		t.Errorf("after unskip: queue %+v, skipped %+v", st.Queue, st.Skipped)
	}
}

// GitHub lists sub-issues and blockers 30 to a page: a spec with more sub-issues than that keeps every one of them
// out of the groups, and an issue with more blockers than that waits for every one.
func TestSubIssuesAndBlockersPastTheFirstPageCount(t *testing.T) {
	testharness.Parallel(t)
	spec := testharness.Issue{Number: 1, Title: "Spec: big"}
	issues := []testharness.Issue{}
	for n := 2; n <= 36; n++ {
		spec.SubIssues = append(spec.SubIssues, n)
		issues = append(issues, ready(n))
	}
	// #100 is blocked by #101..#135, all ready but #135.
	blocked := ready(100)
	for n := 101; n <= 135; n++ {
		blocked.BlockedBy = append(blocked.BlockedBy, n)
		if n < 135 {
			issues = append(issues, ready(n))
		}
	}
	issues = append(issues, spec, blocked, testharness.Issue{Number: 135, Title: "Not ready"})
	s := issuesRepo(t, issues, testharness.Options{})
	queue, held := queueOf(t, s)
	for _, g := range groups(queue) {
		if slices.ContainsFunc(g, func(n int) bool { return n <= 36 || n == 100 }) {
			t.Errorf("a group with a sub-issue or #100: %v", g)
		}
	}
	if i := slices.IndexFunc(held, func(h heldIssue) bool { return h.Number == 100 }); i < 0 || !strings.Contains(held[i].Reason, "#135") {
		t.Errorf("held: %+v", held)
	}
}

// A claim that fails part way leaves nothing behind: the labels come off, and the comments already posted are
// deleted.
func TestAClaimThatFailsPartWayTakesItsCommentsBack(t *testing.T) {
	testharness.Parallel(t)
	issues := []testharness.Issue{ready(10), ready(11)}
	issues[1].RefuseComments = true
	s := issuesRepo(t, issues, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[10,11]}`)
	if code != http.StatusBadGateway || j.Status != "failed" {
		t.Fatalf("start: %d %q %+v", code, msg, j)
	}
	if c := s.Comments("acme/widgets", 10); len(c) != 0 {
		t.Errorf("comments left on #10: %q", c)
	}
	if q, _ := queueOf(t, s); !slices.ContainsFunc(groups(q), func(g []int) bool { return slices.Equal(g, []int{10, 11}) }) {
		t.Errorf("the group isn't back in the queue: %+v", q)
	}
}

// In a two-level tree the parent is a spec item and its open sub-issues are held as its own, with no spec label
// anywhere; an issue whose sub-issues are all closed is a plain issue. GitHub isn't asked for the sub-issues of every
// open issue to find this out.
func TestAnIssueWithOpenSubIssuesIsASpec(t *testing.T) {
	testharness.Parallel(t)
	spec := ready(1)
	spec.SubIssues = []int{2, 3}
	done := ready(5)
	done.SubIssues = []int{6}
	issues := []testharness.Issue{spec, ready(2), ready(3), done,
		{Number: 6, Title: "Issue 6", State: "CLOSED", Labels: []string{"ready-for-agent"}}, ready(7), ready(8)}
	issues[6].BlockedBy = []int{2} // #8: blocked by a sub-issue, so held out, saying why
	s := issuesRepo(t, issues, testharness.Options{})
	q, held := queueOf(t, s)
	if len(q) == 0 || q[0].Kind != "spec" || q[0].Number != 1 {
		t.Fatalf("queue %+v: want spec #1 first", q)
	}
	for _, it := range q[1:] {
		if it.Kind == "spec" {
			t.Errorf("a second spec: %+v", it)
		}
	}
	if got := groups(q); !equalGroups(got, [][]int{{5, 7}}) {
		t.Errorf("groups %v, want [[5 7]]", got)
	}
	if want := []heldIssue{{8, "Issue 8", "blocked by #2, which is a sub-issue of spec #1"}}; !slices.Equal(held, want) {
		t.Errorf("held %+v, want %+v", held, want)
	}
	if c := subIssueCalls(s); len(c) != 0 {
		t.Errorf("sub_issues calls with the sub-issue tree read: %v", c)
	}
}

// subIssueCalls is the server's gh api .../sub_issues calls so far.
func subIssueCalls(s *testharness.Server) [][]string {
	var out [][]string
	for _, c := range s.Calls() {
		if len(c) >= 3 && c[0] == "api" && strings.Contains(strings.Join(c, " "), "/sub_issues") {
			out = append(out, c)
		}
	}
	return out
}

// The queue reads every open issue, however many: past GitHub's 1000 for one search, and past a page of 100. Open
// pull requests, which the REST list mixes in, stay out.
func TestTheQueueReadsEveryOpenIssue(t *testing.T) {
	testharness.Parallel(t)
	var issues []testharness.Issue
	for n := 1; n <= 1150; n++ {
		issues = append(issues, testharness.Issue{Number: n, Title: fmt.Sprintf("Issue %d", n)})
	}
	issues[1099] = ready(1100)
	issues[1100] = ready(1101)
	issues[1100].BlockedBy = []int{1149} // held out by a blocker past the 1000th, which isn't ready
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Issues: map[string][]testharness.Issue{"acme/widgets": issues},
		Pulls:  map[string][]testharness.PR{"acme/widgets": {{Number: 1200, Head: "feature", State: "OPEN"}}},
	})
	q, held := queueOf(t, s)
	if got := groups(q); !equalGroups(got, [][]int{{1100}}) {
		t.Errorf("groups %v, want [[1100]]", got)
	}
	if want := []heldIssue{{1101, "Issue 1101", "blocked by #1149, which isn't labelled ready-for-agent"}}; !slices.Equal(held, want) {
		t.Errorf("held %+v, want %+v", held, want)
	}
}

// Without the sub-issue tree (a token or GitHub version without sub-issue summaries) nothing says which issues are
// specs, and a spec's tickets would go into groups implement-issues won't build: the queue read fails, saying why.
func TestASubIssueTreeErrorFailsTheQueueRead(t *testing.T) {
	testharness.Parallel(t)
	parent := ready(2)
	parent.SubIssues = []int{3}
	s := issuesRepo(t, []testharness.Issue{parent, ready(3), ready(4)}, testharness.Options{
		GraphQLErrors: map[string]string{"acme/widgets": "Field 'subIssuesSummary' doesn't exist on type 'Issue'"},
	})
	var st groupsState
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 || !strings.Contains(st.Repos[0].Error, "subIssuesSummary") || len(st.Repos[0].Queue) != 0 {
		t.Errorf("repos: %+v", st.Repos)
	}
}

// A spec is the lowest level with sub-issues. In a three-level tree, as in a repo with a roadmap issue (#7 over the specs #12 and
// #18, each over its tickets), the middle issues are the specs; the top one is in no item and no group, whatever its
// labels; the bottom ones are held as their spec's and are in no group. An issue below the top one with no tickets
// of its own stays out of the groups too. No spec label is read.
func TestSpecsAreTheLowestLevelWithSubIssues(t *testing.T) {
	testharness.Parallel(t)
	top := ready(7)
	top.SubIssues = []int{12, 18, 20}
	mid1, mid2 := ready(12), ready(18)
	mid1.SubIssues, mid2.SubIssues = []int{89, 94}, []int{129}
	blocked := ready(300)
	blocked.BlockedBy = []int{89}
	issues := []testharness.Issue{top, mid1, mid2, ready(20), ready(89), ready(94), ready(129), ready(200), blocked}
	s := issuesRepo(t, issues, testharness.Options{})
	q, held := queueOf(t, s)
	var specs []int
	for _, it := range q {
		if it.Kind == "spec" {
			specs = append(specs, it.Number)
		}
	}
	if !slices.Equal(specs, []int{12, 18}) {
		t.Errorf("specs %v, want [12 18]: queue %+v", specs, q)
	}
	if got := groups(q); !equalGroups(got, [][]int{{200}}) {
		t.Errorf("groups %v, want [[200]]", got)
	}
	if want := []heldIssue{{300, "Issue 300", "blocked by #89, which is a sub-issue of spec #12"}}; !slices.Equal(held, want) {
		t.Errorf("held %+v, want %+v", held, want)
	}
}

// An issue with the old spec label and no open sub-issues is a plain issue: it goes into a group like any other.
func TestASpecLabelWithoutSubIssuesIsAPlainIssue(t *testing.T) {
	testharness.Parallel(t)
	s := issuesRepo(t, []testharness.Issue{ready(1, "spec"), ready(2)}, testharness.Options{})
	q, _ := queueOf(t, s)
	if len(q) != 1 || !equalGroups(groups(q), [][]int{{1, 2}}) {
		t.Errorf("queue %+v, want one group of #1 and #2", q)
	}
}

// A spec's job builds only its tickets with the ready label: a spec with none is held, not queued, and one with some
// is queued however many of its other tickets still need information.
func TestASpecIsQueuedOnlyWithAReadyTicket(t *testing.T) {
	testharness.Parallel(t)
	waiting, some := ready(1), ready(2)
	waiting.SubIssues, some.SubIssues = []int{3, 4}, []int{5, 6}
	needsInfo := func(n int) testharness.Issue {
		return testharness.Issue{Number: n, Title: fmt.Sprintf("Issue %d", n), Labels: []string{"needs-info"}}
	}
	s := issuesRepo(t, []testharness.Issue{waiting, some, needsInfo(3), needsInfo(4), needsInfo(5), ready(6)},
		testharness.Options{})
	q, held := queueOf(t, s)
	if len(q) != 1 || q[0].Kind != "spec" || q[0].Number != 2 {
		t.Errorf("queue %+v, want spec #2 alone", q)
	}
	if want := []heldIssue{{1, "Issue 1", "has no ticket labelled ready-for-agent"}}; !slices.Equal(held, want) {
		t.Errorf("held %+v, want %+v", held, want)
	}
}

// spec1 is spec #1 over tickets: each ticket of its own number, ready unless notReady, blocked by blockedBy (native
// dependencies).
func spec1(tickets ...testharness.Issue) []testharness.Issue {
	spec := ready(1)
	for _, tk := range tickets {
		spec.SubIssues = append(spec.SubIssues, tk.Number)
	}
	return append([]testharness.Issue{spec}, tickets...)
}

func ticket(n int, blockedBy ...int) testharness.Issue {
	is := ready(n)
	is.Title = fmt.Sprintf("Ticket %d", n)
	is.BlockedBy = blockedBy
	return is
}

func specsHeld(held []heldIssue) []heldIssue {
	return slices.DeleteFunc(slices.Clone(held), func(h heldIssue) bool { return h.Number != 1 })
}

// implement-spec leaves out a ticket with an open blocker outside the spec: a spec whose only ready ticket has one
// would have nothing to build, so it is held, naming the blocker.
func TestASpecWhoseReadyTicketIsBlockedOutsideIsHeld(t *testing.T) {
	testharness.Parallel(t)
	outside := testharness.Issue{Number: 9, Title: "Issue 9"}
	for _, c := range []struct {
		name   string
		ticket testharness.Issue
	}{
		{"native dependency", ticket(2, 9)},
		{"Blocked by line", testharness.Issue{Number: 2, Title: "Ticket 2", Labels: []string{"ready-for-agent"}, Body: "Blocked by #9"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := issuesRepo(t, append(spec1(c.ticket), outside), testharness.Options{})
			q, held := queueOf(t, s)
			if len(q) != 0 {
				t.Errorf("queue %+v, want none", q)
			}
			want := []heldIssue{{1, "Issue 1", "no ready ticket can start: #2 is blocked by #9, outside the spec"}}
			if got := specsHeld(held); !slices.Equal(got, want) {
				t.Errorf("held %+v, want %+v", got, want)
			}
		})
	}
}

// A spec is queued when any ready ticket can start: one with no blockers, or one blocked only by tickets of the spec
// that can start themselves.
func TestASpecWithABuildableTicketIsQueued(t *testing.T) {
	testharness.Parallel(t)
	outside := testharness.Issue{Number: 9, Title: "Issue 9"}
	for _, c := range []struct {
		name   string
		issues []testharness.Issue
	}{
		{"another ticket free", append(spec1(ticket(2, 9), ticket(3)), outside)},
		{"blocked inside by a buildable ticket", spec1(ticket(2), ticket(3, 2))},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := issuesRepo(t, c.issues, testharness.Options{})
			q, held := queueOf(t, s)
			if len(q) != 1 || q[0].Kind != "spec" || q[0].Number != 1 {
				t.Errorf("queue %+v, want spec #1", q)
			}
			if got := specsHeld(held); len(got) != 0 {
				t.Errorf("held %+v", got)
			}
		})
	}
}

// A ready ticket blocked by a ticket of the same spec that can't start (not ready, or in a cycle of blockers) can't
// start either.
func TestASpecWhoseReadyTicketWaitsOnAnUnbuildableTicketIsHeld(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct {
		name   string
		issues []testharness.Issue
		reason string
	}{
		{"blocker not ready", spec1(testharness.Issue{Number: 2, Title: "Ticket 2"}, ticket(3, 2)),
			"no ready ticket can start: #3 is blocked by #2, which isn't labelled ready-for-agent"},
		{"cycle", spec1(ticket(2, 3), ticket(3, 2)),
			"no ready ticket can start: #2 is blocked by #3, and their blockers form a cycle"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := issuesRepo(t, c.issues, testharness.Options{})
			q, held := queueOf(t, s)
			if len(q) != 0 {
				t.Errorf("queue %+v, want none", q)
			}
			if want := []heldIssue{{1, "Issue 1", c.reason}}; !slices.Equal(specsHeld(held), want) {
				t.Errorf("held %+v, want %+v", held, want)
			}
		})
	}
}
