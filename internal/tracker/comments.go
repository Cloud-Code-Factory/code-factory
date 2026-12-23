package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
)

// trusted are the author_associations of a trusted author (docs/agents/trust.md).
var trusted = []string{"OWNER", "MEMBER", "COLLABORATOR"}

// TrustedCommentSince says whether a trusted author commented on repo's issue number since then: the dispatcher's own
// claim and release comments, posted as the operator, don't count.
func TrustedCommentSince(ctx context.Context, repo string, number int, since time.Time) (bool, error) {
	since = since.UTC().Truncate(time.Second) // GitHub's times are in whole seconds
	path := fmt.Sprintf("repos/%s/issues/%d/comments", repo, number)
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// GitHub's since is by when a comment was last updated, so an older one edited since is among them.
	out, err := ghOut(ctx, "api", "--paginate", path+"?per_page=100&since="+since.Format(time.RFC3339))
	if err != nil {
		return false, err
	}
	d := json.NewDecoder(bytes.NewReader(out))
	for d.More() {
		var page []struct {
			Body        string    `json:"body"`
			Association string    `json:"author_association"`
			CreatedAt   time.Time `json:"created_at"`
		}
		if err := d.Decode(&page); err != nil {
			return false, fmt.Errorf("gh api %s: %w", path, err)
		}
		for _, c := range page {
			if slices.Contains(trusted, c.Association) && !c.CreatedAt.Before(since) && !claims.IsOwn(c.Body) {
				return true, nil
			}
		}
	}
	return false, nil
}
