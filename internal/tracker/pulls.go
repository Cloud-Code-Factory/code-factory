package tracker

import (
	"context"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// openPulls is every open pull request of the repo, newest first, from one paged GraphQL query, and a second for Mine
// when a team is asked to review one (teamReviews). The queue read beside it waits for it, so a call stuck on a stalled
// network fails (callTimeout) rather than hold Auto up.
func openPulls(ctx context.Context, repo string) ([]PullRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	owner, name, _ := strings.Cut(repo, "/")
	type data struct {
		Viewer     ghUser `json:"viewer"`
		Repository struct {
			PullRequests struct {
				Nodes    []ghPull `json:"nodes"`
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	var prs []PullRequest
	var teams []int // the indexes in prs of those a team is asked to review, not Mine otherwise
	args := []string{"api", "graphql", "--paginate", "-f", "query=" + pullsQuery, "-F", "owner=" + owner, "-F", "name=" + name}
	for cursor := ""; ; {
		call := args
		if cursor != "" {
			call = append(slices.Clone(args), "-f", "endCursor="+cursor)
		}
		out, ghErr := github.Gh(ctx, call...)
		// A team the sign-in may not read is an error beside the page's data. gh prints that page, but reads no further
		// and exits 1: the next call goes on from there.
		stopped := false
		cursor = ""
		err := graphqlPages(out, "reviewRequests", func(d data, forgiven bool) {
			stopped = forgiven
			for _, n := range d.Repository.PullRequests.Nodes {
				pr := n.view()
				pr.Mine = n.isFor(d.Viewer.Login)
				if !pr.Mine && n.asksTeam() {
					teams = append(teams, len(prs))
				}
				prs = append(prs, pr)
			}
			if p := d.Repository.PullRequests.PageInfo; forgiven && p.HasNextPage {
				cursor = p.EndCursor
			}
		})
		if ghErr != nil && !stopped {
			return nil, ghErr
		}
		if err != nil {
			return nil, err
		}
		if !stopped || cursor == "" {
			break
		}
	}
	if len(teams) > 0 {
		mine := teamReviews(ctx, repo)
		for _, i := range teams {
			prs[i].Mine = mine[prs[i].Number]
		}
	}
	return prs, nil
}

// teamReviews are the numbers of the repo's open pull requests whose review GitHub's search says is requested from the
// signed-in login, through a team too. Those it can't read (a sign-in that may not read teams) are left out, with no
// error: Mine then goes by the rest.
func teamReviews(ctx context.Context, repo string) map[int]bool {
	type data struct {
		Search struct {
			Nodes []struct {
				Number int `json:"number"`
			} `json:"nodes"`
		} `json:"search"`
	}
	mine := map[int]bool{}
	out, _ := github.Gh(ctx, "api", "graphql", "--paginate", "-f", "query="+teamReviewsQuery,
		"-f", "search=repo:"+repo+" is:pr is:open review-requested:@me")
	_ = graphqlPages(out, "", func(d data, _ bool) {
		for _, n := range d.Search.Nodes {
			mine[n.Number] = true
		}
	})
	return mine
}

const teamReviewsQuery = `query($search: String!, $endCursor: String) {
  search(query: $search, type: ISSUE, first: 100, after: $endCursor) {
    nodes { ... on PullRequest { number } }
    pageInfo { hasNextPage endCursor }
  }
}`

// pullsQuery asks nothing of a team but that it is one: any field of a team needs a scope (read:org) that gh's sign-in
// may lack, and GitHub would refuse the whole query.
const pullsQuery = `query($owner: String!, $name: String!, $endCursor: String) {
  viewer { login }
  repository(owner: $owner, name: $name) {
    pullRequests(first: 100, states: OPEN, orderBy: {field: CREATED_AT, direction: DESC}, after: $endCursor) {
      nodes {
        number title isDraft headRefName isCrossRepository reviewDecision
        author { __typename login }
        assignees(first: 100) { nodes { login } }
        reviewRequests(first: 100) { nodes { requestedReviewer { __typename ... on User { login } } } }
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
	Assignees struct {
		Nodes []ghUser `json:"nodes"`
	} `json:"assignees"`
	ReviewRequests struct {
		Nodes []struct {
			Reviewer *struct {
				Type  string `json:"__typename"`
				Login string `json:"login"` // a user's only
			} `json:"requestedReviewer"` // null for one the sign-in can't read
		} `json:"nodes"`
	} `json:"reviewRequests"`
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

// isFor says whether login opened it, is assigned to it or is asked by name to review it.
func (p ghPull) isFor(login string) bool {
	if login == "" {
		return false
	}
	if p.Author != nil && p.Author.Login == login || slices.Contains(p.Assignees.Nodes, ghUser{login}) {
		return true
	}
	for _, r := range p.ReviewRequests.Nodes {
		if r.Reviewer != nil && r.Reviewer.Login == login {
			return true
		}
	}
	return false
}

// asksTeam says whether a team is asked to review it, or a reviewer that can't be read, which may be one.
func (p ghPull) asksTeam() bool {
	for _, r := range p.ReviewRequests.Nodes {
		if r.Reviewer == nil || r.Reviewer.Type == "Team" || r.Reviewer.Type == "EnterpriseTeam" {
			return true
		}
	}
	return false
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
