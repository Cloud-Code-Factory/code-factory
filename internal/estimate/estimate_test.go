package estimate_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/estimate"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

var (
	on  = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC) // Auto turned on
	now = on.Add(2 * time.Hour)
)

const repo = "acme/widgets"

func job(kind string, status state.Status, ended time.Time, numbers ...int) state.Job {
	return state.Job{Repo: repo, Kind: kind, Status: status, Numbers: numbers, Started: on, Since: ended}
}

func spec(n int) tracker.Item { return tracker.Item{Kind: tracker.Spec, Number: n} }

func group(ns ...int) tracker.Item {
	it := tracker.Item{Kind: tracker.Issues}
	for _, n := range ns {
		it.Issues = append(it.Issues, tracker.Issue{Number: n})
	}
	return it
}

func autoOn() state.Auto { return state.Auto{Repo: repo, On: true, Since: on} }

// 2 hours busy (the merge-stuck job is still running) and 6 issues merged since Auto was turned on: 3 issues an
// hour. Failed and stopped jobs add no issues, nor do jobs merged before Auto was turned on.
func TestRateCountsIssuesMergedPerHourOfBusyTime(t *testing.T) {
	jobs := []state.Job{
		job(tracker.Spec, state.Merged, on.Add(30*time.Minute), 3),
		job(tracker.Issues, state.Merged, on.Add(time.Hour), 4, 5, 6, 7, 8),
		job(tracker.Issues, state.Failed, on.Add(time.Hour), 9, 10),
		job(tracker.Issues, state.Stopped, on.Add(time.Hour), 11, 12),
		job(tracker.Issues, state.MergeStuck, on.Add(time.Hour), 13),
		job(tracker.Spec, state.Merged, on.Add(-time.Hour), 14),
		{Repo: "acme/gears", Kind: tracker.Spec, Status: state.Merged, Numbers: []int{1}, Since: on.Add(time.Hour)},
	}
	e, ok := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{Items: []tracker.Item{spec(20)}}, now)
	if !ok || !e.HasRate || e.Rate != 3.0 {
		t.Errorf("estimate: %+v, want a rate of 3.0", e)
	}
}

// Time with no job running doesn't lower the rate, a pause included: 3 issues in the hour a job ran, then an hour
// paused and an hour with nothing running, is 3 an hour.
func TestRateLeavesOutTimeWithNoJobRunning(t *testing.T) {
	a := autoOn()
	a.PausedFor = time.Hour
	jobs := []state.Job{job(tracker.Issues, state.Merged, on.Add(time.Hour), 1, 2, 3)}
	e, _ := estimate.ForRepo(a, false, jobs, tracker.Queue{}, now.Add(time.Hour))
	if e.Rate != 3.0 {
		t.Errorf("rate %v, want 3.0", e.Rate)
	}
}

// Work left is the queue's issues (a spec counts as 1) and the issues of jobs not merged yet; held issues are
// counted apart. The finish is now + work left ÷ rate.
func TestWorkLeftAndTheFinish(t *testing.T) {
	jobs := []state.Job{
		job(tracker.Issues, state.Merged, on.Add(time.Hour), 1, 2, 3, 4, 5, 6),
		job(tracker.Issues, state.AwaitingMerge, on.Add(time.Hour), 7, 8),
		job(tracker.Spec, state.Working, on.Add(time.Hour), 9),
		job(tracker.Spec, state.NeedsYou, on.Add(time.Hour), 10),
		job(tracker.Spec, state.Failed, on.Add(time.Hour), 11),
	}
	q := tracker.Queue{Items: []tracker.Item{spec(20), group(21, 22)}, Held: []tracker.Held{{Number: 30}, {Number: 31}}}
	e, _ := estimate.ForRepo(autoOn(), false, jobs, q, now)
	if e.WorkLeft != 7 || e.Held != 2 || e.Why != "" {
		t.Fatalf("estimate: %+v, want 7 left, 2 held", e)
	}
	if want := now.Add(140 * time.Minute); !e.Finish.Equal(want) {
		t.Errorf("finish %v, want %v", e.Finish, want)
	}
}

// An issue still in the queue as last read and already claimed by a live job counts once.
func TestWorkLeftCountsEachIssueOnce(t *testing.T) {
	jobs := []state.Job{
		job(tracker.Issues, state.Merged, on.Add(time.Hour), 1, 2, 3, 4, 5, 6),
		job(tracker.Issues, state.Working, on.Add(time.Hour), 21, 22),
		job(tracker.Spec, state.Working, on.Add(time.Hour), 20),
	}
	q := tracker.Queue{Items: []tracker.Item{spec(20), group(21, 22, 23)}}
	if e, _ := estimate.ForRepo(autoOn(), false, jobs, q, now); e.WorkLeft != 4 {
		t.Errorf("work left %d, want 4", e.WorkLeft)
	}
}

// A tiny rate can't overflow the finish: it is capped.
func TestTheFinishIsCapped(t *testing.T) {
	a := autoOn()
	a.Since = now.Add(-100 * 365 * 24 * time.Hour)
	jobs := []state.Job{span(tracker.Spec, state.Merged, a.Since, now.Add(-time.Minute), 1)}
	items := make([]tracker.Item, 5000)
	for i := range items {
		items[i] = spec(100 + i)
	}
	e, _ := estimate.ForRepo(a, false, jobs, tracker.Queue{Items: items}, now)
	if !e.Finish.Equal(now.Add(estimate.MaxFinish)) {
		t.Errorf("finish %v, want now + %v", e.Finish, estimate.MaxFinish)
	}
}

