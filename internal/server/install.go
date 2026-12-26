package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Installing on a worker (internal/install; ADR 0019): the tools step's plan, run there once the operator has read its
// commands and clicked. Only the Mac's console: it changes another machine. A call names a plan by its ID and never
// carries a command.
//
//	POST /api/worker/install {alias, plan, docker}
//	                                         runs that plan, or rejoins the install under way there; 409 when the
//	                                         machine, checked again first, no longer needs that plan. docker, false
//	                                         when left out, is the operator's choice to have Docker installed, without
//	                                         which no plan that installs it is run
//	GET  /api/worker/install?alias=          where it stands: each command, its state and its output
//	POST /api/worker/install/cancel {alias}  ends it, on the worker too
//
// Each answers {install}.

type installRequest struct {
	Alias string `json:"alias"`
	Plan  string `json:"plan"`
	// Docker is the operator's choice to have Docker installed too.
	Docker bool `json:"docker"`
}

// installOn says whether a call may be about the worker alias; false once it has answered why not.
func (s *Server) installOn(w http.ResponseWriter, alias string) bool {
	if s.Installs == nil {
		httpError(w, http.StatusServiceUnavailable, "this server installs nothing on workers")
		return false
	}
	if _, ok := s.cfg.Worker(alias); !ok {
		httpError(w, http.StatusNotFound, "there is no worker "+alias)
		return false
	}
	return true
}

func (s *Server) startInstall(w http.ResponseWriter, r *http.Request) {
	var req installRequest
	if !decode(w, r, &req) || !s.installOn(w, req.Alias) {
		return
	}
	if s.Capacity != nil && s.Capacity.On(req.Alias) {
		httpError(w, http.StatusConflict, "a capacity test is running on "+req.Alias+": install once it has ended")
		return
	}
	choice := workers.InstallTools
	if req.Docker {
		choice = workers.InstallDocker
	}
	st, err := s.Installs.Start(req.Alias, req.Plan, choice)
	logAction("install on a worker", err, "worker", req.Alias, "docker", req.Docker)
	if errors.Is(err, install.ErrClosed) {
		httpError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"install": st})
}

func (s *Server) installState(w http.ResponseWriter, r *http.Request) {
	alias := r.URL.Query().Get("alias")
	if s.installOn(w, alias) {
		writeJSON(w, http.StatusOK, map[string]any{"install": s.Installs.State(alias)})
	}
}

func (s *Server) cancelInstall(w http.ResponseWriter, r *http.Request) {
	var req installRequest
	if !decode(w, r, &req) || !s.installOn(w, req.Alias) {
		return
	}
	st := s.Installs.Cancel(req.Alias)
	logAction("cancel an install on a worker", nil, "worker", req.Alias)
	writeJSON(w, http.StatusOK, map[string]any{"install": st})
}

// InstallPlan checks the worker now and makes its install plan from that, the one with Docker when the operator chose it
// (install.Manager.Plan).
func (s *Server) InstallPlan(ctx context.Context, alias string, choice workers.InstallChoice) (*workers.InstallPlan, error) {
	wk, ok := s.cfg.Worker(alias)
	if !ok || s.Workers == nil {
		return nil, config.NotFound{Msg: "there is no worker " + alias}
	}
	rd := s.Workers.Check(ctx, alias)
	if rd.Status == workers.Unreachable {
		return nil, errors.New(alias + " can't be reached: " + rd.Error)
	}
	setup := s.setupOf(wk, &rd, false)
	if choice == workers.InstallDocker {
		return setup.DockerPlan(), nil
	}
	return setup.Plan(), nil
}
