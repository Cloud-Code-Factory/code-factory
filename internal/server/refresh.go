package server

import (
	"context"
	"net/http"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// refresh is the Repos view's refresh icon: POST /api/refresh makes a pass now (the refresh's: merged pull requests,
// accounts, gh's login, every repo's queue and triage queue read from GitHub, Auto) and answers once a pass that began no earlier
// than the request has finished, with when the queues were read. A pass under way is waited for, not doubled.
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	if !s.needSched(w) {
		return
	}
	tracker.RefreshLogin() // gh may be signed in as someone else since
	// The pass runs to its end even if the page stops waiting: a half pass would leave some repos unread.
	if err := s.Sched.Refresh(context.WithoutCancel(r.Context())); err != nil {
		httpError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queuesReadAt": s.queuesReadAt()})
}

// queuesReadAt is when the last pass finished reading the queues from GitHub, as the page has times; "" before the
// first.
func (s *Server) queuesReadAt() string {
	if s.Sched == nil {
		return ""
	}
	t := s.Sched.QueuesReadAt()
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
