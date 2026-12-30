package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Cloud workers (ADR 0013): Add cloud worker in Settings › Workers asks Code Factory Cloud for a worker, sending
// the public half of code-factory's cloud-worker key, saves it as a cloud worker with its control plane ID, writes its
// Host entry in code-factory's own ssh config, then runs the usual readiness check: its card shows Creating, then
// Checking, then its readiness. Remove deletes it at Code Factory Cloud, then its alias. Both are the Mac's only.

// cloudWorkerPoll is how often a cloud worker being made is asked after; cloudWorkerWait is how long it may take.
const (
	cloudWorkerPoll = time.Second
	cloudWorkerWait = 15 * time.Minute
)

// cloudWorkerState is a cloud worker's card while it is made and checked: creating, checking, or failed with Error.
type cloudWorkerState struct {
	State string
	Error string
	// Hold keeps the worker unconnected to: its host, or the host keys it must have, aren't known or saved yet.
	Hold bool
}

// HoldsWorker is whether alias is a worker not to be connected to yet: one whose Host entry isn't written yet
// (connectWorker), or a cloud worker still being made, as saved (config.CloudWorker.Creating) or as its card's state has
// it (cloudWorkerState.Hold): a connection made before its host keys are known would take any
// host's key, and stay open for later commands to share.
func (s *Server) HoldsWorker(alias string) bool {
	s.cloudMu.Lock()
	unwritten := s.unwritten[alias] > 0
	s.cloudMu.Unlock()
	if unwritten {
		return true
	}
	wk, ok := s.cfg.Worker(alias)
	if !ok || wk.Cloud == nil {
		return false
	}
	st, _ := s.cloudWorkerState(alias)
	return wk.Cloud.Creating || st.Hold
}

func (s *Server) cloudWorkerState(alias string) (cloudWorkerState, bool) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	st, ok := s.cloudWorkers[alias]
	return st, ok
}

func (s *Server) setCloudWorker(alias string, st cloudWorkerState) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.cloudWorkers == nil {
		s.cloudWorkers = map[string]cloudWorkerState{}
	}
	s.cloudWorkers[alias] = st
}

func (s *Server) forgetCloudWorker(alias string) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	delete(s.cloudWorkers, alias)
}

// cloudWorkersAllowed is what the account allows for cloud workers, read from Code Factory Cloud while this Mac is
// signed in; nil when it isn't, or has no Code Factory Cloud here (cloudClient).
func (s *Server) cloudWorkersAllowed(ctx context.Context) *CloudWorkers {
	c := s.cloudClient()
	if c == nil || !c.SignedIn() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	a, err := s.cloudAccount(ctx)
	switch {
	case cloud.Is(err, cloud.CodeSignedOut):
		return nil
	case err != nil:
		return &CloudWorkers{Error: err.Error()}
	}
	return &CloudWorkers{Included: a.Workers, Limit: a.WorkerLimit}
}

// writeSSHConfig writes Code Factory's ssh config from the config as it is now. One at a time: a slower write, from an older
// read, would otherwise take out the entry and host key of a worker added meanwhile.
func (s *Server) writeSSHConfig() error {
	if s.WriteSSHConfig == nil {
		return errors.New("no ssh config of Code Factory's own here")
	}
	s.sshConfigMu.Lock()
	defer s.sshConfigMu.Unlock()
	return s.WriteSSHConfig()
}

// cloudRefusal answers err from Code Factory Cloud: its refusals (signed out, workers not included, the worker limit
// or the spend cap reached) a Conflict with its sentence, anything else a Bad Gateway.
func cloudRefusal(w http.ResponseWriter, err error) {
	var ce *cloud.Error
	switch {
	case errors.As(err, &ce) && (ce.Code == cloud.CodeSignedOut || ce.Code == cloud.CodeWorkersNotIncluded ||
		ce.Code == cloud.CodeWorkerLimit || ce.Code == cloud.CodeSpendCap):
		httpError(w, http.StatusConflict, ce.Message)
	case errors.As(err, new(config.Conflict)), errors.As(err, new(config.NotFound)), errors.As(err, new(config.Invalid)):
		configError(w, err)
	default:
		httpError(w, http.StatusBadGateway, err.Error())
	}
}

type cloudWorkerRequest struct {
	Name string `json:"name"`
	// SessionsAtOnce is its sessions at once; 0: both its numbers are those suggested for its machine once checked.
	SessionsAtOnce int `json:"sessionsAtOnce,omitempty"`
}

