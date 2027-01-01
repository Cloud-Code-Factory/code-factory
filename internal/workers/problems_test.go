package workers_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// texts are the problems' texts, those that stop jobs or those that don't.
func texts(r workers.Readiness, blocks bool) []string {
	var out []string
	for _, p := range r.Problems {
		if p.Blocks == blocks {
			out = append(out, p.Text)
		}
	}
	return out
}

// sameAsCLI fails unless each missing item and each warning the CLI prints is one problem, and no other.
func sameAsCLI(t *testing.T, r workers.Readiness) {
	t.Helper()
	if got := texts(r, true); !slices.Equal(got, r.Missing) {
		t.Errorf("problems that stop jobs %q, missing %q", got, r.Missing)
	}
	if got := texts(r, false); !slices.Equal(got, r.Warnings) {
		t.Errorf("problems that don't %q, warnings %q", got, r.Warnings)
	}
}

// parts are the problems without their texts, to compare with what is expected.
func parts(r workers.Readiness) []workers.Problem {
	out := slices.Clone(r.Problems)
	for i := range out {
		out[i].Text = ""
	}
	return out
}

func wantProblems(t *testing.T, r workers.Readiness, want ...workers.Problem) {
	t.Helper()
	sameAsCLI(t, r)
	if got := parts(r); !(len(got) == 0 && len(want) == 0) && !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("problems\n%s\nwant\n%s", g, w)
	}
}

// Each thing wrong on a worker is one problem, as a kind and its parts, beside the text the CLI prints; those that stop
// jobs come first.
func TestEachProblemIsAKindAndItsParts(t *testing.T) {
	t.Parallel()
	need := plugin.NodeMinimum()
	for name, c := range map[string]struct {
		set  func(f *fakeSSH)
		want []workers.Problem
	}{
		"nothing": {func(*fakeSSH) {}, nil},
		"tools": {func(f *fakeSSH) { f.remove("box", "tmux"); f.remove("box", "claude"); f.remove("box", "node") }, []workers.Problem{
			{Kind: workers.ProblemTool, Blocks: true, Tools: []string{"tmux"}},
			{Kind: workers.ProblemNode, Blocks: true, Need: need},
			{Kind: workers.ProblemTool, Blocks: true, Tools: []string{"claude"}},
		}},
		"an old node": {func(f *fakeSSH) { f.tool("box", "node", "echo v20.11.1") }, []workers.Problem{
			{Kind: workers.ProblemNode, Blocks: true, Need: need, Found: "v20.11.1"}}},
		"a node that doesn't run": {func(f *fakeSSH) { f.tool("box", "node", "exit 1") }, []workers.Problem{
			{Kind: workers.ProblemNode, Blocks: true, Need: need, Broken: true}}},
		"gh signed out": {func(f *fakeSSH) { f.tool("box", "gh", "exit 1") }, []workers.Problem{
			{Kind: workers.ProblemGitHubSignIn, Blocks: true}}},
		"another OS and CPU": {func(f *fakeSSH) { f.worker("box", "FreeBSD", "riscv64", 4) }, []workers.Problem{
			{Kind: workers.ProblemOS, Blocks: true, Found: "FreeBSD"},
			{Kind: workers.ProblemCPU, Blocks: true, Found: "riscv64"}}},
		"an account signed out, the other not set up": {func(f *fakeSSH) {
			f.tool("box", "claude", `if [ -n "$CLAUDE_CONFIG_DIR" ]; then echo '{"loggedIn": false}'; else echo '`+signedIn+`'; fi`)
			f.file("box", "home/.claude.json", notOnboarded)
		}, []workers.Problem{
			{Kind: workers.ProblemSignIn, Blocks: true, Account: "work"},
			{Kind: workers.ProblemFirstRun, Blocks: true}}},
		"a locked Keychain, once for every account": {func(f *fakeSSH) {
			f.worker("box", "Darwin", "arm64", 4)
			f.tool("box", "security", "exit 1")
			f.tool("box", "claude", `echo '{"loggedIn": false}'`)
		}, []workers.Problem{{Kind: workers.ProblemKeychain, Blocks: true}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeSSH(t)
			f.worker("box", "Linux", "x86_64", 4)
			c.set(f)
			wantProblems(t, f.ssh().Check(context.Background(), "box", accounts), c.want...)
		})
	}
}

