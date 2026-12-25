package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type triageIssue struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Terminal string `json:"terminal"`
	Mine     bool   `json:"mine"`
}

type triageTerminal struct {
	ID    string `json:"id"`
	Repo  string `json:"repo"`
	Kind  string `json:"kind"`
	Issue int    `json:"issue"`
	Name  string `json:"name"`
}

type triageState struct {
	Repos []struct {
		Name      string        `json:"name"`
		Error     string        `json:"error"`
		Queue     []queueItem   `json:"queue"`
		Triage    []triageIssue `json:"triage"`
		SlotsHeld int           `json:"slotsHeld"`
		Labels    struct {
			Triage string `json:"triage"`
		} `json:"labels"`
		MissingLabels []missingLabel `json:"missingLabels"`
		Estimate      *struct {
			WorkLeft int `json:"workLeft"`
		} `json:"estimate"`
	} `json:"repos"`
	Terminals []triageTerminal `json:"terminals"`
}

func triageNow(t *testing.T, s *testharness.Server) triageState {
	t.Helper()
	var st triageState
	s.GetJSON("/api/state", &st)
	if len(st.Repos) != 1 {
		t.Fatalf("repos %+v", st.Repos)
	}
	return st
}

func numbersOf(is []triageIssue) []int {
	var ns []int
	for _, i := range is {
		ns = append(ns, i.Number)
	}
	return ns
}

// triageRepo is acme/widgets with issues waiting for triage among others: a plain one, one also ready, one also
// claimed, a ticket under a spec, and a closed one.
func triageRepo(t *testing.T, o testharness.Options) *testharness.Server {
	t.Helper()
	if o.Repos == nil {
		o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}
	}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": {
		{Number: 9, Title: "Newer bug", Labels: []string{"needs-triage"}},
		{Number: 2, Title: "Older idea", Labels: []string{"needs-triage", "ready-for-agent"}},
		{Number: 4, Title: "Claimed", Labels: []string{"needs-triage", "in-progress"}},
		{Number: 5, Title: "Spec: gears", Labels: []string{"ready-for-agent"}, SubIssues: []int{6}},
		{Number: 6, Title: "Ticket", Labels: []string{"needs-triage", "ready-for-agent"}},
		{Number: 7, Title: "Closed", State: "CLOSED", Labels: []string{"needs-triage"}},
		{Number: 8, Title: "Ready only", Labels: []string{"ready-for-agent"}},
		{Number: 10, Title: "Other label", Labels: []string{"triage-me"}},
	}}
	return testharness.Start(t, o)
}

// The triage queue is every open issue with the triage label (needs-triage by default), oldest first, whatever other
// labels it has; closed ones never show. It is no work left.
func TestTriageQueueListsOpenIssuesWithTheTriageLabel(t *testing.T) {
	testharness.Parallel(t)
	s := triageRepo(t, testharness.Options{})
	st := triageNow(t, s)
	r := st.Repos[0]
	if r.Labels.Triage != "needs-triage" {
		t.Errorf("triage label %q, want needs-triage", r.Labels.Triage)
	}
	if got := numbersOf(r.Triage); !slices.Equal(got, []int{2, 4, 6, 9}) {
		t.Fatalf("triage queue %v, want [2 4 6 9]", got)
	}
	if r.Triage[0].Title != "Older idea" || r.Triage[0].Terminal != "" {
		t.Errorf("first row %+v", r.Triage[0])
	}

	// The setting changes which issues it lists.
	if code, b := s.Post("/api/repo", `{"name":"acme/widgets","labels":{"ready":"","inProgress":"","triage":"triage-me"}}`); code != http.StatusOK {
		t.Fatalf("edit: %d %s", code, b)
	}
	r = triageNow(t, s).Repos[0]
	if r.Labels.Triage != "triage-me" {
		t.Errorf("triage label %q after the edit", r.Labels.Triage)
	}
	if got := numbersOf(r.Triage); !slices.Equal(got, []int{10}) {
		t.Errorf("triage queue after the edit %v, want [10]", got)
	}
}

// An issue that loses the triage label leaves the triage queue at the next queue read.
func TestAnIssueLeavesTheTriageQueueWithItsLabel(t *testing.T) {
	testharness.Parallel(t)
	s := triageRepo(t, testharness.Options{})
	s.SetIssueLabels("acme/widgets", 9, "ready-for-agent")
	s.WaitFor("#9 to leave the triage queue", func() bool {
		return !slices.Contains(numbersOf(triageNow(t, s).Repos[0].Triage), 9)
	})
}

