package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type missingLabel struct {
	Role string `json:"role"`
	Name string `json:"name"`
}

type labelsRepo struct {
	Name          string         `json:"name"`
	MissingLabels []missingLabel `json:"missingLabels"`
	Pauses        []pause        `json:"pauses"`
}

func missingOf(t *testing.T, s *testharness.Server) []missingLabel {
	t.Helper()
	var st struct {
		Repos []labelsRepo `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos %+v", st.Repos)
	}
	return st.Repos[0].MissingLabels
}

// noClaimLabel is acme/widgets with a ready spec, on GitHub without its in-progress label.
func noClaimLabel(t *testing.T, o testharness.Options) *testharness.Server {
	t.Helper()
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": specs(3)}
	o.Labels = map[string][]string{"acme/widgets": {"ready-for-agent", "needs-triage", "bug"}}
	return testharness.Start(t, o)
}

func labelCreates(s *testharness.Server) [][]string {
	var out [][]string
	for _, c := range s.Calls() {
		if len(c) >= 2 && c[0] == "label" && c[1] == "create" {
			out = append(out, c)
		}
	}
	return out
}

// A repo whose claim label is missing on GitHub shows it in its state, and Start there is refused before anything is
// claimed, with no failed job.
func TestMissingClaimLabelShowsAndRefusesStart(t *testing.T) {
	testharness.Parallel(t)
	s := noClaimLabel(t, testharness.Options{})
	if got := missingOf(t, s); !slices.Equal(got, []missingLabel{{"inProgress", "in-progress"}}) {
		t.Fatalf("missing labels %+v, want in-progress", got)
	}
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusConflict || j.ID != "" {
		t.Fatalf("start: %d %+v %q, want a 409 refusal with no job", code, j, msg)
	}
	if want := "in-progress"; !strings.Contains(msg, want) {
		t.Errorf("refusal %q doesn't name the label", msg)
	}
	if w := ghWrites(s); len(w) != 0 {
		t.Errorf("claimed anyway: %v", w)
	}
	if len(s.AuthChecks()) != 0 || len(s.ClaudeRuns()) != 0 {
		t.Error("the refused Start went on to the sign-in check or a session")
	}
	var st jobsState
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 0 {
		t.Errorf("jobs %+v, want none: a refused Start isn't a failed job", st.Jobs)
	}
}

// Auto doesn't start jobs in a repo whose claim label is missing, and doesn't pause for failed jobs there either.
func TestAutoStartsNothingWithoutTheClaimLabel(t *testing.T) {
	testharness.Parallel(t)
	s := noClaimLabel(t, testharness.Options{})
	setAuto(t, s, true)
	time.Sleep(5 * testharness.Refresh)
	st := autoNow(t, s)
	if len(st.Jobs) != 0 || len(ghWrites(s)) != 0 || len(s.ClaudeRuns()) != 0 {
		t.Fatalf("Auto started something: jobs %+v, writes %v", st.Jobs, ghWrites(s))
	}
	if p := st.Repos[0].Pauses; len(p) != 0 {
		t.Errorf("pauses %+v, want none", p)
	}

	// Once the label is created, Auto starts the spec.
	mustPost(t, s, "/api/labels", map[string]string{"repo": "acme/widgets", "name": "in-progress"})
	s.WaitFor("Auto to start the spec", func() bool { return len(jobsWith(autoNow(t, s), "working")) == 1 })
}

// POST /api/labels creates a missing label with gh label create, in its role's colour and description, and the
// warning clears.
func TestCreateMissingLabel(t *testing.T) {
	testharness.Parallel(t)
	s := noClaimLabel(t, testharness.Options{})
	mustPost(t, s, "/api/labels", map[string]string{"repo": "acme/widgets", "name": "in-progress"})
	c := labelCreates(s)
	if len(c) != 1 {
		t.Fatalf("label creates %v, want one", c)
	}
	if c[0][2] != "in-progress" || flagValue(c[0], "--repo") != "acme/widgets" || flagValue(c[0], "--color") != "fbca04" ||
		flagValue(c[0], "--description") != "Claimed by a Code Factory job" {
		t.Errorf("gh %v", c[0])
	}
	if got := missingOf(t, s); len(got) != 0 {
		t.Errorf("still missing %+v", got)
	}
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Errorf("start after creating the label: %d %s", code, msg)
	}
}

// Only a missing label the repo is configured with can be created; nothing else reaches GitHub.
func TestCreateLabelRefusesOthers(t *testing.T) {
	testharness.Parallel(t)
	s := noClaimLabel(t, testharness.Options{})
	for body, want := range map[string]int{
		`{"repo":"acme/gears","name":"in-progress"}`:       http.StatusNotFound,
		`{"repo":"acme/widgets","name":"wontfix"}`:         http.StatusBadRequest,
		`{"repo":"acme/widgets","name":"spec"}`:            http.StatusBadRequest, // no spec label any more
		`{"repo":"acme/widgets","name":"bug"}`:             http.StatusBadRequest,
		`{"repo":"acme/widgets","name":"ready-for-agent"}`: http.StatusConflict, // exists already
	} {
		if code, out := s.Post("/api/labels", body); code != want {
			t.Errorf("%s: %d %s, want %d", body, code, out, want)
		}
	}
	if c := labelCreates(s); len(c) != 0 {
		t.Errorf("label creates %v, want none", c)
	}
}

// Renaming a label in the repo's panel to one GitHub doesn't have shows the warning.
func TestRenamingToAMissingLabelShowsTheWarning(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Labels: map[string][]string{"acme/widgets": {"ready-for-agent", "in-progress", "needs-triage"}},
	})
	if got := missingOf(t, s); len(got) != 0 {
		t.Fatalf("missing %+v before the rename", got)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets",
		"labels": map[string]string{"ready": "agent-ready", "inProgress": "in-progress"}})
	if got := missingOf(t, s); !slices.Equal(got, []missingLabel{{"ready", "agent-ready"}}) {
		t.Errorf("missing %+v, want agent-ready", got)
	}
}

// No label says an issue is a spec: a repo without a spec label misses nothing, and none is offered.
func TestNoSpecLabelIsMissing(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3)},
		Labels: map[string][]string{"acme/widgets": {"ready-for-agent", "in-progress", "needs-triage"}},
	})
	if got := missingOf(t, s); len(got) != 0 {
		t.Fatalf("missing labels %+v, want none", got)
	}
	for _, c := range s.Calls() {
		if strings.Contains(strings.Join(c, " "), "/labels/spec") {
			t.Errorf("asked GitHub for a spec label: %v", c)
		}
	}
}
