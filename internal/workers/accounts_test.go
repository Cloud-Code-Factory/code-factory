package workers_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// workSignedOut is a claude signed in on the default account and signed out on every named one.
const workSignedOut = `if [ -n "$CLAUDE_CONFIG_DIR" ]; then echo '{"loggedIn": false}'; else echo '` + signedIn + `'; fi`

// The accounts a worker needs, each with the repos that use it.
func needed() []workers.Account {
	return []workers.Account{{Name: "", Repos: []string{"o/a"}}, {Name: "work", Dir: "~/.claude-work", Repos: []string{"o/b", "o/c"}}}
}

func on(repo, account string, tools ...string) config.Repo {
	return config.Repo{Name: repo, Account: account, AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: tools}
}

// With one account usable and another signed out or not set up, the worker is ready: the other is a problem that names
// the repos it holds back, and only their jobs are held back. A cloud worker is judged the same way.
func TestAnAccountThatIsntReadyHoldsBackOnlyItsRepos(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(f *fakeSSH)
		kind workers.ProblemKind
		text string
		why  string
	}{
		"signed out": {func(f *fakeSSH) { f.tool("box", "claude", workSignedOut) }, workers.ProblemSignIn,
			"claude sign-in for the work account (~/.claude-work on box), which holds back o/b and o/c", "a claude sign-in for the work account"},
		"not set up": {func(f *fakeSSH) { f.file("box", "home/.claude-work/.claude.json", notOnboarded) }, workers.ProblemFirstRun,
			"claude setup not finished for the work account (~/.claude-work on box), which holds back o/b and o/c", "first-run setup isn't finished for the work account"},
	} {
		for _, cloud := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newFakeSSH(t)
				f.worker("box", "Linux", "x86_64", 4)
				c.set(f)
				ssh := f.ssh()
				ssh.Cloud = func(string) bool { return cloud }
				r := ssh.Check(context.Background(), "box", needed())
				if r.Status != workers.Ready || len(r.MachineMissing()) != 0 {
					t.Errorf("readiness %+v", r)
				}
				wantProblems(t, r, workers.Problem{Kind: c.kind, Account: "work", Repos: []string{"o/b", "o/c"}})
				if !slices.Equal(r.Warnings, []string{c.text}) {
					t.Errorf("warnings %q, want %q", r.Warnings, c.text)
				}
				if why := r.HoldsBack(on("o/a", ""), workers.StartsJob); why != "" {
					t.Errorf("o/a held back: %q", why)
				}
				for _, what := range []workers.Starting{workers.StartsJob, workers.StartsClaude} {
					if why := r.HoldsBack(on("o/b", "work"), what); !strings.Contains(why, c.why) {
						t.Errorf("o/b: why %q, want %q", why, c.why)
					}
				}
				if why := r.HoldsBack(on("o/b", "work"), workers.StartsShell); why != "" {
					t.Errorf("a shell needs no account: %q", why)
				}
			})
		}
	}
}

// With no usable account among those it needs, the worker isn't ready, yet nothing of the machine's own is missing.
func TestNoUsableAccountIsNotReady(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "claude", workSignedOut)
	f.file("box", "home/.claude.json", notOnboarded)
	r := f.ssh().Check(context.Background(), "box", needed())
	if r.Status != workers.NotReady || len(r.MachineMissing()) != 0 {
		t.Errorf("readiness %+v", r)
	}
	wantProblems(t, r,
		workers.Problem{Kind: workers.ProblemSignIn, Blocks: true, Account: "work", Repos: []string{"o/b", "o/c"}},
		workers.Problem{Kind: workers.ProblemFirstRun, Blocks: true, Repos: []string{"o/a"}})
}

