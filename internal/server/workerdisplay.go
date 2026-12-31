package server

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A wall display on a worker's own screen (ADR 0020), set up from its details in Settings by ADR 0019's rules: the server
// makes the commands, the page shows them and names a plan by its ID, and a machine that changed since runs nothing. Only
// the Mac's console. The display token goes to the worker on a command's standard input, and is in no answer here.
//
//	POST /api/worker/display/check {alias}         looks at the worker, and answers {check}: what is missing, or the plan
//	POST /api/worker/display {alias, plan, choice} runs that plan, choice being set-up or remove, or rejoins the run under
//	                                               way there; 409 when the machine changed since. A set-up may have a theme,
//	                                               else it keeps the one there is
//	POST /api/worker/display/theme {alias, theme}  sets the display's theme, which it gets with its next summary: nothing
//	                                               runs on the worker
//	GET  /api/worker/display?alias=                where the run stands, and {remove}, the plan that removes a display
//	POST /api/worker/display/cancel {alias}        ends it, on the worker too
//	GET  /api/worker/display/state?alias=          asks the worker whether the browser runs, and answers {state}
//	POST /api/display-link/send                    writes the new display link on the workers that have an old one
//
// The second, fourth and fifth answer {install}, the second with {unsaved} too when its theme couldn't be saved: why.

const (
	// displayLookLimit is how long a look at a worker may take: each address is tried for 5 seconds.
	displayLookLimit = 40 * time.Second
	// displayRunLimit is how long a setup's commands may run in all.
	displayRunLimit = 2 * time.Minute
	// displayReadsKept is how long an address that no longer reads the summary is remembered.
	displayReadsKept = 30 * 24 * time.Hour
)

type displayRequest struct {
	Alias  string                `json:"alias"`
	Plan   string                `json:"plan"`
	Choice workers.InstallChoice `json:"choice"`
	Theme  string                `json:"theme"` // as WorkerView.WallDisplayTheme
}

// matchDevice is the theme of a wall display that is light or dark as its device is, which the config has as "".
const matchDevice = "device"

// checkTheme refuses a theme no wall display can have (config.Invalid).
func checkTheme(theme string) error {
	switch theme {
	case matchDevice, config.ThemeLight, config.ThemeDark:
		return nil
	}
	return config.Invalid{Msg: "choose " + matchDevice + ", " + config.ThemeLight + " or " + config.ThemeDark}
}

// setTheme sets the theme, a checked one, of the worker's wall display.
func (s *Server) setTheme(alias, theme string) error {
	kept := theme
	if theme == matchDevice {
		kept = ""
	}
	err := s.cfg.SetWallDisplayTheme(alias, kept)
	logAction("set a wall display's theme", err, "worker", alias, "theme", theme)
	return err
}

// setDisplayTheme is POST /api/worker/display/theme. It applies at once, also while a run is under way there.
func (s *Server) setDisplayTheme(w http.ResponseWriter, r *http.Request) {
	var req displayRequest
	if !decode(w, r, &req) || !s.displayOn(w, req.Alias) {
		return
	}
	err := checkTheme(req.Theme)
	if err == nil {
		err = s.setTheme(req.Alias, req.Theme)
	}
	if err != nil {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// NewDisplays is the Manager that sets up and removes workers' wall displays, over cmd (workers.SSH.Cmd).
func (s *Server) NewDisplays(cmd func(ctx context.Context, worker, script string, tty bool) *exec.Cmd) *install.Manager {
	return &install.Manager{Cmd: cmd, Use: s.Use(uses.Display), Worker: s.Uses.Now, Plan: s.displayPlan, Secret: s.displaySecret, OnStart: s.displayStarts, OnEnded: s.displayEnded,
		Timeout: displayRunLimit, Folder: workers.DisplayWorkDir, What: "the change to the wall display"}
}

// displayOn says whether a call may be about the worker alias; false once it has answered why not.
func (s *Server) displayOn(w http.ResponseWriter, alias string) bool {
	if s.Displays == nil || s.RunOnWorker == nil {
		httpError(w, http.StatusServiceUnavailable, "this server sets up no wall displays")
		return false
	}
	wk, ok := s.cfg.Worker(alias)
	if !ok {
		httpError(w, http.StatusNotFound, "there is no worker "+alias)
		return false
	}
	if wk.Cloud != nil {
		httpError(w, http.StatusConflict, "a cloud worker has no screen for a wall display")
		return false
	}
	return true
}

func (s *Server) checkDisplay(w http.ResponseWriter, r *http.Request) {
	var req displayRequest
	if !decode(w, r, &req) || !s.displayOn(w, req.Alias) {
		return
	}
	found, ours, err := s.lookForDisplay(r.Context(), req.Alias)
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"check": found.Check(req.Alias, ours)})
}

