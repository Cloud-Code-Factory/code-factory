package scheduler

import "github.com/Cloud-Code-Factory/code-factory/internal/state"

// SlotsHeld is how many of repo's jobs hold a slot now (the slot rule is state.Status.HoldsSlot).
func SlotsHeld(jobs []state.Job, repo string) int {
	n := 0
	for _, j := range jobs {
		if j.Repo == repo && j.Status.HoldsSlot() {
			n++
		}
	}
	return n
}
