package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// The getting-started guide's live checklist (GET /api/guide), checked again each time the guide opens: per account,
// whether the mattpocock-skills plugin is installed; per repo, whether its checkout is set up for those skills and
// which of its labels GitHub hasn't got. A file missing or unreadable is an unticked item, never an error.

// guideFiles are what /setup-matt-pocock-skills writes into a repo's checkout.
var guideFiles = []string{"docs/agents/issue-tracker.md", "docs/agents/triage-labels.md"}

func (s *Server) guide(w http.ResponseWriter, r *http.Request) {
	g := Guide{Accounts: []GuideAccount{}, Repos: []GuideRepo{}}
	// The default account's config folder is ~/.claude, as claude has it with CLAUDE_CONFIG_DIR unset, whatever
	// code-factory's own environment says; with no home folder, nothing is installed there.
	home, _ := os.UserHomeDir()
	installed, _ := accounts.InstalledSkills("", home)
	g.Accounts = append(g.Accounts, GuideAccount{Installed: installed})
	if s.ConfigStatus().Status != ConfigLoaded {
		writeJSON(w, http.StatusOK, g)
		return
	}
	for _, a := range s.cfg.AccountList() {
		installed, _ := accounts.InstalledSkills(a.ConfigDir, home)
		g.Accounts = append(g.Accounts, GuideAccount{Name: a.Name, ConfigDir: a.ConfigDir, Installed: installed})
	}
	repos := s.cfg.ReposByName()
	g.Repos = make([]GuideRepo, len(repos))
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() { g.Repos[i] = s.guideRepo(r, repo) })
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) guideRepo(r *http.Request, repo config.Repo) GuideRepo {
	folder := repo.MacFolder("")
	gr := GuideRepo{Name: repo.Name, Folder: folder, SetUp: true, MissingLabels: []tracker.MissingLabel{}}
	for _, f := range guideFiles {
		if st, err := os.Stat(filepath.Join(folder, f)); err != nil || !st.Mode().IsRegular() {
			gr.SetUp = false
		}
	}
	// The missing-label check itself, read now rather than from the last queue read: a label created on GitHub
	// since shows ticked when the guide opens.
	missing, err := tracker.MissingLabels(r.Context(), repo)
	if err != nil {
		gr.Error = err.Error()
	} else {
		gr.MissingLabels = append(gr.MissingLabels, missing...)
	}
	return gr
}

// guideSeen says whether the guide was seen; a server without jobs has no state file, and shows it as seen.
func (s *Server) guideSeen() bool {
	return s.Jobs == nil || s.Jobs.Store.GuideSeen()
}

// markGuideSeen is the guide's Go to the console: POST /api/guide/seen keeps in the state file that it was seen.
func (s *Server) markGuideSeen(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	if err := s.Jobs.Store.SetGuideSeen(); err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"guideSeen": true})
}
