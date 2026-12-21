package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
)

// hook is where a job's Stop and Notification hooks post: POST /hook/<job id>, with the job's own hook token as a
// bearer header. It is outside /api/: Claude Code's http hook sends no Origin and has no page token, so the Guard
// checks only that it comes from this machine, to this address; the job's token is checked here.
func (s *Server) hook(w http.ResponseWriter, r *http.Request) {
	if !s.needJobs(w) {
		return
	}
	var ev jobs.HookEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&ev); err != nil {
		httpError(w, http.StatusBadRequest, "bad hook input: "+err.Error())
		return
	}
	err := s.Jobs.Hook(r.Context(), r.PathValue("id"), bearer(r), ev)
	switch {
	case errors.Is(err, jobs.HookRefused):
		httpError(w, http.StatusUnauthorized, err.Error())
	case err != nil:
		httpError(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}
