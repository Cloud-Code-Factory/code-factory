package server

import (
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// workerTools is what a worker's last check says of its tools.
type workerTools struct {
	on    workers.ToolsOn
	cloud bool
}

// toolsOnWorkers is what the last check of each worker says of its tools, in the config's order. It asks nothing of a
// worker, so an asleep one sleeps on; one never checked says nothing.
func (s *Server) toolsOnWorkers() []workerTools {
	var out []workerTools
	for _, w := range s.cfg.WorkerList() {
		var last workers.Readiness
		if s.Workers != nil {
			last, _ = s.Workers.Last(w.Alias)
		}
		out = append(out, workerTools{workers.ToolsFound(w.Alias, last), w.Cloud != nil})
	}
	return out
}

// toolChecks are repo's (RepoState.ToolChecks), from the workers it may use: not the cloud ones while the Code Factory
// GitHub App isn't installed on it. Never use workers doesn't count, as the form that shows them can turn it off.
func toolChecks(on []workerTools, repo config.Repo, appMissing bool) *workers.ToolChecks {
	var may []workers.ToolsOn
	for _, w := range on {
		if !w.cloud || !appMissing {
			may = append(may, w.on)
		}
	}
	return workers.ToolChecksOf(may, repo.Name, repo.WorkerTools)
}