// With every issue of the work left in a live job, the finish is the running jobs', whatever the rate: a job of 2 issues
// that has run 5 of a typical 47 minutes ends in 42. The queue as last read may still list the job's issues, and held
// ones are not work left.
func TestAllWorkLeftInRunningJobsFinishesWithThem(t *testing.T) {
	live := span(tracker.Issues, state.Working, now.Add(-5*time.Minute), time.Time{}, 21, 22)
	old := span(tracker.Spec, state.Merged, on.Add(-2*time.Hour), on.Add(-73*time.Minute), 1)
	recent := span(tracker.Spec, state.Merged, on, on.Add(47*time.Minute), 3)
	held := []tracker.Held{{Number: 30}}
	for name, q := range map[string]tracker.Queue{
		"nothing queued":              {},
		"its issues still listed":     {Items: []tracker.Item{group(21, 22)}},
		"one of its issues, and held": {Items: []tracker.Item{group(22)}, Held: held},
	} {
		for _, merged := range []state.Job{recent, old} {
			e, _ := estimate.ForRepo(autoOn(), false, []state.Job{merged, live}, q, now)
			if !e.RunningOnly || e.PausedRunning || e.Why != "" || e.WorkLeft != 2 || !e.Finish.Equal(now.Add(42*time.Minute)) {
				t.Errorf("%s: %+v, want its running job's finish in 42m", name, e)
			}
			if e.HasRate != (merged.Numbers[0] == 3) {
				t.Errorf("%s: %+v, want a rate only from a merge since Auto was turned on", name, e)
			}
		}
	}
	// 1 issue in 52 busy minutes, 3 left: one that no live job has brings back the rate's finish.
	e, _ := estimate.ForRepo(autoOn(), false, []state.Job{recent, live}, tracker.Queue{Items: []tracker.Item{group(21, 22, 23)}}, now)
	if e.RunningOnly || e.WorkLeft != 3 || !e.Finish.Equal(now.Add(156*time.Minute)) {
		t.Errorf("one more queued: %+v, want a finish in 156m", e)
	}
	e, _ = estimate.ForRepo(autoOn(), false, []state.Job{old, live}, tracker.Queue{Items: []tracker.Item{spec(23)}}, now)
	if e.RunningOnly || e.Why != estimate.NotYet || !e.Finish.IsZero() {
		t.Errorf("one more queued, no rate: %+v, want not yet", e)
	}
	e, _ = estimate.ForRepo(autoOn(), false, []state.Job{live}, tracker.Queue{}, now)
	if e.RunningOnly || e.Why != estimate.NotYet || !e.Finish.IsZero() {
		t.Errorf("no merged job ever: %+v, want not yet", e)
	}
}

// An overdue job and a resumed one finish as they do with Auto off.
func TestRunningJobsFinishAlikeWithAutoOnAndOff(t *testing.T) {
	overdue := running(30*time.Minute, 2)
	resumed := running(5*time.Minute, 4)
	resumed.EarlierRuns = []state.Run{{From: now.Add(-3 * time.Hour), To: now.Add(-170 * time.Minute)}}
	for name, live := range map[string]state.Job{"overdue": overdue, "resumed": resumed} {
		jobs := append(mergedJobs(80, 10, 20, 60, 20), live)
		e, _ := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{}, now)
		if off := estimate.ForRepoAutoOff(repo, jobs, now); !e.RunningOnly || !e.Finish.Equal(off.Finish) {
			t.Errorf("%s: %+v, want Auto off's finish %v", name, e, off.Finish)
		}
	}
}

func TestNoRateBeforeTheFirstMerge(t *testing.T) {
	jobs := []state.Job{job(tracker.Spec, state.Working, on, 1)}
	e, ok := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{Items: []tracker.Item{spec(2)}}, now)
	if !ok || e.HasRate || e.Why != estimate.NotYet || !e.Finish.IsZero() {
		t.Errorf("estimate: %+v", e)
	}
}

// 6 issues in the hour the job ran: 6 an hour.
func TestPausedOrQueueEmptyKeepsTheRateWithoutAFinish(t *testing.T) {
	jobs := []state.Job{job(tracker.Issues, state.Merged, on.Add(time.Hour), 1, 2, 3, 4, 5, 6)}
	q := tracker.Queue{Items: []tracker.Item{spec(2)}}
	paused := autoOn()
	paused.Pauses = []state.Pause{{Kind: "usage-cap"}}
	for name, c := range map[string]struct {
		a      state.Auto
		global bool
		q      tracker.Queue
		why    string
	}{
		"its own pause":   {paused, false, q, estimate.Paused},
		"the global one":  {autoOn(), true, q, estimate.Paused},
		"the queue empty": {autoOn(), false, tracker.Queue{}, estimate.QueueEmpty},
	} {
		e, _ := estimate.ForRepo(c.a, c.global, jobs, c.q, now)
		if e.Rate != 6.0 || e.Why != c.why || !e.Finish.IsZero() {
			t.Errorf("%s: %+v", name, e)
		}
	}
}

