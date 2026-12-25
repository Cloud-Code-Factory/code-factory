package tracker

import (
	"strings"
	"testing"
)

// A GraphQL answer with an errors field is an error, even with data (a 200 answer can carry one), so the queue read
// fails rather than read a tree that is missing what the error was about.
func TestParseSubIssueTree(t *testing.T) {
	page := `{"data":{"repository":{"issues":{"nodes":[{"number":1,"subIssuesSummary":{"total":2,"completed":1},"parent":null},` +
		`{"number":2,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1}}]}}}}`
	tree, err := parseSubIssueTree([]byte(page+"\n"+page), "acme/widgets")
	if err != nil {
		t.Fatal(err)
	}
	if tree[1] != (treeNode{subIssues: 2, openSubIssues: 1}) || tree[2] != (treeNode{parent: 1}) {
		t.Errorf("tree %+v", tree)
	}
	for name, out := range map[string]string{
		"errors only":      `{"data":{"repository":null},"errors":[{"message":"Field 'subIssuesSummary' doesn't exist"}]}`,
		"errors with data": `{"data":{"repository":{"issues":{"nodes":[]}}},"errors":[{"message":"rate limited"}]}`,
		"a later page":     page + "\n" + `{"errors":[{"message":"timeout"}]}`,
	} {
		if _, err := parseSubIssueTree([]byte(out), "acme/widgets"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A parent in another repo isn't a parent here: its number names a different issue of this repo.
func TestParseSubIssueTreeLeavesOutAParentInAnotherRepo(t *testing.T) {
	out := `{"data":{"repository":{"issues":{"nodes":[` +
		`{"number":2,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"nameWithOwner":"acme/other"}}},` +
		`{"number":3,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"nameWithOwner":"Acme/Widgets"}}}]}}}}`
	tree, err := parseSubIssueTree([]byte(out), "acme/widgets")
	if err != nil {
		t.Fatal(err)
	}
	if tree[2] != (treeNode{}) || tree[3] != (treeNode{parent: 1}) {
		t.Errorf("tree %+v", tree)
	}
}

// A renamed repo answers under its new name: its node id, not its name, says a parent is in this repo.
func TestParseSubIssueTreeTellsReposApartByID(t *testing.T) {
	out := `{"data":{"repository":{"id":"R_1","issues":{"nodes":[` +
		`{"number":2,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"id":"R_1","nameWithOwner":"acme/renamed"}}},` +
		`{"number":3,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"id":"R_2","nameWithOwner":"acme/widgets"}}}]}}}}`
	tree, err := parseSubIssueTree([]byte(out), "acme/widgets")
	if err != nil {
		t.Fatal(err)
	}
	if tree[2] != (treeNode{parent: 1}) || tree[3] != (treeNode{}) {
		t.Errorf("tree %+v", tree)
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
		if got := strings.Join(callName(c.args), " "); got != c.want {
			t.Errorf("callName(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

// noneBuildable marks a spec's hold as waiting outside only when one of its ready tickets waits, directly or through
// other tickets, on a blocker outside the spec: a cycle or a ticket that isn't ready is not something a blocker
// closing elsewhere can fix.
func TestNoneBuildableSaysWhetherATicketWaitsOutside(t *testing.T) {
	ready := []ghLabel{{"ready-for-agent"}}
	for _, c := range []struct {
		name        string
		open        map[int]ghIssue
		blockers    map[int][]int
		ready       []int
		want        string
		wantOutside bool
	}{
		{"outside", map[int]ghIssue{2: {Labels: ready}}, map[int][]int{2: {9}}, []int{2},
			"#2 is blocked by #9, outside the spec", true},
		{"through a ready ticket", map[int]ghIssue{2: {Labels: ready}, 3: {Labels: ready}},
			map[int][]int{2: {3}, 3: {9}}, []int{2, 3}, "#2 is blocked by #3, which is blocked by #9, outside the spec", true},
		{"not ready", map[int]ghIssue{2: {Labels: ready}, 3: {}}, map[int][]int{2: {3}}, []int{2},
			"#2 is blocked by #3, which isn't labelled ready-for-agent", false},
		{"cycle", map[int]ghIssue{2: {Labels: ready}, 3: {Labels: ready}}, map[int][]int{2: {3}, 3: {2}},
			[]int{2, 3}, "#2 is blocked by #3, and their blockers form a cycle", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr := &tracker{open: c.open, blockers: c.blockers}
			tr.repo.Labels.Ready = "ready-for-agent"
			why, outside := tr.noneBuildable([]int{2, 3}, c.ready)
			if why != c.want || outside != c.wantOutside {
				t.Errorf("noneBuildable = %q, %v; want %q, %v", why, outside, c.want, c.wantOutside)
			}
		})
	}
}