// lookForDisplay looks at the worker for a wall display, changing nothing, with what the Mac itself lacks for one.
func (s *Server) lookForDisplay(ctx context.Context, alias string) (workers.DisplayFound, []workers.DisplayProblem, error) {
	addresses, ours, err := s.displayAddresses()
	if err != nil {
		return workers.DisplayFound{}, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, displayLookLimit)
	defer cancel()
	out, err := s.RunOnWorker(ctx, alias, workers.DisplayProbe(addresses))
	if err != nil {
		return workers.DisplayFound{}, nil, err
	}
	return workers.ReadDisplayProbe(out, addresses), ours, nil
}

// displayAddresses are the addresses, without a token, a worker may reach the wall display by, or what the Mac lacks.
func (s *Server) displayAddresses() ([]string, []workers.DisplayProblem, error) {
	sw := s.RemoteAccess
	if sw == nil || sw.Listener == nil {
		return nil, nil, errors.New("no remote access here")
	}
	var ours []workers.DisplayProblem
	if !s.cfg.RemoteAccess().LAN.Enabled {
		ours = append(ours, workers.DisplayProblem{Kind: workers.DisplayLAN, Text: "The Mac doesn't answer on this network.",
			Fix: "Turn on On this network in Settings › Remote access, and confirm it on the Mac."})
	}
	token, err := ReadDisplayToken(sw.dir())
	if err != nil {
		return nil, nil, err
	}
	if token == nil {
		ours = append(ours, workers.DisplayProblem{Kind: workers.DisplayToken, Text: "There is no display link yet.",
			Fix: "Choose Create a display link in Settings › Remote access, and confirm it on the Mac."})
	}
	if len(ours) > 0 {
		return nil, ours, nil
	}
	links, err := sw.Listener.DisplayLinks()
	if err != nil {
		return nil, nil, err
	}
	if len(links) == 0 {
		ours = append(ours, workers.DisplayProblem{Kind: workers.DisplayLAN, Text: "On this network is on, but it didn't start.",
			Fix: "See why in Settings › Remote access."})
	}
	addresses := workers.DisplayAddresses(links)
	// The .local name first: the worker keeps the one that answers, and the Mac's LAN address can change.
	slices.Reverse(addresses)
	return addresses, ours, nil
}

// displayPlan is the plan the operator's choice asks for, from a fresh look at the worker (install.Manager.Plan).
func (s *Server) displayPlan(ctx context.Context, alias string, choice workers.InstallChoice) (*workers.InstallPlan, error) {
	if choice == workers.DisplayRemove {
		return workers.DisplayRemovePlan(), nil // the same whatever is there
	}
	found, ours, err := s.lookForDisplay(ctx, alias)
	switch {
	case err != nil:
		return nil, err
	case choice == workers.DisplaySetUp:
		return found.Check(alias, ours).Plan, nil
	case choice != workers.DisplaySendLink:
		return nil, nil
	case len(ours) > 0:
		return nil, errors.New(ours[0].Text + " " + ours[0].Fix)
	}
	plan := found.LinkPlan()
	if plan == nil {
		return nil, errors.New(alias + " can't open the wall display on the Mac")
	}
	return plan, nil
}

// displaySecret is the display token, for the command that writes its link on the worker, which is remembered by when the
// token was made. That is read first: one replaced in between is then an old link, and never taken for the new one.
func (s *Server) displaySecret(alias string) (string, error) {
	made := displayTokenMade(s.RemoteAccess.dir())
	token, err := ReadDisplayToken(s.RemoteAccess.dir())
	if err == nil && token == nil {
		err = errors.New("the display link was revoked meanwhile")
	}
	if err != nil {
		return "", err
	}
	s.displayMu.Lock()
	defer s.displayMu.Unlock()
	if s.displayLinks == nil {
		s.displayLinks = map[string]string{}
	}
	s.displayLinks[alias] = linkMade(made)
	return string(token), nil
}

