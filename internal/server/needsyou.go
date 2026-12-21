package server

import "github.com/Cloud-Code-Factory/code-factory/internal/jobs"

// trustNote is the Needs you note on a folder-trust check: Claude Code keeps the answer for the repository.
const trustNote = "Trusting it covers the whole repository: later jobs in this repo on this account won't ask again."

// setupNote is the Needs you note on Claude Code's first-run setup, for a job on worker (empty: this machine).
func setupNote(worker string) string {
	where := "the Mac"
	if worker != "" {
		where = worker
	}
	return "The job's account hasn't finished Claude Code's first-run setup on " + where + ". Finish it there in the " +
		"job's terminal (pick a theme, sign in): Code Factory never answers these screens. The job goes on once its " +
		"session starts working."
}

// needsYou is the Needs you list of jobs, oldest first.
func needsYou(all []Job) []NeedsYou {
	out := []NeedsYou{}
	for _, j := range all {
		if j.WaitsOnYou {
			n := NeedsYou{Job: j.ID, Name: j.Name, Repo: j.Repo, Why: j.Waiting, Since: j.Since, WaitKind: j.WaitKind}
			switch j.WaitKind {
			case jobs.WaitTrust:
				n.Note = trustNote
			case jobs.WaitSetup:
				n.Note = setupNote(j.Worker)
			}
			out = append(out, n)
		}
	}
	return out
}