// A pause holds back only new jobs: a repo's running ones carry on, so it finishes when the last of them should, as
// with Auto off, whatever its queue. It keeps its rate if it has one, but needs none: a merge before Auto was turned on
// gives the typical job length (60m here).
func TestAPausedRepoFinishesWithItsRunningJobs(t *testing.T) {
	old := span(tracker.Spec, state.Merged, on.Add(-2*time.Hour), on.Add(-time.Hour), 1)
	recent := span(tracker.Spec, state.Merged, on, on.Add(time.Hour), 3)
	ownPause := autoOn()
	ownPause.Pauses = []state.Pause{{Kind: "usage-cap"}}
	for name, c := range map[string]struct {
		a       state.Auto
		global  bool
		merged  state.Job
		hasRate bool
	}{
		"its own pause":                     {ownPause, false, recent, true},
		"the global one":                    {autoOn(), true, recent, true},
		"no merge since Auto was turned on": {ownPause, false, old, false},
	} {
		jobs := []state.Job{c.merged, running(20*time.Minute, 2)}
		for _, q := range []tracker.Queue{{}, {Items: []tracker.Item{spec(20), group(21, 22, 23)}}} {
			e, _ := estimate.ForRepo(c.a, c.global, jobs, q, now)
			if !e.PausedRunning || e.Why != "" || !e.Finish.Equal(now.Add(40*time.Minute)) || e.HasRate != c.hasRate {
				t.Errorf("%s, %d queued: %+v, want a finish of its running jobs in 40m", name, len(q.Items), e)
			}
		}
	}
	// Lifting the pause brings back the rate's estimate: 1 issue in 80 busy minutes, 2 left.
	q := tracker.Queue{Items: []tracker.Item{spec(20)}}
	e, _ := estimate.ForRepo(autoOn(), false, []state.Job{recent, running(20*time.Minute, 2)}, q, now)
	if e.PausedRunning || !e.Finish.Equal(now.Add(160*time.Minute)) {
		t.Errorf("not paused: %+v, want a finish in 160m", e)
	}
}

// Paused with no running jobs, or with no merged job to learn from, there is no finish, rate or not.
func TestAPausedRepoWithoutARunningJobOrAMergeHasNoFinish(t *testing.T) {
	q := tracker.Queue{Items: []tracker.Item{spec(20)}}
	for name, jobs := range map[string][]state.Job{
		"no jobs":        nil,
		"no running job": {span(tracker.Spec, state.Merged, on.Add(-2*time.Hour), on.Add(-time.Hour), 1)},
		"no merged job":  {running(20*time.Minute, 2)},
	} {
		if e, _ := estimate.ForRepo(autoOn(), true, jobs, q, now); e.Why != estimate.Paused || e.PausedRunning || !e.Finish.IsZero() {
			t.Errorf("%s: %+v, want paused with no finish", name, e)
		}
	}
}

func TestNoEstimateWithAutoOff(t *testing.T) {
	if _, ok := estimate.ForRepo(state.Auto{Repo: repo}, false, nil, tracker.Queue{}, now); ok {
		t.Error("an estimate with Auto off")
	}
}

// The total takes in a finish of running jobs with Auto on. Its rate is only that of repos with work left, and a repo
// with a finish but no rate is counted as that, not as having no estimate.
func TestGlobalTakesRunningJobsWithAutoOn(t *testing.T) {
	rated := estimate.Repo{HasRate: true, Rate: 0.9, WorkLeft: 2, RunningOnly: true, Finish: now.Add(42 * time.Minute)}
	unrated := estimate.Repo{WorkLeft: 1, RunningOnly: true, Finish: now.Add(time.Hour)}
	idle := estimate.Repo{HasRate: true, Rate: 7.8, Why: estimate.QueueEmpty}
	g, _ := estimate.Global([]estimate.Repo{rated, idle}, false)
	if !g.HasRate || g.Rate != 0.9 || g.NoRate != 0 || g.Why != "" || !g.Finish.Equal(rated.Finish) {
		t.Errorf("beside a repo with no work left: %+v", g)
	}
	g, _ = estimate.Global([]estimate.Repo{rated, unrated}, false)
	if g.Rate != 0.9 || g.NoRate != 1 || g.NotEstimated != 0 || !g.Finish.Equal(unrated.Finish) {
		t.Errorf("beside one with no rate: %+v", g)
	}
	g, ok := estimate.Global([]estimate.Repo{unrated, idle}, false)
	if !ok || g.HasRate || g.NoRate != 1 || g.NotEstimated != 0 || g.Why != "" || !g.Finish.Equal(unrated.Finish) {
		t.Errorf("the only finish from one with no rate: %+v", g)
	}
}

