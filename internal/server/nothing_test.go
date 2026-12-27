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

type nothingJob struct {
	flowJob
	Name           string `json:"name"`
	Waiting        string `json:"waiting"`
	NothingToBuild bool   `json:"nothingToBuild"`
	Built          []int  `json:"built"`
}

type nothingState struct {
	Jobs     []nothingJob `json:"jobs"`
	NeedsYou []struct {
		Job  string `json:"job"`
		Why  string `json:"why"`
		Note string `json:"note"`
	} `json:"needsYou"`
	Repos []struct {
		SlotsHeld int `json:"slotsHeld"`
		Pauses    []struct {
			Kind string `json:"kind"`
		} `json:"pauses"`
	} `json:"repos"`
}

func nothingNow(s *testharness.Server, id string) (nothingJob, nothingState) {
	var st nothingState
	s.StateNow(&st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return j, st
		}
	}
	return nothingJob{}, st
}

// startedGroup is a started job for the issue group #11, #12, #13 of acme/widgets, which also has #20.
func startedGroup(t *testing.T, o testharness.Options) (*testharness.Server, job) {
	t.Helper()
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), IssuesPerGroup: 3}}
	ready := []string{"ready-for-agent"}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": {
		{Number: 11, Title: "One", Labels: ready}, {Number: 12, Title: "Two", Labels: ready},
		{Number: 13, Title: "Three", Labels: ready}, {Number: 20, Title: "Not ready"},
	}}
	s := testharness.Start(t, o)
	code, j, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[11,12,13]}`)
	if code != 200 {
		t.Fatalf("start: %d %q", code, msg)
	}
	if !slices.Equal(j.Numbers, []int{11, 12, 13}) {
		t.Fatalf("numbers: %v", j.Numbers)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	return s, j
}

// reports has job j's session end its turn on line, and waits until it waits with nothing to build.
func reports(s *testharness.Server, j job, line string) nothingJob {
	s.TypeInto(j.Name, "!stop Looked at every issue.\\n\\n"+line)
	s.WaitFor("nothing to build", func() bool { got, _ := nothingNow(s, j.ID); return got.Status == "nothing-to-build" })
	got, _ := nothingNow(s, j.ID)
	return got
}

// reportsAgain sets j's session working and has it report anew.
func reportsAgain(s *testharness.Server, j job, line string) nothingJob {
	s.TypeInto(j.Name, "look again")
	s.WaitFor("working", func() bool { got, _ := nothingNow(s, j.ID); return got.Status == "working" })
	return reports(s, j, line)
}

// closeComments is the body of each closing comment on the issue.
func closeComments(s *testharness.Server, number int) []string {
	var out []string
	for _, c := range s.Comments("acme/widgets", number) {
		if strings.Contains(c, "Code Factory closed this") {
			out = append(out, c)
		}
	}
	return out
}

// A report of nothing to build after the work turn waits on you with its reason, holds no slot, isn't failed, offers
// only the job's own issues, and gets no pull request step. Close closes exactly those, each with a comment that gives
// the reason, takes every claim off, and ends the job, which is neither failed nor merged; its worktree stays.
func TestCloseEndsAJobWithNothingToBuild(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{})
	got := reports(s, j, "NOTHING TO BUILD (#11, #13, #20): merged by hand in #9")
	if !got.Live || !got.WaitsOnYou || got.CanMerge || got.Failed || !got.NothingToBuild || got.Waiting != "merged by hand in #9" || !slices.Equal(got.Built, []int{11, 13}) {
		t.Errorf("job: %+v", got)
	}
	_, st := nothingNow(s, j.ID)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != "merged by hand in #9" || st.NeedsYou[0].Note != "" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if st.Repos[0].SlotsHeld != 0 {
		t.Errorf("slots held: %d", st.Repos[0].SlotsHeld)
	}
	if typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Error("the pull request step was typed")
	}
	for _, n := range []int{11, 12, 13} {
		if s.IssueState("acme/widgets", n) != "OPEN" {
			t.Errorf("#%d closed without a click", n)
		}
	}
	code, b := s.Post("/api/close-built", `{"id":"`+j.ID+`","numbers":[11]}`)
	refusals.Check(t, "closeBuiltChanged", code, b, j.Name, "widgets-issues-11")

	if code, b := s.Post("/api/close-built", `{"id":"`+j.ID+`","numbers":[11,13]}`); code != 200 {
		t.Fatalf("close: %d %s", code, b)
	}
	for n, want := range map[int]string{11: "CLOSED", 12: "OPEN", 13: "CLOSED", 20: "OPEN"} {
		if got := s.IssueState("acme/widgets", n); got != want {
			t.Errorf("#%d is %s, want %s", n, got, want)
		}
		c := closeComments(s, n)
		if want == "CLOSED" && (len(c) != 1 || !strings.HasPrefix(c[0], "<!-- code-factory:claim -->\n") || !strings.HasSuffix(c[0], "merged by hand in #9")) || want == "OPEN" && len(c) != 0 {
			t.Errorf("#%d closing comments: %q", n, c)
		}
	}
	for _, n := range []string{"11", "12", "13"} {
		if !released(s, n) || len(releaseComments(s, n)) != 1 {
			t.Errorf("#%s not released once: %q", n, releaseComments(s, n))
		}
	}
	got, st = nothingNow(s, j.ID)
	if got.Status != "stopped" || got.Failed || got.Live || got.NothingToBuild || got.Error != "" || got.Note != "closed #11 #13: merged by hand in #9" || len(st.NeedsYou) != 0 {
		t.Errorf("ended: %+v, needs you %+v", got, st.NeedsYou)
	}
	if _, err := os.Stat(got.Worktree); err != nil {
		t.Errorf("worktree: %v", err)
	}
	s.WaitFor("the window to go", func() bool { return !slices.Contains(windowNames(t, s, false), j.Name) })
}

// What GitHub refuses keeps the job waiting, with the error on it and in Needs you, and another click does what is
// left: no second comment on an issue, be its closing or its release that was refused.
func TestCloseFinishesWhatGitHubRefused(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{})
	reports(s, j, "NOTHING TO BUILD (#11, #12): merged in #9")
	body := `{"id":"` + j.ID + `","numbers":[11,12]}`
	waits := func(why string) {
		t.Helper()
		code, b := s.Post("/api/close-built", body)
		if code != 502 || !strings.Contains(string(b), why) {
			t.Fatalf("close: %d %s, want 502 with %q", code, b, why)
		}
		got, st := nothingNow(s, j.ID)
		if got.Status != "nothing-to-build" || !strings.Contains(got.Error, why) || len(st.NeedsYou) != 1 || st.NeedsYou[0].Note != got.Error {
			t.Fatalf("job %+v, needs you %+v", got, st.NeedsYou)
		}
	}
	s.Refuse("acme/widgets", 12, true, false)
	waits("closing #12")
	if s.IssueState("acme/widgets", 11) != "CLOSED" || s.IssueState("acme/widgets", 12) != "OPEN" || released(s, "11") {
		t.Error("want #11 closed, #12 open, nothing released")
	}
	s.Refuse("acme/widgets", 12, false, false)
	s.Refuse("acme/widgets", 13, false, true)
	waits("releasing its claims")
	s.Refuse("acme/widgets", 13, false, false)
	if code, b := s.Post("/api/close-built", body); code != 200 {
		t.Fatalf("last close: %d %s", code, b)
	}
	if got, _ := nothingNow(s, j.ID); got.Status != "stopped" || got.Error != "" {
		t.Errorf("ended: %+v", got)
	}
	for n, closed := range map[int]int{11: 1, 12: 1, 13: 0} {
		var rel int
		for _, c := range s.Comments("acme/widgets", n) {
			if strings.Contains(c, "released this") {
				rel++
			}
		}
		if got := len(closeComments(s, n)); got != closed || rel != 1 {
			t.Errorf("#%d: %d closing and %d release comments, want %d and 1", n, got, rel, closed)
		}
	}
}

// A report that names no issue offers no Close. End job takes the claim off, closes nothing and ends the job; the
// queue marks the item as waiting for a change, also after a restart, and Start by hand still works.
func TestEndJobClosesNothingAndHoldsTheItem(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	code, b := s.Post("/api/end-job", `{"id":"`+j.ID+`"}`)
	refusals.Check(t, "endJobNotWaiting", code, b, j.Name, "widgets-spec-3")
	got := reports(s, j, "NOTHING TO BUILD: no ticket is ready")
	if len(got.Built) != 0 {
		t.Errorf("built: %v", got.Built)
	}
	if code, b := s.Post("/api/close-built", `{"id":"`+j.ID+`","numbers":[]}`); code != 409 {
		t.Errorf("close with nothing built: %d %s", code, b)
	}
	if code, b := s.Post("/api/end-job", `{"id":"`+j.ID+`"}`); code != 200 {
		t.Fatalf("end job: %d %s", code, b)
	}
	if got, _ := nothingNow(s, j.ID); got.Status != "stopped" || got.Note != "nothing to build: no ticket is ready" {
		t.Errorf("ended: %+v", got)
	}
	if !released(s, "3") || s.IssueState("acme/widgets", 3) != "OPEN" || len(closeComments(s, 3)) != 0 {
		t.Error("want #3 released, open, with no closing comment")
	}
	s.WaitFor("#3 back, marked", func() bool { return spec3Waits(s) == j.Name })
	s.Restart()
	s.WaitFor("#3 still marked after a restart", func() bool { return spec3Waits(s) == j.Name })
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != 200 {
		t.Errorf("start by hand: %d %q", code, msg)
	}
}

// After the pull request step the report is taken too, here with its issues the spec's sub-issue and another spec's: the
// sub-issue only is offered. A line typed into the session sets it working again, and a turn that then ends with neither
// a pull request nor a report gets the pull request step, and after it fails, as any job does.
func TestAReportAfterThePullRequestStep(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	got := reports(s, j, "NOTHING TO BUILD (#1003, #1004): merged in #9")
	if !slices.Equal(got.Built, []int{1003}) {
		t.Errorf("built: %v, want the spec's own sub-issue", got.Built)
	}
	if got := reportsAgain(s, j, "NOTHING TO BUILD (#3): merged in #9"); len(got.Built) != 0 {
		t.Errorf("built: %v, want no spec with an open ticket", got.Built)
	}
	s.TypeInto(j.Name, "look again")
	s.WaitFor("working again", func() bool { got, _ := nothingNow(s, j.ID); return got.Status == "working" && !got.NothingToBuild })
}

// A job whose worktree has work of its own is never taken for one with nothing to build: the flow goes on as without
// the report.
func TestAReportOverWorkOfItsOwnIsIgnored(t *testing.T) {
	testharness.Parallel(t)
	for name, work := range map[string]func(t *testing.T, wt string){
		"a commit": func(t *testing.T, wt string) {
			out, err := exec.Command("git", "-C", wt, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "work").CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		},
		"an uncommitted file": func(t *testing.T, wt string) {
			if err := os.WriteFile(filepath.Join(wt, "new.txt"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			testharness.Parallel(t)
			s, j := startedJob(t)
			work(t, j.Worktree)
			s.TypeInto(j.Name, "!stop NOTHING TO BUILD (#3): merged in #9")
			s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
			s.TypeInto(j.Name, "!stop NOTHING TO BUILD (#3): merged in #9")
			s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
		})
	}
}

// On a worker the report, the check and Close are the same.
func TestNothingToBuildOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session", func() bool { got, _ := nothingNow(s, j.ID); return got.Status == "working" })
	s.TypeIntoWorker(j.Name, "!stop NOTHING TO BUILD (#3, #1003): merged in #9")
	s.WaitFor("nothing to build", func() bool { got, _ := nothingNow(s, j.ID); return got.Status == "nothing-to-build" })
	if code, b := s.Post("/api/close-built", `{"id":"`+j.ID+`","numbers":[3,1003]}`); code != 200 {
		t.Fatalf("close: %d %s", code, b)
	}
	if got, _ := nothingNow(s, j.ID); got.Status != "stopped" || s.IssueState("acme/widgets", 3) != "CLOSED" {
		t.Errorf("job %+v, #3 %s", got, s.IssueState("acme/widgets", 3))
	}
}

// An End job GitHub refused halfway puts issues back in the queue while their job still waits: neither Auto nor Start by
// hand runs a second job on them. Set working again, the job claims them again.
func TestARefusedEndJobKeepsItsIssues(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{})
	reports(s, j, "NOTHING TO BUILD (#11): merged in #9")
	s.Refuse("acme/widgets", 13, false, true)
	if code, b := s.Post("/api/end-job", `{"id":"`+j.ID+`"}`); code != 502 {
		t.Fatalf("end job: %d %s, want 502", code, b)
	}
	setAuto(t, s, true)
	s.WaitFor("#11 and #12 back in the queue", func() bool {
		var st jobsState
		s.StateNow(&st)
		return len(st.Repos[0].Queue) == 1
	})
	time.Sleep(5 * testharness.Refresh)
	if _, st := nothingNow(s, j.ID); len(st.Jobs) != 1 {
		t.Errorf("Auto started another job: %+v", st.Jobs)
	}
	setAuto(t, s, false)
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","kind":"issues","numbers":[11,12]}`); code != 409 || !strings.Contains(msg, j.Name+" still has") {
		t.Errorf("start by hand: %d %q", code, msg)
	}
	s.Refuse("acme/widgets", 13, false, false)
	s.TypeInto(j.Name, "look again")
	s.WaitFor("claimed again", func() bool {
		var n int
		for _, w := range ghWrites(s) {
			if w[1] == "edit" && w[2] == "11" && flagValue(w, "--add-label") == "in-progress" {
				n++
			}
		}
		return n == 2
	})
}

