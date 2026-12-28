package state

import "time"

// Activity, which keeps a wall display from being dimmed, is something starting to need you, or a job starting (resumed too),
// finishing or failing. The store sees each as it is written, so when the last one was outlives the wait or the job
// that made it, and a restart.

// LastActivity is when there was last activity; zero, none is known of.
func (s *Store) LastActivity() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.LastActivity
}

// isActivity is whether a job going from one status to another is activity; from is "" for a new job. A wait that turns
// into another kind of wait goes on, as it does for the notifications.
func isActivity(from, to Status) bool {
	return from == "" ||
		to.WaitsOnYou() && !from.WaitsOnYou() ||
		to.Finished() != from.Finished() || // it finished, or was resumed
		to.CountsAsFailed() && !from.CountsAsFailed()
}
