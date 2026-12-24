package server

import (
	"cmp"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
)

// trustNote is the Needs you note on a folder-trust check: Claude Code keeps the answer for the repository.
const trustNote = "Trusting it covers the whole repository: later jobs in this repo on this account won't ask again."

// setupNote is the Needs you note on Claude Code's first-run setup, for a job, or a terminal, on worker (empty: this
// machine).
func setupNote(worker string, terminal bool) string {
	where, whose, then := "the Mac", "The job's account", "the job's terminal"
	if worker != "" {
		where = worker
	}
	after := " The job goes on once its session starts working."
	if terminal {
		whose, then, after = "Its account", "its window", ""
	}
	return whose + " hasn't finished Claude Code's first-run setup on " + where + ". Finish it there in " + then +
		" (pick a theme, sign in): Code Factory never answers these screens." + after
}

// waitNote is what to know before answering a wait of kind, or "".
func waitNote(kind, worker string, terminal bool) string {
	switch kind {
	case jobs.WaitTrust:
		return trustNote
	case jobs.WaitSetup:
		return setupNote(worker, terminal)
	}
	return ""
}

// needsYou is the Needs you list: the jobs and the terminals waiting on you, the longest waiting first.
func needsYou(all []Job, terms []BlankTerminal) []NeedsYou {
	out := []NeedsYou{}
	for _, j := range all {
		if j.WaitsOnYou {
			note := waitNote(j.WaitKind, j.Worker, false)
			if j.NothingToBuild {
				note = j.Error // why its Close or End job didn't finish
			}
			out = append(out, NeedsYou{Job: j.ID, Name: j.Name, Repo: j.Repo, Why: j.Waiting, Since: j.Since, WaitKind: j.WaitKind,
				Note: note})
		}
	}
	for _, t := range terms {
		if t.WaitKind != "" {
			out = append(out, NeedsYou{Terminal: t.ID, Name: t.Name, Repo: t.Repo, Why: t.Waiting, Since: t.WaitSince, WaitKind: t.WaitKind,
				Note: waitNote(t.WaitKind, t.Worker, true)})
		}
	}
	// Since is UTC in one fixed layout, so its text sorts as its time.
	slices.SortStableFunc(out, func(a, b NeedsYou) int { return cmp.Compare(a.Since, b.Since) })
	return out
}