// The guide's label check and label creation cover the triage label.
func TestTheTriageLabelIsCheckedAndCreated(t *testing.T) {
	testharness.Parallel(t)
	s := triageRepo(t, testharness.Options{Labels: map[string][]string{"acme/widgets": {"ready-for-agent", "in-progress"}}})
	if got := triageNow(t, s).Repos[0].MissingLabels; !slices.Equal(got, []missingLabel{{"triage", "needs-triage"}}) {
		t.Fatalf("missing labels %+v, want needs-triage", got)
	}
	if code, b := s.Post("/api/labels", `{"repo":"acme/widgets","name":"needs-triage"}`); code != http.StatusOK {
		t.Fatalf("create: %d %s", code, b)
	}
	if c := labelCreates(s); len(c) != 1 || c[0][2] != "needs-triage" {
		t.Errorf("label creates %q", c)
	}
}

func startTriage(t *testing.T, s *testharness.Server, n string) triageTerminal {
	t.Helper()
	return startTriageIn(t, s, "acme/widgets", n)
}

func startTriageIn(t *testing.T, s *testharness.Server, repo, n string) triageTerminal {
	t.Helper()
	code, b := s.Post("/api/terminal", `{"repo":"`+repo+`","kind":"claude","issue":`+n+`}`)
	if code != http.StatusOK {
		t.Fatalf("start triage: %d %s", code, b)
	}
	var out struct {
		Terminal triageTerminal `json:"terminal"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out.Terminal
}

// Start triage opens a blank Claude terminal whose first prompt is /triage <n>, on the repo's account, holding no slot
// even in a repo at its limit. While it is open, the issue's row names it, and a second Start triage returns it rather
// than open another. It stays open after the issue leaves the triage queue.
func TestStartTriageOpensOneTriageTerminalPerIssue(t *testing.T) {
	testharness.Parallel(t)
	work := t.TempDir()
	folder := testharness.GitRepo(t)
	s := triageRepo(t, testharness.Options{
		Accounts: []testharness.Account{{Name: "work", ConfigDir: work}},
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: folder, Account: "work", SessionsAtOnce: 1}},
	})
	if code, _, msg := start(t, s, `{"repo":"acme/widgets","number":5}`); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	s.WaitFor("the job's session", func() bool { return len(s.ClaudeRuns()) == 1 })

	tt := startTriage(t, s, "9")
	if tt.Kind != "claude" || tt.Issue != 9 || tt.Repo != "acme/widgets" || tt.Name != "widgets-triage-9" {
		t.Fatalf("terminal %+v", tt)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 2 })
	run := s.ClaudeRuns()[1]
	if want := []string{"-n", "widgets-triage-9", "--remote-control", "widgets-triage-9", "--model", "opus",
		"--append-system-prompt", sessions.BuiltInInstructions, "--", "/triage 9"}; !slices.Equal(run.Args, want) {
		t.Errorf("claude's arguments: %q, want %q", run.Args, want)
	}
	if run.Env["CLAUDE_CONFIG_DIR"] != work {
		t.Errorf("CLAUDE_CONFIG_DIR = %q", run.Env["CLAUDE_CONFIG_DIR"])
	}
	st := triageNow(t, s)
	if st.Repos[0].SlotsHeld != 1 {
		t.Errorf("slots held %d, want the job's 1", st.Repos[0].SlotsHeld)
	}
	if len(st.Terminals) != 1 || st.Terminals[0].Issue != 9 {
		t.Errorf("terminals %+v", st.Terminals)
	}
	if i := slices.IndexFunc(st.Repos[0].Triage, func(i triageIssue) bool { return i.Number == 9 }); i < 0 || st.Repos[0].Triage[i].Terminal != tt.ID {
		t.Errorf("triage queue %+v, want #9 with its terminal %s", st.Repos[0].Triage, tt.ID)
	}

	again := startTriage(t, s, "9")
	if again.ID != tt.ID {
		t.Errorf("a second Start triage opened %s", again.ID)
	}
	if n := len(triageNow(t, s).Terminals); n != 1 {
		t.Errorf("%d terminals, want 1", n)
	}
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","issue":9}`); code != http.StatusBadRequest || !strings.Contains(string(b), "shell terminal can't be a triage terminal") {
		t.Errorf("a shell for triage: %d %s", code, b)
	}
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude","issue":-1}`); code != http.StatusBadRequest || !strings.Contains(string(b), "#-1") || strings.Contains(string(b), "not \"claude") {
		t.Errorf("a negative issue: %d %s", code, b)
	}

	// Its issue leaves the triage queue; the terminal stays.
	s.SetIssueLabels("acme/widgets", 9)
	s.WaitFor("#9 to leave the triage queue", func() bool {
		return !slices.Contains(numbersOf(triageNow(t, s).Repos[0].Triage), 9)
	})
	if ts := triageNow(t, s).Terminals; len(ts) != 1 || ts[0].ID != tt.ID {
		t.Errorf("terminals after #9 left %+v", ts)
	}
	if w := ghWrites(s); slices.ContainsFunc(w, func(c []string) bool { return slices.Contains(c, "9") }) {
		t.Errorf("gh writes about #9: %q", w)
	}

	// Closed, Start triage is offered again: a new one opens.
	if code, b := s.Post("/api/terminal/close", `{"id":"`+tt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if next := startTriage(t, s, "9"); next.ID == tt.ID {
		t.Error("a closed triage terminal came back")
	}
}

