package server_test

import (
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A pull request from another repository under the job's branch name isn't the job's, whatever its state: the turn's
// end gets the pull request step as with none, and the job neither fails nor shows it.
func TestACrossRepositoryPullRequestIsNotTheJobs(t *testing.T) {
	testharness.Parallel(t)
	for _, state := range []string{"CLOSED", "OPEN", "MERGED"} {
		t.Run(state, func(t *testing.T) {
			s, j := startedJob(t)
			s.SetPRs("acme/widgets", testharness.PR{Number: 13, Head: branchOf(s, j.ID), State: state, CrossRepository: true})
			s.TypeInto(j.Name, "!stop")
			s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
			s.WaitFor("working on it", func() bool { return jobByID(s, j.ID).Status == "working" })
			if got := jobByID(s, j.ID); got.Failed || got.PR != 0 {
				t.Errorf("job: %+v", got)
			}
		})
	}
}

// The repo's own pull request for the branch is the job's, however many newer ones other repositories have opened
// under the same branch name.
func TestCrossRepositoryPullRequestsDontHideTheJobsOwn(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	branch := branchOf(s, j.ID)
	prs := []testharness.PR{{Number: 12, Head: branch, State: "OPEN"}}
	for n := 13; n < 1500; n++ {
		prs = append(prs, testharness.PR{Number: n, Head: branch, State: "CLOSED", CrossRepository: true})
	}
	s.SetPRs("acme/widgets", prs...)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	if got := jobByID(s, j.ID); got.PR != 12 {
		t.Errorf("job: %+v", got)
	}

	// Its own merging is noticed past them too.
	prs[0].State = "MERGED"
	s.SetPRs("acme/widgets", prs...)
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	if got := jobByID(s, j.ID); got.PR != 12 {
		t.Errorf("job: %+v", got)
	}
}
