package server

import "net/http"

// dismiss takes a finished job off the Jobs list: POST /api/dismiss {id}. Its worktree and branch stay, and it still
// counts towards the failed-jobs pause. 404 for an unknown job, 409 for one that hasn't finished (nothing changes).
func (s *Server) dismiss(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	j, err := s.Jobs.Dismiss(req.ID)
	logAction("dismiss", err, jobArgs(j, req.ID)...)
	jobAnswer(w, j, err)
}

// clearFinished is Clear finished: POST /api/clear-finished {} dismisses every finished job, and answers their ids.
func (s *Server) clearFinished(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	js, err := s.Jobs.DismissFinished()
	logAction("clear finished", err, "jobs", len(js))
	ids := []string{}
	for _, j := range js {
		ids = append(ids, j.ID)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "dismissed": ids})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dismissed": ids})
}
