package server

import (
	"errors"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
)

// A worker's GitHub sign-in (internal/login, workers.GitHubLoginScript): `gh auth login` on the worker over its
// connection, its one-time code shown in the page and entered at GitHub in the Mac's browser. Only the Mac's console: it
// gives the worker what the GitHub account reaches.
//
//	POST /api/worker/github {alias}          starts one, or rejoins the one running on that worker
//	POST /api/worker/github/token {alias, token}  starts one with a token in place of the code; refused while one runs
//	GET  /api/worker/github?alias=           where it stands: its phase, code, page and error
//	POST /api/worker/github/cancel {alias}   ends it, on the worker too (or forgets one that ended)
//
// Each answers {login}. A token goes on to gh's standard input there and nowhere else: no answer, log or file has it.
// A cloud worker has none: its jobs reach GitHub through a grant (ADR 0013).

// gitHubTarget is the sign-in a call names, or false once it has answered.
func (s *Server) gitHubTarget(w http.ResponseWriter, alias string) (login.Target, bool) {
	if s.GitHubLogins == nil {
		httpError(w, http.StatusServiceUnavailable, "this server signs no worker in to GitHub")
		return login.Target{}, false
	}
	wk, ok := s.cfg.Worker(alias)
	if !ok {
		httpError(w, http.StatusNotFound, "there is no worker "+alias)
		return login.Target{}, false
	}
	if wk.Cloud != nil {
		httpError(w, http.StatusForbidden, alias+" is a cloud worker: its jobs reach GitHub through the Code Factory GitHub App, with no sign-in there")
		return login.Target{}, false
	}
	return login.Target{Worker: alias}, true
}

type gitHubSignInRequest struct {
	Alias string `json:"alias"`
}

func (s *Server) startGitHubSignIn(w http.ResponseWriter, r *http.Request) {
	var req gitHubSignInRequest
	if !decode(w, r, &req) {
		return
	}
	t, ok := s.gitHubTarget(w, req.Alias)
	if !ok {
		return
	}
	st, err := s.GitHubLogins.StartAt(t)
	gitHubSignInStarted(w, t, st, err)
}

type gitHubTokenRequest struct {
	Alias string `json:"alias"`
	Token string `json:"token"`
}

func (s *Server) startGitHubTokenSignIn(w http.ResponseWriter, r *http.Request) {
	var req gitHubTokenRequest
	if !decode(w, r, &req) {
		return
	}
	t, ok := s.gitHubTarget(w, req.Alias)
	if !ok {
		return
	}
	st, err := s.GitHubLogins.StartWithToken(t, req.Token)
	gitHubSignInStarted(w, t, st, err)
}

// gitHubSignInStarted answers a sign-in just started, or why it wasn't.
func gitHubSignInStarted(w http.ResponseWriter, t login.Target, st login.State, err error) {
	logAction("sign a worker in to GitHub", err, "worker", t.Worker)
	if err != nil {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, login.ErrClosed), errors.Is(err, login.ErrNoWorkers):
			code = http.StatusServiceUnavailable
		case errors.Is(err, login.ErrUnderWay):
			code = http.StatusConflict
		case errors.Is(err, login.ErrBadToken):
			code = http.StatusBadRequest
		}
		httpError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"login": st})
}

func (s *Server) gitHubSignInState(w http.ResponseWriter, r *http.Request) {
	t, ok := s.gitHubTarget(w, r.URL.Query().Get("alias"))
	if !ok {
		return
	}
	st, _ := s.GitHubLogins.StateAt(t)
	writeJSON(w, http.StatusOK, map[string]any{"login": st})
}

func (s *Server) cancelGitHubSignIn(w http.ResponseWriter, r *http.Request) {
	var req gitHubSignInRequest
	if !decode(w, r, &req) {
		return
	}
	t, ok := s.gitHubTarget(w, req.Alias)
	if !ok {
		return
	}
	st := s.GitHubLogins.CancelAt(t)
	logAction("cancel a worker's GitHub sign-in", nil, "worker", t.Worker)
	writeJSON(w, http.StatusOK, map[string]any{"login": st})
}