// addCloudWorker is Add cloud worker: made at Code Factory Cloud, saved, its alias written, then checked in the
// background while its card shows Creating and Checking.
func (s *Server) addCloudWorker(w http.ResponseWriter, r *http.Request, c *cloud.Client) {
	var req cloudWorkerRequest
	if !decode(w, r, &req) {
		return
	}
	if err := config.CheckCloudWorkerName(req.Name); err != nil {
		configError(w, err)
		return
	}
	if req.SessionsAtOnce < 0 {
		configError(w, config.Invalid{Msg: "sessions at once can't be negative"})
		return
	}
	if _, ok := s.cfg.Worker(req.Name); ok {
		configError(w, config.Conflict{Msg: "there is already a worker " + req.Name})
		return
	}
	if s.WriteSSHConfig == nil {
		httpError(w, http.StatusNotFound, "no cloud workers here")
		return
	}
	// Not made, as it is paid for and this Mac could never reach it. A refusal of the certificate is left to Code Factory
	// Cloud's own answer: what CloudSSHWhy says of that may be out of date.
	if s.CloudSSHWhy != nil && s.CloudSSHWhy(r.Context(), false) == workers.WhyOldSSH {
		httpError(w, http.StatusConflict, workers.WhyOldSSH)
		return
	}
	pub, err := workers.CloudKey(s.CloudDir)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "making the cloud-worker key: "+err.Error())
		return
	}
	// Not the request's context: once Code Factory Cloud has made the worker, the answer is saved here (or the worker
	// deleted there) even if the request goes meanwhile, so no worker is left that the operator pays for and the Mac
	// doesn't know.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	cw, err := c.CreateWorker(ctx, req.Name, pub)
	logAction("add cloud worker", err, "worker", req.Name)
	if err != nil {
		cloudRefusal(w, err)
		return
	}
	wk := config.Worker{Alias: req.Name, SessionsAtOnce: req.SessionsAtOnce, SettingUp: true,
		Cloud: &config.CloudWorker{ID: cw.ID, Host: cw.Host, User: cw.User, Port: cw.Port, HostKeys: cw.HostKeys,
			Creating: cw.State != cloud.WorkerReady}}
	if req.SessionsAtOnce == 0 {
		wk = unnumbered(wk)
	}
	if err := s.cfg.AddWorker(wk); err != nil {
		// Not kept here, so not kept there either: the operator would pay for a worker the Mac doesn't know.
		if derr := c.DeleteWorker(context.WithoutCancel(ctx), cw.ID); derr != nil {
			slog.Error("deleting a cloud worker the config refused", "worker", req.Name, "error", derr.Error())
		}
		configError(w, err)
		return
	}
	st := cloudWorkerState{State: "checking"}
	if cw.State != cloud.WorkerReady {
		st.State, st.Hold = "creating", true
	}
	s.setCloudWorker(req.Name, st)
	if err := s.writeSSHConfig(); err != nil {
		// Held: without its entry, the alias is whatever the operator's own ssh config makes of it.
		s.setCloudWorker(req.Name, cloudWorkerState{State: "failed", Error: "writing its alias in Code Factory's ssh config: " + err.Error(), Hold: true})
	} else {
		go s.finishCloudWorker(c, req.Name, cw)
	}
	v := WorkerView{Alias: wk.Alias, SessionsAtOnce: wk.SessionsAtOnce, ImplementersAtOnce: wk.Implementers(), Jobs: []string{},
		Cloud: true, SettingUp: true}
	v.State, v.Error = s.cloudState(req.Name)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) cloudState(alias string) (string, string) {
	st, _ := s.cloudWorkerState(alias)
	return st.State, st.Error
}

// ResumeCloudWorkers takes up, at the start, the wait for each cloud worker still being made when Code Factory last
// quit, and holds it until then. Call it before anything connects to workers.
func (s *Server) ResumeCloudWorkers() {
	c := s.cloudClient()
	for _, wk := range s.cfg.WorkerList() {
		if wk.Cloud == nil || !wk.Cloud.Creating {
			continue
		}
		if c == nil {
			s.setCloudWorker(wk.Alias, cloudWorkerState{State: "failed", Error: "no Code Factory Cloud here to finish making it at.", Hold: true})
			continue
		}
		s.setCloudWorker(wk.Alias, cloudWorkerState{State: "creating", Hold: true})
		go s.finishCloudWorker(c, wk.Alias, cloud.Worker{ID: wk.Cloud.ID, State: cloud.WorkerCreating})
	}
}

