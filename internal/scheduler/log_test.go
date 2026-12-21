package scheduler

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// A repo Auto holds back logs why once, not on every pass, and again only when the reason changes.
func TestHoldingBackIsLoggedOncePerReason(t *testing.T) {
	logs := logtest.Capture(t)
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{Store: store}
	repo := config.Repo{Name: "acme/widgets", SessionsAtOnce: 1, Labels: config.Labels{InProgress: "in-progress"}}
	q := tracker.Queue{Items: []tracker.Item{{Kind: tracker.Spec, Number: 4, Title: "Next"}}}
	pass := func() {
		t.Helper()
		if err := s.fillRepo(context.Background(), repo, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetAuto(repo.Name, true); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(state.Job{ID: "a", Repo: repo.Name, Name: "widgets-spec-3", Status: state.Working}); err != nil {
		t.Fatal(err)
	}
	pass()
	pass()
	if err := s.Pause(repo.Name, PauseUsageCap, "the default account is at 95% of its usage"); err != nil {
		t.Fatal(err)
	}
	pass()
	pass()
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	pass()

	got := logs.Find("Auto holding back")
	if len(got) != 3 {
		t.Fatalf("%d hold lines, want 3: %v", len(got), got)
	}
	for i, want := range []string{"no free slot: 1 of 1 sessions in use", "usage-cap: the default account is at 95% of its usage", "the global Pause is on"} {
		if got[i].Attrs["repo"] != repo.Name || got[i].Attrs["why"] != want {
			t.Errorf("line %d = %v, want why=%q", i, got[i], want)
		}
	}
}
