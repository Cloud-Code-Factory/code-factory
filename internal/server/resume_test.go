package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// resumable is a job as the state has it, with whether Resume applies.
type resumable struct {
	workerJob
	CanResume bool   `json:"canResume"`
	Waiting   string `json:"waiting"`
	Step      string `json:"step"`
}

func resumableNow(t *testing.T, s *testharness.Server, id string) resumable {
	t.Helper()
	var st struct {
		Jobs []resumable `json:"jobs"`
	}
	s.StateNow(&st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("no job %s in the state", id)
	return resumable{}
}

func resume(t *testing.T, s *testharness.Server, id string) (int, job, []byte) {
	t.Helper()
	code, b := s.Post("/api/resume", `{"id":"`+id+`"}`)
	var out struct {
		Job job `json:"job"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("POST /api/resume: %d %s", code, b)
	}
	return code, out.Job, b
}

func stopJob(t *testing.T, s *testharness.Server, id string) {
	t.Helper()
	if code, b := s.Post("/api/stop", `{"id":"`+id+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
}

// hadATurn has job j's session end a turn, so that it has a transcript to go on from, and waits until the pull request
// step has it working again.
func hadATurn(s *testharness.Server, j job) {
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.WaitFor("working on it", func() bool { got, _ := status(s, j.ID); return got == "working" })
}

// stoppedJob is a job on a named account that was stopped after a turn.
func stoppedJob(t *testing.T) (*testharness.Server, job) {
	t.Helper()
	s, j := startedJobOnAnAccount(t)
	hadATurn(s, j)
	stopJob(t, s, j.ID)
	return s, j
}

// resumedJob is stoppedJob resumed, its session running.
func resumedJob(t *testing.T) (*testharness.Server, job) {
	t.Helper()
	s, j := stoppedJob(t)
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	s.WaitFor("the resumed session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	return s, j
}

// claimed counts how often in-progress was put on the issue.
func claimed(s *testharness.Server, number string) int {
	n := 0
	for _, w := range ghWrites(s) {
		if slices.Equal(w, []string{"issue", "edit", number, "--repo", "acme/widgets", "--add-label", "in-progress"}) {
			n++
		}
	}
	return n
}

// refusedResume checks that a resume of j is refused with this name's recorded sentence ("" none), saying why, and left
// the job, its claims and its windows as they were.
func refusedResume(t *testing.T, s *testharness.Server, j job, name, why string) {
	t.Helper()
	before, writes, runs := resumableNow(t, s, j.ID), len(ghWrites(s)), len(s.ClaudeRuns())
	code, _, b := resume(t, s, j.ID)
	if name != "" {
		refusals.Check(t, name, code, b)
	}
	if code != http.StatusConflict || !strings.Contains(string(b), why) {
		t.Errorf("resume: %d %s, want 409 saying %q", code, b, why)
	}
	after := resumableNow(t, s, j.ID)
	if after.Status != before.Status || after.Error != before.Error || after.CanResume != before.CanResume {
		t.Errorf("the job was %+v, and is now %+v", before, after)
	}
	if w := ghWrites(s)[writes:]; len(w) != 0 {
		t.Errorf("gh writes: %q", w)
	}
	if _, ok := jobWindow(t, s, j.Name); ok && before.Status != "working" {
		t.Error("a window was left")
	}
	if n := len(s.ClaudeRuns()); n != runs {
		t.Errorf("claude ran %d more times", n-runs)
	}
}

// Resume on a stopped job claims its issue again, then opens its window with claude going on in the same session: same
// job, worktree, branch and account, and no second job.
func TestResumeGoesOnWithAStoppedJob(t *testing.T) {
	testharness.Parallel(t)
	s, j := stoppedJob(t)
	was := resumableNow(t, s, j.ID)
	if !was.CanResume || was.Status != "stopped" {
		t.Fatalf("stopped: %+v", was)
	}
	code, got, b := resume(t, s, j.ID)
	if code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	if got.Status != "working" || got.ID != j.ID || got.Name != j.Name || got.SessionID != j.SessionID || got.Worktree != j.Worktree ||
		got.Branch != j.Branch || got.Account != "work" || got.Error != "" {
		t.Errorf("resumed %+v, was %+v", got, j)
	}
	s.WaitFor("claude to run again", func() bool { return len(s.ClaudeRuns()) == 2 })
	first, run := s.ClaudeRuns()[0], s.ClaudeRuns()[1]
	if flagValue(run.Args, "--resume") != j.SessionID || slices.Contains(run.Args, "--session-id") || run.Dir != j.Worktree {
		t.Errorf("resumed as %q in %s", run.Args, run.Dir)
	}
	if line := run.Args[len(run.Args)-1]; !strings.Contains(line, "carry on where you left off") || strings.Contains(line, "\n") {
		t.Errorf("its first line: %q", line)
	}
	for _, f := range []string{"-n", "--remote-control", "--model", "--permission-mode", "--plugin-dir", "--settings"} {
		if a, b := flagValue(first.Args, f), flagValue(run.Args, f); a != b || a == "" {
			t.Errorf("%s: %q, then %q", f, a, b)
		}
	}
	if run.Env["CLAUDE_CONFIG_DIR"] != first.Env["CLAUDE_CONFIG_DIR"] {
		t.Errorf("config folder %q, then %q", first.Env["CLAUDE_CONFIG_DIR"], run.Env["CLAUDE_CONFIG_DIR"])
	}
	if claimed(s, "3") != 2 {
		t.Errorf("gh writes: %q", ghWrites(s))
	}
	_, st := stateJob(t, s, j.ID)
	if len(st.Jobs) != 1 || len(st.Repos[0].Queue) != 0 {
		t.Errorf("jobs %+v, queue %+v", st.Jobs, st.Repos[0].Queue)
	}
	if now := resumableNow(t, s, j.ID); now.CanResume {
		t.Error("a live job can be resumed")
	}
	refusedResume(t, s, j, "resumeNotFinished", "it's working")
	if code, _, b := resume(t, s, "nope"); code != http.StatusNotFound {
		t.Errorf("unknown job: %d %s", code, b)
	}
}

// A resumed job's pull request goes on to the merge as any job's.
func TestAResumedJobsPullRequestGoesOnToTheMerge(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumedJob(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	if code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.WaitFor("the merge step", func() bool { return typed(s, j.SessionID, "/code-factory:merge") })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "MERGED"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	if resumableNow(t, s, j.ID).CanResume {
		t.Error("a merged job can be resumed")
	}
}

// A resumed job whose pull request merged meanwhile ends as merged with its first turn.
func TestAResumedJobWithAMergedPullRequestIsMerged(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumedJob(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "MERGED"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
}

// A resumed job with no pull request gets the pull request step once, then is stalled with its window and claim kept; a
// line typed sets it working, and it stalls again.
func TestAResumedJobWithNoPullRequestIsStalled(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumedJob(t)
	steps := func() (n int) {
		for _, l := range s.Typed(j.SessionID) {
			if l == "/code-factory:pull-request" {
				n++
			}
		}
		return n
	}
	before := steps()
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step again", func() bool { return steps() == before+1 })
	s.WaitFor("working on it", func() bool { return jobByID(s, j.ID).Status == "working" })
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("stalled", func() bool { return jobByID(s, j.ID).Status == "stalled" })
	now := resumableNow(t, s, j.ID)
	if !strings.Contains(now.Waiting, "no pull request") || now.CanResume {
		t.Errorf("stalled: %+v", now)
	}
	if _, st := status(s, j.ID); len(st.NeedsYou) != 1 {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if _, ok := jobWindow(t, s, j.Name); !ok {
		t.Error("its window is gone")
	}
	if n := len(releaseComments(s, "3")); n != 1 { // the Stop's
		t.Errorf("%d releases", n)
	}

	s.TypeInto(j.Name, "try the other gauge")
	s.WaitFor("working again", func() bool { return jobByID(s, j.ID).Status == "working" })
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "CLOSED"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("stalled for its closed pull request", func() bool {
		now := resumableNow(t, s, j.ID)
		return now.Status == "stalled" && strings.Contains(now.Waiting, "#12 was closed")
	})
	if n := steps(); n != before+1 {
		t.Errorf("the step was typed %d times since it was resumed", n-before)
	}
}

// A resumed job whose session exits fails as any does, with its claim off, and can be resumed again.
func TestAResumedJobWhoseSessionExitsCanBeResumedAgain(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumedJob(t)
	s.TypeInto(j.Name, "!exit")
	s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	now := resumableNow(t, s, j.ID)
	if now.Error == "" || !now.CanResume || len(releaseComments(s, "3")) != 2 {
		t.Errorf("failed: %+v, releases %q", now, releaseComments(s, "3"))
	}
	code, got, b := resume(t, s, j.ID)
	if code != http.StatusOK || got.Status != "working" || got.Error != "" {
		t.Errorf("resumed again: %d %s", code, b)
	}
}

// Each thing a resume can't go on without refuses it, says so, and changes nothing.
func TestResumeIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, j := stoppedJob(t)

	s.SetIssueLabels("acme/widgets", 3, "ready-for-agent", "in-progress")
	refusedResume(t, s, j, "", "#3 is claimed by something else")
	s.SetIssueLabels("acme/widgets", 3, "ready-for-agent")

	account := s.ClaudeRuns()[0].Env["CLAUDE_CONFIG_DIR"]
	s.SetAuth(`{"loggedIn": false}`)
	refusedResume(t, s, j, "", "isn't signed in")
	s.SetAuth(`{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "subscriptionType": "max"}`)

	projects := filepath.Join(account, "projects")
	if err := os.Rename(projects, projects+"-away"); err != nil {
		t.Fatal(err)
	}
	refusedResume(t, s, j, "", "its session's transcript is gone")
	if err := os.Rename(projects+"-away", projects); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(j.Worktree, j.Worktree+"-away"); err != nil {
		t.Fatal(err)
	}
	refusedResume(t, s, j, "", "is gone")
	if err := os.Rename(j.Worktree+"-away", j.Worktree); err != nil {
		t.Fatal(err)
	}

	s.CloseIssue("acme/widgets", 3)
	refusedResume(t, s, j, "resumeIssueClosed", "#3 is closed")

	if code, b := s.Post("/api/dismiss", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", code, b)
	}
	code, _, b := resume(t, s, j.ID)
	if code != http.StatusConflict || !strings.Contains(string(b), "dismissed") {
		t.Errorf("dismissed: %d %s", code, b)
	}
}

// A job started since on the same issue has it: the resume names that job.
func TestResumeIsRefusedWhileAnotherJobHasTheIssue(t *testing.T) {
	testharness.Parallel(t)
	s, j := stoppedJob(t)
	code, other, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	s.WaitFor("the started session", func() bool { return strings.Contains(s.Screen(other.Name), "fake claude: session") })
	refusedResume(t, s, j, "", "job "+other.Name+" has #3 now")
}

// Resumes and a Start on the same issue at the same time leave one live job, claimed once.
func TestResumesAndAStartAtOnceLeaveOneJob(t *testing.T) {
	testharness.Parallel(t)
	s, j := stoppedJob(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	worked := 0
	for _, call := range [][2]string{{"/api/resume", `{"id":"` + j.ID + `"}`}, {"/api/resume", `{"id":"` + j.ID + `"}`},
		{"/api/start", `{"repo":"acme/widgets","number":3}`}} {
		wg.Go(func() {
			code, b := s.Post(call[0], call[1])
			mu.Lock()
			defer mu.Unlock()
			if code == http.StatusOK {
				worked++
			} else if code != http.StatusConflict {
				t.Errorf("%s: %d %s", call[0], code, b)
			}
		})
	}
	wg.Wait()
	var st struct {
		Jobs []flowJob `json:"jobs"`
	}
	s.GetJSON("/api/state", &st)
	live := 0
	for _, x := range st.Jobs {
		if x.Live {
			live++
		}
	}
	if worked != 1 || live != 1 || claimed(s, "3") != 2 {
		t.Errorf("%d worked, %d live, claimed %d times in all", worked, live, claimed(s, "3"))
	}
}

// A claim that never came off as the job ended is the job's own still: it isn't put on again.
func TestResumeKeepsAClaimThatNeverCameOff(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	hadATurn(s, j)
	s.Refuse("acme/widgets", 3, false, true)
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusBadGateway {
		t.Fatalf("stop: %d %s", code, b)
	}
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	if n := claimed(s, "3"); n != 1 {
		t.Errorf("claimed %d times", n)
	}
	s.Refuse("acme/widgets", 3, false, false)
	stopJob(t, s, j.ID)
	if !released(s, "3") {
		t.Error("its claim didn't come off as it was stopped again")
	}
}

// Only the claims GitHub kept on as a group's job ended are the job's own still: another of its issues, claimed by
// something else since, refuses the resume.
func TestResumeKnowsWhichOfAGroupsClaimsCameOff(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroupOnAnAccount(t)
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	s.Refuse("acme/widgets", 12, false, true)
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusBadGateway {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.Refuse("acme/widgets", 12, false, false)
	s.SetIssueLabels("acme/widgets", 11, "ready-for-agent", "in-progress")
	refusedResume(t, s, j, "", "#11 is claimed by something else")
	s.SetIssueLabels("acme/widgets", 11, "ready-for-agent")
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	if n := claimed(s, "12"); n != 2 {
		t.Errorf("#12 claimed %d times, want 2: its last claim never came off", n)
	}
}

// A window that doesn't open leaves the job as it was, its claim off again.
func TestAResumeWhoseWindowFailsLetsTheClaimGo(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroupOnAnAccount(t)
	if err := os.RemoveAll(filepath.Join(s.Dir, "launch")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "launch"), nil, 0o600); err != nil { // no launch file can be written
		t.Fatal(err)
	}
	code, _, b := resume(t, s, j.ID)
	if code != http.StatusBadGateway || !strings.Contains(string(b), "resuming its session") {
		t.Fatalf("resume: %d %s", code, b)
	}
	now := resumableNow(t, s, j.ID)
	if now.Status != "stopped" || !now.CanResume {
		t.Errorf("the job: %+v", now)
	}
	for _, n := range []string{"11", "12", "13"} {
		if c := releaseComments(s, n); len(c) != 2 || !strings.Contains(c[1], "couldn't be resumed") {
			t.Errorf("#%s's releases: %q", n, c)
		}
	}
}

// startedGroupOnAnAccount is a stopped group job on a named account.
func startedGroupOnAnAccount(t *testing.T) (*testharness.Server, job) {
	t.Helper()
	ready := []string{"ready-for-agent"}
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), IssuesPerGroup: 3, Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Issues: map[string][]testharness.Issue{"acme/widgets": {
			{Number: 11, Title: "One", Labels: ready}, {Number: 12, Title: "Two", Labels: ready}, {Number: 13, Title: "Three", Labels: ready}}},
	})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[11,12,13]}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	hadATurn(s, j)
	stopJob(t, s, j.ID)
	return s, j
}

// A job that failed before its session opened has none to resume.
func TestAJobWhoseSessionNeverOpenedCantBeResumed(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	s.SetAuth(`{"loggedIn": false}`)
	if code, _, _ := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusConflict {
		t.Fatalf("start: %d", code)
	}
	var st jobsState
	s.GetJSON("/api/state", &st)
	j := st.Jobs[0]
	if resumableNow(t, s, j.ID).CanResume {
		t.Error("it can be resumed")
	}
	refusedResume(t, s, j, "", "before its session started")
}

// A job stopped while claude still asked whether to trust the folder has no session yet, so nothing to resume.
func TestAJobStoppedAtTheTrustCheckCantBeResumed(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	s.TypeInto(j.Name, "!trust")
	s.WaitFor("the trust check in Needs you", func() bool {
		var st needsYouState
		s.GetJSON("/api/state", &st)
		return len(st.NeedsYou) == 1 && st.NeedsYou[0].Kind == "trust"
	})
	stopJob(t, s, j.ID)
	if resumableNow(t, s, j.ID).CanResume {
		t.Error("it can be resumed")
	}
	refusedResume(t, s, j, "", "before its session started")
}

// The transcript a resumed session goes on with is there from before: until its first line is taken, a still startup
// screen isn't an ended turn. Once it has run a turn, a lost Stop ends it as before.
func TestAResumedSessionStillStartingHasntEndedItsTurn(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumedJob(t)
	before := len(s.Typed(j.SessionID))
	s.TypeInto(j.Name, "!starting")
	time.Sleep(15 * testharness.ScreenCheck)
	if got := jobByID(s, j.ID).Status; got != "working" || len(s.Typed(j.SessionID)) != before+1 {
		t.Fatalf("a session that hadn't taken its first line was taken for an ended turn: %q, typed %q", got, s.Typed(j.SessionID))
	}
	s.TypeInto(j.Name, "!stop-lost")
	s.WaitFor("the pull request step", func() bool {
		typed := s.Typed(j.SessionID)
		return typed[len(typed)-1] == "/code-factory:pull-request"
	})
}

// A resumed job's earlier failure no longer counts towards the failed-jobs pause; its next one does.
func TestAResumedJobsEarlierFailureDoesntPauseAuto(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), SessionsAtOnce: 2, Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Issues:   map[string][]testharness.Issue{"acme/widgets": specs(3, 5)},
	})
	if code, b := s.Post("/api/pause", `{"on":true}`); code != http.StatusOK { // Auto starts nothing by itself
		t.Fatalf("pause: %d %s", code, b)
	}
	setAuto(t, s, true)
	running := func(j job) {
		s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	}
	exits := func(j job) {
		s.TypeInto(j.Name, "!exit")
		s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	}
	started := func(n string) job {
		code, j, msg := start(t, s, `{"repo":"acme/widgets","number":`+n+`}`)
		if code != http.StatusOK {
			t.Fatalf("start: %d %s", code, msg)
		}
		running(j)
		return j
	}
	first := started("3")
	hadATurn(s, first)
	exits(first)
	if code, _, b := resume(t, s, first.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	running(first)
	exits(started("5"))
	time.Sleep(3 * testharness.Refresh)
	if p := autoNow(t, s).Repos[0].Pauses; len(p) != 0 {
		t.Fatalf("paused with one of the two running again: %+v", p)
	}
	exits(first)
	s.WaitFor("Auto to pause", func() bool { return len(autoNow(t, s).Repos[0].Pauses) == 1 })
}

// resumableOnWorker is a job on the worker, on a named account, stopped after a turn.
func resumableOnWorker(t *testing.T) (*testharness.Server, workerJob) {
	t.Helper()
	s, _ := onWorker(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	j := startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	s.TypeIntoWorker(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.WaitFor("working on it", func() bool { return workerJobNow(t, s, j.ID).Status == "working" })
	return s, j
}

// A job on a worker goes on there, in its own session and worktree. The hooks its spool holds from before aren't handled
// again, and those that come after are.
func TestResumeOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumableOnWorker(t)
	// One the Mac never read, as it came with the job's end: read again, it would end the resumed job's turn.
	stopJob(t, s, j.ID)
	spool, err := os.OpenFile(filepath.Join(s.WorkerHome, ".code-factory", "spool", j.ID+".jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spool.WriteString(`{"hook_event_name":"Stop","last_assistant_message":"Done.","background_tasks":[]}` + "\n"); err != nil {
		t.Fatal(err)
	}
	spool.Close()
	code, _, b := resume(t, s, j.ID)
	if code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	s.WaitFor("claude to run again", func() bool { return len(s.ClaudeRuns()) == 2 })
	run := s.ClaudeRuns()[1]
	if flagValue(run.Args, "--resume") != j.SessionID || slices.Contains(run.Args, "--session-id") || run.Dir != j.Worktree ||
		run.Env["HOME"] != s.WorkerHome {
		t.Errorf("resumed as %q in %s (HOME %s)", run.Args, run.Dir, run.Env["HOME"])
	}
	if !slices.Contains(windowNames(t, s, true), j.Name) || slices.Contains(windowNames(t, s, false), j.Name) {
		t.Errorf("windows: the worker's %q, the Mac's %q", windowNames(t, s, true), windowNames(t, s, false))
	}
	time.Sleep(10 * testharness.ScreenCheck)
	if now := workerJobNow(t, s, j.ID); now.Status != "working" || now.Worker != "cf-test" || now.Worktree != j.Worktree {
		t.Errorf("resumed: %+v", now)
	}
	s.TypeIntoWorker(j.Name, "!stop")
	steps := func() (n int) {
		for _, l := range s.Typed(j.SessionID) {
			if l == "/code-factory:pull-request" {
				n++
			}
		}
		return n
	}
	s.WaitFor("the pull request step again", func() bool { return steps() == 2 })
}

// A job stopped while its worker was away can't be resumed until its old window there has gone.
func TestResumeWaitsForTheOldWindowOnAWorkerThatWasAway(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumableOnWorker(t)
	s.WorkerDown(true)
	s.WaitFor("the worker to be seen down", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	stopJob(t, s, j.ID)
	refusedResumeOnWorker(t, s, j.ID, "its old window on cf-test is still to be ended")
	s.WorkerDown(false)
	s.WaitFor("the job to be resumed", func() bool {
		code, _, b := resume(t, s, j.ID)
		if code != http.StatusOK && code != http.StatusConflict {
			t.Fatalf("resume: %d %s", code, b)
		}
		return code == http.StatusOK
	})
}

// A worker that can't be reached refuses the resume, with nothing claimed.
func TestResumeIsRefusedWhileItsWorkerIsAway(t *testing.T) {
	testharness.Parallel(t)
	s, j := resumableOnWorker(t)
	stopJob(t, s, j.ID)
	s.WorkerDown(true)
	refusedResumeOnWorker(t, s, j.ID, "cf-test")
}

func refusedResumeOnWorker(t *testing.T, s *testharness.Server, id, why string) {
	t.Helper()
	writes := len(ghWrites(s))
	code, _, b := resume(t, s, id)
	if code != http.StatusConflict || !strings.Contains(string(b), why) {
		t.Errorf("resume: %d %s, want 409 saying %q", code, b, why)
	}
	if w := ghWrites(s)[writes:]; len(w) != 0 {
		t.Errorf("gh writes: %q", w)
	}
	if now := workerJobNow(t, s, id); now.Status != "stopped" {
		t.Errorf("the job: %+v", now)
	}
}

// A job resumed on a cloud worker gets a new grant, which the end of its old one leaves alone.
func TestResumeOnACloudWorkerGetsANewGrant(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	j := startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	// The fake session writes no transcript on the default account.
	enc := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, j.Worktree)
	dir := filepath.Join(s.WorkerHome, ".claude", "projects", enc)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, j.SessionID+".jsonl"), []byte("{\"type\":\"user\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stopJob(t, s, j.ID)
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK { // at once, as the old grant ends
		t.Fatalf("resume: %d %s", code, b)
	}
	s.WaitFor("claude to run again", func() bool { return len(s.ClaudeRuns()) == 2 })
	out := shell(t, s, j, "gh pr create --repo acme/widgets --head "+j.Branch+" --title Gears --body Built")
	if !strings.HasSuffix(out, "exit 0\n") {
		t.Errorf("gh in the resumed job: %q", out)
	}
	if g := fake.Grants(); len(g) == 0 || g[len(g)-1].Revoked || g[len(g)-1].Job != j.ID {
		t.Errorf("grants %+v", g)
	}
}

// A resumed session gets the Node its worktree's .nvmrc asks for, as a start's does, and one that isn't installed is
// said once, however often the job is resumed.
func TestAResumedJobSaysOnceThatItsNodeIsntInstalled(t *testing.T) {
	testharness.Parallel(t)
	s, j := stoppedJob(t)
	if err := os.WriteFile(filepath.Join(j.Worktree, ".nvmrc"), []byte("24.3.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const says = "The repo's .nvmrc asks for Node 24.3.0, which isn't installed in nvm, so this started on the default Node."
	for range 2 {
		if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
			t.Fatalf("resume: %d %s", code, b)
		}
		var st noticesState
		s.GetJSON("/api/state", &st)
		if len(st.Jobs) != 1 || strings.Count(st.Jobs[0].Notice, says) != 1 {
			t.Errorf("jobs: %+v", st.Jobs)
		}
		stopJob(t, s, j.ID)
	}
	if err := os.Remove(filepath.Join(j.Worktree, ".nvmrc")); err != nil { // as good as installed: nothing is missing now
		t.Fatal(err)
	}
	if code, _, b := resume(t, s, j.ID); code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, b)
	}
	var st noticesState
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || strings.Contains(st.Jobs[0].Notice, says) {
		t.Errorf("still said once it no longer holds: %+v", st.Jobs)
	}
}