// The global line sums the rates of the repos with work left that have one, finishes with the last of them, and counts the
// rest as not yet estimated.
func TestGlobal(t *testing.T) {
	repos := []estimate.Repo{
		{HasRate: true, Rate: 3, WorkLeft: 3, Finish: now.Add(time.Hour)},
		{HasRate: true, Rate: 1.5, WorkLeft: 4, Finish: now.Add(3 * time.Hour)},
		{HasRate: true, Rate: 0.5, Why: estimate.QueueEmpty},
		{Why: estimate.NotYet},
	}
	g, ok := estimate.Global(repos, false)
	if !ok || g.Rate != 4.5 || !g.Finish.Equal(now.Add(3*time.Hour)) || g.NotEstimated != 1 || g.Why != "" {
		t.Errorf("global: %+v", g)
	}
	paused := []estimate.Repo{
		{HasRate: true, Rate: 3, WorkLeft: 2, Why: estimate.Paused},
		{HasRate: true, Rate: 2, Why: estimate.Paused},
		{WorkLeft: 1, Why: estimate.Paused},
	}
	if g, _ := estimate.Global(paused, true); g.Why != estimate.Paused || !g.Finish.IsZero() || g.Rate != 3 {
		t.Errorf("globally paused: %+v", g)
	}
	if g, _ := estimate.Global(repos[2:], false); g.Why != estimate.QueueEmpty || g.HasRate || g.NotEstimated != 1 {
		t.Errorf("every estimated queue empty: %+v", g)
	}
	if g, _ := estimate.Global(repos[3:], false); g.Why != estimate.NotYet || g.NotEstimated != 1 {
		t.Errorf("none estimated: %+v", g)
	}
	if _, ok := estimate.Global(nil, false); ok {
		t.Error("a global estimate with no repo on Auto")
	}
}

// A repo paused by its own pauses, with work left, is not silently left out of the finish: it is counted apart.
// Paused with no work left counts as a queue empty. Only the global Pause makes the line say paused.
func TestGlobalCountsPausedRepos(t *testing.T) {
	running := estimate.Repo{HasRate: true, Rate: 3, WorkLeft: 6, Finish: now.Add(2 * time.Hour)}
	paused := estimate.Repo{HasRate: true, Rate: 1, WorkLeft: 50, Why: estimate.Paused}
	idle := estimate.Repo{HasRate: true, Rate: 1, Why: estimate.Paused}
	g, _ := estimate.Global([]estimate.Repo{running, paused, idle}, false)
	if g.Paused != 1 || g.Why != "" || !g.Finish.Equal(running.Finish) || g.Rate != 4 {
		t.Errorf("one paused: %+v", g)
	}
	g, _ = estimate.Global([]estimate.Repo{paused, paused, idle}, false)
	if g.Paused != 2 || g.Why != "" || !g.Finish.IsZero() || g.Rate != 2 {
		t.Errorf("every one with work left paused: %+v", g)
	}
	g, _ = estimate.Global([]estimate.Repo{idle}, false)
	if g.Paused != 0 || g.Why != estimate.QueueEmpty {
		t.Errorf("paused with no work left: %+v", g)
	}
	g, _ = estimate.Global([]estimate.Repo{paused, paused}, true)
	if g.Paused != 0 || g.Why != estimate.Paused || !g.Finish.IsZero() {
		t.Errorf("globally paused: %+v", g)
	}
	// With queued issues and no rate yet, it is paused all the same.
	g, _ = estimate.Global([]estimate.Repo{running, {WorkLeft: 1, Why: estimate.Paused}}, false)
	if g.Paused != 1 || g.NotEstimated != 0 || !g.Finish.Equal(running.Finish) || g.Rate != 3 {
		t.Errorf("one paused with no rate: %+v", g)
	}
}

// Paused repos with a finish of their running jobs count towards the finish, apart from those left out of it, under
// their own pauses and the global Pause alike, with a rate or not.
func TestGlobalCountsPausedReposRunningJobs(t *testing.T) {
	paused := estimate.Repo{HasRate: true, Rate: 1, WorkLeft: 50, Why: estimate.Paused}
	first := estimate.Repo{HasRate: true, Rate: 2, WorkLeft: 6, PausedRunning: true, Finish: now.Add(time.Hour)}
	last := estimate.Repo{WorkLeft: 6, PausedRunning: true, Finish: now.Add(3 * time.Hour)}
	off := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, WorkLeft: 2, Finish: now.Add(2 * time.Hour)}
	for _, global := range []bool{false, true} {
		g, _ := estimate.Global([]estimate.Repo{paused, first, last, off}, global)
		if g.PausedRunning != 2 || g.Paused != 1 || g.AutoOff != 1 || g.NotEstimated != 0 || g.Why != "" || g.Rate != 3 || !g.Finish.Equal(last.Finish) {
			t.Errorf("global Pause %v: %+v", global, g)
		}
		g, ok := estimate.Global([]estimate.Repo{last}, global)
		if !ok || g.PausedRunning != 1 || g.HasRate || g.Why != "" || !g.Finish.Equal(last.Finish) {
			t.Errorf("only one with no rate, global Pause %v: %+v", global, g)
		}
	}
}

// span is a job of the repo that ran from start to end (live when end is zero).
func span(kind string, status state.Status, start, end time.Time, numbers ...int) state.Job {
	return state.Job{Repo: repo, Kind: kind, Status: status, Numbers: numbers, Started: start, Since: end}
}

// The rate's hours are busy time: 4 issues merged in 2 hours of running jobs, then 10 hours with the queue empty and
// nothing running, then new work arriving, is 2 issues an hour, not 4 over 12.
func TestRateCountsOnlyBusyTime(t *testing.T) {
	now := on.Add(12 * time.Hour)
	jobs := []state.Job{
		span(tracker.Issues, state.Merged, on, on.Add(time.Hour), 1, 2),
		span(tracker.Issues, state.Merged, on.Add(time.Hour), on.Add(2*time.Hour), 3, 4),
		span(tracker.Spec, state.Working, now, time.Time{}, 5),
	}
	e, _ := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{Items: []tracker.Item{spec(6)}}, now)
	if !e.HasRate || e.Rate != 2.0 {
		t.Errorf("estimate: %+v, want 2.0 issues an hour", e)
	}
	if want := now.Add(time.Hour); !e.Finish.Equal(want) {
		t.Errorf("finish %v, want %v", e.Finish, want)
	}
}

