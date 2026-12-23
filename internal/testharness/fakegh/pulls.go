package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// prList answers `gh pr list --repo R --head B --state S --json F --limit N`, newest first.
func prList(w World, args []string) {
	f := flags(args, "--repo", "--head", "--state", "--json", "--limit")
	repo := one(f, "--repo")
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.PRFailures[repo]; ok {
		fail(msg)
	}
	state := "open"
	if v := f["--state"]; len(v) == 1 {
		state = v[0]
	}
	limit := 30
	if v := f["--limit"]; len(v) == 1 {
		limit, _ = strconv.Atoi(v[0])
	}
	prs := slices.Clone(w.Pulls[repo])
	sort.Slice(prs, func(a, b int) bool { return prs[a].Number > prs[b].Number })
	out := []map[string]any{}
	for _, pr := range prs {
		if v := f["--head"]; len(v) == 1 && pr.Head != v[0] {
			continue
		}
		if state != "all" && !strings.EqualFold(prState(pr), state) {
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, pickPR(repo, pr, one(f, "--json")))
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

// prView answers `gh pr view <number|branch> --repo R --json F`.
func prView(w World, which string, args []string) {
	f := flags(args, "--repo", "--json")
	repo := one(f, "--repo")
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.PRFailures[repo]; ok {
		fail(msg)
	}
	prs := slices.Clone(w.Pulls[repo])
	sort.Slice(prs, func(a, b int) bool { return prs[a].Number > prs[b].Number })
	for _, pr := range prs {
		if strconv.Itoa(pr.Number) == which || pr.Head == which {
			_ = json.NewEncoder(os.Stdout).Encode(pickPR(repo, pr, one(f, "--json")))
			return
		}
	}
	fail(fmt.Sprintf("no pull requests found for branch %q", which))
}

func prState(pr PR) string {
	if pr.State == "" {
		return "OPEN"
	}
	return pr.State
}

func pickPR(repo string, pr PR, fields string) map[string]any {
	url := pr.URL
	if url == "" {
		url = fmt.Sprintf("https://github.com/%s/pull/%d", repo, pr.Number)
	}
	all := map[string]any{"number": pr.Number, "headRefName": pr.Head, "state": prState(pr), "url": url,
		"isCrossRepository": pr.CrossRepository}
	m := map[string]any{}
	for _, f := range strings.Split(fields, ",") {
		v, ok := all[f]
		if !ok {
			fail("fake gh doesn't serve the pull request field " + f)
		}
		m[f] = v
	}
	return m
}
