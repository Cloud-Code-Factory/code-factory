package scheduler

import "context"

// refreshCloud asks the Code Factory Cloud account afresh (placement.Checker.CloudWhy), once a pass, when the config has a
// cloud worker: a cap raised or a sign-in since brings them back to Machines without Settings open. Machines goes by that
// last answer; the jobs module asks again before a start on one, so no job starts past the cap.
func (s *Scheduler) refreshCloud(ctx context.Context) {
	ask := s.placement().CloudWhy
	if ask == nil || s.Cfg == nil {
		return
	}
	for _, w := range s.Cfg.WorkerList() {
		if w.Cloud != nil {
			ask(ctx, true)
			return
		}
	}
}
