package fakegithub

import (
	"encoding/json"
	"fmt"
	"regexp"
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
	_ = json.NewEncoder(w.out).Encode(out)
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
			_ = json.NewEncoder(w.out).Encode(pickPR(repo, pr, one(f, "--json")))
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
// first page, with it every page, each its own JSON document one after the other, as gh prints them. after is the cursor to
// start from ("" the first page). A page with an unreadable team in it (TeamsError) carries an error for each beside its
// data: gh prints it, reads no further page and exits 1.
func openPulls(w World, repo, query, after string, paginate bool) {
	for _, part := range []string{"first: 100", "states: OPEN", "field: CREATED_AT, direction: DESC", "after: $endCursor",
		"pageInfo { hasNextPage endCursor }"} {
		if !strings.Contains(query, part) {
			fail("fake gh wants " + part + " in the open pull requests query " + query)
		}
	}
	if w.TeamsError != "" && strings.Contains(query, "on Team") {
		fail("gh: " + w.TeamsError) // a sign-in without the scope is refused the whole query for a team's fields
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
	start, _ := strconv.Atoi(after)
	for page := start; ; page += 100 {
		end := min(page+100, len(prs))
		nodes := []map[string]any{}
		errs := []map[string]any{}
		for i, pr := range prs[page:end] {
			assignees, requests := []any{}, []any{}
			for _, a := range pr.Assignees {
				assignees = append(assignees, map[string]string{"login": a})
			}
			for _, r := range pr.Reviewers {
				requests = append(requests, map[string]any{"requestedReviewer": map[string]string{"__typename": "User", "login": r}})
			}
			for range pr.ReviewerTeams {
				var team any = map[string]string{"__typename": "Team"}
				if w.TeamsError != "" {
					team = nil
					errs = append(errs, map[string]any{"type": "FORBIDDEN", "message": w.TeamsError, "path": []any{"repository",
						"pullRequests", "nodes", i, "reviewRequests", "nodes", len(requests), "requestedReviewer"}})
				}
				requests = append(requests, map[string]any{"requestedReviewer": team})
			}
			kind := "User"
			if pr.Bot {
				kind = "Bot"
			}
			nodes = append(nodes, map[string]any{"number": pr.Number, "title": pr.Title, "isDraft": pr.Draft,
				"headRefName": pr.Head, "isCrossRepository": pr.CrossRepository,
				"author":         orNull(pr.Author, map[string]string{"__typename": kind, "login": pr.Author}),
				"reviewDecision": orNull(pr.Review, pr.Review),
				"assignees":      map[string]any{"nodes": assignees},
				"reviewRequests": map[string]any{"nodes": requests},
				"commits": map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{
					"statusCheckRollup": orNull(pr.Checks, map[string]string{"state": pr.Checks})}}}}})
		}
		more := end < len(prs)
		answer := map[string]any{"data": map[string]any{"viewer": map[string]string{"login": w.Me}, "repository": map[string]any{
			"pullRequests": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": more, "endCursor": strconv.Itoa(end)}}}}}
		if len(errs) > 0 {
			answer["errors"] = errs
		}
		_ = json.NewEncoder(w.out).Encode(answer)
		if len(errs) > 0 {
			fail("gh: " + w.TeamsError)
		}
		if !paginate || !more {
			return
		}
	}
}

// branchPulls answers the query for the pull requests from a branch of that name in any repository, whatever their state,
// newest first: the page of 100 that starts at after ("" the first).
func branchPulls(w World, repo, query, branch, after string) {
	for _, part := range []string{"first: 100", "field: CREATED_AT, direction: DESC", "after: $endCursor", "pageInfo { hasNextPage endCursor }"} {
		if !strings.Contains(query, part) {
			fail("fake gh wants " + part + " in the query for a branch's pull requests " + query)
		}
	}
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.PRFailures[repo]; ok {
		fail(msg)
	}
	prs := slices.DeleteFunc(slices.Clone(w.Pulls[repo]), func(pr PR) bool { return pr.Head != branch })
	sort.Slice(prs, func(a, b int) bool { return prs[a].Number > prs[b].Number })
	start, _ := strconv.Atoi(after)
	end := min(start+100, len(prs))
	nodes := []map[string]any{}
	for _, pr := range prs[start:end] {
		nodes = append(nodes, pickPR(repo, pr, "number,state,url,isCrossRepository"))
	}
	_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
		"pullRequests": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": end < len(prs), "endCursor": strconv.Itoa(end)}}}}})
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
		commits := []any{}
		for _, id := range pr.Commits[max(0, len(pr.Commits)-100):] {
			commits = append(commits, map[string]any{"commit": map[string]string{"oid": id}})
		}
		_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
			"pullRequest": map[string]any{"state": prState(pr), "headRefName": pr.Head, "isCrossRepository": pr.CrossRepository, "headRef": ref,
				"commits": map[string]any{"nodes": commits}}}}})
		return
	}
	fail("Could not resolve to a PullRequest with the number of " + number + ".")
}

var reviewSearchTerms = regexp.MustCompile(`^repo:(\S+) is:pr is:open review-requested:@me$`)

// reviewSearch answers the search for a repo's open pull requests whose review is requested from Me, by name or through
// one of MyTeams, all on one page.
func reviewSearch(w World, search string) {
	m := reviewSearchTerms.FindStringSubmatch(search)
	if m == nil {
		fail("fake gh doesn't know the search " + search)
	}
	if w.TeamsError != "" {
		fail("gh: " + w.TeamsError)
	}
	nodes := []map[string]any{}
	for _, pr := range w.Pulls[m[1]] {
		mine := slices.ContainsFunc(pr.ReviewerTeams, func(t string) bool { return slices.Contains(w.MyTeams, t) })
		if prState(pr) == "OPEN" && (mine || slices.Contains(pr.Reviewers, w.Me)) {
			nodes = append(nodes, map[string]any{"number": pr.Number})
		}
	}
	_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"search": map[string]any{
		"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}}}})
}
