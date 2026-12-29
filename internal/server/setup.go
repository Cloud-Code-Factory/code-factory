package server

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"sync"
)

// Config statuses: a config file loaded, none there (the setup wizard), or one that failed to load.
const (
	ConfigLoaded  = "loaded"
	ConfigMissing = "missing"
	ConfigInvalid = "invalid"
)

// ConfigStatus is the config status now.
func (s *Server) ConfigStatus() ConfigStatus {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	return s.status
}

// SetConfigStatus sets the config status the server starts with (New's is loaded).
func (s *Server) SetConfigStatus(cs ConfigStatus) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	s.status = cs
}

// configured wraps a route that needs a loaded config: without one it answers 409, not configured.
func (s *Server) configured(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.ConfigStatus().Status != ConfigLoaded {
			httpError(w, http.StatusConflict, "Code Factory is not configured yet: finish setup first")
			return
		}
		h(w, r)
	}
}

// OpenAtLogin is Open at login as Finish setup sets it: Set registers (on) or unregisters Code Factory.app as a
// macOS login item, and Asked records in the state file that you were asked, so the menu bar doesn't ask again.
type OpenAtLogin struct {
	Set   func(on bool) error
	Asked func() error
}

// offersOpenAtLogin is whether the wizard offers Open at login: inside the app, on this machine's console only.
func (s *Server) offersOpenAtLogin(r *http.Request) bool {
	return s.OpenAtLogin != nil && remoteRequest(r) == nil
}

// setOpenAtLogin is Finish setup's Open at login: the login item as the box says, and the ask recorded. Its
// failure doesn't block Finish setup: it is logged, and returned ("" when none) for the answer to carry it to the page.
func (s *Server) setOpenAtLogin(r *http.Request, on *bool) string {
	if on == nil || !s.offersOpenAtLogin(r) {
		return ""
	}
	err := s.OpenAtLogin.Set(*on)
	logAction("open at login", err, "on", *on)
	if aerr := s.OpenAtLogin.Asked(); aerr != nil {
		slog.Error("open at login: recording the ask", "error", aerr.Error())
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// setupDefaultAccount is the setup wizard's look at the default account (GET /api/setup/default-account): claude
// auth status run once with CLAUDE_CONFIG_DIR unset, so the wizard can say whether claude's own login is signed in
// before anything else is added. Only the wizard asks, so nothing is checked with no config until the page opens it.
func (s *Server) setupDefaultAccount(w http.ResponseWriter, r *http.Request) {
	if s.Accounts == nil {
		writeJSON(w, http.StatusOK, Account{Usage: []UsageWindow{}, NoCap: true})
		return
	}
	s.Accounts.Check(r.Context())
	writeJSON(w, http.StatusOK, s.accountsView()[0])
}

// setupClaudeFolders is the look for Claude config folders (GET /api/setup/claude-folders) by the setup wizard and by
// Settings' Add account: the .claude* folders in the home folder that claude has used as CLAUDE_CONFIG_DIR and that no
// account in the config uses, each with a suggested account name, for them to offer. It reads the home folder only,
// writes nothing and needs no config.
func (s *Server) setupClaudeFolders(w http.ResponseWriter, r *http.Request) {
	home, err := os.UserHomeDir()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	found, err := s.cfg.UnusedClaudeFolders(home)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, found)
}

var setupMu sync.Mutex // one Finish at a time

// finishSetup writes the first config: the wizard's accounts, repo and numbers for the Mac, added through one checked config update that
// creates the config file. 409 once a config is loaded, or while the config file is invalid unless the request says
// start fresh (it then replaces the file); 400 for a repo, account or field the checks refuse (an account name's
// pattern, default reserved, the default account's folder, two of one name) and 502 when GitHub couldn't be asked about a repo's name, with no file written. 409 too, with nothing written, for a config
// file that appeared since (with none there) or that loads now (start fresh): Reload loads it. On success the config
// status is loaded and OnLoad starts what waited for it.
func (s *Server) finishSetup(w http.ResponseWriter, r *http.Request) {
	var req Setup
	if !decode(w, r, &req) {
		return
	}
	setupMu.Lock()
	defer setupMu.Unlock()
	startFresh := req.StartFresh != nil && *req.StartFresh
	switch cs := s.ConfigStatus(); {
	case cs.Status == ConfigInvalid && !startFresh:
		httpError(w, http.StatusConflict, "the config file failed to load: fix it and reload, or start fresh to replace it")
		return
	case cs.Status != ConfigMissing && cs.Status != ConfigInvalid:
		httpError(w, http.StatusConflict, "Code Factory already has a config: setup is only for a first one")
		return
	}
	// A config file made or fixed by hand since code-factory last read it is never replaced: reload it instead.
	file := fileNone
	if s.ConfigStatus().Status == ConfigInvalid {
		file = fileInvalid
	}
	name, err := s.addRepoToConfig(r.Context(), req.Repo, req.Accounts, macNumbers{req.SessionsAtOnce, req.ImplementersAtOnce}, file)
	logAction("finish setup", err, "repo", name, "folder", req.Repo.folder(), "accounts", len(req.Accounts),
		"startFresh", startFresh, "sessionsAtOnce", given(req.SessionsAtOnce), "implementersAtOnce", given(req.ImplementersAtOnce))
	if err != nil {
		configError(w, err)
		return
	}
	if s.OnLoad != nil {
		s.OnLoad() // the restart check first, before anything can start a job
	}
	s.SetConfigStatus(ConfigStatus{Status: ConfigLoaded})
	s.afterAdd(w, r, name, s.setOpenAtLogin(r, req.OpenAtLogin))
}

// reloadConfig is the setup screen's Reload: POST /api/config/reload reads the config file again and answers with the
// new config status. A file that now loads makes it loaded, and OnLoad starts what waited for it; one still failing
// is invalid with the new error; none there is missing. 409 once a config is loaded. The file is never written.
func (s *Server) reloadConfig(w http.ResponseWriter, r *http.Request) {
	setupMu.Lock()
	defer setupMu.Unlock()
	if s.ConfigStatus().Status == ConfigLoaded {
		httpError(w, http.StatusConflict, "Code Factory already has a config loaded")
		return
	}
	var cs ConfigStatus
	switch err := s.cfg.Reload(); {
	case err == nil:
		if s.OnLoad != nil {
			s.OnLoad() // the restart check first, before anything can start a job
		}
		cs = ConfigStatus{Status: ConfigLoaded}
	case errors.Is(err, fs.ErrNotExist):
		cs = ConfigStatus{Status: ConfigMissing}
	default:
		cs = ConfigStatus{Status: ConfigInvalid, Error: err.Error(), Path: s.cfg.Path()}
	}
	s.SetConfigStatus(cs)
	logAction("reload config", nil, "status", cs.Status)
	writeJSON(w, http.StatusOK, cs)
}
