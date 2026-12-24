package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Merge in a review terminal: the click types /code-factory:merge and the pull request's number into its session, while its pull request is open and
// the session is idle.

type mergeView struct {
	ID       string `json:"id"`
	Merged   bool   `json:"merged"`
	CanMerge bool   `json:"canMerge"`
}

func mergeViewOf(t *testing.T, s *testharness.Server, id string) mergeView {
	t.Helper()
	var st struct {
		Terminals []mergeView `json:"terminals"`
	}
	s.StateNow(&st)
	i := slices.IndexFunc(st.Terminals, func(v mergeView) bool { return v.ID == id })
	if i < 0 {
		t.Fatalf("no terminal %s in %+v", id, st.Terminals)
	}
	return st.Terminals[i]
}

func canMerge(t *testing.T, s *testharness.Server, id string) {
	t.Helper()
	s.WaitFor("Merge to be offered", func() bool { return mergeViewOf(t, s, id).CanMerge })
}

// reviewed is a review terminal of #20 whose review is over, its session idle.
func reviewed(t *testing.T, o testharness.Options, pr testharness.PR) (s *testharness.Server, rt reviewTerminal, folder, origin string) {
	t.Helper()
	s, folder, origin = reviewServer(t, o, pr)
	rt = review(t, s, 20)
	s.WaitFor("claude to start", func() bool { return strings.Contains(s.Screen(rt.Name), "fake claude: session") })
	s.TypeInto(rt.Name, "!plain Nothing to fix.")
	canMerge(t, s, rt.ID)
	return s, rt, folder, origin
}

func clickMerge(t *testing.T, s *testharness.Server, id string) (int, []byte) {
	t.Helper()
	return s.Post("/api/merge", `{"terminal":"`+id+`"}`)
}

// mergesTyped is how many times a merge line, whatever follows the command, was typed into the review terminals (whose
// sessions have no session id).
func mergesTyped(s *testharness.Server) int {
	n := 0
	for _, l := range s.Typed("none") {
		if strings.HasPrefix(l, "/code-factory:merge") {
			n++
		}
	}
	return n
}

// Merge is offered once the review is over, on a draft too, and its click types the merge line, once, with the pull
// request's number: the branch can have another one open.
func TestMergeInAReviewTerminalTypesTheMergeLine(t *testing.T) {
	testharness.Parallel(t)
	draft := gears
	draft.Draft = true
	s, _, _ := reviewServer(t, testharness.Options{}, draft)
	rt := review(t, s, 20)
	s.WaitFor("claude to start", func() bool { return strings.Contains(s.Screen(rt.Name), "fake claude: session") })
	time.Sleep(4 * testharness.ScreenCheck)
	if mergeViewOf(t, s, rt.ID).CanMerge {
		t.Error("Merge is offered while the review runs")
	}
	code, b := clickMerge(t, s, rt.ID)
	refusals.Check(t, "mergeReviewBusy", code, b)

	s.TypeInto(rt.Name, "!plain Want me to fix the first one?")
	canMerge(t, s, rt.ID)
	if code, b := clickMerge(t, s, rt.ID); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.WaitFor("the merge line", func() bool { return mergesTyped(s) == 1 })
	if typed := strings.Join(s.Typed("none"), " "); !strings.HasSuffix(typed, " /code-factory:merge 20") {
		t.Errorf("typed %q, want the pull request's number after the command", typed)
	}
	if mergeViewOf(t, s, rt.ID).CanMerge {
		t.Error("Merge is still offered after the click")
	}
	if code, b := clickMerge(t, s, rt.ID); code != http.StatusConflict {
		t.Errorf("a second click: %d %s", code, b)
	}
	// Stuck: its session says why in the terminal, and Merge is back.
	s.TypeInto(rt.Name, "!plain MERGE STUCK: CI still fails")
	canMerge(t, s, rt.ID)
	if n := mergesTyped(s); n != 1 {
		t.Errorf("the merge line was typed %d times", n)
	}
}

// Merge isn't offered, and its click refused with nothing typed, while the session shows a prompt or still has
// background shells running.
func TestMergeWaitsForAnIdleReviewTerminal(t *testing.T) {
	testharness.Parallel(t)
	s, rt, _, _ := reviewed(t, testharness.Options{}, gears)
	for cue, why := range map[string]string{"!ask-quiet": "a prompt on its screen", "!question": "a question on its screen",
		"!plain-shells Waiting for the checks.": "at work"} {
		s.TypeInto(rt.Name, cue)
		s.WaitFor("no Merge after "+cue, func() bool { return !mergeViewOf(t, s, rt.ID).CanMerge })
		if code, b := clickMerge(t, s, rt.ID); code != http.StatusConflict || !strings.Contains(errorOf(t, b), why) {
			t.Errorf("%s: %d %s, want %q", cue, code, b, why)
		}
		s.TypeInto(rt.Name, "go on") // answers a dialog
		s.TypeInto(rt.Name, "!plain Done.")
		canMerge(t, s, rt.ID)
	}
	if n := mergesTyped(s); n != 0 {
		t.Errorf("the merge line was typed %d times", n)
	}
}

