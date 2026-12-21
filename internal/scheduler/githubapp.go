package scheduler

import "github.com/Cloud-Code-Factory/code-factory/internal/config"

// The Code Factory GitHub App (ADR 0013): a job on a cloud worker reaches GitHub only through the App, so a repo
// runs on cloud workers only where the App is installed. Without it, its jobs stay off cloud workers, Auto's and by
// hand alike; they still run on self-run workers (their own gh sign-in) and on the Mac.

// noAppAnswer is why a cloud worker takes no job when nothing answers for the App (GitHubApp is nil).
const noAppAnswer = "whether the Code Factory GitHub App is installed on this repo isn't known here"

// appWhy is why the worker can't take a job of repo for want of the Code Factory GitHub App, or "": always "" for a
// self-run worker.
func (s *Scheduler) appWhy(w config.Worker, repo config.Repo) string {
	if w.Cloud == nil {
		return ""
	}
	if s.GitHubApp == nil {
		return noAppAnswer
	}
	return s.GitHubApp(repo.Name)
}

// worker is the config's worker with this alias; false for the Mac ("") or one the config hasn't got.
func (s *Scheduler) worker(alias string) (config.Worker, bool) {
	if alias == "" || s.Cfg == nil {
		return config.Worker{}, false
	}
	return s.Cfg.Worker(alias)
}