func linkMade(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

// displayStarts notes, before anything is written there, that the worker has a wall display: a setup cut short can then be
// repaired or removed.
func (s *Server) displayStarts(alias string, choice workers.InstallChoice) error {
	wk, ok := s.cfg.Worker(alias)
	if !ok {
		return config.NotFound{Msg: "there is no worker " + alias}
	}
	s.displayMu.Lock()
	delete(s.displayLinks, alias)
	s.displayMu.Unlock()
	if choice == workers.DisplayRemove || wk.WallDisplay != nil {
		return nil
	}
	return s.cfg.NoteWallDisplay(alias, "")
}

// displayEnded notes how a run left the worker's wall display. One that failed after it wrote the display link over an old
// one has left the new one there; a first setup that failed stays unfinished.
func (s *Server) displayEnded(alias string) {
	run := s.Displays.State(alias)
	if run.Phase == "" {
		return // its worker was removed meanwhile
	}
	if run.Error != "" {
		wrote := slices.ContainsFunc(run.Runs, func(r workers.InstallRun) bool { return r.DisplayToken && r.State == workers.RunDone })
		if wk, _ := s.cfg.Worker(alias); !wrote || wk.WallDisplay == nil || wk.WallDisplay.Link == "" {
			return
		}
	}
	var err error
	if run.Choice == workers.DisplayRemove {
		err = s.cfg.ForgetWallDisplay(alias)
	} else {
		s.displayMu.Lock()
		link := s.displayLinks[alias]
		s.displayMu.Unlock()
		err = s.cfg.NoteWallDisplay(alias, link)
	}
	if err != nil {
		slog.Error("saving a worker's wall display", "worker", alias, "error", err.Error())
	}
}

func (s *Server) startDisplay(w http.ResponseWriter, r *http.Request) {
	var req displayRequest
	if !decode(w, r, &req) || !s.displayOn(w, req.Alias) {
		return
	}
	if req.Choice != workers.DisplaySetUp && req.Choice != workers.DisplayRemove {
		httpError(w, http.StatusBadRequest, "choose set-up or remove")
		return
	}
	if req.Theme != "" {
		if err := checkTheme(req.Theme); err != nil {
			configError(w, err)
			return
		}
	}
	st, err := s.runDisplay(req)
	if err != nil {
		notStarted(w, err, http.StatusConflict)
		return
	}
	// Only now does a first setup have a wall display to keep it with. The run may be another one, rejoined: a remove
	// forgets the theme as it ends, and a first setup still looking at the worker has no display yet (config.Conflict): it
	// keeps the theme it was asked for with. A theme that isn't saved is said beside the run, which goes on.
	v := map[string]any{"install": st}
	if req.Theme != "" && st.Choice != workers.DisplayRemove {
		if err := s.setTheme(req.Alias, req.Theme); err != nil && !errors.As(err, new(config.Conflict)) {
			v["unsaved"] = "The choice of light or dark wasn't saved: " + err.Error()
		}
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) runDisplay(req displayRequest) (workers.Install, error) {
	st, err := s.Displays.Start(req.Alias, req.Plan, req.Choice)
	logAction("change a worker's wall display", err, "worker", req.Alias, "choice", string(req.Choice))
	return st, err
}

func (s *Server) displayRun(w http.ResponseWriter, r *http.Request) {
	alias := r.URL.Query().Get("alias")
	if s.displayOn(w, alias) {
		writeJSON(w, http.StatusOK, map[string]any{"install": s.Displays.State(alias), "remove": workers.DisplayRemovePlan()})
	}
}

func (s *Server) cancelDisplay(w http.ResponseWriter, r *http.Request) {
	var req displayRequest
	if !decode(w, r, &req) || !s.displayOn(w, req.Alias) {
		return
	}
	st := s.Displays.Cancel(req.Alias)
	logAction("cancel a change to a worker's wall display", nil, "worker", req.Alias)
	writeJSON(w, http.StatusOK, map[string]any{"install": st})
}

func (s *Server) displayState(w http.ResponseWriter, r *http.Request) {
	alias := r.URL.Query().Get("alias")
	if !s.displayOn(w, alias) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), displayLookLimit)
	defer cancel()
	out, err := s.RunOnWorker(ctx, alias, workers.DisplayStateScript())
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	browser, addresses := workers.ReadDisplayState(out)
	writeJSON(w, http.StatusOK, map[string]any{"state": workers.DisplayState{Browser: browser, LastRead: s.lastDisplayRead(addresses)}})
}

