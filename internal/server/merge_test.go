package server_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// typed is whether line was typed into the job's session (as one line, by the dispatcher or anyone).
func typed(s *testharness.Server, sessionID, line string) bool {
	return slices.Contains(s.Typed(sessionID), line)
}

// A work turn that ends with no pull request gets /code-factory:pull-request typed in, and the job works on.
func TestATurnWithNoPullRequestGetsThePullRequestStep(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.WaitFor("working on it", func() bool { got, _ := status(s, j.ID); return got == "working" })
}

// A work turn that ends with a pull request open gets no pull request step: under Merge Ask it waits for the Merge
// click, in Needs you, and nothing is typed.
func TestATurnWithAPullRequestWaitsForTheMergeClick(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branchOf(s, j.ID), State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { got, _ := status(s, j.ID); return got == "awaiting-merge" })
	if typed(s, j.SessionID, "/code-factory:pull-request") || typed(s, j.SessionID, "/code-factory:merge") {
		t.Errorf("typed: %q", s.Typed(j.SessionID))
	}
	_, st := status(s, j.ID)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Job != j.ID || !strings.Contains(st.NeedsYou[0].Why, "Merge") {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if got := jobByID(s, j.ID); !got.Live || !got.WaitsOnYou || !got.CanMerge || got.Failed {
		t.Errorf("what its status means: %+v", got)
	}
}

// branchOf is the job's branch as the API lists it.
func branchOf(s *testharness.Server, id string) string {
	var st jobsState
	s.GetJSON("/api/state", &st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return j.Branch
		}
	}
	return ""
}

// flowJob is a job as the flow's tests read it from the API.
type flowJob struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Failed   bool   `json:"failed"`
	Error    string `json:"error"`
	Worktree string `json:"worktree"`
	PR       int    `json:"pr"`
	PRURL    string `json:"prUrl"`
	PRDraft  bool   `json:"prDraft"`
	Note     string `json:"note"`
	// What its status means, as the server tells the page.
	Live       bool `json:"live"`
	WaitsOnYou bool `json:"waitsOnYou"`
	CanMerge   bool `json:"canMerge"`
}

func jobByID(s *testharness.Server, id string) flowJob {
	var st struct {
		Jobs []flowJob `json:"jobs"`
	}
	s.GetJSON("/api/state", &st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return j
		}
	}
	return flowJob{}
}

// awaitingMerge is a started job whose pull request is open and waits for the Merge click.
func awaitingMerge(t *testing.T) (*testharness.Server, job, string) {
	t.Helper()
	s, j := startedJob(t)
	branch := branchOf(s, j.ID)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	return s, j, branch
}

// The Merge click types /code-factory:merge into the session; the job is merging and out of Needs you.
func TestTheMergeClickTypesTheMergeStep(t *testing.T) {
	testharness.Parallel(t)
	s, j, _ := awaitingMerge(t)
	code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`)
	if code != 200 {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.WaitFor("the merge step", func() bool { return typed(s, j.SessionID, "/code-factory:merge") })
	if got, st := status(s, j.ID); got != "merging" || len(st.NeedsYou) != 0 {
		t.Errorf("after the click: %q %+v", got, st.NeedsYou)
	}
	code, b = s.Post("/api/merge", `{"id":"`+j.ID+`"}`)
	refusals.Check(t, "mergeNotWaiting", code, b) // a second click
	if code, _ := s.Post("/api/merge", `{"id":"nope"}`); code != 404 {
		t.Errorf("no such job: %d", code)
	}
}

// Under Merge Auto the merge step is typed with no click.
func TestMergeAutoTypesTheMergeStepByItself(t *testing.T) {
	testharness.Parallel(t)
	folder := testharness.GitRepo(t)
	s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: folder, Merge: "auto"}}})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != 200 {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the merge step", func() bool { return typed(s, j.SessionID, "/code-factory:merge") })
	s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 0 {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

// merging is a job whose merge step was clicked and runs.
func merging(t *testing.T) (*testharness.Server, job, string) {
	t.Helper()
	s, j, branch := awaitingMerge(t)
	if code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`); code != 200 {
		t.Fatalf("merge: %d %s", code, b)
	}
	return s, j, branch
}

