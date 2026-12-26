package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A worker's capacity test (internal/capacity): how many copies of a repo's own command it runs at once. Only the Mac's
// console: it runs a command on another machine. Never on a cloud worker or a Fly Sprite, which are billed by use.
//
//	POST /api/worker/capacity {alias, repo, command}  starts it, or rejoins the one under way there; 409 when the worker
//	                                                  has jobs or can't take it, with nothing run
//	GET  /api/worker/capacity?alias=                  where it stands: each number of copies, and what it suggests
//	POST /api/worker/capacity/cancel {alias}          ends it, on the worker too
//	POST /api/worker/capacity/dismiss {alias}         forgets the last one, with what it suggests
//
// Each answers {test}. It changes neither number: the page saves one the operator accepts as any other (POST /api/worker).

type capacityRequest struct {
	Alias   string `json:"alias"`
	Repo    string `json:"repo"`
	Command string `json:"command"`
}

// maxCapacityCommand is the longest command a test takes, in bytes.
const maxCapacityCommand = 4 << 10

// billedByUse is why a cloud worker or a Fly Sprite isn't tested.
const billedByUse = "its capacity isn't tested: it is billed by use"

// capacityOn says whether a call may be about the worker alias; false once it has answered why not.
func (s *Server) capacityOn(w http.ResponseWriter, alias string) bool {
	if s.Capacity == nil {
		httpError(w, http.StatusServiceUnavailable, "this server tests no worker's capacity")
		return false
	}
	if _, ok := s.cfg.Worker(alias); !ok {
		httpError(w, http.StatusNotFound, "there is no worker "+alias)
		return false
	}
	return true
}

func (s *Server) startCapacityTest(w http.ResponseWriter, r *http.Request) {
	var req capacityRequest
	if !decode(w, r, &req) || !s.capacityOn(w, req.Alias) {
		return
	}
	req.Command = strings.TrimSpace(req.Command)
	repo, ok := s.cfg.Repo(req.Repo)
	why := ""
	switch {
	case !ok:
		why = "there is no repo " + req.Repo
	case !repo.MayRunOnWorkers():
		why = repo.Name + " may not run on workers (Where jobs run, in its settings, is The Mac only)"
	case req.Command == "":
		why = "give the command to run"
	case len(req.Command) > maxCapacityCommand || strings.ContainsRune(req.Command, 0):
		why = "that command is too long, or has a character no command has"
	}
	if why != "" {
		httpError(w, http.StatusBadRequest, why)
		return
	}
	if s.billed(req.Alias) {
		httpError(w, http.StatusConflict, billedByUse)
		return
	}
	st, err := s.Capacity.Start(req.Alias, repo.Name, req.Command)
	logAction("test a worker's capacity", err, "worker", req.Alias, "repo", repo.Name)
	if errors.Is(err, capacity.ErrClosed) {
		httpError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"test": st})
}

// billed says whether the worker is a cloud worker, or a Fly Sprite as its last check has it: known without waking it.
func (s *Server) billed(alias string) bool {
	if wk, ok := s.cfg.Worker(alias); ok && wk.Cloud != nil {
		return true
	}
	if s.Workers == nil {
		return false
	}
	rd, _ := s.Workers.Last(alias)
	return rd.Sprite
}

// CapacityCheck checks the worker now and says why repo can't be tested on it (capacity.Manager.Check): it can't be
// reached, it is billed by use, something else is under way there, or it can't clone the repo. What else a job there
// needs, such as a Claude account, the test does without.
func (s *Server) CapacityCheck(ctx context.Context, alias, repo string) error {
	if _, ok := s.cfg.Worker(alias); !ok || s.Workers == nil {
		return errors.New("there is no worker " + alias)
	}
	if s.Installs != nil && s.Installs.On(alias) {
		return errors.New("an install is under way on " + alias + ": test it once that has ended")
	}
	if s.Displays != nil && s.Displays.On(alias) {
		return errors.New("its wall display is being set up or removed: test it once that has ended")
	}
	if s.FirstRuns != nil && s.FirstRuns.On(alias) {
		return errors.New("a first-run terminal is open on " + alias + ": test it once that is closed")
	}
	rd := s.Workers.Check(ctx, alias)
	switch {
	case rd.Status == workers.Unreachable:
		return errors.New(alias + " can't be reached: " + rd.Error)
	case s.billed(alias) || rd.Sprite:
		return errors.New(billedByUse)
	}
	for _, p := range rd.Problems {
		switch {
		case p.Kind == workers.ProblemGitHubSignIn:
			return errors.New(alias + " isn't signed in to GitHub, which the test clones " + repo + " with: sign in first")
		case p.Kind == workers.ProblemTool && (slices.Contains(p.Tools, "gh") || slices.Contains(p.Tools, "git")):
			return errors.New(alias + " lacks " + strings.Join(p.Tools, ", ") + ": the test clones " + repo + " with gh and git, so install them first")
		}
	}
	return nil
}

func (s *Server) capacityTestState(w http.ResponseWriter, r *http.Request) {
	alias := r.URL.Query().Get("alias")
	if s.capacityOn(w, alias) {
		writeJSON(w, http.StatusOK, map[string]any{"test": s.Capacity.State(alias)})
	}
}

func (s *Server) cancelCapacityTest(w http.ResponseWriter, r *http.Request) {
	var req capacityRequest
	if !decode(w, r, &req) || !s.capacityOn(w, req.Alias) {
		return
	}
	st := s.Capacity.Cancel(req.Alias)
	logAction("cancel a worker's capacity test", nil, "worker", req.Alias)
	writeJSON(w, http.StatusOK, map[string]any{"test": st})
}

func (s *Server) dismissCapacityTest(w http.ResponseWriter, r *http.Request) {
	var req capacityRequest
	if !decode(w, r, &req) || !s.capacityOn(w, req.Alias) {
		return
	}
	s.Capacity.Dismiss(req.Alias)
	writeJSON(w, http.StatusOK, map[string]any{"test": s.Capacity.State(req.Alias)})
}
