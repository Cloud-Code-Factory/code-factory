package workers_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// jobsWorld is a worker, mini, in a config, with the jobs that ran there and what is kept of its memory.
type jobsWorld struct {
	t     *testing.T
	cfg   *config.Config
	path  string
	store *state.Store
	n     int
}

func newJobsWorld(t *testing.T, w config.Worker) *jobsWorld {
	t.Helper()
	j := &jobsWorld{t: t, cfg: &config.Config{}, path: filepath.Join(t.TempDir(), "state.json")}
	j.reopen()
	w.Alias = "mini"
	if err := j.cfg.AddWorker(w); err != nil {
		t.Fatal(err)
	}
	j.read(0, false) // a pass before any job
	return j
}

// reopen is a restart: the state file read again.
func (j *jobsWorld) reopen() {
	j.t.Helper()
	var err error
	if j.store, err = state.Open(j.path); err != nil {
		j.t.Fatal(err)
	}
}

func (j *jobsWorld) worker() config.Worker {
	w, _ := j.cfg.Worker("mini")
	return w
}

func (j *jobsWorld) read(used float64, critical bool) {
	j.t.Helper()
	if err := workers.NoteMemory(j.store, j.worker(), j.store.Jobs(), used, critical); err != nil {
		j.t.Fatal(err)
	}
}

func (j *jobsWorld) start() state.Job {
	j.t.Helper()
	j.n++
	job := state.Job{ID: fmt.Sprint("j", j.n), Name: "job", Worker: "mini", Status: state.Working, Started: time.Now().UTC()}
	return j.put(job)
}

func (j *jobsWorld) end(job state.Job) {
	job.Status = state.Merged
	j.put(job)
}

func (j *jobsWorld) put(job state.Job) state.Job {
	j.t.Helper()
	if err := j.store.Put(job); err != nil {
		j.t.Fatal(err)
	}
	return job
}

// run runs jobs one after the other, each with one reading.
func (j *jobsWorld) run(jobs int, used float64, critical bool) {
	j.t.Helper()
	for range jobs {
		job := j.start()
		j.read(used, critical)
		j.end(job)
	}
}

func (j *jobsWorld) set(sessions, implementers int) {
	j.t.Helper()
	if err := j.cfg.SetWorker(config.Worker{Alias: "mini", SessionsAtOnce: sessions, ImplementersAtOnce: implementers}); err != nil {
		j.t.Fatal(err)
	}
}

// want checks the implementers at once suggested now; 0: none.
func (j *jobsWorld) want(when string, implementers int) {
	j.t.Helper()
	got := 0
	if s := workers.AfterJobs(j.store, j.worker()); s != nil {
		got = s.Implementers
	}
	if got != implementers {
		j.t.Errorf("%s: %d implementers suggested, want %d", when, got, implementers)
	}
}

