package scheduler

import (
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// checkAccount pauses repo's Auto while its account (the repo's account now: running jobs keep theirs) is at the
// usage cap, its login ended or its claude setup isn't finished, and lifts each pause by itself once that clears. An account not checked yet changes
// nothing.
func (s *Scheduler) checkAccount(repo config.Repo, acs []accounts.Status) error {
	i := slices.IndexFunc(acs, func(a accounts.Status) bool { return a.Name == repo.Account })
	if i < 0 || acs[i].Checked.IsZero() {
		return nil
	}
	a := acs[i]
	if a.Error == "" { // a failed claude auth status neither pauses nor lifts: the sign-in check still guards each job
		login, ended := a.LoginEnded(time.Now())
		if err := s.setPause(repo.Name, PauseLogin, login, ended); err != nil {
			return err
		}
		setup, unfinished := a.SetupNeeded()
		if err := s.setPause(repo.Name, PauseSetup, setup, unfinished); err != nil {
			return err
		}
	}
	usage, capped := a.Capped()
	return s.setPause(repo.Name, PauseUsageCap, usage, capped)
}

// setPause puts a pause of this kind on repo with reason when on, or lifts it when not. It writes only on a change,
// so a pass that finds nothing new doesn't ask for another.
func (s *Scheduler) setPause(repo, kind, reason string, on bool) error {
	cur := s.Store.AutoOf(repo)
	i := slices.IndexFunc(cur.Pauses, func(p state.Pause) bool { return p.Kind == kind })
	switch {
	case on && (i < 0 || cur.Pauses[i].Reason != reason):
		return s.Pause(repo, kind, reason)
	case !on && i >= 0:
		return s.Resume(repo, kind)
	}
	return nil
}
