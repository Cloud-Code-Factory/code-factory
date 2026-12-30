package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A repo with no folder in the config runs on the Mac from its own clone, ~/code-factory/<owner>/<repo>.

// ownClone is acme/widgets with no folder in the config, a pull request open from the branch gears, and the repo gh
// clones it from.
func ownClone(t *testing.T, o testharness.Options) (s *testharness.Server, origin string) {
	t.Helper()
	origin = testharness.GitRepo(t)
	addBranches(t, origin, "gears")
	o.Repos = []testharness.Repo{{Name: "acme/widgets", SessionsAtOnce: 2}}
	o.Pulls = map[string][]testharness.PR{"acme/widgets": {gears}}
	if o.Clones == nil {
		o.Clones = map[string]string{"acme/widgets": origin}
	}
	s, _ = widgets(t, o)
	return s, origin
}

func macClone(s *testharness.Server) string {
	return filepath.Join(s.Home, "code-factory", "acme", "widgets")
}

func ghClones(s *testharness.Server) int {
	n := 0
	for _, c := range s.Calls() {
		if len(c) >= 2 && c[0] == "repo" && c[1] == "clone" {
			n++
		}
	}
	return n
}

func noMacClone(t *testing.T, s *testharness.Server, after string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(s.Home, "code-factory")); !os.IsNotExist(err) {
		t.Errorf("a clone on the Mac after %s: %v", after, err)
	}
}

// Reading the queue and opening the guide make no clone. The first job does, and works in a worktree of it from
// origin's default branch, as a terminal after it does, whose worktree goes from there when it closes.
func TestTheFirstJobMakesTheReposOwnClone(t *testing.T) {
	testharness.Parallel(t)
	s, origin := ownClone(t, testharness.Options{})
	var g guideView
	s.GetJSON("/api/guide", &g)
	mustPost(t, s, "/api/refresh", map[string]any{})
	if len(g.Repos) != 1 || g.Repos[0].SetUp || g.Repos[0].Folder != macClone(s) || len(reposOf(s)[0].Queue) != 1 {
		t.Errorf("guide %+v, queue %+v", g.Repos, reposOf(s)[0].Queue)
	}
	noMacClone(t, s, "reading the queue and the guide")

	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	if want := filepath.Join(macClone(s), ".claude", "worktrees", j.Name); j.Worktree != want {
		t.Errorf("worktree %s, want %s", j.Worktree, want)
	}
	clone, err := filepath.EvalSymlinks(macClone(s)) // a Mac's temporary folders are behind a symlink
	if err != nil {
		t.Fatal(err)
	}
	if checks := s.AuthChecks(); !slices.ContainsFunc(checks, func(c testharness.ClaudeCall) bool {
		d, _ := filepath.EvalSymlinks(c.Dir)
		return d == clone
	}) {
		t.Errorf("no sign-in check in the clone: %+v", checks)
	}
	git(t, origin, "commit", "-q", "--allow-empty", "-m", "merged")
	bt := openBlank(t, s, "acme/widgets", "claude")
	tip, _ := git(t, origin, "rev-parse", "HEAD")
	if got, _ := git(t, termWorktree(macClone(s), bt), "rev-parse", "HEAD"); got != tip {
		t.Errorf("the terminal starts at %q, want origin's %s", got, tip)
	}
	if n := ghClones(s); n != 1 {
		t.Errorf("%d clones", n)
	}
	mustPost(t, s, "/api/terminal/close", map[string]any{"id": bt.ID})
	if _, err := os.Stat(termWorktree(macClone(s), bt)); !os.IsNotExist(err) {
		t.Errorf("the closed terminal's worktree is still there: %v", err)
	}
	if strings.Contains(string(readConfig(t, s)), macClone(s)) {
		t.Error("the clone's place was saved in the config")
	}
}

