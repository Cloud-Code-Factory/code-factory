package server

import "net/http"

// merge is the Merge click: POST /api/merge {id} types /code-factory:merge into a job whose pull request waits for
// it. 404 for an unknown job; 409 for a job with no pull request waiting, or a session showing a prompt.
func (s *Server) merge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	j, err := s.Jobs.Merge(r.Context(), req.ID)
	logAction("merge", err, jobArgs(j, req.ID)...)
	jobAnswer(w, j, err)
}
