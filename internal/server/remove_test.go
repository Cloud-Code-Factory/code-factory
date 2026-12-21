package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func readConfig(t *testing.T, s *testharness.Server) []byte {
	t.Helper()
	b, err := os.ReadFile(s.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// reads is how many gh calls so far named repo.
func reads(s *testharness.Server, repo string) int {
	n := 0
	for _, c := range s.Calls() {
		if slices.Contains(c, repo) {
			n++
		}
	}
	return n
}

// Remove takes a repo out of the config file and the state, and its queue is no longer read. Its Auto goes off and
// its skips stay: put back in the file by hand, it starts with Auto off and its earlier skip still holds.
func TestRemoveRepoTakesItOutAndKeepsItsSkips(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}, {Name: "acme/gears", Folder: t.TempDir()}},
		Issues: map[string][]testharness.Issue{
			"acme/widgets": specs(3, 5),
			"acme/gears":   specs(7),
		},
	})
	mustPost(t, s, "/api/pause", map[string]any{"on": true}) // Auto on starts nothing
	mustPost(t, s, "/api/skip", map[string]any{"repo": "acme/widgets", "number": 3})
	mustPost(t, s, "/api/auto", map[string]any{"repo": "acme/widgets", "on": true})

	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
	rs := reposOf(s)
	if len(rs) != 1 || rs[0].Name != "acme/gears" {
		t.Fatalf("repos after the remove: %+v", rs)
	}
	var file struct {
		Repos []struct {
			Name string `json:"name"`
		} `json:"repos"`
	}
	if err := json.Unmarshal(readConfig(t, s), &file); err != nil || len(file.Repos) != 1 || file.Repos[0].Name != "acme/gears" {
		t.Fatalf("config file repos %+v (%v), want only acme/gears", file.Repos, err)
	}

	// No queue reads for it follow, over several refreshes.
	time.Sleep(2 * testharness.Refresh) // a refresh already under way finishes
	before := reads(s, "acme/widgets")
	time.Sleep(4 * testharness.Refresh)
	if n := reads(s, "acme/widgets"); n != before {
		t.Errorf("gh named acme/widgets %d more times after the remove", n-before)
	}

	// Put back by hand: Auto off, the skip still holds.
	s.Kill()
	var cfg map[string]any
	if err := json.Unmarshal(readConfig(t, s), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["repos"] = append(cfg["repos"].([]any), map[string]any{"name": "acme/widgets", "folder": t.TempDir()})
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(s.ConfigPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	r := repoOf(t, s, "acme/widgets")
	if r.Auto {
		t.Errorf("a removed repo, added back, has Auto on")
	}
	if got := specNumbers(r.Queue); !slices.Equal(got, []int{5}) {
		t.Errorf("queue added back %v, want [5]: the skip of 3 still holds", got)
	}
}

// Removing a repo the config doesn't have answers 404 and leaves the file as it was.
func TestRemoveUnknownRepoIs404(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}}})
	before := readConfig(t, s)
	if code, out := s.Post("/api/remove-repo", `{"name":"acme/nope"}`); code != http.StatusNotFound {
		t.Errorf("remove acme/nope: %d %s, want 404", code, out)
	}
	if after := readConfig(t, s); !bytes.Equal(before, after) {
		t.Errorf("the config file changed:\n%s\nto\n%s", before, after)
	}
}

// A job running in a repo when it's removed carries on.
func TestRemoveRepoLeavesItsRunningJob(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})

	time.Sleep(4 * testharness.Refresh)
	var st jobsState
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 0 {
		t.Errorf("repos after the remove: %+v", st.Repos)
	}
	if len(st.Jobs) != 1 || st.Jobs[0].ID != j.ID || st.Jobs[0].Status != "working" {
		t.Errorf("jobs after the remove: %+v, want %s still working", st.Jobs, j.ID)
	}
	ws, err := s.Tmux.Windows(t.Context(), "code-factory")
	if err != nil || len(ws) == 0 {
		t.Errorf("the job's window is gone after the remove: %v %v", ws, err)
	}
}

// A removed repo's running job keeps the repo settings it started with, across a restart too: Stop still releases
// its claim.
func TestARemovedReposJobStopsAndReleasesItsClaim(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
	s.Restart()

	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off: %q", ghWrites(s))
	}
	if got := jobByID(s, j.ID); got.Status != "stopped" || got.Error != "" {
		t.Errorf("job after Stop: %+v", got)
	}
}

// A removed repo's job moves on through the flow: its turn ends, its pull request step is typed, and a pull request
// merged on GitHub (after a restart) finishes it and releases its claim.
func TestARemovedReposJobMovesOnAndFinishes(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})

	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	branch := branchOf(s, j.ID)
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })

	s.Restart()
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	if got := jobByID(s, j.ID); got.Failed || got.Error != "" || !released(s, "3") {
		t.Errorf("job: %+v; writes %q", got, ghWrites(s))
	}
}

// A running job recorded before jobs kept their repo's settings takes them from the config at the restart check,
// and keeps them once its repo is removed.
func TestAnOlderRunningJobKeepsItsReposSettingsFromTheRestart(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	s.Kill()
	path := filepath.Join(s.Dir, "state.json")
	var st map[string]any
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	for _, x := range st["jobs"].([]any) {
		delete(x.(map[string]any), "repoConfig")
	}
	b, _ = json.Marshal(st)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()

	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off: %q", ghWrites(s))
	}
}

// Remove finds the repo by its name in any case, as Add repo's check for a repo twice does, and answers with the
// name as the config had it.
func TestRemoveRepoMatchesItsNameInAnyCase(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}, {Name: "acme/gears", Folder: t.TempDir()}},
	})
	code, out := postJSON(t, s, "/api/remove-repo", map[string]any{"name": "ACME/Widgets"})
	if code != http.StatusOK || !bytes.Contains([]byte(out), []byte(`"removed":"acme/widgets"`)) {
		t.Fatalf("remove: %d %s", code, out)
	}
	if rs := reposOf(s); len(rs) != 1 || rs[0].Name != "acme/gears" {
		t.Errorf("repos after the remove: %+v", rs)
	}
}

// Once the repo is out of the config file the remove is done: a state file that can't be saved (turning its Auto
// off) doesn't make it answer as though nothing happened.
func TestRemoveRepoIsDoneWhenItsAutoCantBeSaved(t *testing.T) {
	testharness.Parallel(t)
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}, {Name: "acme/gears", Folder: t.TempDir()}},
	})
	mustPost(t, s, "/api/pause", map[string]any{"on": true}) // Auto on starts nothing
	mustPost(t, s, "/api/auto", map[string]any{"repo": "acme/widgets", "on": true})
	if err := os.Chmod(s.Dir, 0o500); err != nil { // the state file can't be replaced
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.Dir, 0o700) })

	code, out := postJSON(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
	if code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, out)
	}
	if rs := reposOf(s); len(rs) != 1 || rs[0].Name != "acme/gears" {
		t.Errorf("repos after the remove: %+v", rs)
	}
	if bytes.Contains(readConfig(t, s), []byte("acme/widgets")) {
		t.Errorf("config file still has acme/widgets:\n%s", readConfig(t, s))
	}
}
