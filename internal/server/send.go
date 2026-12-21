package server

import (
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// send types a line into a running job's session and presses Enter: POST /api/send {id, text}. Line breaks become
// spaces and control characters are dropped (tmux.CleanText). 400 for nothing to send, 404 for an unknown job, 409
// for a job with no running session or one showing a prompt or menu (nothing is typed then).
func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	text, err := tmux.CleanText(req.Text)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.Jobs.Send(r.Context(), req.ID, text)
	logAction("send", err, jobArgs(j, req.ID)...) // not the text: it is yours, typed into the session
	jobAnswer(w, j, err)
}