// Two jobs running at once count their overlap once; time before Auto was turned on doesn't count, nor does a failed
// job add issues, though its running time is busy time. 9:00–10:00 and 9:30–11:00 are 2 hours busy; a job from 8:00
// counts from 9:00.
func TestBusyTimeCountsOverlapOnce(t *testing.T) {
	now := on.Add(5 * time.Hour)
	jobs := []state.Job{
		span(tracker.Issues, state.Merged, on, on.Add(time.Hour), 1, 2),
		span(tracker.Issues, state.Merged, on.Add(30*time.Minute), on.Add(2*time.Hour), 3, 4, 5),
		span(tracker.Spec, state.Failed, on.Add(-time.Hour), on.Add(90*time.Minute), 6),
		{Repo: "acme/gears", Kind: tracker.Spec, Status: state.Working, Numbers: []int{1}, Started: on.Add(3 * time.Hour)},
	}
	e, _ := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{}, now)
	if !e.HasRate || e.Rate != 2.5 {
		t.Errorf("estimate: %+v, want 5 issues over 2 busy hours", e)
	}
}

// A live job is busy until now.
func TestALiveJobIsBusyUntilNow(t *testing.T) {
	jobs := []state.Job{
		span(tracker.Issues, state.Merged, on, on.Add(time.Hour), 1, 2, 3),
		span(tracker.Spec, state.Working, on.Add(time.Hour), time.Time{}, 4),
	}
	if e, _ := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{}, on.Add(3*time.Hour)); e.Rate != 1.0 {
		t.Errorf("rate %v, want 3 issues over 3 busy hours", e.Rate)
	}
}

// With Auto off a running job is expected to end at its start plus the typical job length: the median of the recent
// merged jobs' lengths (50, 55 and 57 minutes: 55), whatever started them, dismissed or not, whatever the issue
// count and however long the repo sat idle before. A job started 20 minutes ago ends in 35.
func TestAutoOffFinishesRunningJobsAtTheTypicalLength(t *testing.T) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	dismissed := span(tracker.Spec, state.Merged, ago(30*time.Hour), ago(30*time.Hour-55*time.Minute), 2)
	dismissed.Dismissed = true
	jobs := []state.Job{
		span(tracker.Issues, state.Merged, ago(50*time.Hour), ago(50*time.Hour-50*time.Minute), 1, 3, 4, 5),
		dismissed,
		span(tracker.Spec, state.Merged, ago(26*time.Hour), ago(26*time.Hour-57*time.Minute), 6),
		span(tracker.Issues, state.Failed, ago(5*time.Hour), ago(time.Hour), 7),
		span(tracker.Issues, state.Working, ago(20*time.Minute), time.Time{}, 20, 21, 22, 23, 24),
		span(tracker.Spec, state.AwaitingMerge, ago(10*time.Minute), ago(5*time.Minute), 25),
		{Repo: "acme/gears", Kind: tracker.Spec, Status: state.Merged, Numbers: []int{1}, Started: ago(5 * time.Hour), Since: ago(time.Hour)},
	}
	e := estimate.ForRepoAutoOff(repo, jobs, now)
	if !e.AutoOff || !e.HasLength || e.JobLength != 55*time.Minute || e.HasRate || e.WorkLeft != 6 || e.Why != "" {
		t.Fatalf("estimate: %+v, want Auto off, jobs of 55m over 6 issues", e)
	}
	if want := now.Add(45 * time.Minute); !e.Finish.Equal(want) {
		t.Errorf("finish %v, want the later job's end %v", e.Finish, want)
	}
	e = estimate.ForRepoAutoOff(repo, jobs[:5], now)
	if want := now.Add(35 * time.Minute); !e.Finish.Equal(want) {
		t.Errorf("finish %v, want %v", e.Finish, want)
	}
}

// mergedJobs is jobs of the repo that merged one an hour, the first the longest ago and the last an hour before now, each
// having run its length in minutes.
func mergedJobs(minutes ...int) []state.Job {
	var jobs []state.Job
	for i, m := range minutes {
		end := now.Add(-time.Duration(len(minutes)-i) * time.Hour)
		jobs = append(jobs, span(tracker.Spec, state.Merged, end.Add(-time.Duration(m)*time.Minute), end, 1000+i))
	}
	return jobs
}

// running is a live job of the repo that has run for d.
func running(d time.Duration, n int) state.Job {
	return span(tracker.Spec, state.Working, now.Add(-d), time.Time{}, n)
}

// A job at or past the typical length (20m here) is expected to run the median of the lengths of the merged jobs that
// ran longer than it has; past them all, one more typical length from now. So it never finishes now.
func TestAutoOffAnOverdueJobFinishesAsLongerJobsDid(t *testing.T) {
	history := mergedJobs(80, 10, 20, 60, 20)
	for ranFor, left := range map[time.Duration]time.Duration{
		19 * time.Minute: time.Minute,
		20 * time.Minute: 50 * time.Minute, // of 60 and 80: 70
		30 * time.Minute: 40 * time.Minute,
		60 * time.Minute: 20 * time.Minute, // of 80: one as long as it has run isn't longer
		80 * time.Minute: 20 * time.Minute,
		90 * time.Minute: 20 * time.Minute,
	} {
		e := estimate.ForRepoAutoOff(repo, append(history, running(ranFor, 2)), now)
		if e.JobLength != 20*time.Minute || !e.Finish.Equal(now.Add(left)) || e.Why != "" {
			t.Errorf("run for %v: %+v, want a finish %v from now", ranFor, e, left)
		}
	}
}

