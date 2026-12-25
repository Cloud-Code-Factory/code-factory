package tracker

import (
	"testing"
	"time"
)

// A body reads as a spec's when it has both of /to-spec's headings, as whole Markdown headings.
func TestReadsAsASpec(t *testing.T) {
	cases := map[string]struct {
		body string
		want bool
	}{
		"to-spec's template":       {"## Problem Statement\n\nx\n\n## User Stories\n\n1. As a\n\n## Implementation Decisions\n\n- y\n", true},
		"GitHub's line endings":    {"## User Stories\r\n\r\nx\r\n\r\n## Implementation Decisions\r\n", true},
		"any level and case":       {"# USER STORIES\n###### implementation decisions ######\n", true},
		"underlined":               {"User Stories\n===\n\nImplementation Decisions\n---\n", true},
		"extra spaces":             {"  ##   User   Stories  \n##\tImplementation Decisions", true},
		"after a closed fence":     {"```\ncode\n```\n## User Stories\n## Implementation Decisions", true},
		"code on one line":         {"```x```\n## User Stories\n## Implementation Decisions", true},
		"none":                     {"", false},
		"only user stories":        {"## User Stories\n", false},
		"only decisions":           {"## Implementation Decisions\n", false},
		"part of a heading":        {"## User Stories so far\n## Implementation Decisions\n", false},
		"plain text":               {"User Stories\nImplementation Decisions\n", false},
		"no space after the marks": {"##User Stories\n##Implementation Decisions\n", false},
		"seven marks":              {"####### User Stories\n####### Implementation Decisions\n", false},
		"a fence":                  {"```md\n## User Stories\n## Implementation Decisions\n```\n", false},
		"one in a fence":           {"## User Stories\n```\n## Implementation Decisions\n```\n", false},
		"a longer fence":           {"````\n```\n## User Stories\n## Implementation Decisions\n````\n", false},
		"a tilde fence":            {"~~~\n```\n## User Stories\n## Implementation Decisions\n~~~\n", false},
		"a fence never closed":     {"```\n## User Stories\n## Implementation Decisions\n", false},
		"indented code":            {"    ## User Stories\n\t## Implementation Decisions\n", false},
		"a comment":                {"<!--\n## User Stories\n## Implementation Decisions\n-->\n", false},
		"one in a comment":         {"## User Stories\n<!-- say what you decided\n\n## Implementation Decisions\n-->\n", false},
		"after a comment":          {"<!-- a template's\nhint -->\n## User Stories\n<!-- one line -->\n## Implementation Decisions\n", true},
		"a comment's mark in code": {"```\n<!--\n```\n## User Stories\n## Implementation Decisions\n", true},
		"a quote":                  {"> ## User Stories\n> ## Implementation Decisions\n", false},
		"an underlined quote":      {"> User Stories\n---\n> Implementation Decisions\n---\n", false},
	}
	for name, c := range cases {
		if got := readsAsSpec(c.body); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A spec settles 5 minutes after its newest open ticket was created.
func TestASpecSettles(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	it := Item{Kind: Spec, Number: 1, NewestTicket: created}
	if !it.Settling(created) || !it.Settling(created.Add(5*time.Minute-time.Second)) {
		t.Error("not settling within 5 minutes")
	}
	if it.Settling(created.Add(5 * time.Minute)) {
		t.Error("still settling after 5 minutes")
	}
	if (Item{Kind: Issues}).Settling(created) {
		t.Error("an issue group settles")
	}
}
