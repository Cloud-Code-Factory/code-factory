package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	basemachine "github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// assignServer is acme/widgets, "only assigned to me" as given and gh signed in as alex, with issues waiting for
// triage: #1 nobody's, #2 robin's, #3 alex's, and #4, nobody's, which GitHub won't assign to alex though it says nothing.
func assignServer(t *testing.T, onlyAssigned bool) (*testharness.Server, string) {
	t.Helper()
	folder := testharness.GitRepo(t)
	return testharness.Start(t, testharness.Options{Me: "alex",
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: folder, OnlyAssignedToMe: onlyAssigned}},
		Issues: map[string][]testharness.Issue{"acme/widgets": {
			{Number: 1, Title: "Nobody's", Labels: []string{"needs-triage"}},
			{Number: 2, Title: "Robin's", Assignees: []string{"robin"}, Labels: []string{"needs-triage"}},
			{Number: 3, Title: "Alex's", Assignees: []string{"alex"}, Labels: []string{"needs-triage"}},
			{Number: 4, Title: "Not alex's to take", IgnoreAssignees: true, Labels: []string{"needs-triage"}},
		}}}), folder
}

// assigneeCalls are the gh calls that read or write one issue's assignees.
func assigneeCalls(s *testharness.Server) (reads, writes [][]string) {
	for _, c := range s.Calls() {
		switch all := strings.Join(c, " "); {
		case !strings.Contains(all, "assignee"), c[1] == "graphql": // the queue reads the open pull requests' own
		case strings.HasPrefix(all, "issue view "):
			reads = append(reads, c)
		default:
			writes = append(writes, c)
		}
	}
	return reads, writes
}

// terminalNotices are what the console says of each open terminal, oldest first.
func terminalNotices(s *testharness.Server) []string {
	var st noticesState
	s.GetJSON("/api/state", &st)
	var ns []string
	for _, bt := range st.Terminals {
		ns = append(ns, bt.Notice)
	}
	return ns
}

// In a repo set to "only assigned to me", Start triage assigns an issue that is nobody's to the Mac's gh login, so the
// queue picks it once it has the ready label. Start triage again returns the open terminal and assigns nothing.
func TestStartTriageAssignsAnUnassignedIssueToYou(t *testing.T) {
	testharness.Parallel(t)
	s, _ := assignServer(t, true)
	tt := startTriage(t, s, "1")
	if got := s.Assignees("acme/widgets", 1); !slices.Equal(got, []string{"alex"}) {
		t.Fatalf("#1 is assigned to %q, want alex", got)
	}
	if ns := terminalNotices(s); !slices.Equal(ns, []string{""}) {
		t.Errorf("notices %q, want none", ns)
	}
	reads, writes := assigneeCalls(s)
	if again := startTriage(t, s, "1"); again.ID != tt.ID {
		t.Errorf("a second Start triage opened %s", again.ID)
	}
	if r, w := assigneeCalls(s); len(r) != len(reads) || len(w) != len(writes) {
		t.Errorf("a second Start triage read %q and wrote %q", r[len(reads):], w[len(writes):])
	}

	s.SetIssueLabels("acme/widgets", 1, "ready-for-agent")
	s.WaitFor("#1 to be picked", func() bool {
		q, held := queueOf(t, s)
		return len(held) == 0 && len(q) == 1 && slices.Equal(groupNumbers(q[0]), []int{1})
	})
}

// An issue that is somebody's, you or another, keeps its assignees, and nothing is written.
func TestStartTriageLeavesAnAssignedIssueAsItIs(t *testing.T) {
	testharness.Parallel(t)
	s, _ := assignServer(t, true)
	for n, want := range map[int]string{2: "robin", 3: "alex"} {
		startTriage(t, s, map[int]string{2: "2", 3: "3"}[n])
		if got := s.Assignees("acme/widgets", n); !slices.Equal(got, []string{want}) {
			t.Errorf("#%d is assigned to %q, want %s", n, got, want)
		}
	}
	if _, writes := assigneeCalls(s); len(writes) != 0 {
		t.Errorf("wrote %q", writes)
	}
	if ns := terminalNotices(s); !slices.Equal(ns, []string{"", ""}) {
		t.Errorf("notices %q, want none", ns)
	}
}

// Without "only assigned to me", Start triage reads and writes no assignees; with it, neither does a blank terminal.
func TestOnlyStartTriageInAnOnlyAssignedRepoAssigns(t *testing.T) {
	testharness.Parallel(t)
	off, _ := assignServer(t, false)
	startTriage(t, off, "1")
	on, _ := assignServer(t, true)
	openBlank(t, on, "acme/widgets", "claude")
	for name, s := range map[string]*testharness.Server{"the setting off": off, "a blank terminal": on} {
		if reads, writes := assigneeCalls(s); len(reads)+len(writes) != 0 {
			t.Errorf("%s: read %q, wrote %q", name, reads, writes)
		}
		if got := s.Assignees("acme/widgets", 1); len(got) != 0 {
			t.Errorf("%s: #1 is assigned to %q", name, got)
		}
	}
}