// A repo's missing tools are one problem that doesn't stop the worker's other jobs, after those that do.
func TestARepoToolIsAProblemThatNamesTheRepo(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "gh", "exit 1")
	r := f.ssh().Check(context.Background(), "box", accounts, workers.RepoTools{Repo: "acme/api", Tools: []string{"go", "make"}})
	wantProblems(t, r,
		workers.Problem{Kind: workers.ProblemGitHubSignIn, Blocks: true},
		workers.Problem{Kind: workers.ProblemRepoTools, Repos: []string{"acme/api"}, Tools: []string{"go", "make"}})
}

// Two logins are compared by email and organization, and the problem has only the part that differs.
func TestAnotherLoginHasOnlyThePartThatDiffers(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		there       string // claude auth status's email, orgId and orgName on the worker
		mac         workers.Identity
		login, here workers.Login
	}{
		"the same email in two organizations": {`"email": "a@x.com", "orgId": "o1", "orgName": "Acme"`,
			workers.Identity{Email: "A@x.com", OrgID: "o2", OrgName: "Globex"},
			workers.Login{Organization: "Acme"}, workers.Login{Organization: "Globex"}},
		"two emails in one organization": {`"email": "a@x.com", "orgId": "o1", "orgName": "Acme"`,
			workers.Identity{Email: "b@x.com", OrgID: "o1", OrgName: "Acme"},
			workers.Login{Email: "a@x.com"}, workers.Login{Email: "b@x.com"}},
		"both": {`"email": "a@x.com", "orgId": "o1", "orgName": "Acme"`,
			workers.Identity{Email: "b@y.com", OrgID: "o2", OrgName: "Globex"},
			workers.Login{Email: "a@x.com", Organization: "Acme"}, workers.Login{Email: "b@y.com", Organization: "Globex"}},
		"two organizations of one name": {`"email": "a@x.com", "orgId": "o1", "orgName": "Acme"`,
			workers.Identity{Email: "a@x.com", OrgID: "o2", OrgName: "Acme"},
			workers.Login{Organization: "Acme (o1)"}, workers.Login{Organization: "Acme (o2)"}},
		"two organizations, one without a name": {`"email": "a@x.com", "orgId": "o1"`,
			workers.Identity{Email: "a@x.com", OrgID: "o2", OrgName: "Globex"},
			workers.Login{Organization: "o1"}, workers.Login{Organization: "Globex (o2)"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeSSH(t)
			f.worker("box", "Linux", "x86_64", 4)
			f.tool("box", "claude", `echo '{"loggedIn": true, "authMethod": "claude.ai", `+c.there+`}'`)
			r := f.ssh().Check(context.Background(), "box", []workers.Account{{Name: "work", Dir: "~/.claude-work", Local: c.mac}})
			wantProblems(t, r, workers.Problem{Kind: workers.ProblemOtherLogin, Account: "work", Login: &c.login, MacLogin: &c.here})
			if r.Status != workers.Ready {
				t.Errorf("status %s, want ready", r.Status)
			}
		})
	}
}

// Outdated encryption is a problem that stops no jobs, added to the last check's, and gone with it once the worker
// can't be reached.
func TestOutdatedEncryptionIsAProblem(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	f.file("mini", "kex", "debug1: kex: algorithm: diffie-hellman-group14-sha256\ndebug1: kex: host key algorithm: ssh-ed25519\n")
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Reach: &workers.Reach{}}
	m.Test(context.Background(), "mini")
	r, _ := m.Last("mini")
	wantProblems(t, r, workers.Problem{Kind: workers.ProblemEncryption, Outdated: []string{"key exchange (diffie-hellman-group14-sha256)"}})
	m.Reach.Note("mini", workers.UnreachableError{Msg: "gone"})
	if r, _ := m.Last("mini"); r.Status != workers.Unreachable || len(r.Problems) != 0 {
		t.Errorf("unreachable: %+v", r)
	}
}

