package tracker

import (
	"context"
	"strings"
)

// openPulls is every open pull request of the repo, newest first, from one paged GraphQL query. The queue read beside it
// waits for it, so a call stuck on a stalled network fails (callTimeout) rather than hold Auto up.
func openPulls(ctx context.Context, repo string) ([]PullRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	owner, name, _ := strings.Cut(repo, "/")
	out, err := ghOut(ctx, "api", "graphql", "--paginate", "-f", "query="+pullsQuery, "-F", "owner="+owner, "-F", "name="+name)
	if err != nil {
		return nil, err
	}
	type data struct {
		Repository struct {
			PullRequests struct {
				Nodes []ghPull `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	var prs []PullRequest
	err = graphqlPages(out, func(d data) {
		for _, n := range d.Repository.PullRequests.Nodes {
			prs = append(prs, n.view())
		}
	})
	if err != nil {
		return nil, err
	}
	return prs, nil
}

const pullsQuery = `query($owner: String!, $name: String!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(first: 100, states: OPEN, orderBy: {field: CREATED_AT, direction: DESC}, after: $endCursor) {
      nodes {
        number title isDraft headRefName isCrossRepository reviewDecision
        author { __typename login }
        commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
      }
      pageInfo { hasNextPage endCursor }
    }
  }
}`

// ghPull is a pull request as pullsQuery answers it.
type ghPull struct {
	Number            int    `json:"number"`
	Title             string `json:"title"`
	IsDraft           bool   `json:"isDraft"`
	HeadRefName       string `json:"headRefName"`
	IsCrossRepository bool   `json:"isCrossRepository"`
	ReviewDecision    string `json:"reviewDecision"`
	Author            *struct {
		Type  string `json:"__typename"`
		Login string `json:"login"`
	} `json:"author"` // null for a deleted account
	Commits struct {
		Nodes []struct {
			Commit struct {
				Rollup *struct {
					State string `json:"state"`
				} `json:"statusCheckRollup"` // null without checks
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

func (p ghPull) view() PullRequest {
	pr := PullRequest{Number: p.Number, Title: p.Title, Author: "ghost", Branch: p.HeadRefName, Draft: p.IsDraft,
		Fork: p.IsCrossRepository}
	if a := p.Author; a != nil {
		pr.Author = a.Login
		if a.Type == "Bot" {
			pr.Author += "[bot]"
		}
	}
	for _, c := range p.Commits.Nodes {
		if r := c.Commit.Rollup; r != nil {
			switch r.State {
			case "SUCCESS":
				pr.Checks = "passing"
			case "FAILURE", "ERROR":
				pr.Checks = "failing"
			case "PENDING", "EXPECTED":
				pr.Checks = "running"
			}
		}
	}
	switch p.ReviewDecision {
	case "APPROVED":
		pr.Review = "approved"
	case "CHANGES_REQUESTED":
		pr.Review = "changes-requested"
	}
	return pr
}
