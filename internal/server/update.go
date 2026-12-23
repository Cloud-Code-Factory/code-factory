package server

import (
	"errors"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/update"
)

// versionInfo is the update check for r: a remote device sees the banner and the command, never the Update button
// (an upgrade restarts code-factory, so it's this machine's), and that an upgrade runs or failed, never its output.
func (s *Server) versionInfo(r *http.Request) VersionInfo {
	st := update.Status{Current: s.Version}
	if s.Updates != nil {
		st = s.Updates.Last()
	}
	v := VersionInfo{Current: st.Current, Latest: st.Latest, URL: st.URL, Newer: st.Newer,
		Updatable: s.updatable() && remoteRequest(r) == nil, Command: update.UpgradeCommand, Upgrade: update.Upgrade{State: update.Idle}}
	if s.Upgrader != nil {
		v.Upgrade = s.Upgrader.State()
	}
	if remoteRequest(r) != nil {
		v.Upgrade.Output = "" // it names folders on the Mac
	}
	return v
}

func (s *Server) updatable() bool { return s.Updatable && s.Upgrader != nil }

func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.versionInfo(r))
}

// checkVersion checks for a newer release now, as the menu bar's Check for updates… does (another code-factory's
// menu asks this one): the answer is GET /api/version's after the check, or 502 with why it failed (offline, gh not
// signed in), the last good check standing.
func (s *Server) checkVersion(w http.ResponseWriter, r *http.Request) {
	if s.Updates != nil {
		if _, err := s.Updates.Check(r.Context()); err != nil {
			httpError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, s.versionInfo(r))
}

// upgrade is the Update button: brew upgrade --cask code-factory in the background (GET /api/version follows it),
// then a restart on the same address. Only a cask install, and only from this machine.
func (s *Server) upgrade(w http.ResponseWriter, r *http.Request) {
	if !s.updatable() {
		httpError(w, http.StatusConflict, "Code Factory wasn't installed with brew's cask: upgrade it with "+update.UpgradeCommand+" where you installed it from")
		return
	}
	err := s.Upgrader.Start()
	logAction("upgrade", err)
	if errors.Is(err, update.ErrRunning) {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.versionInfo(r))
}
