package server_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The files the guide and a worker's tools read of a repo: from its folder or clone on the Mac, or, with neither, from
// GitHub's default branch.

// commitFile commits content at path in the checkout dir.
func commitFile(t *testing.T, dir, path, content string) {
	t.Helper()
	writeFile(t, dir, path, content)
	git(t, dir, "add", path)
	git(t, dir, "commit", "-q", "-m", "add "+path)
}

// fileReads is how often GitHub was asked for path in a repo.
func fileReads(s *testharness.Server, path string) int {
	n := 0
	for _, c := range s.Calls() {
		if strings.HasSuffix(strings.Join(c, " "), "/contents/"+path) {
			n++
		}
	}
	return n
}

func setUp(t *testing.T, s *testharness.Server) bool {
	t.Helper()
	var g guideView
	s.GetJSON("/api/guide", &g)
	if len(g.Repos) != 1 {
		t.Fatalf("repos %+v", g.Repos)
	}
	return g.Repos[0].SetUp
}

// With no clone on the Mac, a repo is set up once GitHub's default branch has both files, as it is each time the guide
// opens. Another branch's don't count, nor does a folder of a file's name.
func TestTheGuideReadsGitHubWithNoClone(t *testing.T) {
	testharness.Parallel(t)
	s, origin := ownClone(t, testharness.Options{})
	if setUp(t, s) {
		t.Error("set up with neither file on GitHub")
	}
	commitFile(t, origin, "docs/agents/issue-tracker.md", "GitHub")
	git(t, origin, "checkout", "-q", "-b", "labels")
	commitFile(t, origin, "docs/agents/triage-labels.md", "defaults")
	git(t, origin, "checkout", "-q", "main")
	if setUp(t, s) {
		t.Error("set up with one file on another branch")
	}
	commitFile(t, origin, "docs/agents/triage-labels.md/notes", "a folder")
	if setUp(t, s) {
		t.Error("set up with a folder in a file's place")
	}
	git(t, origin, "rm", "-q", "-r", "docs/agents/triage-labels.md")
	commitFile(t, origin, "docs/agents/triage-labels.md", "defaults")
	if !setUp(t, s) {
		t.Error("not set up with both files on GitHub")
	}
	noMacClone(t, s, "opening the guide")
}

// A file GitHub can't be asked for is an unticked item: the guide still answers.
func TestTheGuideWithNoCloneAndNoGitHub(t *testing.T) {
	testharness.Parallel(t)
	s, _ := ownClone(t, testharness.Options{GhFailures: map[string]string{"acme/widgets": "error connecting to api.github.com"}})
	if setUp(t, s) {
		t.Error("set up with GitHub unreachable")
	}
}

// With a folder or a clone on the Mac, the guide reads that, whatever GitHub has, and doesn't ask it.
func TestTheGuideReadsTheMacsCheckout(t *testing.T) {
	testharness.Parallel(t)
	for name, start := range map[string]func(t *testing.T) (*testharness.Server, string){
		"folder": func(t *testing.T) (*testharness.Server, string) {
			dir := testharness.GitRepo(t)
			s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: dir}}})
			return s, dir
		},
		"clone": func(t *testing.T) (*testharness.Server, string) {
			s, _ := ownClone(t, testharness.Options{})
			bt := openBlank(t, s, "acme/widgets", "shell")
			mustPost(t, s, "/api/terminal/close", map[string]any{"id": bt.ID})
			return s, macClone(s)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := start(t)
			if setUp(t, s) {
				t.Error("set up without the files")
			}
			if name == "folder" {
				writeFile(t, dir, "docs/agents/issue-tracker.md", "GitHub")
				writeFile(t, dir, "docs/agents/triage-labels.md", "defaults")
			} else { // pushed, or fetched by a start: the files checked out there stay as they were
				commitFile(t, dir, "docs/agents/issue-tracker.md", "GitHub")
				commitFile(t, dir, "docs/agents/triage-labels.md", "defaults")
				git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
				git(t, dir, "reset", "-q", "--hard", "HEAD~2")
			}
			if !setUp(t, s) {
				t.Error("not set up with both files there")
			}
			if n := fileReads(s, "docs/agents/issue-tracker.md") + fileReads(s, "docs/agents/triage-labels.md"); n != 0 {
				t.Errorf("GitHub was asked %d times", n)
			}
		})
	}
}

