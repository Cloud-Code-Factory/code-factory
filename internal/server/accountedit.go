package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The Accounts section's edits of named accounts. Each goes through the config's checked update and saves the file;
// it applies to jobs started after it. The default account's only edit is its usage cap.

// addAccount is POST /api/accounts {name, configDir}: 400 for a name or folder the checks refuse (default is
// reserved), 409 for a name the config already has. Only from the Mac (ADR 0009): a remote device never names a
// folder on it.
func (s *Server) addAccount(w http.ResponseWriter, r *http.Request) {
	var req config.Account
	if !decode(w, r, &req) {
		return
	}
	a := config.Account{Name: strings.TrimSpace(req.Name), ConfigDir: strings.TrimSpace(req.ConfigDir)}
	err := s.cfg.AddAccount(a)
	logAction("add account", err, "account", a.Name, "configDir", a.ConfigDir)
	s.accountChanged(w, r, a.Name, err)
}

// editAccount is POST /api/account {name, newName?, configDir?, usageCap?, loadHomeClaudeMd?,
// loadHomeClaudeMdOnWorkers?}: a new name, a new config folder, a new usage cap (1 to 100, for the default account
// too, named ""), or either switch that gives jobs ~/.claude/CLAUDE.md (named accounts only). 404 for an unknown account, 400 for renaming or
// moving the default account or a refused field, 409 for renaming an account repos use (naming them) or onto
// another account's name. A refused cap changes nothing; the cap applies on the scheduler's next pass. An edit that
// carries a config folder is the Mac's alone (ADR 0009): from a remote device it is refused whole, even with the
// folder saved now.
func (s *Server) editAccount(w http.ResponseWriter, r *http.Request) {
	var req AccountEdit
	if !decode(w, r, &req) {
		return
	}
	if req.ConfigDir != nil && !thisMachine(w, r) {
		return
	}
	var configDir string
	if req.ConfigDir != nil {
		configDir = strings.TrimSpace(*req.ConfigDir)
	}
	e := config.AccountEdit{NewName: strings.TrimSpace(req.NewName), ConfigDir: configDir, UsageCap: req.UsageCap,
		LoadHomeClaudeMd: req.LoadHomeClaudeMd, LoadHomeClaudeMdOnWorkers: req.LoadHomeClaudeMdOnWorkers}
	err := s.cfg.EditAccount(req.Name, e)
	args := []any{"account", req.Name, "newName", e.NewName, "configDir", e.ConfigDir}
	if req.UsageCap != nil {
		args = append(args, "usageCap", *req.UsageCap)
	}
	if req.LoadHomeClaudeMd != nil {
		args = append(args, "loadHomeClaudeMd", *req.LoadHomeClaudeMd)
	}
	if req.LoadHomeClaudeMdOnWorkers != nil {
		args = append(args, "loadHomeClaudeMdOnWorkers", *req.LoadHomeClaudeMdOnWorkers)
	}
	logAction("edit account", err, args...)
	newName := req.Name
	if e.NewName != "" {
		newName = e.NewName
	}
	s.accountChanged(w, r, newName, err)
}

// removeAccount is POST /api/account/remove {name}: 404 for an unknown account, 400 for the default account, 409
// while repos use it (naming them).
func (s *Server) removeAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	err := s.cfg.RemoveAccount(req.Name)
	logAction("remove account", err, "account", req.Name)
	s.accountChanged(w, r, "", err)
}

// accountChanged answers an account edit: the refusal, or the account as saved. The accounts are checked again
// (login, plan and usage) and the scheduler then gets a pass, as the account's login and cap decide what Auto may
// start. Both run after the answer, on their own: a claude auth status that hangs never holds up the page.
func (s *Server) accountChanged(w http.ResponseWriter, r *http.Request, name string, err error) {
	if err != nil {
		configError(w, err)
		return
	}
	go func(ctx context.Context) {
		if s.Accounts != nil {
			s.Accounts.Check(ctx)
		}
		if s.Sched != nil {
			s.Sched.Kick()
		}
	}(context.WithoutCancel(r.Context()))
	out := map[string]any{}
	if a, ok := s.cfg.Account(name); ok && name != "" {
		out["account"] = a
	}
	writeJSON(w, http.StatusOK, out)
}