// A job whose session goes while it waits with nothing to build fails, and Auto leaves its item alone.
func TestASessionLostWithNothingToBuildHoldsTheItem(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	reports(s, j, "NOTHING TO BUILD: no ticket is ready")
	setAuto(t, s, true)
	s.TypeInto(j.Name, "!exit")
	s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	s.WaitFor("#3 back, marked", func() bool { return spec3Waits(s) == j.Name })
	time.Sleep(5 * testharness.Refresh)
	if _, st := nothingNow(s, j.ID); len(st.Jobs) != 1 {
		t.Errorf("Auto started it again: %+v", st.Jobs)
	}
}

// After a Close of some of a group's issues, Auto leaves the rest alone too: the session said they can't be built.
func TestAutoLeavesTheRestOfAGroupAfterClose(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{})
	reports(s, j, "NOTHING TO BUILD (#11): merged in #9 @someone")
	if code, b := s.Post("/api/close-built", `{"id":"`+j.ID+`","numbers":[11]}`); code != 200 {
		t.Fatalf("close: %d %s", code, b)
	}
	if c := closeComments(s, 11); len(c) != 1 || strings.Contains(c[0], "@someone") {
		t.Errorf("closing comment: %q, want one that mentions nobody", c)
	}
	setAuto(t, s, true)
	time.Sleep(5 * testharness.Refresh)
	if _, st := nothingNow(s, j.ID); len(st.Jobs) != 1 {
		t.Errorf("Auto started the rest: %+v", st.Jobs)
	}
}

