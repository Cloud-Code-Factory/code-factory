package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/picker"
)

// chooseFolder shows the folder picker on this Mac: POST /api/choose-folder {start, kind}, the field's folder to open
// at and which field it is, "repo" (a repo's Folder; the default) or "config" (an account's Config folder). Either
// picker opens at start (a leading ~ the home folder) when it exists, otherwise a repo's at macOS's default and a
// config folder's at the home folder. The answer is {folder}, or {cancelled: true} on Cancel. One
// picker at a time, of either kind: a second request while one is open is 409.
func (s *Server) chooseFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Start string      `json:"start"`
		Kind  picker.Kind `json:"kind"`
	}
	if !decode(w, r, &req) {
		return
	}
	switch req.Kind {
	case "":
		req.Kind = picker.Repo
	case picker.Repo, picker.Config:
	default:
		httpError(w, http.StatusBadRequest, "no folder picker of kind "+string(req.Kind))
		return
	}
	if s.Chooser == nil {
		httpError(w, http.StatusNotFound, "this server can't show a folder picker")
		return
	}
	if !s.choosing.TryLock() {
		httpError(w, http.StatusConflict, "a folder picker is already open")
		return
	}
	defer s.choosing.Unlock()
	start := startFolder(req.Kind, req.Start)
	folder, err := s.Chooser.ChooseFolder(r.Context(), req.Kind, start)
	switch {
	case errors.Is(err, picker.Cancelled):
		writeJSON(w, http.StatusOK, map[string]bool{"cancelled": true})
	case err != nil:
		httpError(w, http.StatusInternalServerError, "the folder picker failed: "+err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]string{"folder": folder})
	}
}

// startFolder is where the picker of kind opens, given the field's folder (a leading ~ the home folder): the folder
// when it exists, otherwise macOS's default ("") for a repo and the home folder for a config folder.
func startFolder(kind picker.Kind, typed string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	if home != "" && (typed == "~" || strings.HasPrefix(typed, "~/")) {
		typed = filepath.Join(home, typed[1:])
	}
	if fi, err := os.Stat(typed); typed != "" && err == nil && fi.IsDir() {
		return typed
	}
	if kind == picker.Config {
		return home
	}
	return ""
}