// Removing a repo leaves its clone.
func TestRemovingARepoLeavesItsOwnClone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := ownClone(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "shell")
	mustPost(t, s, "/api/terminal/close", map[string]any{"id": bt.ID})
	mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
	if _, err := os.Stat(filepath.Join(macClone(s), ".git")); err != nil {
		t.Errorf("the clone went with the repo: %v", err)
	}
}

// Each kind of terminal makes the clone when it is the first to need it.
func TestTheFirstTerminalMakesTheReposOwnClone(t *testing.T) {
	testharness.Parallel(t)
	for name, body := range map[string]string{
		"shell":  `{"repo":"acme/widgets","kind":"shell"}`,
		"claude": `{"repo":"acme/widgets","kind":"claude"}`,
		"triage": `{"repo":"acme/widgets","kind":"claude","issue":4}`,
		"review": `{"repo":"acme/widgets","kind":"claude","pullRequest":20}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := ownClone(t, testharness.Options{})
			if code, b := s.Post("/api/terminal", body); code != http.StatusOK {
				t.Fatalf("open: %d %s", code, b)
			}
			if url, _ := git(t, macClone(s), "config", "remote.origin.url"); url != "https://github.com/acme/widgets.git" {
				t.Errorf("the clone's origin is %q", url)
			}
		})
	}
}

// A clone that fails fails a job, unclaimed, with what gh said, and opens no terminal; so does something else at its
// place, which is named and left alone.
func TestAFailedOwnCloneRefusesTheStart(t *testing.T) {
	testharness.Parallel(t)
	refused := func(t *testing.T, s *testharness.Server, why ...string) {
		t.Helper()
		_, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3}`)
		var out struct{ Job job }
		if err := json.Unmarshal(b, &out); err != nil || out.Job.Status != "failed" {
			t.Fatalf("no failed job: %v %s", err, b)
		}
		said := map[string]string{"job": out.Job.Error}
		for _, kind := range []string{"shell", "claude"} {
			code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"`+kind+`"}`)
			if code != http.StatusConflict {
				t.Errorf("%s: %d %s", kind, code, b)
			}
			said[kind] = string(b)
		}
		for what, msg := range said {
			for _, w := range why {
				if !strings.Contains(msg, w) {
					t.Errorf("%s: %q doesn't say %q", what, msg, w)
				}
			}
		}
		if w := ghWrites(s); len(w) != 0 {
			t.Errorf("gh writes: %q", w)
		}
		if ts := terminalsNow(t, s).Terminals; len(ts) != 0 {
			t.Errorf("terminals: %+v", ts)
		}
	}
	t.Run("gh can't clone it", func(t *testing.T) {
		s, _ := ownClone(t, testharness.Options{Clones: map[string]string{}})
		refused(t, s, "the clone on this Mac failed", "Could not resolve to a Repository with the name 'acme/widgets'")
		if _, err := os.Lstat(macClone(s)); !os.IsNotExist(err) {
			t.Errorf("something is at the clone's place: %v", err)
		}
	})
	t.Run("files at its place", func(t *testing.T) {
		s, _ := ownClone(t, testharness.Options{})
		writeFile(t, macClone(s), "notes.txt", "mine")
		refused(t, s, macClone(s), "isn't a git checkout")
		if b, err := os.ReadFile(filepath.Join(macClone(s), "notes.txt")); err != nil || string(b) != "mine" {
			t.Errorf("the files there: %q %v", b, err)
		}
	})
}

// A repo with no folder whose starts are on a worker gets no clone on the Mac.
func TestStartsOnAWorkerMakeNoCloneOnTheMac(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: []string{"go"}}}})
	startOnWorker(t, s)
	openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	noMacClone(t, s, "starts on a worker")
	openBlank(t, s, "acme/widgets", "shell")
	if _, err := os.Stat(filepath.Join(macClone(s), ".git")); err != nil {
		t.Errorf("no clone once one was needed: %v", err)
	}
}

// cloning is whether the console is told that a start is making acme/widgets' clone.
func cloning(s *testharness.Server) bool {
	var st struct {
		Repos []struct {
			Name    string `json:"name"`
			Cloning bool   `json:"cloning"`
		} `json:"repos"`
	}
	s.GetJSON("/api/state", &st)
	for _, r := range st.Repos {
		if r.Name == "acme/widgets" {
			return r.Cloning
		}
	}
	return false
}

// besideMacClone is what is in the folder of acme/widgets' clone.
func besideMacClone(t *testing.T, s *testharness.Server) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Dir(macClone(s)))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

// A job and a terminal started at once make one clone, which the repo says is under way meanwhile, and both go on.
func TestStartsAtOnceShareTheClone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := ownClone(t, testharness.Options{})
	release := s.HoldClones()
	if cloning(s) {
		t.Error("cloning before any start")
	}
	var both sync.WaitGroup
	for path, body := range map[string]string{
		"/api/start":    `{"repo":"acme/widgets","number":3}`,
		"/api/terminal": `{"repo":"acme/widgets","kind":"shell"}`,
	} {
		both.Go(func() {
			if code, b := s.Post(path, body); code != http.StatusOK {
				t.Errorf("%s: %d %s", path, code, b)
			}
		})
	}
	s.WaitFor("the repo to say it is cloning", func() bool { return cloning(s) })
	release()
	both.Wait()
	if n := ghClones(s); n != 1 || cloning(s) {
		t.Errorf("%d clones, still cloning: %v", n, cloning(s))
	}
}

// Quitting stops the clone and the starts that wait for it, and leaves nothing of either: no process, no folder and no
// failed job. One cut off by a crash is cleared up by the next start.
func TestAQuitStopsTheClone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := ownClone(t, testharness.Options{})
	release := s.HoldClones()
	begin := func() (ended chan struct{}) {
		ended = make(chan struct{})
		req := s.Request("POST", "/api/start", strings.NewReader(`{"repo":"acme/widgets","number":3}`))
		req.Header.Set("Origin", s.URL)
		go func() {
			defer close(ended)
			if res, err := http.DefaultClient.Do(req); err == nil { // the connection goes with the server
				res.Body.Close()
			}
		}()
		s.WaitFor("the clone to be half made", func() bool { return cloning(s) && s.HeldRunning() == 1 })
		return ended
	}
	ended := begin()
	s.Stop()
	<-ended
	if got := besideMacClone(t, s); len(got) != 0 || s.HeldRunning() != 0 {
		t.Errorf("left by a quit: %q, %d gh processes", got, s.HeldRunning())
	}
	s.Restart()
	if js := autoNow(t, s).Jobs; len(js) != 0 {
		t.Errorf("jobs after a quit: %+v", js)
	}

	ended = begin()
	s.Kill()
	<-ended
	if got := besideMacClone(t, s); len(got) != 1 || got[0] == "widgets" {
		t.Errorf("left by a crash: %q", got)
	}
	release()
	s.WaitFor("the gh the crash left to end", func() bool { return s.HeldRunning() == 0 })
	s.Restart()
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":3}`); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	if got := besideMacClone(t, s); len(got) != 1 || got[0] != "widgets" {
		t.Errorf("beside the clone: %q", got)
	}
}

