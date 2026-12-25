package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Add a machine by its address (ADR 0007): its host key is read and shown, and once the operator confirms it, a first
// connection with their own key, held to that host key, makes it a worker. The Mac's only, as every change to workers.

// connectRequest is a machine to add: its name, address, user and port (0: 22), and the host key the operator
// confirmed; "" reads it.
type connectRequest struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	User    string `json:"user"`
	Port    int    `json:"port,omitempty"`
	HostKey string `json:"hostKey,omitempty"`
}

func (s *Server) connectWorker(w http.ResponseWriter, r *http.Request) {
	var req connectRequest
	if !decode(w, r, &req) {
		return
	}
	if s.Connect == nil || s.WriteSSHConfig == nil {
		httpError(w, http.StatusNotFound, "no machine can be added by its address here")
		return
	}
	a := config.WorkerAddress{Host: req.Address, User: req.User, Port: req.Port}
	err := config.CheckWorkerName(req.Name)
	if err == nil {
		err = a.CheckTarget()
	}
	if err == nil && req.HostKey != "" {
		if a.HostKey, err = config.HostKey(req.HostKey); err != nil {
			err = config.Invalid{Msg: err.Error()}
		}
	}
	if _, ok := s.cfg.Worker(req.Name); ok && err == nil {
		err = config.Conflict{Msg: "there is already a worker " + req.Name}
	}
	if err != nil {
		configError(w, err)
		return
	}
	if s.SSHAliases != nil && slices.Contains(s.SSHAliases(), req.Name) {
		writeJSON(w, http.StatusOK, WorkerConnect{Outcome: "alias",
			Text: req.Name + " is already a Host in your ~/.ssh/config. Use that alias, or give this machine another name."})
		return
	}
	if a.HostKey == "" {
		key, fingerprint, err := workers.ReadHostKey(r.Context(), a)
		if err != nil {
			connectRefusal(w, err)
			return
		}
		writeJSON(w, http.StatusOK, WorkerConnect{Outcome: "confirm", HostKey: key, KeyType: keyType(key), Fingerprint: fingerprint})
		return
	}
	found, err := s.Connect.Try(r.Context(), req.Name, a)
	if err == nil {
		err = s.addAddressed(r.Context(), config.Worker{Alias: req.Name, SessionsAtOnce: found.SuggestedSessions(), Address: &a, SettingUp: true})
	}
	logAction("add worker by its address", err, "worker", req.Name)
	if err != nil {
		connectRefusal(w, err)
		return
	}
	check := s.checkWorker(r.Context(), req.Name)
	writeJSON(w, http.StatusOK, WorkerConnect{Outcome: "connected", Check: &check})
}

// connectRefusal answers err: a ConnectError as its outcome, anything else as the config's errors are.
func connectRefusal(w http.ResponseWriter, err error) {
	var ce workers.ConnectError
	if !errors.As(err, &ce) {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, WorkerConnect{Outcome: string(ce.Problem), Text: ce.Msg, Commands: ce.Commands})
}

// keyType is the type of the host key as ssh-keygen -l names it: ED25519, ECDSA or RSA.
func keyType(key string) string {
	kind, _, _ := strings.Cut(key, " ")
	switch {
	case strings.HasPrefix(kind, "ecdsa-"):
		return "ECDSA"
	case kind == "ssh-rsa":
		return "RSA"
	}
	return strings.ToUpper(strings.TrimPrefix(kind, "ssh-"))
}

// addAddressed saves wk, added by its address, and writes its Host entry. Nothing connects to it in between: without the
// entry, ssh would take its name for a host of the operator's network and check no host key. When the entry can't be
// written, the worker isn't kept.
func (s *Server) addAddressed(ctx context.Context, wk config.Worker) error {
	s.holdUnwritten(wk.Alias, true)
	defer s.holdUnwritten(wk.Alias, false)
	if err := s.cfg.AddWorker(wk); err != nil {
		return err
	}
	if err := s.writeSSHConfig(); err != nil {
		if rerr := s.cfg.RemoveWorker(wk.Alias, nil); rerr != nil {
			slog.Error("removing a worker whose ssh config entry couldn't be written", "worker", wk.Alias, "error", rerr.Error())
		}
		return err
	}
	// A connection already open to that address, by an alias of the operator's, wasn't held to this host key, and ssh would
	// share it with this worker.
	if s.CloseWorker != nil {
		s.CloseWorker(context.WithoutCancel(ctx), wk.Alias) // even when the page has gone
	}
	if err := s.Connect.Done(wk.Alias); err != nil {
		slog.Error("removing what adding a worker left", "worker", wk.Alias, "error", err.Error())
	}
	return nil
}

// holdUnwritten holds the worker (HoldsWorker), or ends one hold: two adds at once under one name each have their own, so the
// one refused doesn't end the other's.
func (s *Server) holdUnwritten(alias string, hold bool) {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.unwritten == nil {
		s.unwritten = map[string]int{}
	}
	if hold {
		s.unwritten[alias]++
	} else if s.unwritten[alias]--; s.unwritten[alias] <= 0 {
		delete(s.unwritten, alias)
	}
}
