package tracker

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// PullNow is one pull request as GitHub has it now, open or not. Its branch is untrusted text.
type PullNow struct {
	Number int
	State  string // OPEN, CLOSED or MERGED
	Branch string // its head branch, in the fork when Fork
	Fork   bool   // its branch is in another repository, not in the repo itself
	// BranchGone: its branch was deleted since.
	BranchGone bool
}

// ReadPull reads repo's pull request number n from GitHub now.
func ReadPull(ctx context.Context, repo string, n int) (PullNow, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	owner, name, _ := strings.Cut(repo, "/")
	out, err := ghOut(ctx, "api", "graphql", "-f", "query="+pullQuery, "-F", "owner="+owner, "-F", "name="+name, "-F", fmt.Sprintf("number=%d", n))
	if err != nil {
		return PullNow{}, err
	}
	type data struct {
		Repository struct {
			PullRequest *struct {
				State             string    `json:"state"`
				HeadRefName       string    `json:"headRefName"`
				IsCrossRepository bool      `json:"isCrossRepository"`
				HeadRef           *struct{} `json:"headRef"` // null once the branch is deleted
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	pr, found := PullNow{Number: n}, false
	if err := graphqlPages(out, "", func(d data, _ bool) {
		if p := d.Repository.PullRequest; p != nil {
			found = true
			pr.State, pr.Branch, pr.Fork, pr.BranchGone = p.State, p.HeadRefName, p.IsCrossRepository, p.HeadRef == nil
		}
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
    pullRequest(number: $number) { state headRefName isCrossRepository headRef { name } }
  }
}`
