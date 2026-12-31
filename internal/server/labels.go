package server

import (
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// createLabel is a missing label's Create button: POST /api/labels {repo, name} runs gh label create with the
// label's role's colour and description, then reads the repo's queue again so the warning clears. code-factory
// never creates a label without this click. 404 for a repo the config doesn't have, 400 for a name that isn't one
// of the repo's labels, 409 for a label GitHub has already, 502 when gh fails.
func (s *Server) createLabel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo string `json:"repo"`
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	repo, ok := s.cfg.Repo(req.Repo)
	if !ok {
		httpError(w, http.StatusNotFound, "no repo "+req.Repo+" in the config")
		return
	}
	l := repo.Labels
	if req.Name != l.Ready && req.Name != l.InProgress && req.Name != l.Triage {
		httpError(w, http.StatusBadRequest, req.Name+" isn't one of "+repo.Name+"'s labels")
		return
	}
	missing, err := tracker.MissingLabels(r.Context(), repo)
	limited := github.IsRateLimit(err) // gh is tried all the same, and says so itself when the label is there
	if err != nil && !limited {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	if !limited && !(tracker.Queue{MissingLabels: missing}).Missing(req.Name) {
		s.refreshQueue(r.Context(), repo)
		httpError(w, http.StatusConflict, repo.Name+" has the label "+req.Name+" already")
		return
	}
	err = tracker.CreateLabel(r.Context(), repo, req.Name)
	logAction("create label", err, "repo", repo.Name, "label", req.Name)
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	if s.Jobs != nil {
		s.Jobs.LabelMade(repo.Name, req.Name) // GitHub may not be read again for a while
	}
	s.refreshQueue(r.Context(), repo)
	if s.Sched != nil {
		s.Sched.Kick() // with its claim label back, Auto may start there again
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo.Name, "created": req.Name})
}
