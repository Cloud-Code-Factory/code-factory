package server_test

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The model sessions start with: the default model, or a repo's own.

// startedOn is the model of the nth session claude was started for, given before the "--" that ends the flags.
func startedOn(t *testing.T, s *testharness.Server, n int) string {
	t.Helper()
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) > n })
	a := s.ClaudeRuns()[n].Args
	if end := slices.Index(a, "--"); end >= 0 && slices.Index(a, "--model") > end {
		t.Errorf("args %q: want --model before --", a)
	}
	return flagValue(a, "--model")
}

func models(t *testing.T, s *testharness.Server) (global, repo string) {
	t.Helper()
	var st struct {
		DefaultModel string `json:"defaultModel"`
		Repos        []struct {
			Model string `json:"model"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos: %+v", st.Repos)
	}
	return st.DefaultModel, st.Repos[0].Model
}

// On the Mac and on a worker alike, a job, a blank Claude terminal and a triage terminal start on the repo's model:
// Opus with nothing set, the default model once it changes, and the repo's own over it. Both settings survive a
// restart.
func TestSessionsStartOnTheReposModel(t *testing.T) {
	testharness.Parallel(t)
	for _, worker := range []string{"", "cf-test"} {
		var s *testharness.Server
		on := ""
		if worker == "" {
			s, _ = widgets(t, testharness.Options{})
		} else {
			s, _ = onWorker(t, testharness.Options{})
			on = `,"worker":"` + worker + `"`
			installSkills(t, filepath.Join(s.Home, ".claude"), "triage")
		}
		if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3`+on+`}`); code != http.StatusOK {
			t.Fatalf("%q: start: %d %s", worker, code, msg)
		}
		if got := startedOn(t, s, 0); got != "opus" {
			t.Errorf("%q: a job with nothing set started on %q", worker, got)
		}
		open := func(more string) string {
			t.Helper()
			n := len(s.ClaudeRuns())
			openOn(t, s, `{"repo":"acme/widgets","kind":"claude"`+more+on+`}`)
			return startedOn(t, s, n)
		}
		if got := open(""); got != "opus" {
			t.Errorf("%q: a Claude terminal with nothing set started on %q", worker, got)
		}
		mustPost(t, s, "/api/default-model", map[string]any{"model": "sonnet"})
		if got := open(""); got != "sonnet" {
			t.Errorf("%q: a Claude terminal with the default model Sonnet started on %q", worker, got)
		}
		if got := open(`,"issue":9`); got != "sonnet" {
			t.Errorf("%q: a triage terminal with the default model Sonnet started on %q", worker, got)
		}
		mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "model": "opus"})
		if got := open(""); got != "opus" {
			t.Errorf("%q: a Claude terminal in a repo pinned to Opus started on %q", worker, got)
		}
		s.Restart()
		if global, repo := models(t, s); global != "sonnet" || repo != "opus" {
			t.Errorf("%q: after a restart: default %q, the repo's %q", worker, global, repo)
		}
	}
}

// A job in a repo pinned to a model starts on it, whatever the default model.
func TestAJobStartsOnItsReposPinnedModel(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "model": "sonnet"})
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	if got := startedOn(t, s, 0); got != "sonnet" {
		t.Errorf("started on %q", got)
	}
}

// An unknown model is refused, naming the field, and changes nothing; a repo goes back to following the default model
// with an empty one.
func TestEditModels(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{DefaultModel: "sonnet"})
	for path, body := range map[string]string{
		"/api/default-model": `{"model":"haiku"}`,
		"/api/repo":          `{"name":"acme/widgets","model":"haiku"}`,
	} {
		if code, b := s.Post(path, body); code != http.StatusBadRequest || !strings.Contains(string(b), "not opus or sonnet") {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
	code, b := s.Post("/api/default-model", `{"model":"haiku"}`)
	refusals.Check(t, "defaultModelUnknown", code, b)
	if global, repo := models(t, s); global != "sonnet" || repo != "" {
		t.Errorf("after refused edits: default %q, the repo's %q", global, repo)
	}
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "model": "opus"})
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "model": ""})
	if _, repo := models(t, s); repo != "" {
		t.Errorf("the repo's model after Default: %q", repo)
	}
}
