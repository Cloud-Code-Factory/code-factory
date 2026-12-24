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

// closeBuilt is Close on a job with nothing to build: POST /api/close-built {id, numbers} closes the issues its session
// says are already built, numbers being those its card named, and ends the job. 404 for an unknown job; 409 for one
// that isn't waiting with nothing to build, or that offers other issues; 502 when GitHub refused part of it: the job, which
// comes back with the error, keeps waiting, and another call finishes the rest.
func (s *Server) closeBuilt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string `json:"id"`
		Numbers []int  `json:"numbers"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	j, err := s.Jobs.CloseBuilt(r.Context(), req.ID, req.Numbers)
	logAction("close built", err, append(jobArgs(j, req.ID), "numbers", req.Numbers)...)
	jobAnswer(w, j, err)
}

// endJob is End job on a job with nothing to build: POST /api/end-job {id} releases its claims and ends it, closing no
// issue. It answers as closeBuilt does.
func (s *Server) endJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	j, err := s.Jobs.EndJob(r.Context(), req.ID)
	logAction("end job", err, jobArgs(j, req.ID)...)
	jobAnswer(w, j, err)
}
