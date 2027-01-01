// Package estimate is a repo's finish estimate, and its sum over every repo (GLOSSARY.md): with Auto on, from its
// Auto rate (issues merged per hour of busy time) and its work left; with Auto off, from its typical job length and
// its running jobs' machines and start times, as while Auto is paused and jobs run, or while its running jobs have all its
// work left. It only reads: the state and the queue as last read.
package estimate

import (
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// Why there is no finish time.
const (
	NotYet     = "not-yet"     // no job merged since Auto was turned on: no rate yet
	Paused     = "paused"      // Auto is paused (its own pauses, every machine held back or the global Pause)
	QueueEmpty = "queue-empty" // no work left
	NoHistory  = "no-history"  // Auto off: no job ever merged, so no typical job length to learn from
	NoJobs     = "no-jobs"     // Auto off: no live jobs, so nothing to finish
)

// LengthJobs is how many of a repo's most recently merged jobs its typical job length is the median of.
const LengthJobs = 10

// OverdueJobs is how many of a repo's most recently merged jobs are looked at for ones that ran longer than a job past
// the typical job length has.
const OverdueJobs = 20

// MachineJobs is how many of a repo's merged jobs must have run on a machine (the Mac or a worker) for a job running
// there to be compared with those alone.
const MachineJobs = 5

// Repo is one repo's estimate.
type Repo struct {
	AutoOff   bool          // Auto is off: JobLength, not Rate, and WorkLeft only the live jobs' issues
	Rate      float64       // Auto on: issues merged per hour of busy time; only with HasRate
	HasRate   bool          // Auto on: a job has merged since Auto was turned on
	JobLength time.Duration // Auto off: the typical job length; only with HasLength
	HasLength bool          // Auto off: a job has ever merged
	WorkLeft  int           // the queue's issues and those of jobs not merged yet (Auto off: only the latter)
	Held      int           // issues held out of the queue, and so out of the estimate
	// PausedRunning: Auto is on but paused, and Finish is only its running jobs', from the typical job length. Paused with
	// no such finish is Why.
	PausedRunning bool
	// RunningOnly: Auto is on and not paused, its live jobs have all the work left, and Finish is theirs, from the typical
	// job length, not the rate's.
	RunningOnly bool
	Finish      time.Time // when the work left should be done; zero when Why says why not
	Why         string    // NotYet, Paused or QueueEmpty (Auto off: NoHistory or NoJobs); "" when there is a finish
}

// ForRepo is a's repo's estimate as of now, from its jobs (all jobs will do: only its own count) and its queue; false
// when its Auto is off. The rate is the issues merged since Auto was turned on per hour of busy time: the time since
// then that at least one of the repo's jobs was running, whatever else held it. While Auto is paused nothing starts from
// the queue, so the finish is its running jobs' (runningFinish), which needs no rate. So it is while they have all
// the work left.
func ForRepo(a state.Auto, globalPaused bool, jobs []state.Job, q tracker.Queue, now time.Time) (Repo, bool) {
	if !a.On {
		return Repo{}, false
	}
	e := Repo{Held: len(q.Held)}
	// Each issue counts once: the queue as last read can still list an issue a live job has since claimed.
	left, running := map[int]bool{}, map[int]bool{} // running: those of live jobs
	for _, it := range q.Items {
		countIn(left, it.Kind, it.Numbers())
	}
	merged := 0
	for _, j := range jobs {
		switch {
		case j.Repo != a.Repo:
		case j.Status.Live():
			countIn(left, j.Kind, j.Numbers)
			countIn(running, j.Kind, j.Numbers)
		case j.Status == state.Merged && j.EndedAt().After(a.Since):
			merged += issues(j.Kind, len(j.Numbers))
		}
	}
	e.WorkLeft = len(left)
	if t := busyTime(a.Repo, jobs, a.Since, now); merged > 0 && t > 0 {
		e.HasRate, e.Rate = true, float64(merged)/t.Hours()
	}
	paused := a.PausedNow(globalPaused)
	if paused || len(running) == len(left) {
		e.Finish = runningFinish(a.Repo, jobs, now)
	}
	switch {
	case !e.Finish.IsZero():
		e.PausedRunning, e.RunningOnly = paused, !paused
	case paused:
		e.Why = Paused
	case !e.HasRate:
		e.Why = NotYet
	case e.WorkLeft == 0:
		e.Why = QueueEmpty
	default:
		e.Finish = now.Add(finishIn(e.WorkLeft, e.Rate))
	}
	return e, true
}

// busyTime is how long, between since and now, at least one of repo's jobs was running: each from its start until it
// ended (merged, failed or stopped), or until now while it is live; not between an end and a resume. Jobs running at once count once.
func busyTime(repo string, jobs []state.Job, since, now time.Time) time.Duration {
	type span struct{ from, to time.Time }
	var spans []span
	for _, j := range jobs {
		if j.Repo != repo || j.Started.IsZero() {
			continue
		}
		for _, r := range j.Runs(now) {
			from, to := r.From, r.To
			if from.Before(since) {
				from = since
			}
			if to.After(now) {
				to = now
			}
			if to.After(from) {
				spans = append(spans, span{from, to})
			}
		}
	}
	slices.SortFunc(spans, func(a, b span) int { return a.from.Compare(b.from) })
	var busy time.Duration
	var end time.Time // the end of the time counted so far
	for _, s := range spans {
		if s.from.Before(end) {
			s.from = end
		}
		if s.to.After(s.from) {
			busy += s.to.Sub(s.from)
			end = s.to
		}
	}
	return busy
}

// ForRepoAutoOff is repo's estimate as of now while its Auto is off, from its jobs (all jobs will do: only its own
// count): its running jobs' finish (runningFinish). The work left is only its live jobs' issues: with Auto off nothing
// starts from the queue.
func ForRepoAutoOff(repo string, jobs []state.Job, now time.Time) Repo {
	e := Repo{AutoOff: true}
	left := map[int]bool{}
	for _, j := range jobs {
		if j.Repo == repo && j.Status.Live() {
			countIn(left, j.Kind, j.Numbers)
		}
	}
	e.WorkLeft = len(left)
	e.JobLength, e.HasLength = JobLength(repo, jobs)
	e.Finish = runningFinish(repo, jobs, now)
	switch {
	case !e.HasLength:
		e.Why = NoHistory
	case e.Finish.IsZero():
		e.Why = NoJobs
	}
	return e
}

// runningFinish is when the last of repo's live jobs should end; zero when it has none, or has never merged a job. Each
// is compared with the merged jobs sameMachine gives, and ends once it has run their typical length
// (what it ran before a resume counts). One that already has is expected to run as long as the median of those of the
// OverdueJobs most recent that ran longer than it has, or one more typical length from now when none did.
func runningFinish(repo string, jobs []state.Job, now time.Time) time.Time {
	merged := mergedJobs(repo, jobs)
	if len(merged) == 0 {
		return time.Time{}
	}
	var finish time.Time
	for _, j := range jobs {
		if j.Repo != repo || !j.Status.Live() {
			continue
		}
		like := sameMachine(merged, j.Worker)
		typical := median(lengths(like, LengthJobs))
		soFar, total := ran(j.Runs(now)), typical
		if soFar >= typical {
			total = soFar + typical
			if longer := slices.DeleteFunc(lengths(like, OverdueJobs), func(d time.Duration) bool { return d <= soFar }); len(longer) > 0 {
				total = median(longer)
			}
		}
		if end := now.Add(total - soFar); end.After(finish) {
			finish = end
		}
	}
	return finish
}

// sameMachine is those of merged that ran on worker ("" is the Mac) when there are at least MachineJobs, else all of them.
func sameMachine(merged []state.Job, worker string) []state.Job {
	var there []state.Job
	for _, j := range merged {
		if j.Worker == worker {
			there = append(there, j)
		}
	}
	if len(there) < MachineJobs {
		return merged
	}
	return there
}

// JobLength is repo's typical job length: the median length of its LengthJobs most recently merged jobs, whichever
// machine each ran on; false when it has never merged a job.
func JobLength(repo string, jobs []state.Job) (time.Duration, bool) {
	merged := mergedJobs(repo, jobs)
	if len(merged) == 0 {
		return 0, false
	}
	return median(lengths(merged, LengthJobs)), true
}

// mergedJobs is repo's merged jobs, the latest merged first: of any age, however they were started, dismissed or not.
func mergedJobs(repo string, jobs []state.Job) []state.Job {
	var merged []state.Job
	for _, j := range jobs {
		if j.Repo == repo && j.Status == state.Merged && !j.Started.IsZero() {
			merged = append(merged, j)
		}
	}
	slices.SortFunc(merged, func(a, b state.Job) int { return b.EndedAt().Compare(a.EndedAt()) })
	return merged
}

// lengths is the time from start to merge, less any between an end and a resume, of each of the first n of merged.
func lengths(merged []state.Job, n int) []time.Duration {
	merged = merged[:min(len(merged), n)]
	ds := make([]time.Duration, len(merged))
	for i, j := range merged {
		ds[i] = ran(j.Runs(j.EndedAt()))
	}
	return ds
}

// median is the middle of ds, which has at least one, or the mean of the middle two.
func median(ds []time.Duration) time.Duration {
	ds = slices.Sorted(slices.Values(ds))
	n := len(ds)
	if n%2 == 1 {
		return ds[n/2]
	}
	return (ds[n/2-1] + ds[n/2]) / 2
}

// ran is how long runs took together.
func ran(runs []state.Run) time.Duration {
	var d time.Duration
	for _, r := range runs {
		d += max(r.To.Sub(r.From), 0)
	}
	return d
}

// MaxFinish caps how far off a finish can be, so a tiny rate can't overflow time.Duration.
const MaxFinish = 10 * 365 * 24 * time.Hour

// finishIn is how long workLeft takes at rate issues an hour, at most MaxFinish.
func finishIn(workLeft int, rate float64) time.Duration {
	d := float64(workLeft) / rate * float64(time.Hour)
	if d >= float64(MaxFinish) {
		return MaxFinish
	}
	return time.Duration(d).Round(time.Second)
}

// issues is how many issues a spec or an issue group counts as: a spec is 1.
func issues(kind string, n int) int {
	if kind == tracker.Spec {
		return 1
	}
	return n
}

// countIn adds the issues of a spec or an issue group to left: a spec counts as 1, its own number.
func countIn(left map[int]bool, kind string, numbers []int) {
	if kind == tracker.Spec && len(numbers) > 1 {
		numbers = numbers[:1]
	}
	for _, n := range numbers {
		left[n] = true
	}
}

// All is the estimate over every repo with Auto on, and every repo with Auto off that has a typical job length.
type All struct {
	Rate          float64   // the sum of the rates of the Auto-on repos with work left, paused or not; only with HasRate
	HasRate       bool      // an Auto-on repo with work left has a rate (Auto-off repos have none)
	Finish        time.Time // the latest of the repos' finishes; zero when Why says why not, or when every one with work left is paused
	NotEstimated  int       // repos with Auto on, not paused, and no rate or finish yet
	NoRate        int       // repos with Auto on, not paused, and no rate yet, whose running jobs have all the work left: in Finish, counted apart
	PausedRunning int       // repos with Auto on that pauses hold, with running jobs: in Finish for those only, counted apart
	Paused        int       // repos with Auto on and work left that pauses hold, with no finish: left out of Finish
	AutoOff       int       // repos with Auto off and a typical job length: in Finish, counted apart
	Why           string    // NotYet (no repo has a rate or a job length), Paused (the global Pause, or no finish beside Auto-off repos while pauses hold the rest), QueueEmpty, NoJobs (only Auto-off repos, none with live jobs); "" otherwise
}

// Global sums repos: each with Auto on, or with Auto off (an Auto-off one counts only with a typical job length);
// false when none count. Only the Auto-on repos with work left add to the rate. A paused repo with running
// jobs adds their finish; one with none has no finish, so it is counted in Paused rather than silently left out of the finish. globalPaused is the
// global Pause, which each Auto-on repo's own estimate already takes in: here it only says why there is no finish.
func Global(repos []Repo, globalPaused bool) (All, bool) {
	var g All
	// estimated is the repos with Auto on that have a rate or a finish, or are paused; empty, those of them with no work left.
	estimated, empty, offUnratedLive := 0, 0, 0
	for _, r := range repos {
		switch {
		case r.AutoOff && !r.HasLength:
			// Not counted, but its running jobs mean "no jobs running" would be wrong.
			if r.WorkLeft > 0 {
				offUnratedLive++
			}
			continue
		case r.AutoOff:
			g.AutoOff++
		case r.Why == NotYet:
			g.NotEstimated++
		default:
			estimated++
			if r.HasRate && r.WorkLeft > 0 {
				g.HasRate = true
				g.Rate += r.Rate
			}
			switch {
			case r.PausedRunning:
				g.PausedRunning++
			case r.RunningOnly && !r.HasRate:
				g.NoRate++
			case r.Why == QueueEmpty || r.WorkLeft == 0 && r.Why == Paused:
				empty++
			case r.Why == Paused:
				g.Paused++
			}
		}
		if r.Finish.After(g.Finish) {
			g.Finish = r.Finish
		}
	}
	if estimated+g.AutoOff+g.NotEstimated == 0 {
		return All{}, false
	}
	switch {
	case !g.Finish.IsZero():
	case estimated == 0 && g.AutoOff == 0:
		g.Why = NotYet
	case globalPaused && estimated > 0:
		g.Why, g.Paused = Paused, 0
	case g.Paused > 0 && g.AutoOff > 0:
		// No finish beside Auto-off repos: those have no jobs running, and the rest with work left are paused. Say so,
		// or the line would give an Auto-off count and no reason.
		g.Why = Paused
	case g.Paused > 0:
		// Only Auto-on repos: "+N repos paused" already says why.
	case estimated == 0 && g.NotEstimated == 0 && offUnratedLive == 0:
		g.Why = NoJobs
	case estimated == 0:
		// Repos with Auto on and no rate yet, or with Auto off and no job length, may well have jobs running: "no jobs
		// running" would be wrong.
	case empty == estimated:
		g.Why = QueueEmpty
	}
	return g, true
}