// A triage terminal survives a restart, still for its issue.
func TestATriageTerminalOutlivesARestart(t *testing.T) {
	testharness.Parallel(t)
	s := triageRepo(t, testharness.Options{})
	tt := startTriage(t, s, "2")
	s.Restart()
	if again := startTriage(t, s, "2"); again.ID != tt.ID {
		t.Errorf("after a restart, Start triage opened %s, want %s", again.ID, tt.ID)
	}
}

// While the queue can't be read, the Triage list still has each issue whose triage terminal is open, so Open its
// terminal stays offered.
func TestAnOpenTriageTerminalStaysListedWhenTheQueueCantBeRead(t *testing.T) {
	testharness.Parallel(t)
	s := triageRepo(t, testharness.Options{})
	tt := startTriage(t, s, "9")
	s.FailGh("acme/widgets", "HTTP 502: Bad Gateway")
	s.WaitFor("the queue read to fail", func() bool { return triageNow(t, s).Repos[0].Error != "" })
	if got := triageNow(t, s).Repos[0].Triage; len(got) != 1 || got[0].Number != 9 || got[0].Terminal != tt.ID {
		t.Errorf("triage after a failed read %+v, want only #9 with its terminal %s", got, tt.ID)
	}
}

// Triage terminals for the same issue number in two repos with the same short name share a name. Both are open at
// once, each with its own window and its own Open in Claude link, and closing one leaves the other running.
func TestTriageTerminalsOfTheSameNameAreToldApart(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{
		{Name: "acme/widgets", Folder: testharness.GitRepo(t)},
		{Name: "globex/widgets", Folder: testharness.GitRepo(t)},
	}})
	a, b := startTriageIn(t, s, "acme/widgets", "9"), startTriageIn(t, s, "globex/widgets", "9")
	if a.Name != "widgets-triage-9" || b.Name != a.Name || a.ID == b.ID {
		t.Fatalf("terminals %+v and %+v, want two named widgets-triage-9", a, b)
	}
	s.WaitFor("both sessions", func() bool { return len(s.ClaudeRuns()) == 2 })

	dir := filepath.Join(s.Home, ".claude")
	// The folder is as Claude Code writes it, symlinks resolved: here .claude is one.
	session := func(pid int, tt triageTerminal, link string, started int) {
		writeSessionFile(t, dir, pid, fmt.Sprintf(`{"name":%q,"cwd":"/elsewhere/worktrees/term-%s","bridgeSessionId":%q,"startedAt":%d}`,
			tt.Name, tt.ID[:4], link, started))
	}
	session(os.Getppid(), b, "session_01b", 200)
	if code, url := remoteControl(t, s, "terminal="+a.ID); code != http.StatusOK || url != claudeCode {
		t.Errorf("the first's link with only the second's session file: %d %q, want the session list", code, url)
	}
	session(os.Getpid(), a, "session_01a", 100)
	for tt, want := range map[triageTerminal]string{a: "session_01a", b: "session_01b"} {
		if code, url := remoteControl(t, s, "terminal="+tt.ID); code != http.StatusOK || url != claudeCode+"/"+want {
			t.Errorf("%s's link: %d %q, want %s", tt.Repo, code, url, want)
		}
	}

	if code, body := s.Post("/api/terminal/close", `{"id":"`+a.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, body)
	}
	var st triageState
	s.GetJSON("/api/state", &st)
	if len(st.Terminals) != 1 || st.Terminals[0].ID != b.ID {
		t.Errorf("terminals after closing the first: %+v, want only %s", st.Terminals, b.ID)
	}
	if ws := windowNames(t, s, false); !slices.Contains(ws, b.Name) {
		t.Errorf("windows after closing the first: %q", ws)
	}
}