// What the machine itself lacks stops every repo's jobs, whatever its accounts; an account that isn't usable is still
// said to hold back only its own.
func TestTheMachinesOwnProblemsStopEveryJob(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.remove("box", "tmux")
	f.tool("box", "gh", "exit 1")
	f.tool("box", "claude", workSignedOut)
	r := f.ssh().Check(context.Background(), "box", needed())
	if want := []string{"tmux", "gh sign-in"}; r.Status != workers.NotReady || !slices.Equal(r.MachineMissing(), want) {
		t.Errorf("status %s, machine missing %q, want %q", r.Status, r.MachineMissing(), want)
	}
	wantProblems(t, r,
		workers.Problem{Kind: workers.ProblemTool, Blocks: true, Tools: []string{"tmux"}},
		workers.Problem{Kind: workers.ProblemGitHubSignIn, Blocks: true},
		workers.Problem{Kind: workers.ProblemSignIn, Account: "work", Repos: []string{"o/b", "o/c"}})

	f = newFakeSSH(t)
	f.worker("mini", "Darwin", "arm64", 4)
	f.tool("mini", "security", "exit 1")
	f.tool("mini", "claude", workSignedOut)
	r = f.ssh().Check(context.Background(), "mini", needed())
	wantProblems(t, r, workers.Problem{Kind: workers.ProblemKeychain, Blocks: true})
	if r.Status != workers.NotReady || !slices.Equal(r.MachineMissing(), []string{"Keychain locked"}) {
		t.Errorf("a locked Keychain: %+v", r)
	}
}

// With no repo allowed on workers, a worker needs no account, and says so.
func TestNoRepoOnWorkersNeedsNoAccount(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "claude", `echo '{"loggedIn": false}'`)
	r := f.ssh().Check(context.Background(), "box", nil)
	if r.Status != workers.Ready || len(r.Accounts) != 0 || !slices.Equal(r.Notes, []string{workers.NoReposNote}) {
		t.Errorf("readiness %+v", r)
	}
}

// A repo's change of account, or taking to workers, shows in the last check at once with no ssh to the worker: an asleep
// Sprite, which nothing checks, says what it needs now. An account no check has looked at is neither fine nor a problem,
// and holds nothing back: the start's own check decides. One no longer needed is still known, for a job that runs on it.
func TestTheLastCheckFollowsTheReposWithoutWakingASprite(t *testing.T) {
	t.Parallel()
	busy := false
	f, m := sprite(t, &busy)
	f.tool("sprite", "claude", workSignedOut)
	accs := needed()
	m.Accounts = func() []workers.Account { return accs }
	m.Check(context.Background(), "sprite")
	before := len(f.connections())
	last := func(status workers.Status) workers.Readiness {
		t.Helper()
		r, _ := m.Last("sprite")
		if r.Status != workers.Asleep || r.LastStatus != status {
			t.Errorf("status %s, last %s, want asleep, %s", r.Status, r.LastStatus, status)
		}
		return r
	}
	signIn := workers.Problem{Kind: workers.ProblemSignIn, Account: "work", Repos: []string{"o/b", "o/c"}}
	wantProblems(t, last(workers.Ready), signIn)

	accs = needed()[1:] // o/a moved off workers: none usable
	r := last(workers.NotReady)
	signIn.Blocks = true
	wantProblems(t, r, signIn)
	if c, ok := r.Account(""); !ok || !c.SignedIn || len(r.Accounts) != 1 {
		t.Errorf("the account no longer needed: %+v %v, accounts %+v", c, ok, r.Accounts)
	}

	accs = []workers.Account{{Name: "", Repos: []string{"o/a"}}, {Name: "ci", Dir: "~/.claude-ci", Repos: []string{"o/b"}}}
	r = last(workers.Ready)
	wantProblems(t, r)
	if want := []workers.AccountCheck{{Name: "", Dir: "~/.claude", SignedIn: true}, {Name: "ci", Dir: "~/.claude-ci", Unchecked: true}}; !slices.Equal(r.Accounts, want) {
		t.Errorf("accounts %+v, want %+v", r.Accounts, want)
	}
	if why := r.HoldsBack(on("o/b", "ci"), workers.StartsJob); why != "" {
		t.Errorf("an account not looked at holds back: %q", why)
	}

	accs = nil
	if r := last(workers.Ready); !slices.Contains(r.Notes, workers.NoReposNote) {
		t.Errorf("notes %q", r.Notes)
	}
	if n := len(f.connections()); n != before {
		t.Errorf("%d connections to the asleep Sprite", n-before)
	}
}

