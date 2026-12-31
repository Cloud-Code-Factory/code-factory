package server

import (
	"cmp"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Light or dark: one choice for every wall display, wherever it is opened. Each gets it with its next summary.

// matchDevice is the theme of wall displays that are light or dark as their devices are, which the config has as "".
const matchDevice = "device"

// displayTheme is the wall displays' theme as the summary and the Mac's console have it, matchDevice included.
func (s *Server) displayTheme() string { return cmp.Or(s.cfg.DisplayTheme(), matchDevice) }

// setDisplayTheme is POST /api/display-theme on this machine's console. It applies at once, as night hours do, and runs
// nothing on any worker.
func (s *Server) setDisplayTheme(w http.ResponseWriter, r *http.Request) {
	var req DisplayThemeEdit
	if !decode(w, r, &req) {
		return
	}
	theme := req.Theme
	switch theme {
	case matchDevice:
		theme = ""
	case config.ThemeLight, config.ThemeDark:
	default:
		configError(w, config.Invalid{Msg: "choose " + matchDevice + ", " + config.ThemeLight + " or " + config.ThemeDark})
		return
	}
	err := s.cfg.SetDisplayTheme(theme)
	logAction("set the wall displays' theme", err, "theme", req.Theme)
	if err != nil {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"displayTheme": s.displayTheme()})
}