// mineServer is acme/widgets with issues waiting for triage that alex opened, is assigned to, or has nothing to do with
// (one of a deleted account's among them), and a ready issue assigned to nobody. It is read again only when asked.
func mineServer(t *testing.T, me string, onlyAssigned bool) *testharness.Server {
	t.Helper()
	return testharness.Start(t, testharness.Options{Me: me, Refresh: time.Hour,
		Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), OnlyAssignedToMe: onlyAssigned}},
		Issues: map[string][]testharness.Issue{"acme/widgets": {
			{Number: 1, Title: "Opened by you", Author: "alex", Labels: []string{"needs-triage"}},
			{Number: 2, Title: "Assigned to you", Author: "sam", Assignees: []string{"robin", "alex"}, Labels: []string{"needs-triage"}},
			{Number: 3, Title: "Neither", Author: "sam", Assignees: []string{"robin"}, Body: "@alex, look", Labels: []string{"needs-triage"}},
			{Number: 4, Title: "From a deleted account", Labels: []string{"needs-triage"}},
			{Number: 5, Title: "Ready", Author: "sam", Labels: []string{"ready-for-agent"}},
		}}})
}

// triageMine are the triage issues marked Mine.
func triageMine(is []triageIssue) []int {
	return numbersOf(slices.DeleteFunc(slices.Clone(is), func(i triageIssue) bool { return !i.Mine }))
}

// Mine is a triage issue the Mac's gh login opened or is assigned to; a mention doesn't count. "Only assigned to me"
// doesn't change it, and Mine doesn't narrow the queue as that does.
func TestMineIsATriageIssueYouOpenedOrAreAssigned(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct {
		onlyAssigned bool
		queued       int
	}{{false, 1}, {true, 0}} {
		s := mineServer(t, "alex", c.onlyAssigned)
		r := triageNow(t, s).Repos[0]
		if got := numbersOf(r.Triage); !slices.Equal(got, []int{1, 2, 3, 4}) {
			t.Errorf("only assigned %v: triage queue %v, want [1 2 3 4]", c.onlyAssigned, got)
		}
		if got := triageMine(r.Triage); !slices.Equal(got, []int{1, 2}) {
			t.Errorf("only assigned %v: Mine %v, want [1 2]", c.onlyAssigned, got)
		}
		if len(r.Queue) != c.queued {
			t.Errorf("only assigned %v: queue %+v, want %d items", c.onlyAssigned, r.Queue, c.queued)
		}
	}
}

// While gh's login can't be read, the queue and the triage queue load with no error and nothing is Mine, until a later
// read; with "only assigned to me" on, which needs the login, the queue fails.
func TestAnUnreadLoginLeavesTheTriageQueueWithNothingMine(t *testing.T) {
	testharness.Parallel(t)
	s := mineServer(t, "", false)
	r := triageNow(t, s).Repos[0]
	if r.Error != "" || len(r.Queue) != 1 || !slices.Equal(numbersOf(r.Triage), []int{1, 2, 3, 4}) {
		t.Errorf("error %q, queue %+v, triage %+v: want them as ever", r.Error, r.Queue, r.Triage)
	}
	if got := triageMine(r.Triage); len(got) != 0 {
		t.Errorf("Mine %v, want none", got)
	}
	s.SetMe("alex")
	refreshNow(t, s)
	if got := triageMine(triageNow(t, s).Repos[0].Triage); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("Mine once the login is read %v, want [1 2]", got)
	}

	if r := triageNow(t, mineServer(t, "", true)).Repos[0]; r.Error == "" {
		t.Error("only assigned to me: no error, want the login's")
	}
}