// onWorker is jobs as they would be had they run on worker.
func onWorker(worker string, jobs ...state.Job) []state.Job {
	for i := range jobs {
		jobs[i].Worker = worker
	}
	return jobs
}

// A running job is compared with the repo's merged jobs on its own machine, the Mac or a worker, when at least 5 ran
// there, else with those on every machine. The typical job length stays that of them all.
func TestARunningJobIsComparedWithThoseOnItsMachine(t *testing.T) {
	both := slices.Concat(mergedJobs(30, 30, 30, 30, 30), onWorker("pi", mergedJobs(60, 60, 60, 60, 60)...))
	four := slices.Concat(mergedJobs(30, 30, 30, 30, 30, 30), onWorker("pi", mergedJobs(60, 60, 60, 60)...))
	spread := slices.Concat(mergedJobs(20, 20, 20, 50, 50), onWorker("pi", mergedJobs(20, 20, 20, 90, 90)...))
	spreadFour := slices.Concat(mergedJobs(20, 20, 20, 50, 50), onWorker("pi", mergedJobs(20, 20, 20, 90)...))
	mac := func(d time.Duration) []state.Job { return []state.Job{running(d, 2)} }
	pi := func(d time.Duration) []state.Job { return onWorker("pi", running(d, 3)) }
	for name, c := range map[string]struct {
		merged, live []state.Job
		length, left time.Duration // in minutes
	}{
		"on the Mac":                     {both, mac(0), 45, 30},
		"on the worker":                  {both, pi(0), 45, 60},
		"on both, the later":             {both, slices.Concat(pi(0), mac(0)), 45, 60},
		"on a worker with none":          {both, onWorker("new", running(0, 4)), 45, 45},
		"on a worker with 4":             {four, pi(0), 30, 30},
		"overdue on the Mac":             {spread, mac(30 * time.Minute), 20, 20},
		"overdue on the worker":          {spread, pi(30 * time.Minute), 20, 60},
		"overdue on a worker with 4":     {spreadFour, pi(30 * time.Minute), 20, 20}, // of 50, 50 and 90
		"overdue past all on the Mac":    {spread, mac(60 * time.Minute), 20, 20},    // not the worker's 90
		"all on one worker, as on a Mac": {onWorker("pi", mergedJobs(80, 10, 20, 60, 20)...), pi(30 * time.Minute), 20, 40},
	} {
		jobs := slices.Concat(c.merged, c.live)
		e := estimate.ForRepoAutoOff(repo, jobs, now)
		if e.JobLength != c.length*time.Minute || !e.Finish.Equal(now.Add(c.left*time.Minute)) {
			t.Errorf("%s: %+v, want jobs of %dm and a finish %dm from now", name, e, c.length, c.left)
		}
		if auto, _ := estimate.ForRepo(autoOn(), false, jobs, tracker.Queue{}, now); !auto.Finish.Equal(e.Finish) {
			t.Errorf("%s, Auto on: finish %v, want %v", name, auto.Finish, e.Finish)
		}
	}
}

// A machine's own are its last 10 for the typical length and its last 20 for longer ones, not those of the repo's last
// 10 and 20 that ran there: here the Mac's are all later than the worker's.
func TestAMachinesJobsAreItsOwnLastTenAndTwenty(t *testing.T) {
	worker := []int{500, 90} // the 21st and 20th most recent there
	for range 9 {
		worker = append(worker, 200)
	}
	for range 10 {
		worker = append(worker, 60)
	}
	mac := mergedJobs(slices.Repeat([]int{10}, 25)...)
	old := onWorker("pi", mergedJobs(worker...)...)
	for i := range old {
		old[i].Started, old[i].Since = old[i].Started.Add(-1000*time.Hour), old[i].Since.Add(-1000*time.Hour)
	}
	for ranFor, left := range map[time.Duration]time.Duration{
		0:                 60 * time.Minute,
		100 * time.Minute: 100 * time.Minute, // of nine 200s
		210 * time.Minute: 60 * time.Minute,  // the 500 is too old
	} {
		jobs := slices.Concat(mac, old, onWorker("pi", running(ranFor, 2)))
		if e := estimate.ForRepoAutoOff(repo, jobs, now); !e.Finish.Equal(now.Add(left)) {
			t.Errorf("run for %v: finish %v, want %v from now", ranFor, e.Finish.Sub(now), left)
		}
	}
}

// What an overdue job ran before a resume counts, and the time between doesn't: 25 minutes, then 5 more, is 30.
func TestAnOverdueJobCountsWhatItRanBeforeAResume(t *testing.T) {
	live := running(5*time.Minute, 2)
	live.EarlierRuns = []state.Run{{From: now.Add(-3 * time.Hour), To: now.Add(-155 * time.Minute)}}
	if e := estimate.ForRepoAutoOff(repo, append(mergedJobs(10, 20, 20, 60, 80), live), now); !e.Finish.Equal(now.Add(40 * time.Minute)) {
		t.Errorf("finish %v, want 40 minutes from now, %v", e.Finish, now.Add(40*time.Minute))
	}
}

