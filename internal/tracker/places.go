package tracker

import "fmt"

// A spec is the lowest level of the sub-issue tree that has sub-issues: an open issue with open sub-issues, none of
// which has open sub-issues of its own. An issue whose open sub-issues include one with sub-issues of its own is a
// container (a PRD over several specs): never queued, never grouped. Every open issue below a spec or a container
// is held out of the issue groups; an issue whose sub-issues are all closed is a plain issue. No label says any of
// this: implement-issues' place.ts reads it the same way, so the skill and the queue agree. A spec with no tickets yet
// is plain here too; the queue holds it out by its body (unsplit.go).

// Kinds of Place.
const (
	PlacePlain          = ""                // in no tree, or a leaf whose parent is closed: it may go in a group
	PlaceSpec           = "spec"            // the lowest level with open sub-issues: a spec item
	PlaceContainer      = "container"       // has a spec (or another container) among its open sub-issues
	PlaceBelowSpec      = "below-spec"      // an open sub-issue of a spec (Of): built with it
	PlaceBelowContainer = "below-container" // an open sub-issue of a container (Of) with none of its own
)

// Place is where an open issue sits among sub-issues.
type Place struct {
	Kind string
	Of   int // the spec or container it is below
}

// Node is one open issue as the sub-issue tree gives it.
type Node struct {
	OpenSubIssues int // as GitHub counts them, other repos' included
	Parent        int // its parent, when that is open and in this repo; else 0
}

// Places is every open issue's Place, from nodes: every open issue of the repo.
func Places(nodes map[int]Node) map[int]Place {
	children := map[int][]int{}
	for n, nd := range nodes {
		if _, open := nodes[nd.Parent]; nd.Parent != 0 && open {
			children[nd.Parent] = append(children[nd.Parent], n)
		}
	}
	hasSubs := func(n int) bool { return nodes[n].OpenSubIssues > 0 || len(children[n]) > 0 }
	kindOf := func(n int) string {
		if !hasSubs(n) {
			return PlacePlain
		}
		for _, c := range children[n] {
			if hasSubs(c) {
				return PlaceContainer
			}
		}
		return PlaceSpec
	}
	places := map[int]Place{}
	for n := range nodes {
		if k := kindOf(n); k != PlacePlain {
			places[n] = Place{Kind: k}
			continue
		}
		p := nodes[n].Parent
		if _, open := nodes[p]; p == 0 || !open {
			continue
		}
		switch kindOf(p) {
		case PlaceSpec:
			places[n] = Place{Kind: PlaceBelowSpec, Of: p}
		default: // a container: p has n, so it has sub-issues, and isn't a spec
			places[n] = Place{Kind: PlaceBelowContainer, Of: p}
		}
	}
	return places
}

// why says why an issue in this place can't go in an issue group, or is "" for a plain issue.
func (p Place) why() string {
	switch p.Kind {
	case PlaceSpec:
		return "is a spec"
	case PlaceContainer:
		return "has specs among its sub-issues"
	case PlaceBelowSpec:
		return fmt.Sprintf("is a sub-issue of spec #%d", p.Of)
	case PlaceBelowContainer:
		return fmt.Sprintf("is a sub-issue of #%d, which has specs among its sub-issues", p.Of)
	}
	return ""
}

// nodes is the tree's open issues as Places reads them: a parent that is closed, or not an open issue of this repo,
// is no parent.
func (t *tracker) nodes() map[int]Node {
	nodes := map[int]Node{}
	for n := range t.open {
		tn := t.tree[n]
		nd := Node{OpenSubIssues: tn.openSubIssues}
		if _, open := t.open[tn.parent]; open {
			nd.Parent = tn.parent
		}
		nodes[n] = nd
	}
	return nodes
}
