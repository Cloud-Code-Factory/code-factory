package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Sign in (internal/login): `claude auth login` for an account's config folder, run here with no window, its link and
// its outcome shown in the page. The calls take a config folder, not an account name, and need no loaded config: the
// setup wizard signs accounts in before there is one. "" (or ~/.claude) is the default account.
//
//	POST /api/login {configDir}              starts a login, or rejoins the one running for that folder
//	GET  /api/login?configDir=               the login for that folder: its phase, link and error
//	POST /api/login/code {configDir, code}   types a code claude.ai showed into it
//	POST /api/login/cancel {configDir}       kills it (or forgets one that ended)
//
// Each answers {login}. A remote device reaches them only with the live terminal allowed (RemoteGuard, ADR 0009), and
// then signs in only the folders of the config's accounts: before a config is loaded, none. This machine signs in any
// folder, as its setup wizard does before there is a config.
//
// With a worker (a worker field, or ?worker= on GET), the login runs on that worker over its ssh connection,
// for an account's config folder there as its readiness check names it (~/.claude the default account): only the
// folder of an account of the repos that may run on workers, on a worker in the config, from this machine or a remote device alike.

type loginRequest struct {
	Worker    string `json:"worker,omitempty"`
	ConfigDir string `json:"configDir"`
	Code      string `json:"code,omitempty"`
}

// loginTarget is the login a call names, or false once it has answered.
func (s *Server) loginTarget(w http.ResponseWriter, r *http.Request, worker, dir string) (login.Target, bool) {
	if worker == "" {
		folder, ok := s.loginFolder(w, r, dir)
		return login.Target{ConfigDir: folder}, ok
	}
	if s.Logins == nil {
		httpError(w, http.StatusServiceUnavailable, "this server signs nothing in")
		return login.Target{}, false
	}
	if s.ConfigStatus().Status != ConfigLoaded {
		httpError(w, http.StatusConflict, "no config is loaded: there are no workers")
		return login.Target{}, false
	}
	if _, ok := s.cfg.Worker(worker); !ok {
		httpError(w, http.StatusNotFound, "there is no worker "+worker)
		return login.Target{}, false
	}
	folder, ok := s.workerAccount(dir)
	if !ok {
		httpError(w, http.StatusForbidden, "no account of a repo that may run on workers has that config folder on "+worker)
		return login.Target{}, false
	}
	return login.Target{Worker: worker, ConfigDir: folder}, true
}

// workerAccount is dir as workerFolder has it, and whether it is the folder of an account of a repo that may run on
// workers.
func (s *Server) workerAccount(dir string) (string, bool) {
	folder := workerFolder(dir)
	return folder, slices.ContainsFunc(workers.AccountsOf(s.cfg), func(a workers.Account) bool { return workerFolder(a.Dir) == folder })
}

// workerFolder is an account's config folder on a worker as a login there is keyed: "" for the default account (its
// ~/.claude, as the readiness check names it).
func workerFolder(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "~/.claude" || dir == "~/.claude/" {
		return ""
	}
	return dir
}

// loginFolder is the folder a login call names, or false once it has answered 400, 403 or 503.
func (s *Server) loginFolder(w http.ResponseWriter, r *http.Request, dir string) (string, bool) {
	if s.Logins == nil {
		httpError(w, http.StatusServiceUnavailable, "this server signs nothing in")
		return "", false
	}
	folder, err := config.LoginFolder(dir)
	if err != nil {
		configError(w, err)
		return "", false
	}
	// This machine's setup wizard signs in accounts it hasn't saved yet; a remote device only the config's.
	if remoteRequest(r) != nil && !s.configuredFolder(folder) {
		httpError(w, http.StatusForbidden, "a remote device signs in only the config's accounts")
		return "", false
	}
	return folder, true
}

func (s *Server) startLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decode(w, r, &req) {
		return
	}
	folder, ok := s.loginTarget(w, r, req.Worker, req.ConfigDir)
	if !ok {
		return
	}
	st, err := s.Logins.StartAt(folder)
	logAction("sign in", err, "worker", folder.Worker, "configDir", folder.ConfigDir)
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, login.ErrClosed) || errors.Is(err, login.ErrNoWorkers) {
			code = http.StatusServiceUnavailable
		}
		httpError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"login": st})
}

func (s *Server) loginState(w http.ResponseWriter, r *http.Request) {
	folder, ok := s.loginTarget(w, r, r.URL.Query().Get("worker"), r.URL.Query().Get("configDir"))
	if !ok {
		return
	}
	st, _ := s.Logins.StateAt(folder)
	writeJSON(w, http.StatusOK, map[string]any{"login": st})
}

func (s *Server) loginCode(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decode(w, r, &req) {
		return
	}
	folder, ok := s.loginTarget(w, r, req.Worker, req.ConfigDir)
	if !ok {
		return
	}
	err := s.Logins.CodeAt(folder, req.Code)
	logAction("sign-in code", err, "worker", folder.Worker, "configDir", folder.ConfigDir)
	switch {
	case errors.Is(err, login.ErrNotWaiting):
		httpError(w, http.StatusConflict, err.Error())
	case err != nil:
		httpError(w, http.StatusBadRequest, err.Error())
	default:
		st, _ := s.Logins.StateAt(folder)
		writeJSON(w, http.StatusOK, map[string]any{"login": st})
	}
}

func (s *Server) cancelLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decode(w, r, &req) {
		return
	}
	folder, ok := s.loginTarget(w, r, req.Worker, req.ConfigDir)
	if !ok {
		return
	}
	st := s.Logins.CancelAt(folder)
	logAction("cancel sign in", nil, "worker", folder.Worker, "configDir", folder.ConfigDir)
	writeJSON(w, http.StatusOK, map[string]any{"login": st})
}

// configuredFolder is whether folder (as config.LoginFolder gives it) is a loaded config's account's: "" the default
// account. With no config loaded, none is.
func (s *Server) configuredFolder(folder string) bool {
	if s.ConfigStatus().Status != ConfigLoaded {
		return false
	}
	return folder == "" || slices.ContainsFunc(s.cfg.AccountList(), func(a config.Account) bool {
		return a.ConfigDir != "" && filepath.Clean(a.ConfigDir) == folder
	})
}