// Longer jobs are looked for among the 20 most recently merged only, though the typical length is the last 10's.
func TestOnlyTheLastTwentyMergedJobsAreLookedAtForLongerOnes(t *testing.T) {
	twenty := make([]int, 20)
	for i := range twenty {
		twenty[i] = 20
	}
	twenty[0] = 60 // the 20th most recent
	for name, c := range map[string]struct {
		lengths []int
		left    time.Duration
	}{
		"the 20th is":     {twenty, 30 * time.Minute},
		"the 21st is not": {append([]int{60}, append(twenty[1:], 20)...), 20 * time.Minute},
	} {
		e := estimate.ForRepoAutoOff(repo, append(mergedJobs(c.lengths...), running(30*time.Minute, 2)), now)
		if e.JobLength != 20*time.Minute || !e.Finish.Equal(now.Add(c.left)) {
			t.Errorf("%s: %+v, want a finish %v from now", name, e, c.left)
		}
	}
}

// The typical length is the median of the last LengthJobs merged jobs only, an even count averaging the middle two.
func TestTheTypicalLengthTakesTheLastTenMergedJobs(t *testing.T) {
	var jobs []state.Job
	// Ten old jobs of 5 hours, then ten recent ones of 10 to 100 minutes.
	for i := range 10 {
		start := now.Add(-time.Duration(100-i) * time.Hour)
		jobs = append(jobs, span(tracker.Spec, state.Merged, start, start.Add(5*time.Hour), i))
	}
	for i := range 10 {
		start := now.Add(-time.Duration(20-i) * time.Hour)
		jobs = append(jobs, span(tracker.Spec, state.Merged, start, start.Add(time.Duration(10*(i+1))*time.Minute), 100+i))
	}
	if d, ok := estimate.JobLength(repo, jobs); !ok || d != 55*time.Minute {
		t.Errorf("job length %v %v, want 55m", d, ok)
	}
}

// A resumed job ran from its start until it failed and from its resume on: the time between is neither busy nor its length.
func TestTheTimeBeforeAResumeDoesNotCount(t *testing.T) {
	j := span(tracker.Spec, state.Merged, now.Add(-30*time.Minute), now, 1)
	j.EarlierRuns = []state.Run{{From: now.Add(-3 * time.Hour), To: now.Add(-150 * time.Minute)}}
	if d, ok := estimate.JobLength(repo, []state.Job{j}); !ok || d != time.Hour {
		t.Errorf("job length %v %v, want 1h", d, ok)
	}
	a := autoOn()
	a.Since = now.Add(-4 * time.Hour)
	if e, ok := estimate.ForRepo(a, false, []state.Job{j}, tracker.Queue{}, now); !ok || !e.HasRate || e.Rate != 1 {
		t.Errorf("rate %+v %v, want 1 an hour", e, ok)
	}
}

// What a resumed job ran before counts towards its length: 50 minutes, then 5 more of a typical hour, leave 5.
func TestAutoOffCountsWhatAResumedJobRanBefore(t *testing.T) {
	live := span(tracker.Spec, state.Working, now.Add(-5*time.Minute), time.Time{}, 2)
	live.EarlierRuns = []state.Run{{From: now.Add(-3 * time.Hour), To: now.Add(-130 * time.Minute)}}
	jobs := []state.Job{span(tracker.Spec, state.Merged, now.Add(-30*time.Hour), now.Add(-29*time.Hour), 1), live}
	if e := estimate.ForRepoAutoOff(repo, jobs, now); !e.Finish.Equal(now.Add(5 * time.Minute)) {
		t.Errorf("finish %v, want 5 minutes from now, %v", e.Finish, now.Add(5*time.Minute))
	}
}

// With Auto off, no merged job ever means no estimate; a length with no live jobs means nothing to finish.
func TestAutoOffWithoutAMergeOrAJob(t *testing.T) {
	failed := span(tracker.Spec, state.Failed, now.Add(-2*time.Hour), now.Add(-time.Hour), 1)
	running := span(tracker.Spec, state.Working, now.Add(-time.Minute), time.Time{}, 2)
	if e := estimate.ForRepoAutoOff(repo, []state.Job{failed, running}, now); e.HasLength || e.Why != estimate.NoHistory || !e.Finish.IsZero() || e.WorkLeft != 1 {
		t.Errorf("no merged job: %+v", e)
	}
	old := span(tracker.Spec, state.Merged, now.Add(-900*time.Hour), now.Add(-899*time.Hour), 3)
	if e := estimate.ForRepoAutoOff(repo, []state.Job{old}, now); !e.HasLength || e.JobLength != time.Hour || e.Why != estimate.NoJobs || !e.Finish.IsZero() {
		t.Errorf("no live jobs: %+v", e)
	}
}

