package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// GitHubRepo is a repo as GitHub has it now, for gh's sign-in.
type GitHubRepo struct {
	Name     string // owner/name as GitHub writes it: its letter case, and its new name once renamed
	CanPush  bool
	Archived bool
}

// ErrNoRepo is ReadRepo's error for a repo that doesn't exist or that gh's sign-in can't see: GitHub doesn't say which.
var ErrNoRepo = errors.New("no such repo on GitHub, or the sign-in can't see it")

// repoTimeout is the longest ReadRepo waits for GitHub: someone waits for its answer.
const repoTimeout = 20 * time.Second

// ReadRepo asks GitHub about the repo named name (owner/name, in any letter case, or a name it had before). The error is
// ErrNoRepo, or why GitHub couldn't be asked.
func ReadRepo(ctx context.Context, name string) (GitHubRepo, error) {
	ctx, cancel := context.WithTimeout(ctx, repoTimeout)
	defer cancel()
	owner, repo, _ := strings.Cut(name, "/")
	// -f, not -F, which would send a repo named 123 as a number.
	out, err := ghOut(ctx, "api", "graphql", "-f", "query="+repoQuery, "-f", "owner="+owner, "-f", "name="+repo)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return GitHubRepo{}, fmt.Errorf("GitHub didn't answer within %d seconds", int(repoTimeout.Seconds()))
	}
	var answer struct {
		Data struct {
			Repository *struct {
				NameWithOwner    string `json:"nameWithOwner"`
				ViewerPermission string `json:"viewerPermission"`
				IsArchived       bool   `json:"isArchived"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Type string `json:"type"`
		} `json:"errors"`
	}
	// gh prints an answer with errors in it and exits 1, so the answer is read first.
	bad := json.Unmarshal(out, &answer)
	for _, e := range answer.Errors {
		if e.Type == "NOT_FOUND" {
			return GitHubRepo{}, ErrNoRepo
		}
	}
	if err != nil {
		return GitHubRepo{}, err
	}
	if bad != nil {
		return GitHubRepo{}, fmt.Errorf("gh api graphql: %w", bad)
	}
	r := answer.Data.Repository
	if r == nil || r.NameWithOwner == "" {
		return GitHubRepo{}, errors.New("GitHub answered with no repo")
	}
	return GitHubRepo{Name: r.NameWithOwner, Archived: r.IsArchived,
		CanPush: slices.Contains([]string{"WRITE", "MAINTAIN", "ADMIN"}, r.ViewerPermission)}, nil
}

const repoQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) { nameWithOwner viewerPermission isArchived }
}`
