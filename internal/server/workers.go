package server

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"runtime"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Workers in Settings (ADR 0007): this machine's console (and the CLI) adds, checks, changes and removes the
// workers, and sets this machine's own sessions at once. Adding a worker lets code-factory run commands on another
// machine, so a remote device sees the list but changes nothing, and runs no check (in the spirit of ADR 0006).

// WorkerChecker runs a worker's readiness check and keeps its last result (workers.Monitor).
type WorkerChecker interface {
	Check(ctx context.Context, alias string) workers.Readiness
	// Test is Check when a worker is added or tested: it also always reads what its SSH connection negotiates.
	Test(ctx context.Context, alias string) workers.Readiness
	Last(alias string) (workers.Readiness, bool)
	Forget(alias string)
}

// jobsOn are the live jobs on the worker, or on this machine for "": never nil, as the page reads a list.
func (s *Server) jobsOn(alias string) []string {
	if s.Jobs == nil || s.Jobs.Store == nil {
		return []string{}
	}
	return append([]string{}, workers.JobsOn(s.Jobs.Store.Jobs(), alias)...)
}

// inUse are the live jobs and the blank terminals on the worker: while it has any, it can't be removed.
func (s *Server) inUse(alias string) []string {
	if s.Jobs == nil || s.Jobs.Store == nil {
		return nil
	}
	return workers.InUse(s.Jobs.Store.Jobs(), s.Jobs.Store.Terminals(), alias)
}

func (s *Server) listWorkers(w http.ResponseWriter, r *http.Request) {
	local := remoteRequest(r) == nil
	v := Workers{CanEdit: local, MachineSessionsAtOnce: s.cfg.MachineSessionsAtOnce(),
		MachineImplementersAtOnce: s.cfg.MachineImplementersAtOnce(),
		Mac:                       MacView{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), Jobs: s.jobsOn("")},
		Workers:                   []WorkerView{}, Aliases: []string{}, Repos: []WorkerRepo{}}
	if local {
		v.Mac.MacSuggestion = s.macSuggestion(r.Context())
	}
	for _, repo := range s.cfg.RepoList() {
		v.Repos = append(v.Repos, WorkerRepo{Name: repo.Name, WhereJobsRun: cmp.Or(repo.WhereJobsRun, config.MacOnly)})
	}
	for _, wk := range s.cfg.WorkerList() {
		wv := WorkerView{Alias: wk.Alias, SessionsAtOnce: wk.SessionsAtOnce, ImplementersAtOnce: wk.Implementers(), Jobs: s.jobsOn(wk.Alias),
			Cloud: wk.Cloud != nil, SettingUp: wk.SettingUp}
		if st, ok := s.cloudWorkerState(wk.Alias); ok {
			wv.State, wv.Error = st.State, st.Error
		}
		if s.Workers != nil {
			if rd, ok := s.Workers.Last(wk.Alias); ok {
				if !local {
					rd = rd.ForRemote(wk.Alias) // what ssh said, and a login's email and organization, stay on this machine
				}
				wv.Readiness = &rd
			}
		}
		if local && s.Jobs != nil && s.Jobs.Store != nil {
			wv.AfterJobs = workers.AfterJobs(s.Jobs.Store, wk)
		}
		if local {
			wv.WallDisplay = s.wallDisplayOf(wk)
		}
		setup := s.setupOf(wk, wv.Readiness, !local)
		wv.Setup, wv.CanFinish = setup.Steps(), wk.SettingUp && setup.Ready()
		v.Workers = append(v.Workers, wv)
	}
	if local && s.SSHAliases != nil {
		v.Aliases = append(v.Aliases, s.SSHAliases()...)
	}
	if local {
		v.Cloud = s.cloudWorkersAllowed(r.Context())
	}
	s.cloudCards(r.Context(), v.Workers, local, v.Cloud == nil)
	writeJSON(w, http.StatusOK, v)
}

type workerRequest struct {
	Alias string `json:"alias"`
	// SessionsAtOnce is its sessions at once; left out, a change keeps the one it has.
	SessionsAtOnce *int `json:"sessionsAtOnce,omitempty"`
	// ImplementersAtOnce is its implementers at once (0: the default); left out, a change keeps the one it has. A worker
	// added with both left out gets those suggested for its machine.
	ImplementersAtOnce *int `json:"implementersAtOnce,omitempty"`
}

// worker is the worker req asks to add.
func (req workerRequest) worker() config.Worker {
	w := config.Worker{Alias: req.Alias}
	if req.SessionsAtOnce != nil {
		w.SessionsAtOnce = *req.SessionsAtOnce
	}
	if req.ImplementersAtOnce != nil {
		w.ImplementersAtOnce = *req.ImplementersAtOnce
	}
	return w
}

