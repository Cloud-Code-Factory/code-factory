package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A worker's capacity test (internal/capacity): how many copies of code-factory's own workload it runs at once. Only the
// Mac's console: it runs a program on another machine. Never on a cloud worker or a Fly Sprite, which are billed by use.
//
//	POST /api/worker/capacity {alias}                 starts it, or rejoins the one under way there; 409 when the worker
//	                                                  has jobs or can't take it, with nothing run
//	GET  /api/worker/capacity?alias=                  where it stands: each number of copies, and what it suggests
//	POST /api/worker/capacity/cancel {alias}          ends it, on the worker too
//	POST /api/worker/capacity/dismiss {alias}         forgets the last one, with what it suggests
//
// Each answers {test}. It changes neither number: the page saves one the operator accepts as any other (POST /api/worker).

type capacityRequest struct {
	Alias string `json:"alias"`
}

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
	if s.billed(req.Alias) {
		httpError(w, http.StatusConflict, billedByUse)
		return
	}
	st, err := s.Capacity.Start(req.Alias)
	logAction("test a worker's capacity", err, "worker", req.Alias)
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

// CapacityCheck checks the worker now and says what it has, or why it can't be tested (capacity.Manager.Check): it can't
// be reached, it is billed by use, something else is under way there, or it lacks the Node or git the workload runs with.
// What else a job there needs, such as a GitHub sign-in or a Claude account, the test does without.
func (s *Server) CapacityCheck(ctx context.Context, alias string) (capacity.Machine, error) {
	refuse := func(why string) (capacity.Machine, error) { return capacity.Machine{}, errors.New(why) }
	if _, ok := s.cfg.Worker(alias); !ok || s.Workers == nil {
		return refuse("there is no worker " + alias)
	}
	if s.Installs != nil && s.Installs.On(alias) {
		return refuse("an install is under way on " + alias + ": test it once that has ended")
	}
	if s.Displays != nil && s.Displays.On(alias) {
		return refuse("its wall display is being set up or removed: test it once that has ended")
	}
	if s.FirstRuns != nil && s.FirstRuns.On(alias) {
		return refuse("a first-run terminal is open on " + alias + ": test it once that is closed")
	}
	rd := s.Workers.Check(ctx, alias)
	switch {
	case rd.Status == workers.Unreachable:
		return refuse(alias + " can't be reached: " + rd.Error)
	case s.billed(alias) || rd.Sprite:
		return refuse(billedByUse)
	}
	for _, p := range rd.Problems {
		switch {
		case p.Kind == workers.ProblemNode && p.Broken:
			return refuse("the Node on " + alias + " doesn't run, and the test needs it: see the Tools step")
		case p.Kind == workers.ProblemNode && p.Found != "":
			return refuse("the Node on " + alias + " is too old for the test (" + p.Found + ", and it needs " + p.Need + "): update it in the Tools step")
		case p.Kind == workers.ProblemNode:
			return refuse(alias + " has no Node, which the test runs with: install it in the Tools step")
		case p.Kind == workers.ProblemTool && slices.Contains(p.Tools, "git"):
			return refuse(alias + " has no git, which the test runs: install it in the Tools step")
		}
	}
	return capacity.Machine{CPUs: rd.CPUs, Memory: rd.Memory}, nil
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