func TestAfterJobsSuggestsOneMoreOrOneFewer(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		implementers int
		used         float64
		paused       bool
		want         *workers.JobSuggestion
	}{
		"low":                        {2, 0.555, false, &workers.JobSuggestion{Implementers: 3, Peak: 55}},
		"just under 60%":             {2, 0.599, false, &workers.JobSuggestion{Implementers: 3, Peak: 59}},
		"60%":                        {2, 0.60, false, nil},
		"90%":                        {2, 0.90, false, nil},
		"just over 90%":              {2, 0.901, false, &workers.JobSuggestion{Implementers: 1, Peak: 91}},
		"memory-paused":              {4, 0.75, true, &workers.JobSuggestion{Implementers: 3, Peak: 75, MemoryPaused: true}},
		"memory-paused at a low use": {4, 0.40, true, &workers.JobSuggestion{Implementers: 3, Peak: 40, MemoryPaused: true}},
		"none more than 10":          {10, 0.30, false, nil},
		"none fewer than 1":          {1, 0.95, true, nil},
		"up to 10":                   {9, 0.30, false, &workers.JobSuggestion{Implementers: 10, Peak: 30}},
		"the default":                {0, 0.30, false, &workers.JobSuggestion{Implementers: 6, Peak: 30}},
		"not read":                   {2, 0, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newJobsWorld(t, config.Worker{SessionsAtOnce: 1, ImplementersAtOnce: c.implementers})
			w.run(3, c.used, c.paused)
			got := workers.AfterJobs(w.store, w.worker())
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				t.Errorf("suggested %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestAfterJobsWaitsForThreeJobs(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 1, ImplementersAtOnce: 2})
	w.run(2, 0.3, false)
	w.read(0.99, true) // with no job there, it says nothing of the numbers
	third := w.start()
	w.read(0.4, false)
	w.want("two jobs, and one still running", 0)
	unread := w.start()
	w.end(unread)
	w.want("a job its memory was never read during", 0)
	w.end(third)
	w.reopen()
	w.want("three jobs, after a restart", 3)
	w.run(1, 0.95, false)
	w.want("a later job over 90%", 1)
}

func TestAChangeOfEitherNumberStartsTheCountAgain(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 1, ImplementersAtOnce: 2})
	w.run(3, 0.3, false)
	w.want("three jobs", 3)
	w.set(1, 2)
	w.want("the same numbers saved", 3)
	w.set(2, 2)
	w.want("more sessions", 0)
	w.run(3, 0.3, false)
	w.want("three more jobs", 3)
	w.set(2, 3)
	w.set(2, 2)
	w.want("changed and changed back between two passes", 0)
	w.run(2, 0.3, false)
	w.want("two jobs since", 0)
}

// A job that started before the change runs with the old numbers: neither it nor a reading while it works counts.
func TestAJobThatSpansAChangeIsntCounted(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 2, ImplementersAtOnce: 5})
	old := w.start()
	w.read(0.95, true)
	w.set(2, 4)
	beside := w.start()
	w.read(0.95, true)
	w.end(old)
	w.read(0.5, false)
	w.end(beside)
	w.run(1, 0.5, false)
	w.want("two jobs at the new numbers", 0)
	w.run(1, 0.5, false)
	w.want("three", 5)
}

// The CLI's change is dated when it is made, and a job may start before the running code-factory has taken it in.
func TestAJobStartedWithTheOldNumberAfterAChangeIsntCounted(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 2, ImplementersAtOnce: 5})
	w.set(2, 4)
	old := w.start()
	old.Implementers = 5
	w.put(old)
	w.read(0.95, true)
	w.end(old)
	w.run(3, 0.5, false)
	w.want("three jobs at the new number", 5)
}

func TestADismissedSuggestionStaysHiddenUntilTheNumbersChange(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 1, ImplementersAtOnce: 2})
	w.run(3, 0.3, false)
	dismiss := func(n int) {
		t.Helper()
		if err := workers.DismissAfterJobs(w.store, w.worker(), n); err != nil {
			t.Fatal(err)
		}
	}
	dismiss(1)
	w.want("another number dismissed", 3)
	dismiss(3)
	w.run(3, 0.4, false)
	w.reopen()
	w.want("dismissed", 0)
	w.set(2, 2)
	w.run(3, 0.4, false)
	w.want("after a change", 3)
}

func TestAWorkerAddedAgainStartsWithNothingKept(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 1, ImplementersAtOnce: 2})
	w.run(3, 0.3, false)
	if err := w.cfg.RemoveWorker("mini", nil); err != nil {
		t.Fatal(err)
	}
	if err := w.cfg.AddWorker(config.Worker{Alias: "mini", SessionsAtOnce: 1, ImplementersAtOnce: 2}); err != nil {
		t.Fatal(err)
	}
	w.want("added again", 0)
	w.run(2, 0.3, false)
	w.want("two jobs since", 0)
}

func TestACloudWorkerHasNoSuggestion(t *testing.T) {
	t.Parallel()
	w := newJobsWorld(t, config.Worker{SessionsAtOnce: 1, ImplementersAtOnce: 2, Cloud: &config.CloudWorker{ID: "w", Host: "h", User: "u"}})
	w.run(3, 0.3, false)
	w.want("a cloud worker", 0)
	if m, ok := w.store.WorkerMemory("mini"); ok {
		t.Errorf("kept %+v", m)
	}
}
