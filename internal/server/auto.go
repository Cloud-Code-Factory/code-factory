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

// estimateOf is a repo's estimate, for the console and the wall display alike: with Auto on from its queue as last read, which
// also says whether its running jobs have all the work left; with Auto off, or paused with
// jobs running, its finish is from its jobs alone, whatever the queue. queued is false for a
// queue that isn't known (not read yet, or tracker.Queue.Known), which isn't an empty one: when the estimate would need it,
// shown is false and the repo still counts in the total, as one not estimated.
func (s *Server) estimateOf(repo string, jobs []state.Job, q tracker.Queue, queued, paused bool, now time.Time) (e estimate.Repo, shown bool) {
	a := s.Jobs.Store.AutoOf(repo)
	if !a.On {
		return estimate.ForRepoAutoOff(repo, jobs, now), true
	}
	if !queued {
		q = tracker.Queue{}
	}
	e, _ = estimate.ForRepo(a, paused, jobs, q, now)
	if !queued && !e.PausedRunning {
		return estimate.Repo{Why: estimate.NotYet}, false
	}
	return e, true
}

// repoEstimate is a repo's estimate (estimateOf), which it fills in on the repo's card if it shows.
func (s *Server) repoEstimate(rs *RepoState, repo string, jobs []state.Job, q tracker.Queue, queued, paused bool, now time.Time) estimate.Repo {
	e, shown := s.estimateOf(repo, jobs, q, queued, paused, now)
	if !shown {
		return e
	}
	rs.Estimate = &RepoEstimate{AutoOff: e.AutoOff, WorkLeft: e.WorkLeft, Held: e.Held, PausedRunning: e.PausedRunning, RunningOnly: e.RunningOnly, Finish: timeView(e.Finish), Why: e.Why}
	if e.HasRate {
		rs.Estimate.Rate = &e.Rate
	}
	if e.HasLength {
		secs := int64(e.JobLength.Round(time.Second) / time.Second)
		rs.Estimate.JobLength = &secs
	}
	return e
}

// lastFinish is the finish over all repos, as the console's state has it (globalEstimate), zero when there is none. It goes
// by the queues as last read, and starts no read.
func (s *Server) lastFinish(jobs []state.Job, paused bool, now time.Time) time.Time {
	var ests []estimate.Repo
	for _, repo := range s.cfg.ReposByName() {
		q, read, err := s.Jobs.LastQueue(repo.Name)
		e, _ := s.estimateOf(repo.Name, jobs, q, read && q.Known(err), paused, now)
		ests = append(ests, e)
	}
	g, _ := estimate.Global(ests, paused)
	return g.Finish
}

// globalEstimate sums the repos' estimates; nil when none counts.
func globalEstimate(ests []estimate.Repo, paused bool) *GlobalEstimate {
	g, any := estimate.Global(ests, paused)
	if !any {
		return nil
	}
	v := &GlobalEstimate{Finish: timeView(g.Finish), NotEstimated: g.NotEstimated, NoRate: g.NoRate, PausedRunning: g.PausedRunning, Paused: g.Paused, AutoOff: g.AutoOff, Why: g.Why}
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
