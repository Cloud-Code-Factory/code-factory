package state_test

import (
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// Every change of a job's status is logged once, with the job, its repo, the old and new status and the reason;
// a write that leaves the status as it was logs nothing.
func TestStatusChangesAreLoggedOnce(t *testing.T) {
	logs := logtest.Capture(t)
	s, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	j := state.Job{ID: "a1", Repo: "acme/widgets", Name: "widgets-spec-3", Status: state.Working}
	if err := s.Put(j); err != nil {
		t.Fatal(err)
	}
	j.LastLine = "still working"
	if err := s.Put(j); err != nil { // same status: no line
		t.Fatal(err)
	}
	if _, _, err := s.Update("a1", func(j *state.Job) bool {
		j.Status, j.Waiting = state.NeedsYou, "a permission prompt"
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Update("a1", func(j *state.Job) bool { j.Waiting = "other"; return true }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Update("a1", func(j *state.Job) bool {
		j.Status, j.Waiting, j.PR, j.PRURL = state.AwaitingMerge, "", 12, "https://github.com/acme/widgets/pull/12"
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Update("a1", func(j *state.Job) bool {
		j.Status, j.Error = state.Failed, "its session ended"
		return true
	}); err != nil {
		t.Fatal(err)
	}

	got := logs.Find("job status")
	want := []map[string]string{
		{"job": "widgets-spec-3", "repo": "acme/widgets", "from": "none", "to": "working"},
		{"job": "widgets-spec-3", "repo": "acme/widgets", "from": "working", "to": "needs-you", "why": "a permission prompt"},
		{"job": "widgets-spec-3", "repo": "acme/widgets", "from": "needs-you", "to": "awaiting-merge", "pr": "https://github.com/acme/widgets/pull/12"},
		{"job": "widgets-spec-3", "repo": "acme/widgets", "from": "awaiting-merge", "to": "failed", "why": "its session ended", "pr": "https://github.com/acme/widgets/pull/12"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d job status lines, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		for k, v := range w {
			if got[i].Attrs[k] != v {
				t.Errorf("line %d: %s=%q, want %q (%v)", i, k, got[i].Attrs[k], v, got[i])
			}
		}
		if _, ok := got[i].Attrs["why"]; !ok && w["why"] != "" {
			t.Errorf("line %d has no why", i)
		}
	}
}
