package jobs

import (
	"context"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

func TestParseReport(t *testing.T) {
	for line, want := range map[string]*report{
		"NOTHING TO BUILD: no ticket is ready":              {why: "no ticket is ready"},
		"NOTHING TO BUILD (#12): merged in #9":              {why: "merged in #9", built: []int{12}},
		"  NOTHING TO BUILD (#12, #15,#12): merged in #9  ": {why: "merged in #9", built: []int{12, 15}},
		"NOTHING TO BUILD":                                  nil,
		"NOTHING TO BUILD:":                                 nil,
		"NOTHING TO BUILD (12): merged":                     nil,
		"NOTHING TO BUILD (#12 merged)":                     nil,
		"There is NOTHING TO BUILD: no ticket":              nil,
		"nothing to build: no ticket is ready":              nil,
		"":                                                  nil,
	} {
		got, ok := parseReport(line)
		if ok != (want != nil) || ok && (got.why != want.why || !slices.Equal(got.built, want.built)) {
			t.Errorf("parseReport(%q) = %+v %v, want %+v", line, got, ok, want)
		}
	}
}

// A report whose worktree can't be read neither waits as nothing to build nor fails: it stalls, saying so.
func TestAReportThatCantBeCheckedStalls(t *testing.T) {
	j := state.Job{ID: "j1", Name: "acme-1", Repo: "acme/widgets", Kind: tracker.Issues, Numbers: []int{11}, Status: state.TurnEnded,
		Branch: "code-factory/acme-1", Worktree: t.TempDir() + "/gone", LastLine: "NOTHING TO BUILD (#11): merged in #9"}
	m := stopManager(t, "true", j)
	if !m.nothingToBuild(context.Background(), config.Repo{Name: "acme/widgets"}, j) {
		t.Fatal("the flow went on")
	}
	if got, _ := m.Store.Job("j1"); got.Status != state.Stalled || got.Waiting == "" || len(got.Built) != 0 {
		t.Errorf("job: %+v", got)
	}
}

// A job whose session goes while it waits with nothing to build fails, and keeps that it had nothing to build, so Auto
// leaves its item alone; one that was working doesn't get it.
func TestASessionGoneWithNothingToBuildKeepsTheReport(t *testing.T) {
	for status, want := range map[state.Status]bool{state.NothingToBuild: true, state.Working: false} {
		j := state.Job{ID: "j1", Name: "acme-1", Repo: "acme/widgets", Kind: tracker.Issues, Numbers: []int{11}, Status: status, Pane: "%1"}
		m := stopManager(t, "true", j)
		if err := m.sessionEnded(context.Background(), j); err != nil {
			t.Fatal(err)
		}
		if got, _ := m.Store.Job("j1"); got.Status != state.Failed || got.NothingToBuild != want {
			t.Errorf("from %s: %+v, want failed with NothingToBuild %v", status, got, want)
		}
	}
}
