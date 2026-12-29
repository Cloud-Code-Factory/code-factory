package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func (e RepoEdit) apply(r *config.Repo) error {
	switch {
	case e.OwnClone != nil && *e.OwnClone:
		if e.Folder != nil {
			return config.Invalid{Msg: "a repo uses a folder or its own clone, not both"}
		}
		r.Folder = "" // nothing is cloned or deleted: the next start on the Mac sees to the clone
	case e.Folder != nil:
		top, name, err := config.Checkout(*e.Folder)
		if err != nil {
			return err
		}
		if !strings.EqualFold(name, r.Name) {
			return config.Invalid{Msg: top + " is a checkout of " + name + ", not " + r.Name}
		}
		r.Folder = top
	case e.OwnClone != nil && r.OwnClone():
		return config.Invalid{Msg: "name the repo's folder"}
	}
	if e.Account != nil {
		r.Account = *e.Account
	}
	if e.SessionsAtOnce != nil {
		if *e.SessionsAtOnce < 1 {
			return config.Invalid{Msg: "sessions at once is at least 1"}
		}
		r.SessionsAtOnce = *e.SessionsAtOnce
	}
	if e.IssuesPerGroup != nil {
		if *e.IssuesPerGroup == 0 {
			return config.Invalid{Msg: fmt.Sprintf("issues per group is 0: it must be 1 to %d", config.MaxIssuesPerGroup)}
		}
		// The page shows an unset value as the default, and sends it back with every save: a save that doesn't change
		// the size leaves an unset value unset, so the repo keeps following the default.
		if *e.IssuesPerGroup != r.GroupSize() {
			r.IssuesPerGroup = *e.IssuesPerGroup
		}
	}
	if e.OnlyAssignedToMe != nil {
		r.OnlyAssignedToMe = *e.OnlyAssignedToMe
	}
	if e.WhereJobsRun != nil {
		r.WhereJobsRun = *e.WhereJobsRun
		if r.WhereJobsRun == "" {
			return config.Invalid{Msg: fmt.Sprintf("whereJobsRun is %s, %s or %s", config.MacOnly, config.WorkersFirst, config.WorkersOnly)}
		}
	}
	if e.NeverUseWorkers != nil { // with a worker choice, saved or in this edit, the config's checks refuse it
		r.NeverUseWorkers = *e.NeverUseWorkers
	}
	if e.WorkerTools != nil {
		tools := []string{}
		for _, t := range *e.WorkerTools {
			if t = strings.TrimSpace(t); t == "" || slices.Contains(tools, t) {
				continue
			}
			if !workers.ValidToolName(t) {
				return config.Invalid{Msg: fmt.Sprintf("%q isn't a command's name: list each tool a worker needs by its name, such as go or make", t)}
			}
			tools = append(tools, t)
		}
		r.WorkerTools = tools
		if len(tools) == 0 {
			r.WorkerTools = nil
		}
	}
	if e.WorkerToolInstalls != nil {
		for _, t := range slices.Sorted(maps.Keys(*e.WorkerToolInstalls)) {
			if !slices.Contains(r.WorkerTools, t) {
				return config.Invalid{Msg: fmt.Sprintf("%q has an install command and isn't among the commands the repo's jobs need on a worker: list it there too", t)}
			}
		}
		r.WorkerToolInstalls = *e.WorkerToolInstalls // the config's checks see to the rest
	}
	if e.Labels != nil {
		r.Labels = config.Labels{Ready: strings.TrimSpace(e.Labels.Ready),
			InProgress: strings.TrimSpace(e.Labels.InProgress), Triage: strings.TrimSpace(e.Labels.Triage)}
	}
	if e.SkipLabels != nil {
		r.SkipLabels = cleanLabels(*e.SkipLabels)
	}
	if e.Merge != nil {
		r.Merge = *e.Merge
		if r.Merge == "" {
			return config.Invalid{Msg: "merge is ask or auto"}
		}
	}
	if e.Model != nil {
		r.Model = *e.Model
	}
	return nil
}

