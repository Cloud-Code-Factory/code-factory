package server

import (
	"context"
	"net/http"
)

// stop ends a running job: POST /api/stop {id}. Its window goes, its claims are released, its worktree and branch
// stay. 404 for an unknown job, 409 for one that isn't running; 502 when tmux or GitHub failed part way (the job
// as it stands comes back with the error).
func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	j, err := s.Jobs.Stop(r.Context(), req.ID)
	logAction("stop", err, jobArgs(j, req.ID)...) // Auto gets its pass through the jobs manager's OnChange
	jobAnswer(w, j, err)
}

// unknownWindows lists the windows no running job or blank terminal owns, on the Mac and on the workers (a worker's
// as the last round trip to it read them); nil (null to the page) when the Mac's tmux can't be read, which isn't the
// same as no windows ([]).
func (s *Server) unknownWindows(ctx context.Context) []Window {
	ws, err := s.Jobs.Unknown(ctx)
	if err != nil {
		return nil
	}
	out := []Window{}
	for _, w := range ws {
		out = append(out, Window{ID: w.ID, Name: w.Name, Dead: w.Dead, Worker: w.Worker})
	}
	return out
}
