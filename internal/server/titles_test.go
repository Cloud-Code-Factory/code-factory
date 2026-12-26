package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The state names each job and terminal by title, as the wall display's summary does: a job by its own, or its name when
// it was recorded without one; a terminal by that of the issue or pull request it is for, or its name when it is for none
// whose title is known. Asking starts no read of GitHub.
func TestTheStateHasEachJobsAndTerminalsTitle(t *testing.T) {
	testharness.Parallel(t)
	folder, _ := branchedClone(t, "gears")
	s := testharness.Start(t, testharness.Options{
		Repos:   []testharness.Repo{{Name: "acme/widgets", Folder: folder}},
		Refresh: time.Hour,
		Pulls:   map[string][]testharness.PR{"acme/widgets": {{Number: 20, Head: "gears", Title: "Add gears", Author: "sam"}}},
		Issues: map[string][]testharness.Issue{"acme/widgets": {
			{Number: 8, Title: "Oil the gears", Labels: []string{"ready-for-agent"}},
			{Number: 9, Title: "Gears squeak", Labels: []string{"needs-triage"}},
		}},
	})
	titles := func() map[string]string {
		var st server.State
		s.GetJSON("/api/state", &st)
		out := map[string]string{}
		for _, j := range st.Jobs {
			out[j.Name] = j.Title
		}
		for _, x := range st.Terminals {
			out[x.Name] = x.Title
		}
		return out
	}
	s.WaitFor("the queue to be read", func() bool { return len(triageNow(t, s).Repos[0].Triage) == 1 })
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","kind":"issues","numbers":[8]}`); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, b)
	}
	startTriage(t, s, "9")
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","pullRequest":20}`); code != http.StatusOK {
		t.Fatalf("review: %d %s", code, b)
	}
	blank := openBlank(t, s, "acme/widgets", "claude")

	got := titles()
	for name, want := range map[string]string{"widgets-issues-8": "Oil the gears", "widgets-triage-9": "Gears squeak",
		"widgets-review-20": "Add gears", blank.Name: blank.Name} {
		if got[name] != want {
			t.Errorf("%s has the title %q, want %q (%v)", name, got[name], want, got)
		}
	}
	var d server.Display
	s.GetJSON("/api/display", &d)
	if len(d.Running) != 1 || d.Running[0].Title != got["widgets-issues-8"] {
		t.Errorf("the summary's running jobs: %+v", d.Running)
	}

	// What the opens above read may still be under way: wait until no read has started for a while.
	calls, since := len(s.Calls()), time.Now()
	s.WaitFor("GitHub reads to settle", func() bool {
		if n := len(s.Calls()); n != calls {
			calls, since = n, time.Now()
		}
		return time.Since(since) > 700*time.Millisecond
	})
	for range 5 {
		titles()
	}
	if n := len(s.Calls()); n != calls {
		t.Errorf("the state made %d GitHub calls: %v", n-calls, s.Calls()[calls:])
	}

	// The triage terminal's issue leaves the triage queue, so its title is no longer known.
	s.SetIssueLabels("acme/widgets", 9)
	if code, b := s.Post("/api/refresh", `{}`); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	s.WaitFor("the triage terminal to go by its name", func() bool { return titles()["widgets-triage-9"] == "widgets-triage-9" })

	// A job recorded before jobs kept their title.
	s.Kill()
	path := filepath.Join(s.Dir, "state.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	for _, j := range file["jobs"].([]any) {
		if _, ok := j.(map[string]any)["title"]; !ok {
			t.Fatalf("the record has no title: %v", j)
		}
		delete(j.(map[string]any), "title")
	}
	b, _ = json.Marshal(file)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if got := titles()["widgets-issues-8"]; got != "widgets-issues-8" {
		t.Errorf("a job without a title: %q", got)
	}
}

// The state says when the Mac answered, so the page can count time by the Mac's clock.
func TestTheStateSaysWhenTheMacAnswered(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	before := time.Now().Truncate(time.Second)
	var st server.State
	s.GetJSON("/api/state", &st)
	at, err := time.Parse(time.RFC3339, st.AnsweredAt)
	if err != nil || at.Before(before) || at.After(time.Now()) {
		t.Fatalf("answeredAt %q (%v), asked at %s", st.AnsweredAt, err, before)
	}
}