// goWorker is acme/widgets, whose jobs need go on the worker cf-test, with goMod in its default branch on GitHub ("":
// none), once that worker was checked.
func goWorker(t *testing.T, home, goMod string) *testharness.Server {
	t.Helper()
	origin := testharness.GitRepo(t)
	if goMod != "" {
		commitFile(t, origin, "go.mod", goMod)
	}
	s, _ := widgets(t, testharness.Options{Home: home, FakeWorker: true, Me: "worker",
		Workers: []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 2}},
		Clones:  map[string]string{"acme/widgets": origin},
		Repos:   []testharness.Repo{{Name: "acme/widgets", AutoRunsOn: []config.MachineKind{config.MyWorkers}, WorkerTools: []string{"go"}}}})
	s.WaitFor("the worker to be checked", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	return s
}

// asksFor is whether the worker's page says that the repo asks for this Go, which no worker has.
func asksFor(t *testing.T, s *testharness.Server, version string) bool {
	t.Helper()
	code, b := s.Do(s.Request("GET", "/api/workers", nil))
	if code != http.StatusOK {
		t.Fatalf("workers: %d %s", code, b)
	}
	return strings.Contains(string(b), version)
}

// With no clone on the Mac, the Go a worker needs is the one go.mod on GitHub's default branch asks for, asked for once
// however often the worker is checked. The worker stays Ready with it, and with no go.mod at all.
func TestAWorkersGoComesFromGitHubWithNoClone(t *testing.T) {
	testharness.Parallel(t)
	for name, goMod := range map[string]string{"a go.mod": "module widgets\n\ngo 1.999\n", "none": ""} {
		t.Run(name, func(t *testing.T) {
			s := goWorker(t, "", goMod)
			for range 2 {
				mustPost(t, s, "/api/worker/check", map[string]any{"alias": "cf-test"})
			}
			if got := asksFor(t, s, "1.999.0"); got != (goMod != "") {
				t.Errorf("asks for its Go: %v", got)
			}
			if st := workerStatus(t, s, "cf-test"); st != "ready" {
				t.Errorf("the worker is %s", st)
			}
			if n := fileReads(s, "go.mod"); n != 1 {
				t.Errorf("GitHub was asked %d times, want once", n)
			}
			noMacClone(t, s, "checking a worker")
		})
	}
}

// With a clone on the Mac, a worker's Go comes from the go.mod on the default branch it last fetched, and GitHub isn't
// asked. Another repo's checkout in its place isn't read.
func TestAWorkersGoComesFromTheMacsClone(t *testing.T) {
	testharness.Parallel(t)
	for _, of := range []string{"acme/widgets", "acme/gears"} {
		t.Run(of, func(t *testing.T) {
			home, src := t.TempDir(), testharness.GitRepo(t)
			commitFile(t, src, "go.mod", "go 1.998\n")
			clone := filepath.Join(home, "code-factory", "acme", "widgets")
			git(t, src, "clone", "-q", src, clone)
			git(t, clone, "remote", "set-url", "origin", "https://github.com/"+of+".git")
			writeFile(t, clone, "go.mod", "go 1.997\n")
			s := goWorker(t, home, "go 1.999\n")
			want, asked := "1.998.0", 0
			if of != "acme/widgets" {
				want, asked = "1.999.0", 1
			}
			for _, v := range []string{"1.997.0", "1.998.0", "1.999.0"} {
				if got := asksFor(t, s, v); got != (v == want) {
					t.Errorf("asks for Go %s: %v", v, got)
				}
			}
			if n := fileReads(s, "go.mod"); n != asked {
				t.Errorf("GitHub was asked %d times, want %d", n, asked)
			}
		})
	}
}
