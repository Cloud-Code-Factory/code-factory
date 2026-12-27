package server

import (
	"errors"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// firstRunPath is GET /api/term/first-run?worker=&configDir=: a terminal's WebSocket (internal/term) on claude, run on
// that worker for the account whose config folder there is configDir, as its readiness check names it. It is where the
// operator finishes the account's first-run setup (internal/firstrun). Only the Mac's console: it is a session on a
// worker. Its account must be one of a repo that may run on workers; a worker or an account that isn't there (any more)
// has no terminal to connect to again, so the page closes it.
const firstRunPath = "/api/term/first-run"

func (s *Server) firstRun(w http.ResponseWriter, r *http.Request) {
	if s.FirstRuns == nil {
		httpError(w, http.StatusNotFound, "no terminals here")
		return
	}
	worker := r.URL.Query().Get("worker")
	if _, ok := s.cfg.Worker(worker); !ok {
		term.Gone(w, r, "there is no worker "+worker)
		return
	}
	folder, ok := s.workerAccount(r.URL.Query().Get("configDir"))
	if !ok {
		term.Gone(w, r, "no account of a repo that may run on workers has that config folder on "+worker)
		return
	}
	// Asked for before the terminal open there, if one is, is taken over: the worker isn't free in between.
	end, err := s.Use(uses.FirstRun)(worker)
	if errors.As(err, new(config.NotFound)) {
		term.Gone(w, r, err.Error())
		return
	}
	if err != nil {
		term.CantOpen(w, r, err.Error())
		return
	}
	defer end()
	s.FirstRuns.Serve(w, r, firstrun.Target{Worker: worker, ConfigDir: folder})
}
