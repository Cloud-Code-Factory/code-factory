package fakegithub

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MyRepo is a repo the sign-in has access to: its name, how it has access (owner, the default, collaborator or
// organization_member) and when it was last pushed to. What it may do there is World.Permissions, and World.Archived
// says whether it is archived.
type MyRepo struct {
	Name        string    `json:"name"`
	Affiliation string    `json:"affiliation,omitempty"`
	Pushed      time.Time `json:"pushed,omitzero"`
}

// myRepos answers gh api user/repos?<query>: the repos the sign-in has access to by the affiliations asked for (every
// one unless given), archived ones too, by name, or the last pushed first with sort=pushed, as the REST API lists them.
func myRepos(w World, me, query string, paginate bool) {
	if w.MyReposError != "" {
		fail(w.MyReposError)
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		fail("fake gh: " + err.Error())
	}
	repos := slices.DeleteFunc(slices.Clone(w.MyRepos), func(r MyRepo) bool {
		by := r.Affiliation
		if by == "" {
			by = "owner"
		}
		return q.Has("affiliation") && !slices.Contains(strings.Split(q.Get("affiliation"), ","), by)
	})
	slices.SortStableFunc(repos, func(a, b MyRepo) int {
		if q.Get("sort") == "pushed" {
			return b.Pushed.Compare(a.Pushed)
		}
		return strings.Compare(a.Name, b.Name)
	})
	out := []map[string]any{}
	for _, r := range repos {
		can, ok := w.Permissions[me][r.Name]
		if !ok {
			can = "WRITE"
		}
		if can == "" {
			continue
		}
		atLeast := func(p string) bool {
			levels := []string{"READ", "TRIAGE", "WRITE", "MAINTAIN", "ADMIN"}
			return slices.Index(levels, can) >= slices.Index(levels, p)
		}
		out = append(out, map[string]any{"full_name": r.Name, "archived": slices.Contains(w.Archived, r.Name),
			"pushed_at": r.Pushed.UTC().Format(time.RFC3339),
			"permissions": map[string]bool{"pull": true, "triage": atLeast("TRIAGE"), "push": atLeast("WRITE"),
				"maintain": atLeast("MAINTAIN"), "admin": atLeast("ADMIN")}})
	}
	perPage, err := strconv.Atoi(q.Get("per_page"))
	if err != nil {
		perPage = 30
	}
	pages(w, out, min(max(perPage, 1), 100), paginate)
}
