package tracker

import (
	"encoding/json"
	"testing"
)

// treeOf is the tree of one page of a GraphQL answer's data.
func treeOf(t *testing.T, data string) map[int]treeNode {
	t.Helper()
	var page subIssuePage
	if err := json.Unmarshal([]byte(data), &page); err != nil {
		t.Fatal(err)
	}
	tree := map[int]treeNode{}
	page.addTo(tree, "acme/widgets")
	return tree
}

// A parent in another repo isn't a parent here: its number names a different issue of this repo.
func TestSubIssueTreeLeavesOutAParentInAnotherRepo(t *testing.T) {
	out := `{"repository":{"issues":{"nodes":[` +
		`{"number":2,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"nameWithOwner":"acme/other"}}},` +
		`{"number":3,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"nameWithOwner":"Acme/Widgets"}}}]}}}`
	tree := treeOf(t, out)
	if tree[2] != (treeNode{}) || tree[3] != (treeNode{parent: 1}) {
		t.Errorf("tree %+v", tree)
	}
}

// A renamed repo answers under its new name: its node id, not its name, says a parent is in this repo.
func TestSubIssueTreeTellsReposApartByID(t *testing.T) {
	out := `{"repository":{"id":"R_1","issues":{"nodes":[` +
		`{"number":2,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"id":"R_1","nameWithOwner":"acme/renamed"}}},` +
		`{"number":3,"subIssuesSummary":{"total":0,"completed":0},"parent":{"number":1,"repository":{"id":"R_2","nameWithOwner":"acme/widgets"}}}]}}}`
	tree := treeOf(t, out)
	if tree[2] != (treeNode{parent: 1}) || tree[3] != (treeNode{}) {
		t.Errorf("tree %+v", tree)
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
