package tracker

import (
	"maps"
	"testing"
)

// A spec is the lowest level with open sub-issues; above it is a container, below it are its tickets.
func TestPlaces(t *testing.T) {
	cases := map[string]struct {
		nodes map[int]Node
		want  map[int]Place
	}{
		"three levels, a roadmap over its specs": {
			nodes: map[int]Node{
				7: {OpenSubIssues: 2}, 12: {OpenSubIssues: 2, Parent: 7}, 18: {OpenSubIssues: 1, Parent: 7}, 20: {Parent: 7},
				89: {Parent: 12}, 94: {Parent: 12}, 129: {Parent: 18}, 200: {},
			},
			want: map[int]Place{
				7: {Kind: PlaceContainer}, 12: {Kind: PlaceSpec}, 18: {Kind: PlaceSpec}, 20: {Kind: PlaceBelowContainer, Of: 7},
				89: {Kind: PlaceBelowSpec, Of: 12}, 94: {Kind: PlaceBelowSpec, Of: 12}, 129: {Kind: PlaceBelowSpec, Of: 18},
			},
		},
		"two levels": {
			nodes: map[int]Node{1: {OpenSubIssues: 2}, 2: {Parent: 1}, 3: {Parent: 1}, 4: {}},
			want:  map[int]Place{1: {Kind: PlaceSpec}, 2: {Kind: PlaceBelowSpec, Of: 1}, 3: {Kind: PlaceBelowSpec, Of: 1}},
		},
		// Its sub-issues are in another repo: GitHub counts them, so it is a spec with tickets elsewhere.
		"sub-issues in another repo": {
			nodes: map[int]Node{1: {OpenSubIssues: 1}},
			want:  map[int]Place{1: {Kind: PlaceSpec}},
		},
		// A closed parent is no parent (nodes() leaves it out); every sub-issue closed is a plain issue.
		"sub-issues all closed": {
			nodes: map[int]Node{5: {}},
			want:  map[int]Place{},
		},
	}
	for name, c := range cases {
		if got := Places(c.nodes); !maps.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