// While Auto's start in one repo clones it, Auto starts jobs in the others and the refresh answers. Once the clone is
// there Auto goes on in the first, unless it was turned off meanwhile.
func TestAutoDoesntWaitForAClone(t *testing.T) {
	testharness.Parallel(t)
	for _, off := range []bool{false, true} {
		s := testharness.Start(t, testharness.Options{
			Repos:  []testharness.Repo{{Name: "acme/widgets", SessionsAtOnce: 2}, {Name: "acme/gears", Folder: testharness.GitRepo(t), SessionsAtOnce: 1}},
			Issues: map[string][]testharness.Issue{"acme/widgets": specs(3, 5), "acme/gears": specs(7)},
			Clones: map[string]string{"acme/widgets": testharness.GitRepo(t)},
		})
		release := s.HoldClones()
		working := func(repo string) int {
			n := 0
			for _, j := range autoNow(t, s).Jobs {
				if j.Repo == repo && j.Status == "working" {
					n++
				}
			}
			return n
		}
		setAuto(t, s, true)
		s.WaitFor("Auto's clone", func() bool { return cloning(s) })
		mustPost(t, s, "/api/auto", map[string]any{"repo": "acme/gears", "on": true})
		s.WaitFor("the other repo's job", func() bool { return working("acme/gears") == 1 })
		mustPost(t, s, "/api/refresh", map[string]any{})
		if !cloning(s) || working("acme/widgets") != 0 {
			t.Error("the clone is over already")
		}
		if off {
			setAuto(t, s, false)
		}
		release()
		if off {
			s.WaitFor("the clone", func() bool { return !cloning(s) })
			mustPost(t, s, "/api/refresh", map[string]any{})
			if n := len(autoNow(t, s).Jobs); n != 1 {
				t.Errorf("%d jobs with Auto off", n)
			}
			continue
		}
		s.WaitFor("both of its jobs", func() bool { return working("acme/widgets") == 2 })
		if n := ghClones(s); n != 1 {
			t.Errorf("%d clones", n)
		}
	}
}