// A pull request gh pr view reports merged releases the job's claims, ends its session and removes its clean
// worktree.
func TestAMergedPullRequestReleasesTheClaimsAndRemovesACleanWorktree(t *testing.T) {
	testharness.Parallel(t)
	s, j, branch := merging(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
	s.TypeInto(j.Name, `!stop Squash-merged.\nMERGED: https://github.com/acme/widgets/pull/12`)
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	got := jobByID(s, j.ID)
	if !released(s, "3") {
		t.Errorf("claims not released: %q", ghWrites(s))
	}
	if _, err := os.Stat(got.Worktree); !os.IsNotExist(err) {
		t.Errorf("worktree %s still there (%v); note %q", got.Worktree, err, got.Note)
	}
	if s.Screen(j.Name) != "" {
		t.Errorf("its window is still there")
	}
	if got.Failed || got.PR != 12 {
		t.Errorf("job: %+v", got)
	}
}

// A worktree with unsaved work in it stays after the merge.
func TestAMergedPullRequestKeepsADirtyWorktree(t *testing.T) {
	testharness.Parallel(t)
	s, j, branch := merging(t)
	wt := jobByID(s, j.ID).Worktree
	if err := os.WriteFile(filepath.Join(wt, "notes.txt"), []byte("unsaved"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
	s.TypeInto(j.Name, `!stop MERGED: https://github.com/acme/widgets/pull/12`)
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	if _, err := os.Stat(filepath.Join(wt, "notes.txt")); err != nil {
		t.Errorf("the dirty worktree went: %v", err)
	}
	if !released(s, "3") {
		t.Errorf("claims not released: %q", ghWrites(s))
	}
}

// The session's word isn't enough: a merge step that ends with its pull request still open is stuck, with the
// merge skill's reason, in Needs you, and counts as a failed job. Its claims stay.
func TestAStuckMergeWaitsInNeedsYouAsAFailedJob(t *testing.T) {
	testharness.Parallel(t)
	s, j, _ := merging(t)
	s.TypeInto(j.Name, `!stop Three fix rounds spent.\nMERGE STUCK: CI test job still fails after 3 rounds`)
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	got := jobByID(s, j.ID)
	if !got.Failed {
		t.Errorf("not counted as failed: %+v", got)
	}
	_, st := status(s, j.ID)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != "CI test job still fails after 3 rounds" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if released(s, "3") {
		t.Errorf("claims released: %q", ghWrites(s))
	}
	s.WaitFor("a notification", func() bool {
		return slices.ContainsFunc(s.Notifications(), func(n []string) bool { return strings.Contains(strings.Join(n, " "), "3 rounds") })
	})
}

// A merge step that says MERGED while GitHub says open is stuck too.
func TestAMergeClaimedButNotMergedIsStuck(t *testing.T) {
	testharness.Parallel(t)
	s, j, _ := merging(t)
	s.TypeInto(j.Name, `!stop MERGED: https://github.com/acme/widgets/pull/12`)
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	if got := jobByID(s, j.ID); !strings.Contains(got.Error, "open") {
		t.Errorf("job: %+v", got)
	}
}

// A merge step that ends saying neither MERGED nor MERGE STUCK, its pull request still open, is stuck with a reason
// that says what is known and where to look.
func TestAMergeThatEndsWithoutAResultSaysWhereToLook(t *testing.T) {
	testharness.Parallel(t)
	s, j, _ := merging(t)
	s.TypeInto(j.Name, `!stop`)
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	want := "the merge step stopped without saying merged or stuck; its pull request is still open — check its window"
	_, st := status(s, j.ID)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != want {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

// The merge skill waits on CI and the Claude review in background shells: its turn ends with them still running,
// with no MERGED or MERGE STUCK line. That isn't the merge's end: the job stays merging, out of Needs you, whether
// the Stop hook lists the shells or only the screen says they run (even when that line is drawn just after the hook
// arrives), through the screen checks too. Once the shells finish and the session says MERGED, the flow goes
// on as ever.
func TestAMergeWaitingOnBackgroundShellsStaysMerging(t *testing.T) {
	testharness.Parallel(t)
	for _, cue := range []string{"!stop-shells", "!stop-shells-unlisted", "!stop-shells-late"} {
		t.Run(cue, func(t *testing.T) {
			s, j, branch := merging(t)
			s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
			s.TypeInto(j.Name, cue)
			s.WaitFor("the hook", func() bool {
				return slices.ContainsFunc(s.HookPosts(), func(p testharness.HookPost) bool { return p.Event == "Stop" })
			})
			time.Sleep(8 * testharness.ScreenCheck)
			if got, st := status(s, j.ID); got != "merging" || len(st.NeedsYou) != 0 {
				t.Errorf("with background shells running: %q %+v", got, st.NeedsYou)
			}

			s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
			s.TypeInto(j.Name, `!stop MERGED: https://github.com/acme/widgets/pull/12`)
			s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
		})
	}
}

// The pull request step's turn ending with still no pull request is a failed job: its claims are released.
func TestNoPullRequestAfterThePullRequestStepIsAFailedJob(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	got := jobByID(s, j.ID)
	if !got.Failed || !strings.Contains(got.Error, "no pull request from "+branchOf(s, j.ID)) {
		t.Errorf("job: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("claims not released: %q", ghWrites(s))
	}
	s.WaitFor("a notification that it failed", func() bool {
		return slices.ContainsFunc(s.Notifications(), func(n []string) bool {
			all := strings.Join(n, " ")
			return strings.Contains(all, j.Name+" failed") && strings.Contains(all, "no pull request")
		})
	})
}

// A session that moved its worktree to a branch of its own (an implement skill's integration branch) and opened its
// pull request from there still has it found: the job takes that branch, and the flow goes on as usual.
func TestAPullRequestFromTheWorktreesOwnBranchIsFound(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	wt := jobByID(s, j.ID).Worktree
	if out, err := exec.Command("git", "-C", wt, "checkout", "-q", "-b", "issues/3").CombinedOutput(); err != nil {
		t.Fatalf("git checkout: %v: %s", err, out)
	}
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: "issues/3", State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	if got := jobByID(s, j.ID); got.PR != 12 || branchOf(s, j.ID) != "issues/3" {
		t.Errorf("job: %+v, branch %q", got, branchOf(s, j.ID))
	}
	if typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Errorf("typed: %q", s.Typed(j.SessionID))
	}
}

// A pull request merged outside the session (by hand on GitHub) while its job waits for the Merge click is noticed
// on the next refresh: the job is merged, its claims released, its clean worktree removed.
func TestAPullRequestMergedElsewhereIsNoticed(t *testing.T) {
	testharness.Parallel(t)
	s, j, branch := awaitingMerge(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	got := jobByID(s, j.ID)
	if !released(s, "3") {
		t.Errorf("claims not released: %q", ghWrites(s))
	}
	if _, err := os.Stat(got.Worktree); !os.IsNotExist(err) {
		t.Errorf("worktree %s still there (%v); note %q", got.Worktree, err, got.Note)
	}
	if _, st := status(s, j.ID); len(st.NeedsYou) != 0 {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

// So is one merged while its merge is stuck.
func TestAStuckMergeMergedElsewhereIsNoticed(t *testing.T) {
	testharness.Parallel(t)
	s, j, branch := merging(t)
	s.TypeInto(j.Name, `!stop MERGE STUCK: CI still fails`)
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	if got := jobByID(s, j.ID); got.Failed || got.Error != "" || !released(s, "3") {
		t.Errorf("job: %+v; writes %q", got, ghWrites(s))
	}
}
