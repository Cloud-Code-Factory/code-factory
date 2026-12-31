package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// itemRequest names a queue item: {repo, number} for a spec, or {repo, kind: "issues", numbers} for an issue group.
type itemRequest struct {
	Repo    string `json:"repo"`
	Kind    string `json:"kind,omitempty"`
	Number  int    `json:"number,omitempty"`
	Numbers []int  `json:"numbers,omitempty"`
}

func (q itemRequest) item() (kind string, numbers []int) {
	if q.Kind == tracker.Issues {
		return tracker.Issues, q.Numbers
	}
	return tracker.Spec, []int{q.Number}
}

// skipped is repo's skips as queue items, for the page's Unskip.
func (s *Server) skipped(repo string) []tracker.Item {
	items := []tracker.Item{}
	if s.Jobs == nil {
		return items
	}
	for _, k := range s.Jobs.Store.Skips() {
		if k.Repo != repo {
			continue
		}
		it := tracker.Item{Kind: k.Kind}
		for i, n := range k.Numbers {
			title := ""
			if i < len(k.Titles) {
				title = k.Titles[i]
			}
			if k.Kind == tracker.Spec {
				it.Number, it.Title = n, title
			} else {
				it.Issues = append(it.Issues, tracker.Issue{Number: n, Title: title})
			}
		}
		items = append(items, it)
	}
	return items
}

// skip holds a queue item back: it must be in the queue now, and stays out of it until unskip. Only the state file
// keeps it; GitHub never sees it.
func (s *Server) skip(w http.ResponseWriter, r *http.Request) {
	var req itemRequest
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	repo, ok := s.cfg.Repo(req.Repo)
	if !ok {
		httpError(w, http.StatusNotFound, "no repo "+req.Repo+" in the config")
		return
	}
	kind, numbers := req.item()
	q, err := s.queue(r.Context(), repo)
	if !q.Known(err) {
		if github.IsRateLimit(err) {
			refuse(w, err, err.Error())
			return
		}
		httpError(w, http.StatusBadGateway, "couldn't read the queue: "+err.Error())
		return
	}
	i := slices.IndexFunc(q.Items, func(it tracker.Item) bool { return it.Kind == kind && slices.Equal(it.Numbers(), numbers) })
	if i < 0 {
		httpError(w, http.StatusConflict, "that isn't in "+repo.Name+"'s queue")
		return
	}
	it := q.Items[i]
	k := state.Skip{Repo: repo.Name, Kind: kind, Numbers: numbers}
	if kind == tracker.Spec {
		k.Titles = []string{it.Title}
	}
	for _, is := range it.Issues {
		k.Titles = append(k.Titles, is.Title)
	}
	err = s.Jobs.Store.AddSkip(k)
	logAction("skip", err, "repo", repo.Name, "kind", kind, "numbers", fmt.Sprint(numbers))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.refreshQueue(r.Context(), repo)
	writeJSON(w, http.StatusOK, map[string]any{"skipped": it})
}

// unskip takes a skip off: the item is back in a queue read before the skip at once, and otherwise its issues at the next read.
func (s *Server) unskip(w http.ResponseWriter, r *http.Request) {
	var req itemRequest
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	kind, numbers := req.item()
	ok, err := s.Jobs.Store.RemoveSkip(req.Repo, kind, numbers)
	if ok || err != nil {
		logAction("unskip", err, "repo", req.Repo, "kind", kind, "numbers", fmt.Sprint(numbers))
	}
	switch {
	case err != nil:
		httpError(w, http.StatusInternalServerError, err.Error())
	case !ok:
		httpError(w, http.StatusNotFound, "nothing like that is skipped in "+strings.TrimSpace(req.Repo))
	default:
		if repo, ok := s.cfg.Repo(req.Repo); ok {
			s.refreshQueue(r.Context(), repo)
		}
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}
