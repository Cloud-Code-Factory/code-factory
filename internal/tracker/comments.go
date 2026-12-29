package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/claims"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// trusted are the author_associations of a trusted author (docs/agents/trust.md); plugin/scripts/issue-context.ts has
// the same list (TRUSTED): change them in both.
var trusted = []string{"OWNER", "MEMBER", "COLLABORATOR"}

// TrustedCommentSince says whether a trusted author commented on repo's issue number since then, or since it had had
// comments (-1: not known): the dispatcher's own claim and release comments, posted as the operator, don't count.
// since is this machine's clock, which GitHub's may be behind, so a comment past the first had is new whatever its
// time; and since still finds one when an older comment's deletion keeps it among the first had.
func TrustedCommentSince(ctx context.Context, repo string, number, had int, since time.Time) (bool, error) {
	since = since.UTC().Truncate(time.Second) // GitHub's times are in whole seconds
	path := fmt.Sprintf("repos/%s/issues/%d/comments", repo, number)
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	out, err := github.Gh(ctx, "api", "--paginate", path+"?per_page=100") // oldest first
	if err != nil {
		return false, err
	}
	d := json.NewDecoder(bytes.NewReader(out))
	i := 0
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
			isNew := (had >= 0 && i >= had) || !c.CreatedAt.Before(since)
			i++
			if isNew && slices.Contains(trusted, c.Association) && !claims.IsOwn(c.Body) {
				return true, nil
			}
		}
	}
	return false, nil
}
