package claims

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// The names of GitHub's issue statuses that a claim and its release use. An issue's status only shows what is happening
// there: the labels say what is claimed and ready, and nothing reads a status to choose or check work.
const (
	todo       = "Todo"
	inProgress = "In progress"
	inReview   = "In review" // set by GitHub, when a pull request is linked
)

// statusTimeout is the longest GitHub gets to read and set statuses: other work can wait on the claim or release meanwhile,
// and a status is only for show.
const statusTimeout = 8 * time.Second

// closeWithin is how long after a pull request merged GitHub may still close its issue: seconds as a rule, with room for a
// slow day and a clock that is off.
const closeWithin = 10 * time.Minute

// showClaimed sets the status of each of these issues, just claimed, to In progress, but for one GitHub is about to
// close (closing). Best effort: a failure is logged.
func showClaimed(ctx context.Context, r config.Repo, numbers []int) {
	setStatus(ctx, r, numbers, inProgress, func(is issueStatus) bool { return !is.has(inProgress) && !is.closing() })
}

// showReleased sets the status of each of these issues, whose claim just came off, back to Todo, unless it is something
// other than In progress or In review by now. Best effort: a failure is logged.
func showReleased(ctx context.Context, r config.Repo, numbers []int) {
	setStatus(ctx, r, numbers, todo, func(is issueStatus) bool {
		return (is.has(inProgress) || is.has(inReview)) && !is.closing()
	})
}

// issueStatus is an issue with its status, as readStatuses reads it.
type issueStatus struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Status *struct {
		Name string `json:"name"`
	} `json:"status"`
	ClosedBy struct {
		Nodes []struct {
			MergedAt *time.Time `json:"mergedAt"`
		} `json:"nodes"`
	} `json:"closedByPullRequestsReferences"`
	LastClosed struct {
		Nodes []struct {
			CreatedAt time.Time `json:"createdAt"`
		} `json:"nodes"`
	} `json:"timelineItems"`
}

func (is issueStatus) has(status string) bool {
	return is.Status != nil && strings.EqualFold(is.Status.Name, status)
}

// closing says whether a pull request that closes the issue has merged lately (closeWithin) and the issue hasn't been closed
// since. GitHub closes it a few seconds after the merge, and an open status set after that would open it again. An issue
// still open long after a merge stays so: it was opened again, or the merge doesn't close it (a repo can turn that off).
// In such a repo, an issue released just after its merge keeps its status: nothing here tells it from one about to close.
func (is issueStatus) closing() bool {
	var closed time.Time
	for _, c := range is.LastClosed.Nodes {
		closed = c.CreatedAt
	}
	for _, pr := range is.ClosedBy.Nodes {
		if pr.MergedAt != nil && pr.MergedAt.After(closed) && time.Since(*pr.MergedAt) < closeWithin {
			return true
		}
	}
	return false
}

// setStatus sets the status named name on those of the repo's issues numbers that are open and that want picks. An issue
// that is closed is left alone, as an open status would open it again.
func setStatus(ctx context.Context, r config.Repo, numbers []int, name string, want func(issueStatus) bool) {
	if len(numbers) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	if err := trySetStatus(ctx, r, numbers, name, want); err != nil {
		slog.Warn("setting issues' status on GitHub", "repo", r.Name, "issues", numbers, "status", name, "error", err)
	}
}

func trySetStatus(ctx context.Context, r config.Repo, numbers []int, name string, want func(issueStatus) bool) error {
	issues, statuses, err := readStatuses(ctx, r, numbers)
	var set []string
	for _, is := range issues {
		if is.State != "OPEN" || !want(is) {
			continue
		}
		id, ok := statuses[strings.ToLower(name)]
		if !ok {
			return errors.Join(err, fmt.Errorf("the repo has no status named %s", name))
		}
		set = append(set, fmt.Sprintf("s%d: setIssueStatus(input: {issueId: %s, statusId: %s}) { clientMutationId }",
			len(set), quoted(is.ID), quoted(id)))
	}
	if len(set) == 0 {
		return err
	}
	return errors.Join(err, gh(ctx, "api", "graphql", "-f", "query=mutation { "+strings.Join(set, " ")+" }"))
}

// readStatuses reads the issues, and the ids of the statuses the repo has, by name in lower case. When GitHub answers only
// in part, it returns what it got with the error.
func readStatuses(ctx context.Context, r config.Repo, numbers []int) ([]issueStatus, map[string]string, error) {
	var q strings.Builder
	q.WriteString("query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { " +
		"planningStatuses(first: 100) { nodes { id name } }")
	for _, n := range numbers {
		fmt.Fprintf(&q, " i%d: issue(number: %d) { ...issueStatus }", n, n)
	}
	q.WriteString(" } } fragment issueStatus on Issue { id state status { name } " +
		"closedByPullRequestsReferences(first: 50, includeClosedPrs: true) { nodes { mergedAt } } " +
		"timelineItems(last: 1, itemTypes: CLOSED_EVENT) { nodes { ... on ClosedEvent { createdAt } } } }")
	owner, repo, _ := strings.Cut(r.Name, "/")
	out, err := github.Gh(ctx, "api", "graphql", "-f", "query="+q.String(), "-f", "owner="+owner, "-f", "name="+repo)
	var answer struct {
		Data struct {
			Repository map[string]json.RawMessage `json:"repository"`
		} `json:"data"`
	}
	// gh prints an answer with errors in it and exits 1: what is there still counts.
	if bad := json.Unmarshal(out, &answer); bad != nil {
		if err == nil {
			err = fmt.Errorf("gh api graphql: %w", bad)
		}
		return nil, nil, err
	}
	var has struct {
		Nodes []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"nodes"`
	}
	read := func(field string, into any) {
		if raw, ok := answer.Data.Repository[field]; ok {
			if bad := json.Unmarshal(raw, into); bad != nil {
				err = errors.Join(err, fmt.Errorf("gh api graphql: %s: %w", field, bad))
			}
		}
	}
	read("planningStatuses", &has)
	statuses := map[string]string{}
	for _, s := range has.Nodes {
		statuses[strings.ToLower(s.Name)] = s.ID
	}
	var issues []issueStatus
	for _, n := range numbers {
		var is issueStatus
		read(fmt.Sprintf("i%d", n), &is)
		issues = append(issues, is)
	}
	return issues, statuses, err
}

// quoted is s as a GraphQL string.
func quoted(s string) string {
	b, _ := json.Marshal(s) // a string always marshals
	return string(b)
}