// The click reads the pull request again, and is refused with nothing typed when it isn't open, its branch isn't the
// repo's own, or it can't be read, whatever the page showed.
func TestMergeInAReviewTerminalIsRefused(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct {
		name, why string
		now       testharness.PR
	}{
		{"closed", "#20 is closed", testharness.PR{Number: 20, Head: "gears", State: "CLOSED"}},
		{"merged", "#20 is merged", testharness.PR{Number: 20, Head: "gears", State: "MERGED"}},
		{"a fork's", "#20 comes from a fork", testharness.PR{Number: 20, Head: "gears", CrossRepository: true}},
		{"its branch deleted", "isn't on GitHub any more", testharness.PR{Number: 20, Head: "gears", BranchGone: true}},
		{"another branch", "isn't from the branch", testharness.PR{Number: 20, Head: "cogs"}},
		{"unreadable", "couldn't read #20", testharness.PR{Number: 21, Head: "cogs"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			testharness.Parallel(t)
			s, rt, _, _ := reviewed(t, testharness.Options{}, gears)
			s.SetPRs("acme/widgets", c.now)
			code, b := clickMerge(t, s, rt.ID)
			if code != http.StatusConflict || !strings.Contains(errorOf(t, b), c.why) {
				t.Errorf("%d %s, want %q", code, b, c.why)
			}
			if v := mergeViewOf(t, s, rt.ID); c.name != "unreadable" && (v.CanMerge || v.Merged != (c.name == "merged")) {
				t.Errorf("then %+v", v)
			}
			if n := mergesTyped(s); n != 0 {
				t.Errorf("the merge line was typed %d times", n)
			}
		})
	}
}

// A pull request whose branch name the merge script can't put in the path it deletes the branch by (it could delete
// another branch) has no Merge, and its click is refused, saying to merge it on GitHub.
func TestABranchNameTheMergeScriptCantDeleteIsNotMerged(t *testing.T) {
	testharness.Parallel(t)
	heads := []string{"fix#12", "fix%2e", "fix-{branch}"}
	var prs []testharness.PR
	for i, head := range heads {
		prs = append(prs, testharness.PR{Number: 30 + i, Head: head})
	}
	s, _, _ := reviewServer(t, testharness.Options{}, prs...)
	for i, head := range heads {
		rt := review(t, s, 30+i)
		s.WaitFor("claude to start", func() bool { return strings.Contains(s.Screen(rt.Name), "fake claude: session") })
		s.TypeInto(rt.Name, "!plain Nothing to fix.")
		time.Sleep(4 * testharness.ScreenCheck)
		if mergeViewOf(t, s, rt.ID).CanMerge {
			t.Errorf("%s: Merge is offered", head)
		}
		code, b := clickMerge(t, s, rt.ID)
		if msg := errorOf(t, b); code != http.StatusConflict || !strings.Contains(msg, "branch "+head+" has ") || !strings.HasSuffix(msg, "merge it on GitHub") {
			t.Errorf("%s: %d %s", head, code, msg)
		}
	}
	if n := mergesTyped(s); n != 0 {
		t.Errorf("the merge line was typed %d times", n)
	}
}

// Only a review terminal merges: another terminal is refused, and one that isn't there not found.
func TestOnlyAReviewTerminalMerges(t *testing.T) {
	testharness.Parallel(t)
	s, _, _ := reviewServer(t, testharness.Options{}, gears)
	plain := openOn(t, s, `{"repo":"acme/widgets","kind":"claude"}`)
	s.WaitFor("claude to start", func() bool { return strings.Contains(s.Screen(plain.Name), "fake claude: session") })
	s.TypeInto(plain.Name, "!plain Hello.")
	time.Sleep(4 * testharness.ScreenCheck)
	if mergeViewOf(t, s, plain.ID).CanMerge {
		t.Error("a plain terminal offers Merge")
	}
	if code, b := clickMerge(t, s, plain.ID); code != http.StatusConflict || !strings.Contains(errorOf(t, b), "isn't a review terminal") {
		t.Errorf("a plain terminal: %d %s", code, b)
	}
	if code, _ := clickMerge(t, s, "nope"); code != http.StatusNotFound {
		t.Errorf("no such terminal: %d", code)
	}
	if code, _ := s.Post("/api/merge", `{"id":"x","terminal":"y"}`); code != http.StatusBadRequest {
		t.Errorf("a job and a terminal: %d", code)
	}
	if n := mergesTyped(s); n != 0 {
		t.Errorf("the merge line was typed %d times", n)
	}
}

