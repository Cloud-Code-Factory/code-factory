package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A worker's or the Mac's capacity test (internal/capacity): how many copies of code-factory's own workload it runs at once.
// Only the Mac's console: it runs a program there. Never on a cloud worker or a Fly Sprite, which are billed by use.
//
//	POST /api/worker/capacity {alias}                 starts it, or rejoins the one under way there; 409 when the worker
//	                                                  has jobs or can't take it, with nothing run
//	GET  /api/worker/capacity?alias=                  where it stands: each number of copies, and what it suggests
//	POST /api/worker/capacity/cancel {alias}          ends it, on the worker too
//	POST /api/worker/capacity/dismiss {alias}         forgets the last one, with what it suggests
//
// The Mac's are the same without an alias, under /api/machine/capacity: a worker's never mean the Mac by leaving it out.
//
// Each answers {test}. It changes neither number: the page saves one the operator accepts as any other (POST /api/worker).

type capacityRequest struct {
	Alias string `json:"alias"`
}

// billedByUse is why a cloud worker or a Fly Sprite isn't tested.
const billedByUse = "its capacity isn't tested: it is billed by use"

// capacityOf is the machine a call is about: a worker's alias, or capacity.Mac; false once it has answered why there is none.
type capacityOf func(w http.ResponseWriter, r *http.Request) (string, bool)

// workerInBody is the worker a POST names, and workerInQuery the one a GET does.
func (s *Server) workerInBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req capacityRequest
	ok := decode(w, r, &req) && s.capacityOn(w, req.Alias) // before req.Alias is returned: empty, it would be the Mac
	return req.Alias, ok
}

func (s *Server) workerInQuery(w http.ResponseWriter, r *http.Request) (string, bool) {
	alias := r.URL.Query().Get("alias")
	return alias, s.capacityOn(w, alias)
}

// theMac is the Mac, for a call that names no machine.
func (s *Server) theMac(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.Method == http.MethodPost && !decode(w, r, &struct{}{}) {
		return "", false
	}
	return capacity.Mac, s.testsCapacity(w)
}

// aboutMachine serves a capacity test's call with the machine it is about.
func (s *Server) aboutMachine(of capacityOf, do func(w http.ResponseWriter, alias string)) http.HandlerFunc {
	return s.configured(func(w http.ResponseWriter, r *http.Request) {
		if alias, ok := of(w, r); ok {
			do(w, alias)
		}
	})
}

func (s *Server) testsCapacity(w http.ResponseWriter) bool {
	if s.Capacity == nil {
		httpError(w, http.StatusServiceUnavailable, "this server tests no machine's capacity")
		return false
	}
	return true
}

// capacityOn says whether a call may be about the worker alias; false once it has answered why not.
func (s *Server) capacityOn(w http.ResponseWriter, alias string) bool {
	if !s.testsCapacity(w) {
		return false
	}
	if _, ok := s.cfg.Worker(alias); !ok {
		httpError(w, http.StatusNotFound, "there is no worker "+alias)
		return false
	}
	return true
}

func (s *Server) startCapacityTest(w http.ResponseWriter, alias string) {
	if s.billed(alias) {
		httpError(w, http.StatusConflict, billedByUse)
		return
	}
	st, err := s.Capacity.Start(alias)
	logAction("test a machine's capacity", err, "machine", machineName(alias))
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

func (s *Server) capacityTestState(w http.ResponseWriter, alias string) {
	writeJSON(w, http.StatusOK, map[string]any{"test": s.Capacity.State(alias)})
}

func (s *Server) cancelCapacityTest(w http.ResponseWriter, alias string) {
	st := s.Capacity.Cancel(alias)
	logAction("cancel a machine's capacity test", nil, "machine", machineName(alias))
	writeJSON(w, http.StatusOK, map[string]any{"test": st})
}

func (s *Server) dismissCapacityTest(w http.ResponseWriter, alias string) {
	s.Capacity.Dismiss(alias)
	writeJSON(w, http.StatusOK, map[string]any{"test": s.Capacity.State(alias)})
}

func machineName(alias string) string {
	if alias == capacity.Mac {
		return "the Mac"
	}
	return alias
}

// macSuggestion is what the Mac's CPUs and memory suggest for it, and what that is based on; nothing when either can't be
// read.
func (s *Server) macSuggestion(ctx context.Context) MacSuggestion {
	if s.Capacity == nil || s.Capacity.Local == nil {
		return MacSuggestion{}
	}
	mac := s.Capacity.Local
	rd, err := mac.Memory(ctx)
	if err != nil {
		return MacSuggestion{}
	}
	n := workers.SuggestMac(mac.CPUs, rd.MemoryTotal)
	if n == nil {
		return MacSuggestion{}
	}
	return MacSuggestion{Suggested: n, SuggestedFrom: workers.BasedOn(mac.CPUs, rd.MemoryTotal)}
}

// setupMachine is what the setup wizard fills in the Mac's numbers with.
func (s *Server) setupMachine(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.macSuggestion(r.Context()))
}