// setupOf is what the worker's setup checklist is worked out from: rd is its last readiness check, nil when none ran.
func (s *Server) setupOf(wk config.Worker, rd *workers.Readiness, remote bool) workers.Setup {
	st, _ := s.cloudWorkerState(wk.Alias)
	return workers.Setup{Last: rd, Cloud: wk.Cloud != nil, Making: st.State == "creating" || st.State == "checking",
		Failed: st.State == "failed", Accounts: workers.AccountsOf(s.cfg), Remote: remote}
}

// finishWorker is Finish: the worker's setup ends, and it takes jobs from now on. Refused until its last check found it
// ready.
func (s *Server) finishWorker(w http.ResponseWriter, r *http.Request) {
	var req workerRequest
	if !decode(w, r, &req) {
		return
	}
	err := error(config.NotFound{Msg: "no worker " + req.Alias + " in the config"})
	if wk, ok := s.cfg.Worker(req.Alias); ok {
		var last *workers.Readiness
		if s.Workers != nil {
			if rd, ok := s.Workers.Last(req.Alias); ok {
				last = &rd
			}
		}
		if err = nil; wk.SettingUp && !s.setupOf(wk, last, false).Ready() {
			err = config.Conflict{Msg: "worker " + req.Alias + " isn't ready yet: finish the steps that need you first"}
		}
	}
	if err == nil {
		err = s.cfg.FinishWorker(req.Alias)
	}
	logAction("finish a worker's setup", err, "worker", req.Alias)
	if err != nil {
		configError(w, err)
		return
	}
	s.kick() // its slots are new to Auto
	writeJSON(w, http.StatusOK, map[string]any{"finished": req.Alias})
}

// unnumbered is wk with its two numbers left to the first check that reads its machine (workers.SetSuggested), and the
// least of each until then.
func unnumbered(wk config.Worker) config.Worker {
	wk.SessionsAtOnce, wk.ImplementersAtOnce, wk.SuggestNumbers = 1, 1, true
	return wk
}

// addWorker is Add: the worker goes in the config, being set up, and its readiness check runs at once.
func (s *Server) addWorker(w http.ResponseWriter, r *http.Request) {
	var req workerRequest
	if !decode(w, r, &req) {
		return
	}
	wk := req.worker()
	if req.SessionsAtOnce == nil && req.ImplementersAtOnce == nil {
		wk = unnumbered(wk)
	}
	wk.SettingUp = true
	err := s.cfg.AddWorker(wk)
	logAction("add worker", err, "worker", req.Alias)
	if err != nil {
		configError(w, err)
		return
	}
	rd := s.checkWorker(r.Context(), req.Alias)
	writeJSON(w, http.StatusOK, rd)
}

// checkWorkerReq is Check again, or the check before a worker is added.
func (s *Server) checkWorkerReq(w http.ResponseWriter, r *http.Request) {
	var req workerRequest
	if !decode(w, r, &req) {
		return
	}
	if err := config.CheckWorkerAlias(req.Alias); err != nil {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.checkWorker(r.Context(), req.Alias))
}

// checkWorker checks the worker now. One added with neither number gets those suggested for its machine.
func (s *Server) checkWorker(ctx context.Context, alias string) workers.Readiness {
	if s.Workers == nil {
		return workers.Readiness{Status: workers.Unreachable, Error: "no readiness check here"}
	}
	was, _ := s.cfg.Worker(alias) // before the check: another may be added under the alias during it
	rd := s.Workers.Test(ctx, alias)
	if _, ok := s.cfg.Worker(alias); !ok {
		s.Workers.Forget(alias) // a check before adding keeps nothing
	}
	if err := workers.SetSuggested(s.cfg, alias, was.Added, rd); err != nil {
		slog.Error("saving the numbers suggested for a worker", "worker", alias, "error", err.Error())
	}
	return rd
}

// editWorker is a worker's sessions at once, its implementers at once or both changed: one left out stays.
func (s *Server) editWorker(w http.ResponseWriter, r *http.Request) {
	var req workerRequest
	if !decode(w, r, &req) {
		return
	}
	err := s.cfg.SetWorkerNumbers(req.Alias, req.SessionsAtOnce, req.ImplementersAtOnce)
	logAction("change worker", err, "worker", req.Alias)
	if err != nil {
		configError(w, err)
		return
	}
	s.kick() // more sessions or implementers at once may free a slot
	writeJSON(w, http.StatusOK, req)
}