// finishCloudWorker waits for Code Factory Cloud to have the worker ready, then runs its readiness check. A worker
// removed meanwhile is left alone, as is another added since under the same alias: only the worker with this ID is this wait's.
func (s *Server) finishCloudWorker(c *cloud.Client, alias string, cw cloud.Worker) {
	ctx, cancel := context.WithTimeout(context.Background(), cloudWorkerWait)
	defer cancel()
	mine := func() bool {
		wk, ok := s.cfg.Worker(alias)
		_, tracked := s.cloudWorkerState(alias)
		return ok && tracked && wk.Cloud != nil && wk.Cloud.ID == cw.ID
	}
	set := func(st cloudWorkerState) {
		if mine() {
			s.setCloudWorker(alias, st)
		}
	}
	for cw.State != cloud.WorkerReady {
		if cw.State == cloud.WorkerFailed {
			set(cloudWorkerState{State: "failed", Error: "Code Factory Cloud couldn't make it: remove it and add it again.", Hold: true})
			return
		}
		select {
		case <-ctx.Done():
			set(cloudWorkerState{State: "failed", Error: "Code Factory Cloud didn't have it ready in time: remove it and add it again.", Hold: true})
			return
		case <-time.After(cloudWorkerPoll):
		}
		if !mine() {
			return // removed
		}
		next, err := c.Worker(ctx, cw.ID)
		if err != nil {
			if cloud.Is(err, cloud.CodeNotFound) {
				set(cloudWorkerState{State: "failed", Error: "Code Factory Cloud no longer has it: remove it.", Hold: true})
				return
			}
			if errors.Is(err, cloud.ErrHostKey) {
				set(cloudWorkerState{State: "failed", Error: err.Error() + ": remove it and add it again.", Hold: true})
				return
			}
			continue // a blip: ask again
		}
		cw = next
	}
	if !mine() {
		return
	}
	if wk, ok := s.cfg.Worker(alias); ok && wk.Cloud != nil &&
		(wk.Cloud.Creating || wk.Cloud.Host != cw.Host || wk.Cloud.User != cw.User || wk.Cloud.Port != cw.Port ||
			(len(cw.HostKeys) > 0 && !slices.Equal(wk.Cloud.HostKeys, cw.HostKeys))) {
		keys := cw.HostKeys
		if len(keys) == 0 {
			keys = wk.Cloud.HostKeys // named before: its host stays checked
		}
		err := s.cfg.SetCloudWorker(alias, config.CloudWorker{ID: cw.ID, Host: cw.Host, User: cw.User, Port: cw.Port, HostKeys: keys})
		if err == nil {
			err = s.writeSSHConfig()
		}
		if err != nil {
			// Not connected to as it was first answered: that may be another host, or this one with its key unchecked.
			set(cloudWorkerState{State: "failed", Error: "saving how it is reached: " + err.Error(), Hold: true})
			return
		}
		// A connection opened before was made without these keys: nothing shares it now, as the entry with them has its own
		// (workers.SSH).
	}
	set(cloudWorkerState{State: "checking"})
	s.checkWorker(ctx, alias)
	if !mine() {
		return
	}
	s.forgetCloudWorker(alias)
	s.kick()
}

// removeCloudWorker takes wk out of the config, refused as any worker is while it has jobs or terminals, then deletes
// it at Code Factory Cloud. The config goes first, in the same step as that refusal, so no job can start on it while
// it is deleted there; a delete that fails puts it back.
func (s *Server) removeCloudWorker(ctx context.Context, wk config.Worker) error {
	c := s.cloudClient()
	if c == nil {
		return errors.New("no Code Factory Cloud here to delete it at")
	}
	// Read again: its wait may have saved its host keys since, and a failed delete puts back what is read here.
	if now, ok := s.cfg.Worker(wk.Alias); ok && now.Cloud != nil && now.Cloud.ID == wk.Cloud.ID {
		wk = now
	}
	if s.Jobs != nil {
		defer s.Jobs.KeepLeft(wk.Alias)() // until it is deleted there, or back in the config
	}
	if err := s.takeOut(wk.Alias); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := c.DeleteWorker(ctx, wk.Cloud.ID); err != nil {
		// Its entry may have gone from the ssh config, had another worker been added or removed meanwhile.
		s.holdUnwritten(wk.Alias, true)
		defer s.holdUnwritten(wk.Alias, false)
		if wk.Added == "" {
			// Added before that was kept. AddWorker would take it as added now, after what is still to end there, which would
			// be forgotten as a removed worker's (window.Windows.Forget).
			wk.Added = time.Time{}.Format(time.RFC3339Nano)
		}
		if aerr := s.cfg.AddWorker(wk); aerr != nil {
			slog.Error("putting back a cloud worker Code Factory Cloud didn't delete", "worker", wk.Alias, "error", aerr.Error())
		} else if st, ok := s.cloudWorkerState(wk.Alias); ok && st.State != "failed" {
			// Its wait (finishCloudWorker) may have found it gone meanwhile and ended: its card says so rather than
			// staying Creating or Checking. A wait still going sets it again.
			s.setCloudWorker(wk.Alias, cloudWorkerState{State: "failed", Error: "Code Factory Cloud couldn't delete it: remove it again.", Hold: st.Hold})
		}
		if werr := s.writeSSHConfig(); werr != nil {
			s.setCloudWorker(wk.Alias, cloudWorkerState{State: "failed", Error: "writing its alias in Code Factory's ssh config: " + werr.Error(), Hold: true})
		}
		return err
	}
	return nil
}