// The global line adds Auto-off repos that have a typical job length: their finish to the latest finish and a count
// of their own, but nothing to the rate, which is only the Auto-on repos'. One with no merged job is left out. It
// shows with every repo's Auto off, with no rate.
func TestGlobalTakesAutoOffRepos(t *testing.T) {
	on := estimate.Repo{HasRate: true, Rate: 3, WorkLeft: 6, Finish: now.Add(time.Hour)}
	off := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, WorkLeft: 2, Finish: now.Add(4 * time.Hour)}
	idle := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, Why: estimate.NoJobs}
	unrated := estimate.Repo{AutoOff: true, WorkLeft: 1, Why: estimate.NoHistory}
	g, ok := estimate.Global([]estimate.Repo{on, off, idle, unrated}, false)
	if !ok || !g.HasRate || g.Rate != 3 || !g.Finish.Equal(off.Finish) || g.AutoOff != 2 || g.NotEstimated != 0 || g.Why != "" {
		t.Errorf("mixed: %+v", g)
	}
	g, ok = estimate.Global([]estimate.Repo{off, unrated}, false)
	if !ok || g.HasRate || g.Rate != 0 || !g.Finish.Equal(off.Finish) || g.AutoOff != 1 || g.Why != "" {
		t.Errorf("every repo Auto off: %+v", g)
	}
	if g, _ := estimate.Global([]estimate.Repo{idle}, false); g.Why != estimate.NoJobs || g.HasRate || !g.Finish.IsZero() {
		t.Errorf("Auto off with no live jobs: %+v", g)
	}
	notYet := estimate.Repo{Why: estimate.NotYet}
	if g, _ := estimate.Global([]estimate.Repo{idle, notYet}, false); g.Why != "" || g.NotEstimated != 1 || !g.Finish.IsZero() {
		t.Errorf("Auto off with no live jobs, beside a repo not yet estimated: %+v", g)
	}
	offRunning := estimate.Repo{AutoOff: true, WorkLeft: 2, Why: estimate.NoHistory}
	if g, _ := estimate.Global([]estimate.Repo{idle, offRunning}, false); g.Why != "" || g.AutoOff != 1 || !g.Finish.IsZero() {
		t.Errorf("Auto off with no live jobs, beside an Auto-off repo with jobs running and no job length: %+v", g)
	}
	if _, ok := estimate.Global([]estimate.Repo{unrated}, false); ok {
		t.Error("a global estimate from an Auto-off repo with no job length")
	}
}

// The global Pause holds back only the repos with Auto on: an Auto-off repo's running jobs carry on, so its finish
// stands, and the Auto-on repos with work left are counted as paused.
func TestTheGlobalPauseLeavesAutoOffReposAlone(t *testing.T) {
	on := estimate.Repo{HasRate: true, Rate: 3, WorkLeft: 6, Why: estimate.Paused}
	off := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, WorkLeft: 2, Finish: now.Add(4 * time.Hour)}
	g, _ := estimate.Global([]estimate.Repo{on, off}, true)
	if g.Why != "" || !g.Finish.Equal(off.Finish) || g.Paused != 1 || g.AutoOff != 1 || g.Rate != 3 {
		t.Errorf("globally paused with an Auto-off finish: %+v", g)
	}
	idle := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, Why: estimate.NoJobs}
	if g, _ := estimate.Global([]estimate.Repo{on, idle}, true); g.Why != estimate.Paused || !g.Finish.IsZero() || g.Paused != 0 {
		t.Errorf("globally paused, no Auto-off finish: %+v", g)
	}
}

// With no finish, an Auto-off repo with a job length and no jobs beside an Auto-on repo its own pauses hold still
// gets a reason: paused, as nothing else has work left.
func TestGlobalPausedBesideAnIdleAutoOffRepo(t *testing.T) {
	paused := estimate.Repo{HasRate: true, Rate: 1, WorkLeft: 5, Why: estimate.Paused}
	idle := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, Why: estimate.NoJobs}
	g, _ := estimate.Global([]estimate.Repo{paused, idle}, false)
	if g.Why != estimate.Paused || !g.Finish.IsZero() || g.Paused != 1 || g.AutoOff != 1 || g.Rate != 1 {
		t.Errorf("own pause beside an idle Auto-off repo: %+v", g)
	}
	running := estimate.Repo{AutoOff: true, HasLength: true, JobLength: time.Hour, WorkLeft: 2, Finish: now.Add(4 * time.Hour)}
	g, _ = estimate.Global([]estimate.Repo{paused, running}, false)
	if g.Why != "" || !g.Finish.Equal(running.Finish) || g.Paused != 1 {
		t.Errorf("own pause beside an Auto-off finish: %+v", g)
	}
}

// Under the global Pause, every Auto-on repo with a rate and work left counts as paused, however many there are;
// one with no work left or no rate yet doesn't, and the Auto-off finish stands.
func TestTheGlobalPauseCountsEveryAutoOnRepoWithWorkLeft(t *testing.T) {
	repos := []estimate.Repo{
		{HasRate: true, Rate: 2, WorkLeft: 6, Why: estimate.Paused},
		{HasRate: true, Rate: 1, WorkLeft: 3, Why: estimate.Paused},
		{HasRate: true, Rate: 1, Why: estimate.Paused}, // no work left
		{Why: estimate.NotYet},
		{AutoOff: true, HasLength: true, JobLength: time.Hour, WorkLeft: 2, Finish: now.Add(4 * time.Hour)},
	}
	g, _ := estimate.Global(repos, true)
	if g.Why != "" || !g.Finish.Equal(now.Add(4*time.Hour)) || g.Paused != 2 || g.AutoOff != 1 || g.NotEstimated != 1 || g.Rate != 3 {
		t.Errorf("globally paused, several Auto-on repos and an Auto-off finish: %+v", g)
	}
}
