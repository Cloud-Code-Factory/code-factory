package tracker

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// Label roles, as config.Labels names them.
const (
	RoleReady      = "ready"
	RoleInProgress = "inProgress"
	RoleTriage     = "triage"
)

// labelRole is how code-factory creates a label of each role: a fixed colour and description.
type labelRole struct {
	role, color, description string
}

// roleLabel is a configured label name and its role.
type roleLabel struct {
	name string
	labelRole
}

func roles(l config.Labels) []roleLabel {
	return []roleLabel{
		{l.Ready, labelRole{RoleReady, "0e8a16", "Ready for Code Factory to start"}},
		{l.InProgress, labelRole{RoleInProgress, "fbca04", "Claimed by a Code Factory job"}},
		{l.Triage, labelRole{RoleTriage, "d4c5f9", "Waiting for triage"}},
	}
}

// MissingLabels is each of r's configured label names that GitHub hasn't got, in the order ready, in-progress, triage.
func MissingLabels(ctx context.Context, r config.Repo) ([]MissingLabel, error) {
	var names []roleLabel // each name once
	for _, l := range roles(r.Labels) {
		if !slices.ContainsFunc(names, func(n roleLabel) bool { return n.name == l.name }) {
			names = append(names, l)
		}
	}
	gone := make([]bool, len(names))
	if err := fanOut(ctx, len(names), func(ctx context.Context, i int) error {
		_, err := github.Get[ghLabel](ctx, fmt.Sprintf("repos/%s/labels/%s", r.Name, url.PathEscape(names[i].name)))
		switch {
		case err == nil:
		case strings.Contains(err.Error(), "HTTP 404"):
			gone[i] = true
		default:
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := []MissingLabel{}
	for i, l := range names {
		if gone[i] {
			out = append(out, MissingLabel{Role: l.role, Name: l.name})
		}
	}
	return out, nil
}

// Missing says whether the label named name is missing from the queue's repo.
func (q Queue) Missing(name string) bool {
	return slices.ContainsFunc(q.MissingLabels, func(m MissingLabel) bool { return m.Name == name })
}

// CreateLabel creates the label named name in r, with its role's colour and description. A name that isn't one of
// r's configured label names is refused before anything reaches GitHub.
func CreateLabel(ctx context.Context, r config.Repo, name string) error {
	for _, l := range roles(r.Labels) {
		if l.name == name {
			_, err := github.Gh(ctx, "label", "create", name, "--repo", r.Name, "--color", l.color, "--description", l.description)
			return err
		}
	}
	return fmt.Errorf("%s isn't one of %s's labels", name, r.Name)
}