// A check that no longer reads an account keeps what an earlier one found, until the worker is forgotten.
func TestAnAccountNoLongerNeededIsKeptAsLastFound(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	accs := needed()
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accs }}
	m.Check(context.Background(), "box")
	accs = accs[:1]
	m.Check(context.Background(), "box")
	r, _ := m.Last("box")
	if c, ok := r.Account("work"); !ok || !c.SignedIn || len(r.Accounts) != 1 {
		t.Errorf("work: %+v %v, accounts %+v", c, ok, r.Accounts)
	}
	m.Forget("box")
	m.Check(context.Background(), "box")
	r, _ = m.Last("box")
	if _, ok := r.Account("work"); ok {
		t.Error("work still known after the worker was forgotten")
	}
}

// An account no repo on workers uses any more is still read while a job there runs on it, so a login that changes on either
// side shows; one whose config folder changed is known only as last read.
func TestAnAccountAJobStillRunsOnIsRead(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "claude", `echo '{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "email": "me@acme.com", "orgId": "org-1", "orgName": "Acme"}'`)
	accs := needed()
	work := accs[1]
	work.Repos = nil
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accs },
		Running: func(string) []workers.Account { return []workers.Account{work} }}
	m.Check(context.Background(), "box")
	accs = accs[:1]
	m.Check(context.Background(), "box")
	if m.Stale("box") {
		t.Error("stale right after a check")
	}
	work.Local = workers.Identity{Email: "someone@else.com", OrgID: "org-9", OrgName: "Else"}
	if !m.Stale("box") {
		t.Error("not stale with another login on the Mac for the job's account")
	}
	m.Check(context.Background(), "box")
	r, _ := m.Last("box")
	if c, ok := r.Account("work"); !ok || !c.OtherLogin() || len(r.Accounts) != 1 || len(r.Problems) != 0 {
		t.Errorf("work: %+v %v, accounts %+v, problems %+v", c, ok, r.Accounts, r.Problems)
	}
	work.Dir, work.Local = "~/.claude-moved", workers.Identity{}
	m.Check(context.Background(), "box")
	r, _ = m.Last("box")
	if c, ok := r.Account("work"); !ok || c.Dir != "~/.claude-moved" {
		t.Errorf("work, moved: %+v %v", c, ok)
	}
}

// The accounts a worker needs are those of the repos that may run on workers, once each with those repos, with their
// config folders under the worker's home when they are under the Mac's.
func TestAccountsOf(t *testing.T) {
	t.Parallel()
	home, _ := os.UserHomeDir()
	cfg := &config.Config{
		Accounts: []config.Account{{Name: "work", ConfigDir: filepath.Join(home, ".claude-work")}, {Name: "ci", ConfigDir: "/srv/claude"}, {Name: "off", ConfigDir: "/u"}},
		Repos: []config.Repo{on("o/a", ""), on("o/b", "work"), on("o/c", "work"), on("o/d", "ci"),
			{Name: "o/e", Account: "off", NeverUseWorkers: true}, {Name: "o/f", Account: "work", NeverUseWorkers: true}}}
	want := []workers.Account{{Name: "", Repos: []string{"o/a"}}, {Name: "work", Dir: "~/.claude-work", Repos: []string{"o/b", "o/c"}},
		{Name: "ci", Dir: "/srv/claude", Repos: []string{"o/d"}}}
	if got := workers.AccountsOf(cfg); !reflect.DeepEqual(got, want) {
		t.Errorf("accounts %+v, want %+v", got, want)
	}
}