// noteDisplayRead keeps when the address last read the wall display's summary: in memory only.
func (s *Server) noteDisplayRead(from netip.Addr, now time.Time) {
	s.displayMu.Lock()
	defer s.displayMu.Unlock()
	if s.displayReads == nil {
		s.displayReads = map[netip.Addr]time.Time{}
	}
	if _, known := s.displayReads[from]; !known {
		for a, at := range s.displayReads {
			if now.Sub(at) > displayReadsKept {
				delete(s.displayReads, a)
			}
		}
	}
	s.displayReads[from] = now
}

// lastDisplayRead is when a machine with these addresses last read the summary; zero when it hasn't.
func (s *Server) lastDisplayRead(addresses []netip.Addr) time.Time {
	s.displayMu.Lock()
	defer s.displayMu.Unlock()
	var last time.Time
	for _, a := range addresses {
		if at := s.displayReads[a]; at.After(last) {
			last = at
		}
	}
	return last.UTC()
}

// wallDisplayOf is WorkerView.WallDisplay for wk.
func (s *Server) wallDisplayOf(wk config.Worker) string {
	switch {
	case wk.WallDisplay == nil:
		return ""
	case wk.WallDisplay.Link == "":
		return "unfinished"
	case s.RemoteAccess != nil && wk.WallDisplay.Link != linkMade(displayTokenMade(s.RemoteAccess.dir())):
		return "old-link"
	}
	return "set-up"
}

// wallDisplayThemeOf is the theme chosen for wk's wall display, matchDevice included; "" when it has none.
func wallDisplayThemeOf(wk config.Worker) string {
	if wk.WallDisplay == nil {
		return ""
	}
	return cmp.Or(wk.WallDisplay.Theme, matchDevice)
}

// oldDisplays are the workers whose wall display has a display link from before the one there is now; none while there is
// none to send.
func (s *Server) oldDisplays() []string {
	if displayTokenMade(s.RemoteAccess.dir()).IsZero() {
		return nil
	}
	var out []string
	for _, wk := range s.cfg.WorkerList() {
		if s.wallDisplayOf(wk) == "old-link" {
			out = append(out, wk.Alias)
		}
	}
	return out
}

// sendDisplayLink writes the new display link on every worker whose wall display has an old one, at once, and answers when
// each has it or couldn't get it.
func (s *Server) sendDisplayLink(w http.ResponseWriter, r *http.Request) {
	if s.RemoteAccess == nil || s.Displays == nil || s.RunOnWorker == nil {
		httpError(w, http.StatusServiceUnavailable, "this server sets up no wall displays")
		return
	}
	var mu sync.Mutex
	v := DisplayLinksSent{Sent: []string{}, Failed: []DisplayLinkFail{}}
	var wg sync.WaitGroup
	for _, alias := range s.oldDisplays() {
		wg.Go(func() {
			why := s.sendDisplayLinkTo(r.Context(), alias)
			mu.Lock()
			defer mu.Unlock()
			if why != "" {
				v.Failed = append(v.Failed, DisplayLinkFail{Worker: alias, Error: why})
				return
			}
			v.Sent = append(v.Sent, alias)
		})
	}
	wg.Wait()
	slices.Sort(v.Sent)
	slices.SortFunc(v.Failed, func(a, b DisplayLinkFail) int { return cmp.Compare(a.Worker, b.Worker) })
	writeJSON(w, http.StatusOK, v)
}

// sendDisplayLinkTo sends the display link to one worker, and is why it couldn't; "" when it has it.
func (s *Server) sendDisplayLinkTo(ctx context.Context, alias string) string {
	plan, err := s.displayPlan(ctx, alias, workers.DisplaySendLink)
	if err != nil {
		return err.Error()
	}
	if _, err := s.runDisplay(displayRequest{Alias: alias, Plan: plan.ID, Choice: workers.DisplaySendLink}); err != nil {
		return err.Error()
	}
	st := s.Displays.Wait(ctx, alias)
	switch {
	case st.Error != "":
		return st.Error
	case st.Phase != workers.InstallDone:
		return "it hasn't answered yet"
	case st.Choice != workers.DisplaySendLink:
		return "it was being set up or removed: try again" // Start rejoined that
	}
	return ""
}