// Merge Auto, on from the start or switched on, never merges from a review terminal.
func TestMergeAutoLeavesAReviewTerminalAlone(t *testing.T) {
	testharness.Parallel(t)
	s, rt, _, _ := reviewed(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Merge: "auto"}}}, gears)
	setMerge(t, s, "acme/widgets", "ask")
	setMerge(t, s, "acme/widgets", "auto")
	refreshNow(t, s)
	time.Sleep(4 * testharness.ScreenCheck)
	if n := mergesTyped(s); n != 0 {
		t.Errorf("the merge line was typed %d times", n)
	}
	if !mergeViewOf(t, s, rt.ID).CanMerge {
		t.Error("Merge isn't offered under Auto")
	}
}

// Once its turn ends with the pull request merged on GitHub, the terminal is marked merged and stays open, with no
// Merge, after the pull request left the list, a restart, and another turn.
func TestAReviewTerminalIsMarkedMerged(t *testing.T) {
	testharness.Parallel(t)
	s, rt, _, _ := reviewed(t, testharness.Options{}, gears)
	if code, b := clickMerge(t, s, rt.ID); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.WaitFor("the merge line", func() bool { return mergesTyped(s) == 1 })
	s.SetPRs("acme/widgets", testharness.PR{Number: 20, Head: "gears", State: "MERGED", BranchGone: true})
	s.TypeInto(rt.Name, "!plain MERGED: https://github.com/acme/widgets/pull/20")
	s.WaitFor("merged", func() bool { return mergeViewOf(t, s, rt.ID).Merged })
	refreshNow(t, s)
	if st := reviewsNow(t, s); len(st.Repos[0].PullRequests) != 0 || len(st.Terminals) != 1 {
		t.Errorf("after the refresh: %+v", st)
	}
	s.FailPRs("acme/widgets", "HTTP 502: Bad Gateway")
	s.Restart()
	s.WaitFor("the read to fail", func() bool { return reviewsNow(t, s).Repos[0].PullRequestsError != "" })
	if st := reviewsNow(t, s); len(st.Repos[0].PullRequests) != 0 {
		t.Errorf("a merged pull request is among the open ones: %+v", st.Repos[0].PullRequests)
	}
	s.TypeInto(rt.Name, "thanks")
	s.TypeInto(rt.Name, "!plain Any time.")
	time.Sleep(4 * testharness.ScreenCheck)
	if v := mergeViewOf(t, s, rt.ID); !v.Merged || v.CanMerge {
		t.Errorf("after a restart: %+v", v)
	}
}

// A merge made on GitHub is noticed at the next refresh.
func TestARefreshNoticesAReviewTerminalsMerge(t *testing.T) {
	testharness.Parallel(t)
	s, rt, _, _ := reviewed(t, testharness.Options{}, gears)
	s.SetPRs("acme/widgets", testharness.PR{Number: 20, Head: "gears", State: "MERGED"})
	refreshNow(t, s)
	if v := mergeViewOf(t, s, rt.ID); !v.Merged || v.CanMerge {
		t.Errorf("after the refresh: %+v", v)
	}
}