// dismissSuggestion hides the implementers at once suggested after a worker's jobs until either of its numbers changes.
func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Alias        string `json:"alias"`
		Implementers int    `json:"implementers"`
	}
	if !decode(w, r, &req) {
		return
	}
	wk, ok := s.cfg.Worker(req.Alias)
	if !ok {
		configError(w, config.NotFound{Msg: "no worker " + req.Alias + " in the config"})
		return
	}
	if s.Jobs != nil && s.Jobs.Store != nil {
		err := workers.DismissAfterJobs(s.Jobs.Store, wk, req.Implementers)
		logAction("dismiss a worker's suggested implementers", err, "worker", req.Alias, "implementers", req.Implementers)
		if err != nil {
			configError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dismissed": req.Alias})
}

// removeWorker takes a worker out, unless it still has jobs or open blank terminals. The records of its terminals
// closed while it couldn't be reached go with it (jobs.DropClosedTerminals).
func (s *Server) removeWorker(w http.ResponseWriter, r *http.Request) {
	var req workerRequest
	if !decode(w, r, &req) {
		return
	}
	wk, _ := s.cfg.Worker(req.Alias)
	if wk.Cloud != nil {
		// A cloud worker: refused as any worker is, its alias out, then deleted at Code Factory Cloud.
		err := s.removeCloudWorker(r.Context(), wk)
		logAction("remove worker", err, "worker", req.Alias)
		if err != nil {
			cloudRefusal(w, err)
			return
		}
	} else {
		err := s.takeOut(req.Alias)
		logAction("remove worker", err, "worker", req.Alias)
		if err != nil {
			configError(w, err)
			return
		}
	}
	// Before the wait for what runs there: another may be added under the alias meanwhile, and keeps what is its own.
	if s.Workers != nil {
		s.Workers.Forget(req.Alias)
	}
	if s.Jobs != nil && s.Jobs.Store != nil {
		s.Jobs.DropClosedTerminals(req.Alias)
	}
	s.forgetCloudWorker(req.Alias)
	s.EndOn(req.Alias)
	if _, back := s.cfg.Worker(req.Alias); wk.Address != nil && s.CloseWorker != nil && !back {
		// While its entry is still there, which says where its connection is (workers.SSH.Close). Once another was added under
		// the alias, that is the new one's: the old one's ends by itself, unused (ControlPersist).
		s.CloseWorker(context.WithoutCancel(r.Context()), req.Alias)
	}
	if wk.Cloud != nil || wk.Address != nil {
		if err := s.writeSSHConfig(); err != nil {
			slog.Error("removing a worker's alias from Code Factory's ssh config", "worker", req.Alias, "error", err.Error())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": req.Alias})
}

// takeOut takes a worker out of the config, unless it has jobs or open blank terminals. Nothing begins there from then on.
func (s *Server) takeOut(alias string) error {
	return s.Uses.Remove(func() error { return s.cfg.RemoveWorker(alias, s.inUse) })
}

// EndOn is for a worker that was removed, here or by the CLI: it forgets its figures and addresses, and what its jobs said
// of its memory, and then has everything Code Factory runs there end, all at once, and waits for that.
func (s *Server) EndOn(alias string) {
	s.forgetWorkerUse(alias)
	if s.Jobs != nil && s.Jobs.Store != nil {
		if err := s.Jobs.Store.DropWorkerMemory(func(a string) bool { return a == alias }); err != nil {
			slog.Error("forgetting a removed worker's memory use", "worker", alias, "error", err.Error())
		}
	}
	s.Uses.End(alias, s.Ends())
}

// setMachineSessions sets this machine's own sessions at once (0: no cap) and its implementers at once (0: the
// default), each when given: one left out keeps the one it has, so Settings sends only what was changed.
func (s *Server) setMachineSessions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionsAtOnce     *int `json:"sessionsAtOnce,omitempty"`
		ImplementersAtOnce *int `json:"implementersAtOnce,omitempty"`
	}
	if !decode(w, r, &req) {
		return
	}
	err := s.cfg.SetMachine(req.SessionsAtOnce, req.ImplementersAtOnce)
	logAction("set the Mac's sessions at once", err, "sessionsAtOnce", given(req.SessionsAtOnce),
		"implementersAtOnce", given(req.ImplementersAtOnce))
	if err != nil {
		configError(w, err)
		return
	}
	s.kick() // more sessions or implementers at once may free a slot
	writeJSON(w, http.StatusOK, req)
}

// kick asks Auto for a pass now, after a change to the machines' slots, rather than at the next refresh.
func (s *Server) kick() {
	if s.Sched != nil {
		s.Sched.Kick()
	}
}

// given is an optional number as the log shows it: the number, or "kept" when left out.
func given(n *int) any {
	if n == nil {
		return "kept"
	}
	return *n
}