// Reads of what a worker's jobs do that keep failing are a problem that stops no jobs: not a passing failure, gone with
// the next read that works or once nothing there is read, and its error is the Mac's console's alone.
func TestReadsThatKeepFailingAreAProblem(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Reach: &workers.Reach{}}
	m.Test(context.Background(), "mini")
	fail := func(n int) {
		for range n {
			m.Reach.NoteRead("mini", errors.New("invalid_command"))
		}
	}
	last := func() workers.Readiness { r, _ := m.Last("mini"); return r }
	want := workers.Problem{Kind: workers.ProblemReads, Error: "invalid_command"}
	fail(4)
	wantProblems(t, last())
	fail(1)
	wantProblems(t, last(), want)
	if r := last(); r.Status != workers.Ready {
		t.Errorf("status %s, want ready", r.Status)
	}
	wantProblems(t, m.Check(context.Background(), "mini"), want)
	wantProblems(t, last().ForRemote("mini"), workers.Problem{Kind: workers.ProblemReads})
	m.Reach.NoteRead("mini", nil)
	wantProblems(t, last())
	fail(5)
	m.Reach.KeepReads([]string{"mini"})
	wantProblems(t, last(), want)
	m.Reach.KeepReads(nil)
	wantProblems(t, last())
	fail(5)
	m.Reach.Note("mini", workers.UnreachableError{Msg: "gone"})
	if r := last(); r.Status != workers.Unreachable || len(r.Problems) != 0 {
		t.Errorf("unreachable: %+v", r)
	}
	m.Reach.Note("mini", nil)
	fail(4)
	wantProblems(t, last()) // those before the outage don't count
	m.Reach.NoteRead("mini", errors.New(strings.Repeat("é", 5000)))
	if ps := last().Problems; len(ps) != 1 || len(ps[0].Error) > 310 || !strings.HasSuffix(ps[0].Error, "é…") {
		t.Errorf("a long error: %+v", ps)
	}
}

// A remote device gets each problem, but no login and no command.
func TestForRemoteKeepsProblemsWithoutLoginsOrCommands(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.file("box", "home/.claude-work/.claude.json", notOnboarded)
	f.tool("box", "claude", `if [ -n "$CLAUDE_CONFIG_DIR" ]; then echo '{"loggedIn": true, "authMethod": "claude.ai", "email": "a@x.com", "orgName": "Acme"}'; else echo '{"loggedIn": false}'; fi`)
	accs := slices.Clone(accounts)
	accs[1].Local = workers.Identity{Email: "b@y.com", OrgName: "Globex"}
	r := f.ssh().Check(context.Background(), "box", accs)
	before, _ := json.Marshal(r)
	remote := r.ForRemote("box")
	wantProblems(t, remote,
		workers.Problem{Kind: workers.ProblemSignIn, Blocks: true},
		workers.Problem{Kind: workers.ProblemFirstRun, Blocks: true, Account: "work"},
		workers.Problem{Kind: workers.ProblemOtherLogin, Account: "work"})
	body, _ := json.Marshal(remote)
	for _, s := range []string{"a@x.com", "b@y.com", "Acme", "Globex", "ssh -t"} {
		if !strings.Contains(string(before), s) {
			t.Errorf("the Mac's readiness lacks %s", s)
		}
		if strings.Contains(string(body), s) {
			t.Errorf("a remote device saw %s: %s", s, body)
		}
	}
	if after, _ := json.Marshal(r); string(after) != string(before) {
		t.Errorf("ForRemote changed the readiness it was given: %s", after)
	}
}
