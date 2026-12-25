package workers_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// states is a checklist in a line: each step's state, what it waits for after a colon, and ! when it keeps the worker
// from being ready.
func states(steps []workers.SetupStep) string {
	var out []string
	for _, s := range steps {
		one := string(s.Step) + " " + string(s.State)
		if s.WaitsFor != "" {
			one += ":" + string(s.WaitsFor)
		}
		if s.Blocks {
			one += "!"
		}
		out = append(out, one)
	}
	return strings.Join(out, ", ")
}

// Each step's state follows from the last check alone: done when nothing in it needs the operator, waiting while an
// earlier step must come first.
func TestSetupStepsComeFromTheReadinessCheck(t *testing.T) {
	ok := []workers.AccountCheck{{Name: "", SignedIn: true}, {Name: "work", SignedIn: true}}
	found := func(status workers.Status, accounts []workers.AccountCheck, problems ...workers.Problem) *workers.Readiness {
		return &workers.Readiness{Status: status, OS: "linux", Arch: "amd64", Accounts: accounts, Problems: problems}
	}
	tool := func(name string) workers.Problem {
		return workers.Problem{Kind: workers.ProblemTool, Tools: []string{name}, Blocks: true}
	}
	asleep := func(last workers.Status) *workers.Readiness {
		r := found(workers.Asleep, ok)
		r.LastStatus = last
		return r
	}
	const waits = "tools waiting:connect, github waiting:connect, accounts waiting:connect, capacity waiting:connect"
	for name, c := range map[string]struct {
		setup workers.Setup
		want  string
		ready bool
	}{
		"ready": {workers.Setup{Last: found(workers.Ready, ok), Accounts: needed()},
			"connect done, repos done, tools done, github done, accounts done, capacity done", true},
		"not checked yet": {workers.Setup{Accounts: needed()}, "connect waiting, repos done, " + waits, false},
		"unreachable":     {workers.Setup{Last: found(workers.Unreachable, nil), Accounts: needed()}, "connect needs-you!, repos done, " + waits, false},
		"a check that didn't run": {workers.Setup{Last: found(workers.NotReady, nil, workers.Problem{Kind: workers.ProblemCheckFailed, Blocks: true}), Accounts: needed()},
			"connect needs-you!, repos done, " + waits, false},
		"asleep, ready before":        {workers.Setup{Last: asleep(workers.Ready), Accounts: needed()}, "connect done, repos done, tools done, github done, accounts done, capacity done", true},
		"asleep, never checked":       {workers.Setup{Last: asleep(""), Accounts: needed()}, "connect needs-you, repos done, " + waits, false},
		"outdated encryption is done": {workers.Setup{Last: found(workers.Ready, ok, workers.Problem{Kind: workers.ProblemEncryption}), Accounts: needed()}, "connect done, repos done, tools done, github done, accounts done, capacity done", true},
		"no repo on workers":          {workers.Setup{Last: found(workers.Ready, nil)}, "connect done, repos needs-you, tools done, github done, accounts waiting:repos, capacity done", true},
		"nothing installed": {workers.Setup{Last: found(workers.NotReady, nil, tool("tmux"), tool("gh"), tool("claude")), Accounts: needed()},
			"connect done, repos done, tools needs-you!, github waiting:tools, accounts waiting:tools, capacity done", false},
		"a repo's tool missing": {workers.Setup{Last: found(workers.Ready, ok, workers.Problem{Kind: workers.ProblemRepoTools, Tools: []string{"go"}}), Accounts: needed()},
			"connect done, repos done, tools needs-you, github done, accounts done, capacity done", true},
		"nothing signed in": {workers.Setup{Last: found(workers.NotReady, []workers.AccountCheck{{Name: ""}, {Name: "work"}}, workers.Problem{Kind: workers.ProblemGitHubSignIn, Blocks: true},
			workers.Problem{Kind: workers.ProblemSignIn, Blocks: true}, workers.Problem{Kind: workers.ProblemSignIn, Account: "work", Blocks: true}), Accounts: needed()},
			"connect done, repos done, tools done, github needs-you!, accounts needs-you!, capacity done", false},
		"an account not looked at": {workers.Setup{Last: found(workers.Ready, []workers.AccountCheck{ok[0], {Name: "work", Unchecked: true}}), Accounts: needed()},
			"connect done, repos done, tools done, github done, accounts waiting, capacity done", true},
		"a cloud worker": {workers.Setup{Cloud: true, Last: found(workers.Ready, ok), Accounts: needed()},
			"connect done, repos done, tools done, accounts done, capacity done", true},
		"a cloud worker being made": {workers.Setup{Cloud: true, Making: true, Accounts: needed()},
			"connect waiting, repos done, tools waiting:connect, accounts waiting:connect, capacity waiting:connect", false},
		"a cloud worker that wasn't made": {workers.Setup{Cloud: true, Failed: true, Accounts: needed()},
			"connect needs-you!, repos done, tools waiting:connect, accounts waiting:connect, capacity waiting:connect", false},
	} {
		if got := states(c.setup.Steps()); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
		if got := c.setup.Ready(); got != c.ready {
			t.Errorf("%s: ready %v", name, got)
		}
	}
}

