package server

import (
	"net/http"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Night hours: when every wall display may be dimmed. The Mac decides, so that they all change together, and a display
// only does as the summary says.

// brightFor is how long activity keeps the wall displays bright in night hours.
const brightFor = 5 * time.Minute

// dimmed is whether the wall displays are to be dimmed at now: in night hours, by this machine's clock, with no activity
// for brightFor.
func (s *Server) dimmed(now time.Time) bool {
	h := s.cfg.WallDisplayNightHours()
	if h == nil || !h.Has(now.Local()) {
		return false
	}
	if s.Jobs == nil {
		return true
	}
	// Abs: activity can be written just after now was read, and one from long after now, as when the clock was set back,
	// isn't recent.
	// Round: by the wall clock, as the monotonic one stands still while a Mac sleeps.
	return now.Round(0).Sub(s.Jobs.Store.LastActivity()).Abs() >= brightFor
}

// setNightHours is POST /api/night-hours on this machine's console. It applies at once: it gives no access, so nothing
// waits for a confirmation.
func (s *Server) setNightHours(w http.ResponseWriter, r *http.Request) {
	var req NightHoursEdit
	if !decode(w, r, &req) {
		return
	}
	var hours *config.NightHours
	if req.On {
		hours = &config.NightHours{From: req.From, To: req.To}
		if req.From == "" && req.To == "" {
			*hours = config.DefaultNightHours
		}
	}
	err := s.cfg.SetNightHours(hours)
	logAction("set the night hours", err, "on", req.On, "from", req.From, "to", req.To)
	if err != nil {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nightHours": s.cfg.WallDisplayNightHours()})
}
