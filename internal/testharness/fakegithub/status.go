package fakegithub

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// statusNames are the statuses every repo's issues can be in; a status's id is "status:" and its name.
var statusNames = []string{"Backlog", "Todo", "In progress", "In review", "Done"}

// status is the name of the issue's status.
func status(is Issue) string {
	switch {
	case is.Status != "":
		return is.Status
	case state(is) == "CLOSED":
		return "Done"
	}
	return "Backlog"
}

var issueAlias = regexp.MustCompile(`(i\d+): issue\(number: (\d+)\)`)

// issueStatuses answers the query for a repo's statuses and for those of the issues it names by alias. No issue has
// been closed and opened again.
func issueStatuses(w World, repo, query string) {
	if msg, ok := w.StatusFailures[repo]; ok {
		fail("gh: " + msg)
	}
	var statuses []map[string]string
	for _, name := range statusNames {
		statuses = append(statuses, map[string]string{"id": "status:" + name, "name": name})
	}
	out := map[string]any{"planningStatuses": map[string]any{"nodes": statuses}}
	for _, m := range issueAlias.FindAllStringSubmatch(query, -1) {
		is := w.Issues[repo][findIssue(w, repo, m[2])]
		merges := []any{}
		for _, pr := range w.Pulls[repo] {
			if pr.State == "MERGED" && slices.Contains(pr.Closes, is.Number) {
				merges = append(merges, map[string]any{"mergedAt": pr.MergedAt})
			}
		}
		out[m[1]] = map[string]any{"id": fmt.Sprintf("issue:%s:%d", repo, is.Number), "state": state(is),
			"status": map[string]string{"name": status(is)}, "closedByPullRequestsReferences": map[string]any{"nodes": merges},
			"timelineItems": map[string]any{"nodes": []any{}}}
	}
	_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": out}})
}

// setsStatus says whether the call sets issues' statuses.
func setsStatus(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return strings.HasPrefix(a, "query=mutation") && strings.Contains(a, "setIssueStatus(")
	})
}

var statusInput = regexp.MustCompile(`issueId: "issue:([^:"]+):(\d+)", statusId: "status:([^"]+)"`)

// setStatuses answers the mutation that sets issues' statuses, and keeps the change. As on GitHub, a status opens or closes
// its issue.
func setStatuses(dir string, w World, args []string) {
	query := one(flags(args, "-f"), "-f")
	sets := statusInput.FindAllStringSubmatch(query, -1)
	if len(sets) == 0 || len(sets) != strings.Count(query, "setIssueStatus(") {
		fail("fake gh doesn't know the GraphQL query " + query)
	}
	data := map[string]any{}
	for i, m := range sets {
		n, _ := strconv.Atoi(m[2])
		is := &w.Issues[m[1]][findIssue(w, m[1], strconv.Itoa(n))]
		is.Status, is.State = m[3], "OPEN"
		if m[3] == "Done" {
			is.State = "CLOSED"
		}
		data[fmt.Sprintf("s%d", i)] = map[string]any{"clientMutationId": nil}
	}
	save(dir, w)
	_ = json.NewEncoder(w.out).Encode(map[string]any{"data": data})
}