// Every problem is in one step, and each account of the repos on workers has a row that says what it needs next.
func TestSetupAccountsAndProblems(t *testing.T) {
	accounts := []workers.Account{{Name: "", Repos: []string{"o/a"}}, {Name: "out"}, {Name: "new"}, {Name: "other"}, {Name: "later"}}
	problems := []workers.Problem{{Kind: workers.ProblemSignIn, Account: "out"}, {Kind: workers.ProblemFirstRun, Account: "new"},
		{Kind: workers.ProblemFirstRun, Account: "other"}, {Kind: workers.ProblemOtherLogin, Account: "other"},
		{Kind: workers.ProblemGitHubPush, Repos: []string{"o/a"}}, {Kind: workers.ProblemNode, Need: "26.15.1"}, {Kind: workers.ProblemEncryption}}
	last := &workers.Readiness{Status: workers.Ready, OS: "linux", Arch: "amd64", Problems: problems, Notes: []string{workers.NoReposNote, workers.SpriteNote},
		Accounts: []workers.AccountCheck{{SignedIn: true}, {Name: "out"}, {Name: "new", SignedIn: true}, {Name: "other", SignedIn: true}}}
	steps := workers.Setup{Last: last, Accounts: accounts}.Steps()
	shown := 0
	for _, s := range steps {
		shown += len(s.Problems)
	}
	if shown != len(problems) {
		t.Errorf("%d of the %d problems are in a step", shown, len(problems))
	}
	if !reflect.DeepEqual(steps[0].Notes, []string{workers.SpriteNote}) {
		t.Errorf("notes %q", steps[0].Notes)
	}
	var got []string
	for _, a := range steps[4].Accounts {
		got = append(got, a.Name+" "+string(a.State))
	}
	if want := " ready, out sign-in, new first-run, other sign-in, later waiting"; strings.Join(got, ", ") != want {
		t.Errorf("accounts %q, want %q", strings.Join(got, ", "), want)
	}
	// With the Keychain locked, a sign-in that can't be read is neither missing nor there.
	locked := &workers.Readiness{Status: workers.NotReady, Accounts: []workers.AccountCheck{{}}, Problems: []workers.Problem{{Kind: workers.ProblemKeychain, Blocks: true}}}
	if s := (workers.Setup{Last: locked, Accounts: accounts[:1]}).Steps()[4]; s.State != workers.StepNeedsYou || s.Accounts[0].State != workers.AccountWaiting {
		t.Errorf("Keychain locked: %+v", s)
	}
}

// The tools step has the commands that install what is missing by hand, for the machine's OS and CPU, and leaves a
// repo's own tool to the operator. A remote device is given none.
func TestSetupToolsByHand(t *testing.T) {
	missing := []workers.Problem{{Kind: workers.ProblemTool, Tools: []string{"tmux"}}, {Kind: workers.ProblemTool, Tools: []string{"gh"}},
		{Kind: workers.ProblemNode, Need: "26.15.1"}, {Kind: workers.ProblemRepoTools, Tools: []string{"go", "make"}},
		{Kind: workers.ProblemRepoTools, Tools: []string{"go"}}, {Kind: workers.ProblemTool, Tools: []string{"claude"}}}
	node := func(cpu string) string {
		return "mkdir -p ~/.local && curl -fsSL https://nodejs.org/dist/v26.15.1/node-v26.15.1-linux-" + cpu + ".tar.xz | tar -xJ -C ~/.local --strip-components=1"
	}
	const claude = "curl -fsSL https://claude.ai/install.sh | bash"
	for _, c := range []struct {
		os, arch string
		problems []workers.Problem
		want     []string
	}{
		{"linux", "amd64", missing, []string{"tmux gh: sudo apt install tmux gh", "node: " + node("x64"), "claude: " + claude, "go make: "}},
		{"linux", "arm64", missing, []string{"tmux gh libatomic1: sudo apt install tmux gh libatomic1", "node: " + node("arm64"), "claude: " + claude, "go make: "}},
		{"darwin", "arm64", missing, []string{"tmux gh node: brew install tmux gh node", "claude: " + claude, "go make: "}},
		// Node's arm64 build is there, but not the library it needs.
		{"linux", "arm64", []workers.Problem{{Kind: workers.ProblemNode, Need: "26.15.1", Broken: true}}, []string{"libatomic1: sudo apt install libatomic1"}},
		{"linux", "amd64", nil, nil},
	} {
		s := workers.Setup{Last: &workers.Readiness{Status: workers.NotReady, OS: c.os, Arch: c.arch, Problems: c.problems}, Accounts: needed()}
		var got []string
		for _, h := range s.Steps()[2].ByHand {
			got = append(got, strings.Join(h.Tools, " ")+": "+h.Command)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s/%s: %q, want %q", c.os, c.arch, got, c.want)
		}
		if s.Remote = true; s.Steps()[2].ByHand != nil {
			t.Error("a remote device was given commands")
		}
	}
}