// Closing it after a squash-merge that deleted the branch, here and on GitHub, removes the worktree and the local branch
// when the pull request has every commit, and keeps both while one was never pushed or an edit isn't saved.
func TestClosingAMergedReviewTerminal(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct {
		name           string
		pruned         bool
		pushed, edited bool
		gone           bool
	}{
		{"pushed, its ref still here", false, true, false, true},
		{"pushed, its ref pruned", true, true, false, true},
		{"a commit never pushed", true, false, false, false},
		{"an edit not saved", true, true, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			testharness.Parallel(t)
			s, rt, folder, origin := reviewed(t, testharness.Options{}, gears)
			wt := filepath.Join(folder, ".claude", "worktrees", "term-"+rt.ID[:4])
			git(t, wt, "commit", "-q", "--allow-empty", "-m", "a fix")
			git(t, wt, "push", "-q")
			onGitHub, _ := git(t, wt, "rev-parse", "HEAD")
			if !c.pushed {
				git(t, wt, "commit", "-q", "--allow-empty", "-m", "never pushed")
			}
			if c.edited {
				if err := os.WriteFile(filepath.Join(wt, "notes.txt"), []byte("unsaved"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			git(t, origin, "branch", "-D", "gears")
			if c.pruned {
				git(t, folder, "fetch", "-q", "--prune", "origin")
			}
			// "Update branch" on GitHub added a commit this checkout never had.
			s.SetPRs("acme/widgets", testharness.PR{Number: 20, Head: "gears", State: "MERGED", BranchGone: true,
				Commits: []string{onGitHub, strings.Repeat("ab", 20)}})
			if code, b := s.Post("/api/terminal/close", `{"id":"`+rt.ID+`"}`); code != http.StatusOK {
				t.Fatalf("close: %d %s", code, b)
			}
			_, err := os.Stat(wt)
			_, branch := git(t, folder, "rev-parse", "-q", "--verify", "refs/heads/gears")
			if os.IsNotExist(err) != c.gone || branch == c.gone {
				t.Errorf("the worktree: %v, the local branch there: %v, want gone %v", err, branch, c.gone)
			}
		})
	}
}

// On a worker Merge types into the session there, and Close checks its worktree in the same way.
func TestMergeInAReviewTerminalOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, src := onWorker(t, testharness.Options{Pulls: map[string][]testharness.PR{"acme/widgets": {gears}}})
	addBranches(t, src, "gears")
	rt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","pullRequest":20,"worker":"cf-test"}`)
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	if plugin := flagValue(s.ClaudeRuns()[0].Args, "--plugin-dir"); !strings.HasPrefix(plugin, filepath.Join(s.WorkerHome, ".code-factory", "plugin")) {
		t.Errorf("--plugin-dir %q isn't the copy on the worker", plugin)
	}
	s.TypeIntoWorker(rt.Name, "!plain Nothing to fix.")
	canMerge(t, s, rt.ID)
	if code, b := clickMerge(t, s, rt.ID); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.WaitFor("the merge line", func() bool { return mergesTyped(s) == 1 })
	wt := filepath.Join(workerClone(s), ".claude", "worktrees", "term-"+rt.ID[:4])
	git(t, wt, "commit", "-q", "--allow-empty", "-m", "a fix")
	git(t, wt, "push", "-q")
	pushed, _ := git(t, wt, "rev-parse", "HEAD")
	git(t, src, "branch", "-D", "gears")
	git(t, wt, "fetch", "-q", "--prune", "origin")
	s.SetPRs("acme/widgets", testharness.PR{Number: 20, Head: "gears", State: "MERGED", BranchGone: true, Commits: []string{pushed}})
	if code, b := s.Post("/api/terminal/close", `{"id":"`+rt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
}

// A review terminal's session loads code-factory's plugin and no job hooks, and the version it loaded outlives an
// update that would delete it.
func TestAReviewTerminalKeepsItsPlugin(t *testing.T) {
	testharness.Parallel(t)
	s, _, _ := reviewServer(t, testharness.Options{EmbeddedPlugin: true}, gears)
	review(t, s, 20)
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	args := s.ClaudeRuns()[0].Args
	plugin := flagValue(args, "--plugin-dir")
	if plugin != s.PluginDir || slices.Contains(args, "--settings") {
		t.Fatalf("claude's arguments %q, want the plugin %s and no hooks", args, s.PluginDir)
	}
	// As if an earlier version had opened it: the state file names that version's folder.
	s.Kill()
	old := filepath.Join(filepath.Dir(plugin), "v0")
	if err := os.CopyFS(old, os.DirFS(plugin)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.Dir, "state.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.ReplaceAll(string(b), plugin, old)), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if _, err := os.Stat(old); err != nil {
		t.Errorf("the plugin its session runs with went: %v", err)
	}
}

// A fork's review terminal never offers Merge, idle or not, and its click is refused with nothing typed, after a restart
// too, and even were GitHub to say then that the pull request is from the branch checked out there.
func TestAForksReviewTerminalNeverMerges(t *testing.T) {
	testharness.Parallel(t)
	s, _, _ := reviewServer(t, testharness.Options{}, stranger)
	rt := review(t, s, 22)
	s.WaitFor("claude to start", func() bool { return strings.Contains(s.Screen(rt.Name), "fake claude: session") })
	refused := func() {
		t.Helper()
		s.TypeInto(rt.Name, "!plain Nothing to fix.")
		time.Sleep(4 * testharness.ScreenCheck)
		if mergeViewOf(t, s, rt.ID).CanMerge {
			t.Error("Merge is offered")
		}
		code, b := clickMerge(t, s, rt.ID)
		if want := "nothing was typed into widgets-review-22: #22 comes from a fork, which Code Factory never merges"; code != http.StatusConflict || errorOf(t, b) != want {
			t.Errorf("merge: %d %s, want %q", code, b, want)
		}
	}
	refused()
	s.Restart()
	refused()
	s.SetPRs("acme/widgets", testharness.PR{Number: 22, Head: "code-factory/term-" + rt.ID[:4]})
	refreshNow(t, s)
	refused()
	if n := mergesTyped(s); n != 0 {
		t.Errorf("the merge line was typed %d times", n)
	}
}