// A triage terminal on a worker assigns the issue to the Mac's gh login, whoever gh there is signed in as; one the
// worker refuses assigns nobody.
func TestStartTriageOnAWorkerAssignsTheMacsLogin(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Me: "alex",
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t),
			AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, OnlyAssignedToMe: true}}})
	s.SetWorkerLogin("builder")
	const onIt = `{"repo":"acme/widgets","kind":"claude","issue":4,"worker":"cf-test"}`
	if code, b := s.Post("/api/terminal", onIt); code != http.StatusConflict { // the triage skill isn't installed
		t.Fatalf("a triage terminal without its skill: %d %s", code, b)
	}
	if reads, writes := assigneeCalls(s); len(reads)+len(writes) != 0 {
		t.Errorf("a refused terminal read %q and wrote %q", reads, writes)
	}
	installSkills(t, filepath.Join(s.Home, ".claude"), "triage")
	openOn(t, s, onIt)
	if got := s.Assignees("acme/widgets", 4); !slices.Equal(got, []string{"alex"}) {
		t.Errorf("#4 is assigned to %q, want alex", got)
	}
}

// A triage terminal that can't open on the Mac assigns nobody.
func TestATriageTerminalThatDoesntOpenAssignsNobody(t *testing.T) {
	testharness.Parallel(t)
	s, folder := assignServer(t, true)
	if err := os.Rename(folder, folder+"-gone"); err != nil {
		t.Fatal(err)
	}
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","issue":1}`); code != http.StatusConflict {
		t.Fatalf("start triage with no folder: %d %s", code, b)
	}
	if got := s.Assignees("acme/widgets", 1); len(got) != 0 {
		t.Errorf("#1 is assigned to %q", got)
	}
}

// When the issue can't be read or assigned, or GitHub takes the assignment and drops it, the triage terminal opens all the
// same, and the console says the issue wasn't assigned and why, beside what it says of the terminal's base.
func TestAFailedAssignmentOpensTheTriageTerminalAndSaysWhy(t *testing.T) {
	testharness.Parallel(t)
	s, folder := assignServer(t, true)
	src := withOrigin(t, folder)
	if err := os.Rename(src, src+"-gone"); err != nil {
		t.Fatal(err)
	}
	check := func(n, why string) {
		t.Helper()
		tt := startTriage(t, s, n)
		ns := terminalNotices(s)
		if got := ns[len(ns)-1]; !strings.HasPrefix(got, basemachine.StaleBase+" #"+n+" wasn't assigned to you: ") || !strings.Contains(got, why) {
			t.Errorf("#%s's notice %q, want it to say %q", n, got, why)
		}
		if again := startTriage(t, s, n); again.ID != tt.ID {
			t.Errorf("#%s's terminal isn't open", n)
		}
	}
	check("4", "GitHub didn't take alex as an assignee")
	s.Refuse("acme/widgets", 1, false, true)
	check("1", "Must have push access")
	if got := s.Assignees("acme/widgets", 1); len(got) != 0 {
		t.Errorf("#1 is assigned to %q", got)
	}
	s.FailGh("acme/widgets", "gh: Bad credentials (HTTP 401)")
	check("2", "Bad credentials")
}

// A GitHub that doesn't answer holds the triage terminal up only for a while: it opens, and says the issue wasn't assigned.
func TestAStalledGitHubDoesntHoldStartTriageUp(t *testing.T) {
	testharness.Parallel(t)
	s, _ := assignServer(t, true)
	triageNow(t, s)
	release := s.HoldGh()
	began := time.Now()
	startTriage(t, s, "1")
	if took := time.Since(began); took > 45*time.Second {
		t.Errorf("Start triage took %v", took)
	}
	release()
	if ns := terminalNotices(s); len(ns) != 1 || !strings.Contains(ns[0], "#1 wasn't assigned to you: GitHub didn't answer within ") {
		t.Errorf("notices %q", ns)
	}
}

// Once gh is signed in as someone else, Start triage assigns the issue to that login with no Refresh, though GitHub still
// takes the old token: gh makes the change as who it is signed in as now.
func TestStartTriageAssignsWhoGhIsSignedInAsNow(t *testing.T) {
	testharness.Parallel(t)
	s, _ := assignServer(t, true)
	passes(s) // the login is in memory
	s.SetMe("robin")
	startTriage(t, s, "1")
	if got := s.Assignees("acme/widgets", 1); !slices.Equal(got, []string{"robin"}) {
		t.Errorf("#1 is assigned to %q, want robin", got)
	}
}
