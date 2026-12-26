package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
)

// merge is the Merge click: POST /api/merge {id} types /code-factory:merge into a job whose pull request waits for
// it. 404 for an unknown job; 409 for a job with no pull request waiting, or a session showing a prompt. With terminal
// in place of id it is the click in that review terminal (mergeTerminal).
func (s *Server) merge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
		// Terminal is the review terminal to merge from, instead of a job.
		Terminal string `json:"terminal,omitempty"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	if req.Terminal != "" {
		if req.ID != "" {
			httpError(w, http.StatusBadRequest, "a merge is a job's or a review terminal's, not both")
			return
		}
		s.mergeTerminal(w, r, req.Terminal)
		return
	}
	j, err := s.Jobs.Merge(r.Context(), req.ID)
	logAction("merge", err, jobArgs(j, req.ID)...)
	jobAnswer(w, j, err)
}

// mergeTerminal is the Merge click in review terminal id: it types /code-factory:merge and the pull request's number into its
// session, and answers {terminal}. 404 for one that isn't open; 409, with nothing typed, for a terminal that isn't a review terminal, a pull
// request that isn't open from a branch in the repo itself (or whose branch name the merge script can't delete), or a session that isn't idle.
func (s *Server) mergeTerminal(w http.ResponseWriter, r *http.Request, id string) {
	// The line is typed whole even if the page goes away meanwhile.
	t, err := s.Jobs.MergeTerminal(context.WithoutCancel(r.Context()), id)
	args := []any{"terminal", id}
	if t.ID != "" {
		args = []any{"terminal", t.Name, "repo", t.Repo, "pullRequest", t.PullRequest}
	}
	logAction("merge", err, args...)
	var none jobs.NoTerminal
	var refused jobs.Refused
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"terminal": s.terminalView(t)})
	case errors.As(err, &none):
		httpError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &refused):
		httpError(w, http.StatusConflict, refused.Msg)
	default:
		httpError(w, http.StatusBadGateway, err.Error())
	}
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
