package scheduler

import (
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// The jobs manager calls OnChange for every status change, a new job's first (from the zero Job) included: a stop
// and a failed start each ask for a pass; a job that starts working, or starts waiting on you, doesn't.
func TestOnChangeAsksForAPass(t *testing.T) {
	for name, c := range map[string]struct {
		from, to state.Status
		pass     bool
	}{
		"stopped":         {state.Working, state.Stopped, true},
		"failed at start": {"", state.Failed, true},
		"failed later":    {state.TurnEnded, state.Failed, true},
		"merged":          {state.AwaitingMerge, state.Merged, false},
		"started":         {"", state.Working, false},
		"needs you":       {state.Working, state.NeedsYou, false},
		"awaiting merge":  {state.TurnEnded, state.AwaitingMerge, true},
	} {
		s := &Scheduler{}
		s.OnChange(state.Job{Status: c.from}, state.Job{Status: c.to})
		if got := len(s.kicks()) == 1; got != c.pass {
			t.Errorf("%s: a pass asked for %v, want %v", name, got, c.pass)
		}
	}
}