// cleanLabels trims label names and drops empty and repeated ones.
func cleanLabels(in []string) []string {
	out := []string{}
	for _, l := range in {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// editRepo changes a repo's config: its Merge applies to running jobs too (switched to Auto, its jobs waiting for
// the Merge click merge), the rest to jobs started after the edit. 404 for a repo the config doesn't have, 400 for an edit its checks refuse (an
// unknown account, say). An edit that carries a folder, the switch to or from the repo's own clone or install commands is the Mac's
// alone (ADR 0009): from a remote device it is refused whole, even with what is saved now.
func (s *Server) editRepo(w http.ResponseWriter, r *http.Request) {
	var req RepoEdit
	if !decode(w, r, &req) {
		return
	}
	if (req.Folder != nil || req.OwnClone != nil || req.WorkerToolInstalls != nil) && !thisMachine(w, r) {
		return
	}
	var was string // read under UpdateRepo's lock, so two edits at once see each one's switch to Auto once
	var wasTools []string
	var wasInstalls map[string]string
	var wasOnWorkers bool
	repo, err := s.cfg.UpdateRepo(req.Name, func(r *config.Repo) error {
		was = r.Merge
		wasTools, wasInstalls, wasOnWorkers = r.WorkerTools, r.WorkerToolInstalls, r.MayRunOnWorkers()
		return req.apply(r)
	})
	logAction("edit repo", err, "repo", req.Name)
	if err != nil {
		configError(w, err)
		return
	}
	if s.Jobs != nil && was != config.MergeAuto && repo.Merge == config.MergeAuto {
		// Merge is read live: its jobs waiting for the click merge now. Not on the request's context: a client gone
		// mid-way would cancel the typing and stall the jobs.
		s.Jobs.MergeSettingChanged(context.WithoutCancel(r.Context()), repo.Name)
	}
	if s.Workers != nil && (!slices.Equal(wasTools, repo.WorkerTools) || !maps.Equal(wasInstalls, repo.WorkerToolInstalls) ||
		wasOnWorkers != repo.MayRunOnWorkers() && len(repo.WorkerTools) > 0) {
		// The workers are looked at for the new tools now, rather than at their next check: the tools changed, or an install command, which is in the plan shown,
		// or the repo took to workers (or left them) with some, which changes what the checks look for. An asleep Fly
		// Sprite is left to sleep, as the Monitor's periodic check leaves it (Rest), one never checked included (Last
		// says it is Asleep too): a job's start checks it for its repo's tools.
		go func() {
			ctx := context.WithoutCancel(r.Context())
			for _, w := range s.cfg.WorkerList() {
				if _, ok := s.cfg.Worker(w.Alias); !ok {
					continue // removed, and forgotten, during the checks before its own
				}
				if last, _ := s.Workers.Last(w.Alias); last.Status != workers.Asleep {
					s.Workers.Check(ctx, w.Alias)
				}
			}
		}()
	}
	s.refreshQueue(r.Context(), repo) // its labels, skip labels and only-assigned-to-me decide its queue
	if s.Sched != nil {
		s.Sched.Kick() // the account's cap and login, the slots and the labels now decide what Auto may start
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repoConfigView(repo)})
}

// setDefaultModel sets the default model: POST /api/default-model {model}, opus or sonnet. It applies to sessions
// started after it, in the repos with no model of their own. It names no folder, so any device may (ADR 0009).
func (s *Server) setDefaultModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string `json:"model"`
	}
	if !decode(w, r, &req) {
		return
	}
	err := s.cfg.SetDefaultModel(req.Model)
	logAction("set the default model", err, "model", req.Model)
	if err != nil {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// setSkipCloseTerminalConfirm sets whether the console closes a terminal without asking first: POST
// /api/skip-close-terminal-confirm {skip}. It holds for every device, and any may set it.
func (s *Server) setSkipCloseTerminalConfirm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Skip bool `json:"skip"`
	}
	if !decode(w, r, &req) {
		return
	}
	err := s.cfg.SetSkipCloseTerminalConfirm(req.Skip)
	logAction("set skipping the close terminal dialog", err, "skip", req.Skip)
	if err != nil {
		configError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// addRepo adds a repo by its GitHub name or from a folder (repoToAdd), and never clones it: 400 for a repo or a field the
// checks refuse, 409 for a repo the config already has, 502 when GitHub couldn't be asked about a name. From a
// remote device only by name, and only with the live terminal allowed: a request that carries a folder, a blank one too, is
// refused whole (ADR 0009).
func (s *Server) addRepo(w http.ResponseWriter, r *http.Request) {
	var req RepoAdd
	if !decode(w, r, &req) {
		return
	}
	if req.Folder != nil && !thisMachine(w, r) || !terminalHere(w, r) {
		return
	}
	name, err := s.addRepoToConfig(r.Context(), req, nil, macNumbers{}, fileLoaded)
	logAction("add repo", err, "repo", name, "folder", req.folder())
	if err != nil {
		configError(w, err)
		return
	}
	s.afterAdd(w, r, name, "")
}

// The config file an update may write over (addRepoToConfig): the loaded one (fileLoaded: Add repo), none (fileNone:
// the setup wizard with no config file), or one that still fails to load (fileInvalid: the setup screen's Start fresh).
const (
	fileLoaded = iota
	fileNone
	fileInvalid
)

// macNumbers are the Mac's own sessions and implementers at once, as Finish setup sends them; nil: the default.
type macNumbers struct{ sessions, implementers *int }

// addRepoToConfig finds the repo req names (repoToAdd) and adds it, after the named accounts and the Mac's numbers given (the setup wizard's), through
// one checked config update, returning its name. Finish setup never replaces a config file fixed or made by hand since
// code-factory last read it: with fileNone, a config file there now is refused with Conflict; with fileInvalid, one
// that loads now is. Both are checked under the config's lock just before it writes, after the repo is found.
func (s *Server) addRepoToConfig(ctx context.Context, req RepoAdd, accounts []config.Account, mac macNumbers, file int) (string, error) {
	if req.SessionsAtOnce < 0 {
		return "", config.Invalid{Msg: "sessions at once is at least 1"}
	}
	name, folder, err := repoToAdd(ctx, req)
	if err != nil {
		return name, err
	}
	path := s.cfg.Path() // not inside Update: it holds the config's lock
	err = s.cfg.Update(func(c *config.Config) error {
		switch file {
		case fileNone:
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				return config.Conflict{Msg: "a config file is there now: reload to load it"}
			}
		case fileInvalid:
			if _, err := config.Load(path); err == nil {
				return config.Conflict{Msg: "the config file loads now: reload to load it rather than start fresh"}
			}
		}
		if mac.sessions != nil {
			c.MachineSessions = *mac.sessions
		}
		if mac.implementers != nil {
			c.MachineImplementers = *mac.implementers
		}
		for _, a := range accounts {
			c.Accounts = append(c.Accounts, config.Account{Name: strings.TrimSpace(a.Name), ConfigDir: strings.TrimSpace(a.ConfigDir)})
		}
		for _, existing := range c.Repos {
			if strings.EqualFold(existing.Name, name) {
				return config.Conflict{Msg: name + " is already in the config"}
			}
		}
		c.Repos = append(c.Repos, config.Repo{Name: name, Folder: folder, Account: req.Account, SessionsAtOnce: req.SessionsAtOnce,
			IssuesPerGroup: req.IssuesPerGroup, OnlyAssignedToMe: req.OnlyAssignedToMe, SkipLabels: []string{}, Merge: config.MergeAsk,
			WhereJobsRun: config.MacOnly, NeverUseWorkers: true})
		return nil
	})
	return name, err
}

