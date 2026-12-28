package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Resume applies to a failed or stopped job whose session started in a worktree, until it is dismissed.
func TestCanResume(t *testing.T) {
	ran := Job{ID: "a", Status: Failed, SessionID: "s1", Worktree: "/w", SessionOpened: true}
	with := func(change func(*Job)) Job { j := ran; change(&j); return j }
	for _, c := range []struct {
		what string
		job  Job
		want bool
	}{
		{"failed", ran, true},
		{"stopped", with(func(j *Job) { j.Status = Stopped }), true},
		{"merged", with(func(j *Job) { j.Status = Merged }), false},
		{"live, as a stuck merge is", with(func(j *Job) { j.Status = MergeStuck }), false},
		{"working", with(func(j *Job) { j.Status = Working }), false},
		{"dismissed", with(func(j *Job) { j.Dismissed = true }), false},
		{"its session never started", with(func(j *Job) { j.SessionOpened = false }), false},
		{"no worktree", with(func(j *Job) { j.Worktree = "" }), false},
		{"an older record, with a hook seen", with(func(j *Job) { j.SessionOpened, j.Hooked = false, true }), true},
		{"an older record, stopped", with(func(j *Job) { j.SessionOpened, j.Status = false, Stopped }), true},
		{"stopped at a dialog before its first prompt", with(func(j *Job) { j.NeverStarted, j.Status = true, Stopped }), false},
	} {
		if got := c.job.CanResume(); got != c.want {
			t.Errorf("%s: %t, want %t", c.what, got, c.want)
		}
	}
}

// A state file from before jobs could be resumed loads, its jobs never resumed.
func TestAnOlderStateFileHasNoResumedJob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"jobs":[{"id":"a","status":"failed","sessionId":"s1","worktree":"/w","hooked":true,"claimed":false,"started":"2026-03-10T02:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if j, ok := s.Job("a"); !ok || j.Resumed() || !j.CanResume() {
		t.Errorf("job %+v %t", j, ok)
	}
}

func TestRunsOfAResumedJob(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 3, 10, 2, m, 0, 0, time.UTC) }
	j := Job{Status: Working, Started: at(30), Since: at(31), EarlierRuns: []Run{{at(0), at(10)}}}
	if got := j.Runs(at(40)); len(got) != 2 || got[0] != (Run{at(0), at(10)}) || got[1] != (Run{at(30), at(40)}) {
		t.Errorf("live: %v", got)
	}
	j.Status, j.Since = Failed, at(35)
	if got := j.Runs(at(40)); got[1] != (Run{at(30), at(35)}) {
		t.Errorf("ended: %v", got)
	}
}
