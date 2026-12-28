package server

import (
	"context"
	"net/http"
)

// resume has a failed or stopped job go on in its own session: POST /api/resume {id}. Its issues are claimed again, and
// its window opens on the machine, worktree and account it had. 404 for an unknown job, 409 for one that can't be
// resumed, with why (the job stays as it was); 502 when GitHub or its machine failed after its claims were on (they are
// taken off again).
func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	// It goes on if the page goes away, as a start does.
	j, err := s.Jobs.Resume(context.WithoutCancel(r.Context()), req.ID)
	logAction("resume", err, jobArgs(j, req.ID)...)
	jobAnswer(w, j, err)
}