// A session set working again while End job takes its claims off isn't cut off: the click is refused, the job runs on in
// its window, and it holds its claims again.
func TestEndJobIsRefusedOnceItsSessionIsBackAtWork(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{GhDelay: time.Second})
	reports(s, j, "NOTHING TO BUILD (#11): merged in #9")
	edits := func(number, flag string) (n int) {
		for _, w := range ghWrites(s) {
			if w[1] == "edit" && w[2] == number && flagValue(w, flag) == "in-progress" {
				n++
			}
		}
		return n
	}
	type answer struct {
		code int
		body string
	}
	answered := make(chan answer, 1)
	go func() {
		code, b := s.Post("/api/end-job", `{"id":"`+j.ID+`"}`)
		answered <- answer{code, string(b)}
	}()
	s.WaitFor("the first claim coming off", func() bool { return edits("11", "--remove-label") == 1 })
	s.TypeInto(j.Name, "look again")
	if a := <-answered; a.code != 409 || !strings.Contains(a.body, "its session is back") {
		t.Errorf("end job: %d %s, want it refused", a.code, a.body)
	}
	s.WaitFor("claimed again", func() bool {
		return edits("11", "--add-label") == 2 && edits("12", "--add-label") == 2 && edits("13", "--add-label") == 2
	})
	if got, _ := nothingNow(s, j.ID); got.Status == "stopped" || got.Status == "failed" || got.Error != "" {
		t.Errorf("job %+v, want it running", got)
	}
	if _, ok := jobWindow(t, s, j.Name); !ok {
		t.Error("its window is gone")
	}
}
