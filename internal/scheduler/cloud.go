package scheduler

import (
	"context"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Cloud workers' availability (ADR 0013): a cloud worker takes no job while the Code Factory Cloud account says
// cloud workers aren't available (signed out, not included, or the spend cap reached). Machines says so from the
// account's last answer; a start on a cloud worker asks the account afresh first, so no job starts past the cap. Jobs
// already running are left to finish, and self-run workers are never asked about.

// cloudWhy is why worker w, a cloud worker, takes no job now from the account's last answer; "" when it can, or w is
// a self-run worker.
func (s *Scheduler) cloudWhy(w config.Worker) string {
	if w.Cloud == nil || s.CloudWhy == nil {
		return ""
	}
	return s.CloudWhy(context.Background(), false)
}

// cloudRefuses asks the account afresh whether the worker alias, when it is a cloud worker, may take a job now: why
// not, or "".
func (s *Scheduler) cloudRefuses(ctx context.Context, alias string) string {
	if alias == "" || s.CloudWhy == nil || s.Cfg == nil {
		return ""
	}
	if w, ok := s.Cfg.Worker(alias); !ok || w.Cloud == nil {
		return ""
	}
	return s.CloudWhy(ctx, true)
}

// refreshCloud asks the account afresh, once a pass, when the config has a cloud worker: a cap raised or a sign-in
// since brings them back to Machines without Settings open.
func (s *Scheduler) refreshCloud(ctx context.Context) {
	if s.CloudWhy == nil || s.Cfg == nil {
		return
	}
	for _, w := range s.Cfg.WorkerList() {
		if w.Cloud != nil {
			s.CloudWhy(ctx, true)
			return
		}
	}
}
