package tracker

import (
	"context"
	"errors"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// PullNow is one pull request as GitHub has it now, open or not. Its branch is untrusted text.
type PullNow struct {
	Number int
	State  string // OPEN, CLOSED or MERGED
	Branch string // its head branch, in the fork when Fork
	Fork   bool   // its branch is in another repository, not in the repo itself
	// BranchGone: its branch was deleted since.
	BranchGone bool
	// Commits are the IDs of its newest commits, at most 100, oldest first. GitHub has them all, and keeps them once it
	// is merged or closed and its branch deleted.
	Commits []string
}

// ReadPull reads repo's pull request number n from GitHub now.
func ReadPull(ctx context.Context, repo string, n int) (PullNow, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	owner, name, _ := strings.Cut(repo, "/")
	type data struct {
		Repository struct {
			PullRequest *struct {
				State             string    `json:"state"`
				HeadRefName       string    `json:"headRefName"`
				IsCrossRepository bool      `json:"isCrossRepository"`
				HeadRef           *struct{} `json:"headRef"` // null once the branch is deleted
				Commits           struct {
					Nodes []struct {
						Commit struct {
							Oid string `json:"oid"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	pr, found := PullNow{Number: n}, false
	q := github.Question{Query: pullQuery, Vars: map[string]any{"owner": owner, "name": name, "number": n}}
	if err := github.Query(ctx, q, func(d data) github.PageInfo {
		if p := d.Repository.PullRequest; p != nil {
			found = true
			pr.State, pr.Branch, pr.Fork, pr.BranchGone = p.State, p.HeadRefName, p.IsCrossRepository, p.HeadRef == nil
			for _, c := range p.Commits.Nodes {
				pr.Commits = append(pr.Commits, c.Commit.Oid)
			}
		}
		return github.PageInfo{}
	}); err != nil {
		return PullNow{}, err
	}
	if !found {
		return PullNow{}, errors.New("GitHub answered with no pull request")
	}
	return pr, nil
}

const pullQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { state headRefName isCrossRepository headRef { name } commits(last: 100) { nodes { commit { oid } } } }
  }
}`
