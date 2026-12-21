package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// The getting-started guide's live checklist (GET /api/guide), checked again each time the guide opens: per account,
// whether the mattpocock-skills plugin is installed; per repo, whether its checkout is set up for those skills and
// which of its labels GitHub hasn't got. A file missing or unreadable is an unticked item, never an error.

// pluginName is the plugin the guide checks for: its key in installed_plugins.json is pluginName@<marketplace>.
const pluginName = "mattpocock-skills"

// guideFiles are what /setup-matt-pocock-skills writes into a repo's checkout.
var guideFiles = []string{"docs/agents/issue-tracker.md", "docs/agents/triage-labels.md"}

func (s *Server) guide(w http.ResponseWriter, r *http.Request) {
	g := Guide{Accounts: []GuideAccount{}, Repos: []GuideRepo{}}
	g.Accounts = append(g.Accounts, GuideAccount{Installed: pluginInstalled(defaultConfigDir())})
	if s.ConfigStatus().Status != ConfigLoaded {
		writeJSON(w, http.StatusOK, g)
		return
	}
	for _, a := range s.cfg.AccountList() {
		g.Accounts = append(g.Accounts, GuideAccount{Name: a.Name, ConfigDir: a.ConfigDir, Installed: pluginInstalled(a.ConfigDir)})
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
	gr := GuideRepo{Name: repo.Name, Folder: repo.Folder, SetUp: true, MissingLabels: []tracker.MissingLabel{}}
	for _, f := range guideFiles {
		if st, err := os.Stat(filepath.Join(repo.Folder, f)); err != nil || !st.Mode().IsRegular() {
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

// defaultConfigDir is the default account's config folder: ~/.claude, as claude has it with CLAUDE_CONFIG_DIR unset
// (whatever code-factory's own environment says). "" when there is no home folder.
func defaultConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// pluginInstalled says whether dir/plugins/installed_plugins.json lists mattpocock-skills from any marketplace.
func pluginInstalled(dir string) bool {
	if dir == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "plugins", "installed_plugins.json"))
	if err != nil {
		return false
	}
	var f struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(b, &f) != nil {
		return false
	}
	for k := range f.Plugins {
		if strings.HasPrefix(k, pluginName+"@") {
			return true
		}
	}
	return false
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
