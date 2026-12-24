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

// openPulls answers the query for a repo's open pull requests, newest first, 100 a page: without paginate only the
// first page, with it every page, each its own JSON document one after the other, as gh prints them.
func openPulls(w World, repo, query string, paginate bool) {
	for _, part := range []string{"first: 100", "states: OPEN", "field: CREATED_AT, direction: DESC", "after: $endCursor",
		"pageInfo { hasNextPage endCursor }"} {
		if !strings.Contains(query, part) {
			fail("fake gh wants " + part + " in the open pull requests query " + query)
		}
	}
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.PRFailures[repo]; ok {
		fail(msg)
	}
	prs := slices.DeleteFunc(slices.Clone(w.Pulls[repo]), func(pr PR) bool { return prState(pr) != "OPEN" })
	sort.Slice(prs, func(a, b int) bool { return prs[a].Number > prs[b].Number })
	// orNull is v, or null when it is empty, as GraphQL answers for none.
	orNull := func(v string, is any) any {
		if v == "" {
			return nil
		}
		return is
	}
	for page := 0; ; page += 100 {
		end := min(page+100, len(prs))
		nodes := []map[string]any{}
		for _, pr := range prs[page:end] {
			kind := "User"
			if pr.Bot {
				kind = "Bot"
			}
			nodes = append(nodes, map[string]any{"number": pr.Number, "title": pr.Title, "isDraft": pr.Draft,
				"headRefName": pr.Head, "isCrossRepository": pr.CrossRepository,
				"author":         orNull(pr.Author, map[string]string{"__typename": kind, "login": pr.Author}),
				"reviewDecision": orNull(pr.Review, pr.Review),
				"commits": map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{
					"statusCheckRollup": orNull(pr.Checks, map[string]string{"state": pr.Checks})}}}}})
		}
		more := end < len(prs)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
			"pullRequests": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": more, "endCursor": strconv.Itoa(end)}}}}})
		if !paginate || !more {
			return
		}
	}
}

// onePull answers the query for one pull request, open or not: its state, its branch and whether that is still there.
func onePull(w World, repo, number string) {
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.PRFailures[repo]; ok {
		fail(msg)
	}
	for _, pr := range w.Pulls[repo] {
		if strconv.Itoa(pr.Number) != number {
			continue
		}
		var ref any
		if !pr.BranchGone {
			ref = map[string]string{"name": pr.Head}
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
			"pullRequest": map[string]any{"state": prState(pr), "headRefName": pr.Head, "isCrossRepository": pr.CrossRepository, "headRef": ref}}}})
		return
	}
	fail("Could not resolve to a PullRequest with the number of " + number + ".")
}