// afterAdd turns a new repo's Auto off, starts reading its queue, and answers with it at once: the queue lands in the
// state when GitHub has answered (until then the state says it is being read), with why Open at login couldn't be set, if it was asked for (setup.go).
func (s *Server) afterAdd(w http.ResponseWriter, r *http.Request, name string, openAtLoginError string) {
	if s.Sched != nil && s.Jobs != nil && s.Jobs.Store.AutoOf(name).On {
		// A repo of that name added before and taken out by hand keeps no Auto: a new repo starts with it off.
		if _, err := s.Sched.SetAuto(name, false); err != nil {
			httpError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	repo, _ := s.cfg.Repo(name)
	if s.Jobs != nil {
		// A repo of that name taken out by hand left its last read in the cache: that queue was read with its old
		// settings, so it goes, and the read starts afresh.
		s.Jobs.ForgetQueue(name)
		s.Jobs.PeekQueue(r.Context(), repo) // its first read, which goes on after this answer
	}
	writeJSON(w, http.StatusOK, RepoAdded{Repo: repoConfigView(repo), OpenAtLoginError: openAtLoginError})
}

// removeRepo takes a repo out of the config: POST /api/remove-repo {name}, the name in any case. 404 for a repo the
// config doesn't have. Its Auto goes off in the state file, so that adding it again starts with Auto off; its skips stay; its running
// jobs carry on with what they started with; its queue leaves the cache.
func (s *Server) removeRepo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	var name string // as the config has it: the name matches in any case, as Add repo's check for a repo twice does
	err := s.cfg.Update(func(c *config.Config) error {
		i := slices.IndexFunc(c.Repos, func(x config.Repo) bool { return strings.EqualFold(x.Name, req.Name) })
		if i < 0 {
			return config.NotFound{Msg: "no repo " + req.Name + " in the config"}
		}
		name = c.Repos[i].Name
		c.Repos = slices.Delete(c.Repos, i, i+1)
		return nil
	})
	logAction("remove repo", err, "repo", req.Name)
	if err != nil {
		configError(w, err)
		return
	}
	if s.Jobs != nil {
		s.Jobs.ForgetQueue(name)
		off := func(a *state.Auto) bool {
			was := a.On
			a.On = false
			return was
		}
		// The repo is out of the config file by now, so the remove is answered as done either way. Its Auto is off in
		// memory even when the state file couldn't be saved, and adding the repo again turns a saved Auto off anyway.
		if _, err := s.Jobs.Store.UpdateAuto(name, off); err != nil {
			slog.Warn("console: remove repo: saving its Auto off", "repo", name, "error", err.Error())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": name})
}

// configError answers a refused config edit: 404 for a repo the config doesn't have, 409 for a clash, 400 for an
// edit its checks refuse, 502 when GitHub couldn't be asked.
func configError(w http.ResponseWriter, err error) {
	var notFound config.NotFound
	var invalid config.Invalid
	var conflict config.Conflict
	var github githubError
	switch {
	case errors.As(err, &notFound):
		httpError(w, http.StatusNotFound, notFound.Msg)
	case errors.As(err, &invalid):
		httpError(w, http.StatusBadRequest, invalid.Msg)
	case errors.As(err, &conflict):
		httpError(w, http.StatusConflict, conflict.Msg)
	case errors.As(err, &github):
		httpError(w, http.StatusBadGateway, github.msg)
	default:
		httpError(w, http.StatusInternalServerError, err.Error())
	}
}

func repoConfigView(r config.Repo) RepoConfig {
	skip := r.SkipLabels
	if skip == nil {
		skip = []string{}
	}
	tools := r.WorkerTools
	if tools == nil {
		tools = []string{}
	}
	installs := r.WorkerToolInstalls
	if installs == nil {
		installs = map[string]string{}
	}
	return RepoConfig{Name: r.Name, Folder: r.Folder, CloneFolder: config.Repo{Name: r.Name}.MacFolder(""), Account: r.Account, SessionsAtOnce: r.SessionsAtOnce, IssuesPerGroup: r.GroupSize(),
		OnlyAssignedToMe: r.OnlyAssignedToMe, Labels: r.Labels, SkipLabels: skip, Merge: r.Merge, WhereJobsRun: r.WhereJobsRun,
		NeverUseWorkers: r.NeverUseWorkers,
		WorkerTools:     tools, WorkerToolInstalls: installs, Model: r.Model}
}

func (s *Server) accountsView() []Account {
	out := []Account{}
	if s.Accounts == nil {
		return out
	}
	now := time.Now()
	for _, a := range s.Accounts.Last() {
		v := Account{Name: a.Name, ConfigDir: a.ConfigDir, Checked: !a.Checked.IsZero(), Error: a.Error, LoggedIn: a.LoggedIn,
			Plan: a.Plan, Usage: []UsageWindow{}, NoCap: a.NoCap, UsageCap: a.Cap()}
		if !a.LoginEnds.IsZero() {
			v.LoginEndsAt = a.LoginEnds.UTC().Format(time.RFC3339Nano)
		}
		for _, w := range a.Usage {
			v.Usage = append(v.Usage, UsageWindow{Window: w.Name, UsedPercentage: w.UsedPercentage, ResetsAt: w.ResetsAt.UTC().Format(time.RFC3339)})
		}
		v.Capped, _ = a.Capped()
		v.LoginEnded, _ = a.LoginEnded(now)
		v.SignIn, _ = a.SignInNeeded(now)
		v.Setup, _ = a.SetupNeeded()
		if c, ok := s.cfg.Account(a.Name); ok && a.Name != "" {
			v.LoadHomeClaudeMd, v.LoadHomeClaudeMdOnWorkers = c.LoadHomeClaudeMd, c.LoadHomeClaudeMdOnWorkers
		}
		out = append(out, v)
	}
	return out
}
