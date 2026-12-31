package server

import (
	"net/http"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/estimate"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// autoView fills in a repo's Auto, its sessions at once, the slots its jobs hold, its pauses and the machines its
// jobs could start on.
func (s *Server) autoView(rs *RepoState, repo config.Repo, jobs []state.Job) {
	rs.Pauses = []Pause{}
	rs.SlotsHeld = scheduler.SlotsHeld(jobs, repo.Name)
	rs.Machines = []scheduler.Machine{}
	if s.Sched != nil {
		rs.Machines = s.Sched.ShownMachines(repo)
	}
	if s.Jobs == nil {
		return
	}
	a := s.Jobs.Store.AutoOf(repo.Name)
	rs.Auto = a.On
	for _, p := range a.Pauses {
		rs.Pauses = append(rs.Pauses, Pause{Kind: p.Kind, Reason: p.Reason, Since: p.Since.Format("2006-01-02T15:04:05Z")})
	}
}

// needSched answers 503 and is false when this server has no Auto.
func (s *Server) needSched(w http.ResponseWriter) bool {
	if s.Sched == nil {
		httpError(w, http.StatusServiceUnavailable, "this server starts no jobs")
		return false
	}
	return true
}

// auto turns a repo's Auto on or off: POST /api/auto {repo, on}. Turning it on lifts a pause for failed jobs.
func (s *Server) auto(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo string `json:"repo"`
		On   bool   `json:"on"`
	}
	if !decode(w, r, &req) || !s.needSched(w) {
		return
	}
	if _, ok := s.cfg.Repo(req.Repo); !ok {
		httpError(w, http.StatusNotFound, "no repo "+req.Repo+" in the config")
		return
	}
	a, err := s.Sched.SetAuto(req.Repo, req.On)
	logAction("auto", err, "repo", req.Repo, "on", req.On)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": req.Repo, "auto": a.On})
}

// pause turns the global Pause on or off: POST /api/pause {on}. While it is on nothing starts by itself; running
// jobs carry on.
func (s *Server) pause(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &req) || !s.needSched(w) {
		return
	}
	err := s.Sched.SetPaused(req.On)
	logAction("pause", err, "on", req.On)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paused": req.On})
}

// repoEstimate fills in a repo's estimate, and returns it: with Auto on from its queue as last read (qErr when that
// failed: then no estimate shows, but the repo still counts in the total as one not estimated); with Auto off, or paused
// with jobs running, its finish is from its jobs alone, so it shows whatever the queue.
func (s *Server) repoEstimate(rs *RepoState, repo config.Repo, jobs []state.Job, q tracker.Queue, qErr error, paused bool, now time.Time) (estimate.Repo, bool) {
	if s.Jobs == nil {
		return estimate.Repo{}, false
	}
	var e estimate.Repo
	switch a := s.Jobs.Store.AutoOf(repo.Name); {
	case !a.On:
		e = estimate.ForRepoAutoOff(repo.Name, jobs, now)
	case qErr != nil:
		// A queue that couldn't be read (or isn't read yet) isn't an empty one.
		if e, _ = estimate.ForRepo(a, paused, jobs, tracker.Queue{}, now); !e.PausedRunning {
			return estimate.Repo{Why: estimate.NotYet}, true
		}
	default:
		e, _ = estimate.ForRepo(a, paused, jobs, q, now)
	}
	rs.Estimate = &RepoEstimate{AutoOff: e.AutoOff, WorkLeft: e.WorkLeft, Held: e.Held, PausedRunning: e.PausedRunning, Finish: timeView(e.Finish), Why: e.Why}
	if e.HasRate {
		rs.Estimate.Rate = &e.Rate
	}
	if e.HasLength {
		secs := int64(e.JobLength.Round(time.Second) / time.Second)
		rs.Estimate.JobLength = &secs
	}
	return e, true
}

// globalEstimate sums the repos' estimates (those with ok); nil when none counts.
func globalEstimate(ests []estimate.Repo, ok []bool, paused bool) *GlobalEstimate {
	var counted []estimate.Repo
	for i, e := range ests {
		if ok[i] {
			counted = append(counted, e)
		}
	}
	g, any := estimate.Global(counted, paused)
	if !any {
		return nil
	}
	v := &GlobalEstimate{Finish: timeView(g.Finish), NotEstimated: g.NotEstimated, PausedRunning: g.PausedRunning, Paused: g.Paused, AutoOff: g.AutoOff, Why: g.Why}
	if g.HasRate {
		v.Rate = &g.Rate
	}
	return v
}

func timeView(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z")
}
