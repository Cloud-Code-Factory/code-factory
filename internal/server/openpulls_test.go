package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type openPull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Branch string `json:"branch"`
	Draft  bool   `json:"draft"`
	Fork   bool   `json:"fork"`
	Checks string `json:"checks"`
	Review string `json:"review"`
	Mine   bool   `json:"mine"`
	Job    string `json:"job"`
}

type pullsRepo struct {
	Name              string        `json:"name"`
	Error             string        `json:"error"`
	Queue             []queueItem   `json:"queue"`
	Triage            []triageIssue `json:"triage"`
	PullRequests      []openPull    `json:"pullRequests"`
	PullRequestsError string        `json:"pullRequestsError"`
	Estimate          *struct {
		WorkLeft int `json:"workLeft"`
	} `json:"estimate"`
}

func pullsNow(t *testing.T, s *testharness.Server) pullsRepo {
	t.Helper()
	var st struct {
		Repos []pullsRepo `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos %+v", st.Repos)
	}
	return st.Repos[0]
}

func pullNumbers(prs []openPull) []int {
	var ns []int
	for _, pr := range prs {
		ns = append(ns, pr.Number)
	}
	return ns
}

// pullQueries is how many times gh was asked for the open pull requests.
func pullQueries(s *testharness.Server) int {
	n := 0
	for _, c := range s.Calls() {
		if slices.ContainsFunc(c, func(a string) bool {
			return strings.Contains(a, "states: OPEN") && strings.Contains(a, "pullRequests(")
		}) {
			n++
		}
	}
	return n
}

// pullsServer is acme/widgets with a ready spec, an issue waiting for triage and these pull requests, read again only
// when asked.
func pullsServer(t *testing.T, o testharness.Options, prs ...testharness.PR) *testharness.Server {
	t.Helper()
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}
	o.Refresh = time.Hour
	o.Issues = map[string][]testharness.Issue{"acme/widgets": append(
		withTickets(testharness.Issue{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}}),
		testharness.Issue{Number: 9, Title: "Newer bug", Labels: []string{"needs-triage"}})}
	o.Pulls = map[string][]testharness.PR{"acme/widgets": prs}
	return testharness.Start(t, o)
}

func refreshNow(t *testing.T, s *testharness.Server) {
	t.Helper()
	if code, b := s.Post("/api/refresh", `{}`); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
}

// A repo's open pull requests are every one open on GitHub, newest first, whoever opened them, each with its checks
// and review state, or neither when it has none.
func TestOpenPullRequestsAreListed(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{},
		testharness.PR{Number: 20, Head: "gears", Title: "Add gears", Author: "sam", Checks: "SUCCESS", Review: "APPROVED"},
		testharness.PR{Number: 21, Head: "main", Title: "Fix a typo", Author: "stranger", CrossRepository: true, Checks: "FAILURE", Review: "CHANGES_REQUESTED"},
		testharness.PR{Number: 22, Head: "wip", Title: "Try cogs", Author: "sam", Draft: true, Checks: "PENDING", Review: "REVIEW_REQUIRED"},
		testharness.PR{Number: 23, Head: "deps", Title: "Bump cogs", Author: "dependabot", Bot: true, Checks: "ERROR"},
		testharness.PR{Number: 24, Head: "old", Title: "Merged", Author: "sam", State: "MERGED"},
		testharness.PR{Number: 25, Head: "no", Title: "Closed", Author: "sam", State: "CLOSED"},
		testharness.PR{Number: 26, Head: "left", Title: "From a deleted account", Checks: "EXPECTED"},
	)
	r := pullsNow(t, s)
	want := []openPull{
		{Number: 26, Title: "From a deleted account", Author: "ghost", Branch: "left", Checks: "running"},
		{Number: 23, Title: "Bump cogs", Author: "dependabot[bot]", Branch: "deps", Checks: "failing"},
		{Number: 22, Title: "Try cogs", Author: "sam", Branch: "wip", Draft: true, Checks: "running"},
		{Number: 21, Title: "Fix a typo", Author: "stranger", Branch: "main", Fork: true, Checks: "failing", Review: "changes-requested"},
		{Number: 20, Title: "Add gears", Author: "sam", Branch: "gears", Checks: "passing", Review: "approved"},
	}
	if !slices.Equal(r.PullRequests, want) || r.PullRequestsError != "" {
		t.Errorf("open pull requests\n%+v (error %q), want\n%+v", r.PullRequests, r.PullRequestsError, want)
	}
	// They are no work left.
	if len(r.Queue) != 1 || r.Estimate != nil && r.Estimate.WorkLeft > 1 {
		t.Errorf("queue %+v, estimate %+v: want the one spec", r.Queue, r.Estimate)
	}
}

// However many are open, one paged query reads them all.
func TestManyOpenPullRequestsTakeOneQuery(t *testing.T) {
	testharness.Parallel(t)
	var prs []testharness.PR
	for n := 101; n <= 350; n++ {
		prs = append(prs, testharness.PR{Number: n, Head: "b", Title: "One of many"})
	}
	s := pullsServer(t, testharness.Options{}, prs...)
	// The pass made at startup can begin after a refresh this early, and would count as the next one's.
	s.WaitFor("the first pass to begin", func() bool { return pullQueries(s) > 0 })
	refreshNow(t, s)
	before := pullQueries(s)
	refreshNow(t, s)
	if n := pullQueries(s) - before; n != 1 {
		t.Errorf("a pass asked for the open pull requests %d times, want 1", n)
	}
	if got := pullNumbers(pullsNow(t, s).PullRequests); len(got) != 250 || got[0] != 350 || got[249] != 101 {
		t.Errorf("%d open pull requests, want 350 down to 101", len(got))
	}
}

// Refresh reads the list again: a merged or closed pull request leaves it, and a new one joins it.
func TestRefreshReadsOpenPullRequestsAgain(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{}, testharness.PR{Number: 20, Head: "a"}, testharness.PR{Number: 21, Head: "b"}, testharness.PR{Number: 22, Head: "c"})
	if got := pullNumbers(pullsNow(t, s).PullRequests); !slices.Equal(got, []int{22, 21, 20}) {
		t.Fatalf("open pull requests %v", got)
	}
	s.SetPRs("acme/widgets", testharness.PR{Number: 20, Head: "a", State: "MERGED"}, testharness.PR{Number: 21, Head: "b", State: "CLOSED"},
		testharness.PR{Number: 22, Head: "c"}, testharness.PR{Number: 23, Head: "d"})
	refreshNow(t, s)
	if got := pullNumbers(pullsNow(t, s).PullRequests); !slices.Equal(got, []int{23, 22}) {
		t.Errorf("open pull requests after the refresh %v, want [23 22]", got)
	}
}

// When only the pull requests can't be read, the repo says so for them alone: its queue and triage queue carry on,
// and Auto starts work.
func TestUnreadPullRequestsLeaveTheQueueAndAutoAlone(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{}, testharness.PR{Number: 20, Head: "a"})
	s.FailPRs("acme/widgets", "HTTP 502: Bad Gateway")
	refreshNow(t, s)
	r := pullsNow(t, s)
	if !strings.Contains(r.PullRequestsError, "HTTP 502: Bad Gateway") || r.PullRequests == nil || len(r.PullRequests) != 0 {
		t.Errorf("open pull requests %+v, error %q", r.PullRequests, r.PullRequestsError)
	}
	if r.Error != "" || !slices.Equal(specNumbers(r.Queue), []int{3}) || !slices.Equal(numbersOf(r.Triage), []int{9}) {
		t.Errorf("error %q, queue %+v, triage %+v: want them as ever", r.Error, r.Queue, r.Triage)
	}
	if code, b := s.Post("/api/auto", `{"repo":"acme/widgets","on":true}`); code != http.StatusOK {
		t.Fatalf("auto: %d %s", code, b)
	}
	s.WaitFor("Auto to start the spec", func() bool { return len(s.ClaudeRuns()) == 1 })

	s.FailPRs("acme/widgets", "")
	refreshNow(t, s)
	if r := pullsNow(t, s); r.PullRequestsError != "" || !slices.Equal(pullNumbers(r.PullRequests), []int{20}) {
		t.Errorf("read again: %+v, error %q", r.PullRequests, r.PullRequestsError)
	}
}

// When only the queue can't be read, the open pull requests are listed all the same.
func TestAnUnreadQueueLeavesOpenPullRequestsListed(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{GraphQLErrors: map[string]string{"acme/widgets": "Field 'subIssuesSummary' doesn't exist"}},
		testharness.PR{Number: 20, Head: "a", Title: "Add gears"})
	r := pullsNow(t, s)
	if r.Error == "" || r.PullRequestsError != "" || !slices.Equal(pullNumbers(r.PullRequests), []int{20}) {
		t.Errorf("error %q, open pull requests %+v (error %q)", r.Error, r.PullRequests, r.PullRequestsError)
	}
}

// A pull request a running job has names the job, before the job's turn ends too, by its branch. A fork's branch of the
// same name isn't the job's. Once the job is over, nothing has it.
func TestAnOpenPullRequestNamesTheRunningJobThatHasIt(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	branch := branchOf(s, j.ID)
	s.SetPRs("acme/widgets", testharness.PR{Number: 50, Head: branch}, testharness.PR{Number: 51, Head: branch, CrossRepository: true},
		testharness.PR{Number: 52, Head: "another"})
	refreshNow(t, s)
	jobs := func() map[int]string {
		m := map[int]string{}
		for _, pr := range pullsNow(t, s).PullRequests {
			m[pr.Number] = pr.Job
		}
		return m
	}
	if got := jobs(); len(got) != 3 || got[50] != j.ID || got[51] != "" || got[52] != "" {
		t.Errorf("the pull requests' jobs %v, want only #50's, %s", got, j.ID)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if got := jobs(); len(got) != 3 || got[50] != "" {
		t.Errorf("the pull requests' jobs once it stopped %v, want none", got)
	}
}

// A running job has its open pull request in the state answer once a refresh has read it, before its turn ends, and
// whether it is a draft: its status and what that means stay as they were. A fork's branch of the same name isn't its.
func TestAWorkingJobShowsItsOpenPullRequest(t *testing.T) {
	testharness.Parallel(t)
	// Read again only when asked: a pass of the server's own would count as the refresh's.
	s, _ := widgets(t, testharness.Options{Refresh: time.Hour})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	branch := branchOf(s, j.ID)
	fork := testharness.PR{Number: 51, Head: branch, CrossRepository: true}
	s.SetPRs("acme/widgets", fork)
	refreshNow(t, s)
	if got := jobByID(s, j.ID); got.PR != 0 || got.PRURL != "" || got.PRDraft {
		t.Errorf("with only a fork's: %+v, want no pull request", got)
	}

	const url = "https://github.com/acme/widgets/pull/50"
	for _, draft := range []bool{true, false} {
		s.SetPRs("acme/widgets", testharness.PR{Number: 50, Head: branch, Draft: draft}, fork)
		before := pullQueries(s)
		refreshNow(t, s)
		if n := pullQueries(s) - before; n != 1 {
			t.Errorf("the refresh asked for the open pull requests %d times, want 1", n)
		}
		if got := jobByID(s, j.ID); got.PR != 50 || got.PRURL != url || got.PRDraft != draft {
			t.Errorf("job %+v, want #50 at %s, draft %v", got, url, draft)
		}
		got, st := status(s, j.ID)
		if v := jobByID(s, j.ID); got != "working" || v.CanMerge || v.WaitsOnYou || len(st.NeedsYou) != 0 {
			t.Errorf("status %s, job %+v, needs you %+v: want it working on", got, v, st.NeedsYou)
		}
	}
}

// The wall display names a waiting job by the same pull request as the console, before the merge flow records it.
func TestTheWallDisplayNamesAWaitingJobsOpenPullRequest(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.SetPRs("acme/widgets", testharness.PR{Number: 50, Head: branchOf(s, j.ID), Draft: true})
	refreshNow(t, s)
	s.TypeInto(j.Name, "!ask")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	var d server.Display
	s.GetJSON("/api/display", &d)
	if len(d.NeedsYou) != 1 || d.NeedsYou[0].PullRequest != 50 {
		t.Errorf("needs you on the wall display: %+v, want #50", d.NeedsYou)
	}
}

// The pull request the merge flow recorded stays the job's when a refresh can't read the open ones, or lists another
// from its branch in its place. Whether it is a draft isn't known then.
func TestARecordedPullRequestOutlastsTheOpenOnes(t *testing.T) {
	testharness.Parallel(t)
	s, j, branch := awaitingMerge(t)
	recorded := jobByID(s, j.ID)
	check := func(when string, draft bool) {
		t.Helper()
		if got := jobByID(s, j.ID); got.PR != 12 || got.PRURL != recorded.PRURL || got.PRDraft != draft || got.Status != "awaiting-merge" {
			t.Errorf("%s: %+v, want #12 at %s, draft %v", when, got, recorded.PRURL, draft)
		}
	}
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, Draft: true})
	refreshNow(t, s)
	check("read as a draft", true)
	s.FailPRs("acme/widgets", "HTTP 502: Bad Gateway")
	refreshNow(t, s)
	check("unread", false)
	s.FailPRs("acme/widgets", "")
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch}, testharness.PR{Number: 13, Head: branch, Draft: true})
	refreshNow(t, s)
	check("with a newer one from its branch", false)
}

// mineNumbers are the open pull requests marked Mine.
func mineNumbers(prs []openPull) []int {
	return pullNumbers(slices.DeleteFunc(slices.Clone(prs), func(pr openPull) bool { return !pr.Mine }))
}

// teamReads is how many times gh was asked which pull requests wait on a review from the operator's teams.
func teamReads(s *testharness.Server) int {
	n := 0
	for _, c := range s.Calls() {
		if slices.ContainsFunc(c, func(a string) bool { return strings.Contains(a, "review-requested:@me") }) {
			n++
		}
	}
	return n
}

// Mine is a pull request the Mac's gh login opened, is assigned to, or is asked to review by name. With no team asked
// to review any, teams aren't read.
func TestMineIsOpenedByAssignedToOrWaitingOnYou(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{Me: "alex", MyTeams: []string{"gears"}},
		testharness.PR{Number: 20, Head: "a", Author: "alex"},
		testharness.PR{Number: 21, Head: "b", Author: "sam", Assignees: []string{"robin", "alex"}},
		testharness.PR{Number: 22, Head: "c", Author: "sam", Reviewers: []string{"robin", "alex"}},
		testharness.PR{Number: 23, Head: "d", Author: "sam", Assignees: []string{"robin"}, Reviewers: []string{"sam"}},
		testharness.PR{Number: 24, Head: "e"},
	)
	r := pullsNow(t, s)
	if got := mineNumbers(r.PullRequests); len(r.PullRequests) != 5 || !slices.Equal(got, []int{22, 21, 20}) {
		t.Errorf("Mine %v of %+v, want [22 21 20] of five", got, r.PullRequests)
	}
	if n := teamReads(s); n != 0 {
		t.Errorf("teams were read %d times, want none", n)
	}
}

// Mine is also one whose review is requested from a team the operator is in.
func TestMineIncludesReviewsAskedOfYourTeams(t *testing.T) {
	testharness.Parallel(t)
	s := pullsServer(t, testharness.Options{Me: "alex", MyTeams: []string{"gears"}},
		testharness.PR{Number: 20, Head: "a", Author: "sam", ReviewerTeams: []string{"cogs", "gears"}},
		testharness.PR{Number: 21, Head: "b", Author: "sam", ReviewerTeams: []string{"cogs"}},
		testharness.PR{Number: 22, Head: "c", Author: "sam"},
	)
	if got := mineNumbers(pullsNow(t, s).PullRequests); !slices.Equal(got, []int{20}) {
		t.Errorf("Mine %v, want [20]", got)
	}
	if teamReads(s) == 0 {
		t.Error("teams were never read")
	}
}

// A sign-in that can't read teams still lists every open pull request, past the page a team's request is on too, with
// no error, and Mine goes by the rest.
func TestUnreadableTeamsLeaveMineToTheRest(t *testing.T) {
	testharness.Parallel(t)
	prs := []testharness.PR{{Number: 20, Head: "a", Author: "alex"}}
	for n := 101; n <= 350; n++ {
		prs = append(prs, testharness.PR{Number: n, Head: "b", Author: "sam"})
	}
	prs[250].ReviewerTeams = []string{"gears"}                                       // #350
	prs[249].Reviewers = []string{"alex"}                                            // #349
	prs[248].Reviewers, prs[248].ReviewerTeams = []string{"alex"}, []string{"gears"} // #348
	prs[100].ReviewerTeams = []string{"gears"}                                       // #200, on the next page
	s := pullsServer(t, testharness.Options{Me: "alex", MyTeams: []string{"gears"}, TeamsError: "Resource not accessible by personal access token"}, prs...)
	r := pullsNow(t, s)
	if r.PullRequestsError != "" || len(r.PullRequests) != 251 {
		t.Errorf("%d open pull requests, error %q: want 251 and none", len(r.PullRequests), r.PullRequestsError)
	}
	if got := mineNumbers(r.PullRequests); !slices.Equal(got, []int{349, 348, 20}) {
		t.Errorf("Mine %v, want [349 348 20]", got)
	}
}