// Two of Auto's starts whose clones end at once, with room for one job on the Mac: only one starts.
func TestAutoKeepsTheMacsLimitAfterClones(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", SessionsAtOnce: 1}, {Name: "acme/gears", SessionsAtOnce: 1}},
		Issues: map[string][]testharness.Issue{"acme/widgets": specs(3), "acme/gears": specs(7)},
		Clones: map[string]string{"acme/widgets": testharness.GitRepo(t), "acme/gears": testharness.GitRepo(t)},
	})
	mustPost(t, s, "/api/machine", map[string]any{"sessionsAtOnce": 1})
	release := s.HoldClones()
	setAuto(t, s, true)
	mustPost(t, s, "/api/auto", map[string]any{"repo": "acme/gears", "on": true})
	s.WaitFor("both clones", func() bool { return s.HeldRunning() == 2 })
	release()
	s.WaitFor("a job", func() bool { return len(autoNow(t, s).Jobs) > 0 })
	s.WaitFor("both clones to be over", func() bool { return s.HeldRunning() == 0 })
	mustPost(t, s, "/api/refresh", map[string]any{})
	if js := autoNow(t, s).Jobs; len(js) != 1 {
		t.Errorf("%d jobs on a Mac with room for one", len(js))
	}
}

// An issue closed, or a repo removed or given another ready label, while the start of its job clones the repo is left
// alone: no job, no claim.
func TestAStartLooksAgainAfterItsClone(t *testing.T) {
	testharness.Parallel(t)
	for name, change := range map[string]func(s *testharness.Server){
		"closed": func(s *testharness.Server) { s.CloseIssue("acme/widgets", 3) },
		"removed": func(s *testharness.Server) {
			mustPost(t, s, "/api/remove-repo", map[string]any{"name": "acme/widgets"})
		},
		"relabelled": func(s *testharness.Server) {
			mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets",
				"labels": map[string]string{"ready": "build-me", "inProgress": "in-progress", "triage": "needs-triage"}})
		},
	} {
		s, _ := ownClone(t, testharness.Options{})
		release := s.HoldClones()
		var starting sync.WaitGroup
		starting.Go(func() {
			if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3}`); code == http.StatusOK {
				t.Errorf("%s: started: %s", name, b)
			}
		})
		s.WaitFor("the clone", func() bool { return cloning(s) })
		change(s)
		release()
		starting.Wait()
		if js := autoNow(t, s).Jobs; len(js) != 0 {
			t.Errorf("%s: jobs %+v", name, js)
		}
	}
}
