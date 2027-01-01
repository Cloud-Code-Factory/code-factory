package workers_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// ghAnswering is a gh signed in as octocat that answers the push check's query with answer, exiting as given, and keeps
// what it was called with.
func ghAnswering(answer, exit string) string {
	return `echo "$*" >> "$HOME/gh-calls"
[ "$1 $2" = "api user" ] && { echo octocat; exit 0; }
[ "$1 $2" = "api graphql" ] && { printf '%s\n' '` + answer + `'; exit ` + exit + `; }
exit 0`
}

// A repo the GitHub sign-in can't push to is a problem that names it, and holds back that repo's jobs alone: not its
// terminals, nor another repo's jobs. When GitHub doesn't say, nothing is held back.
func TestARepoTheSignInCantPushToHoldsBackOnlyItsJobs(t *testing.T) {
	t.Parallel()
	const notFound = `"errors":[{"type":"NOT_FOUND","path":["r1"],"message":"Could not resolve to a Repository"}]`
	for name, c := range map[string]struct {
		answer, exit string
		held         []string // of o/a, o/b and o/c
	}{
		"it can push to all": {`{"data":{"r0":{"viewerPermission":"ADMIN"},"r1":{"viewerPermission":"MAINTAIN"},"r2":{"viewerPermission":"WRITE"}}}`, "0", nil},
		"it only reads one":  {`{"data":{"r0":{"viewerPermission":"WRITE"},"r1":{"viewerPermission":"READ"},"r2":{"viewerPermission":"WRITE"}}}`, "0", []string{"o/b"}},
		"it triages one, and can't see another": {`{"data":{"r0":{"viewerPermission":"TRIAGE"},"r1":null,"r2":{"viewerPermission":"WRITE"}},` + notFound + `}`, "1",
			[]string{"o/a", "o/b"}},
		"printed on several lines": {"{\n  \"data\": {\n    \"r2\": {\n      \"viewerPermission\": \"READ\"\n    }\n  }\n}", "0", []string{"o/c"}},
		"an organization's policy": {`{"data":{"r0":{"viewerPermission":"WRITE"},"r1":null},"errors":[{"type":"FORBIDDEN","path":["r1"],"message":"Resource protected by organization SAML enforcement."}]}`, "1", nil},
		"no permission named":      {`{"data":{"r0":{"viewerPermission":null},"r1":{"viewerPermission":""}}}`, "0", nil},
		"the query failed":         {`{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`, "1", nil},
		"GitHub is down":           {`<html>502 Bad Gateway</html>`, "1", nil},
		"no answer":                {``, "1", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeSSH(t)
			f.worker("box", "Linux", "x86_64", 4)
			f.tool("box", "gh", ghAnswering(c.answer, c.exit))
			r := f.ssh().Check(context.Background(), "box", needed())
			if r.Status != workers.Ready || len(r.MachineMissing()) != 0 {
				t.Errorf("readiness %+v, want ready", r)
			}
			var want []workers.Problem
			if len(c.held) > 0 {
				want = []workers.Problem{{Kind: workers.ProblemGitHubPush, Repos: c.held}}
			}
			wantProblems(t, r, want...)
			for repo, account := range map[string]string{"o/a": "", "o/b": "work", "o/c": "work"} {
				why := r.HoldsBack(on(repo, account), workers.StartsJob)
				if held := slices.Contains(c.held, repo); held != strings.Contains(why, "can't push to this repo") || !held && why != "" {
					t.Errorf("%s: why %q, held back %v", repo, why, held)
				}
				for _, what := range []workers.Starting{workers.StartsClaude, workers.StartsShell} {
					if why := r.HoldsBack(on(repo, account), what); why != "" {
						t.Errorf("a terminal of %s: %q", repo, why)
					}
				}
			}
		})
	}
}

// GitHub is asked once for all the repos, and not at all by a cloud worker or a gh that isn't signed in. A name that
// can't be a repo's is never sent.
func TestGitHubIsAskedOnceForEveryRepo(t *testing.T) {
	t.Parallel()
	calls := func(gh string, cloud bool, repos ...string) string {
		t.Helper()
		f := newFakeSSH(t)
		f.worker("box", "Linux", "x86_64", 4)
		f.tool("box", "gh", gh)
		s := f.ssh()
		s.Cloud = func(string) bool { return cloud }
		s.Check(context.Background(), "box", []workers.Account{{Repos: repos}})
		b, _ := os.ReadFile(filepath.Join(f.dir, "box", "home", "gh-calls"))
		return string(b)
	}
	in := ghAnswering(`{}`, "0")
	got := calls(in, false, "o/b", "o/a", `o/x"}`)
	if want := `api graphql --hostname github.com -f query={ r0:repository(owner:"o",name:"a"){viewerPermission} r1:repository(owner:"o",name:"b"){viewerPermission} }`; strings.Count(got, "graphql") != 1 || !strings.Contains(got, want) {
		t.Errorf("gh ran as\n%s\nwant once\n%s", got, want)
	}
	if got := calls(in, true, "o/a"); strings.Contains(got, "graphql") {
		t.Errorf("a cloud worker asked: %s", got)
	}
	if got := calls(in, false); strings.Contains(got, "graphql") {
		t.Errorf("asked with no repo on workers: %s", got)
	}
	if got := calls(`echo "$*" >> "$HOME/gh-calls"; exit 1`, false, "o/a"); strings.Contains(got, "graphql") {
		t.Errorf("asked while signed out: %s", got)
	}
}

// A repo allowed on workers since the last check makes it stale, as GitHub wasn't asked about it; one taken off doesn't,
// and its problem goes at once.
func TestARepoNewOnWorkersIsAskedAbout(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "gh", ghAnswering(`{"data":{"r0":{"viewerPermission":"READ"}}}`, "0"))
	repos := []string{"o/a"}
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return []workers.Account{{Repos: repos}} }}
	m.Check(context.Background(), "box")
	last := func() workers.Readiness { r, _ := m.Last("box"); return r }
	wantProblems(t, last(), workers.Problem{Kind: workers.ProblemGitHubPush, Repos: []string{"o/a"}})
	if m.Stale("box") {
		t.Error("stale right after its check")
	}
	repos = []string{"o/a", "o/b"}
	if !m.Stale("box") {
		t.Error("not stale with a repo it wasn't checked for")
	}
	wantProblems(t, last(), workers.Problem{Kind: workers.ProblemGitHubPush, Repos: []string{"o/a"}})
	repos = nil
	if m.Stale("box") {
		t.Error("stale with a repo fewer")
	}
	wantProblems(t, last())
	m.SSH.Cloud = func(string) bool { return true }
	repos = []string{"o/c"}
	if m.Stale("box") {
		t.Error("a cloud worker is stale for a repo it is never checked for")
	}
}

// tokenLogin runs the token's sign-in script with gh as given and token on its input, which stays open, in home. It
// returns whether it signed in, and what it printed.
func tokenLogin(t *testing.T, home, gh, token string) (bool, string) {
	t.Helper()
	bin := t.TempDir()
	for name, body := range map[string]string{"gh": "#!/bin/sh\necho \"$*\" >> \"$HOME/calls\"\n" + gh, "git": "#!/bin/sh\nexit 0\n"} {
		if err := writeScript(filepath.Join(bin, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", workers.GitHubTokenScript())
	cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH")}
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Write([]byte(token + "\n")); err != nil {
		t.Fatal(err)
	}
	return cmd.Wait() == nil, out.String()
}

// A pasted token reaches gh on its input alone, and git is then set to use gh.
func TestGitHubTokenScriptGivesGhTheTokenOnItsInput(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	ok, out := tokenLogin(t, home, `[ "$2" = login ] && { cat > "$HOME/got"; env > "$HOME/env"; }; exit 0`, "made-up-token")
	if !ok {
		t.Fatalf("it failed: %s", out)
	}
	read := func(name string) string { b, _ := os.ReadFile(filepath.Join(home, name)); return string(b) }
	if got := read("got"); got != "made-up-token\n" {
		t.Errorf("gh read %q", got)
	}
	if want := "auth login --hostname github.com --with-token\nconfig set --host github.com git_protocol https\nauth setup-git --hostname github.com\n"; read("calls") != want {
		t.Errorf("gh ran as\n%s\nwant\n%s", read("calls"), want)
	}
	if strings.Contains(read("env")+out, "made-up-token") {
		t.Error("the token is in gh's environment or the output")
	}
}

// A refused token leaves the sign-in there as it was, even by a gh that writes a token down before it asks GitHub.
func TestARefusedTokenLeavesTheEarlierSignIn(t *testing.T) {
	t.Parallel()
	refuse := `[ "$2" = login ] || exit 0
IFS= read -r t; mkdir -p "$HOME/.config/gh"; %s; echo "error validating token: HTTP 401: Bad credentials" >&2; exit 1`
	hosts := func(home string) string {
		b, err := os.ReadFile(filepath.Join(home, ".config", "gh", "hosts.yml"))
		if err != nil {
			return "none"
		}
		return string(b)
	}
	const earlier = "github.com:\n    user: octocat\n    oauth_token: earlier\n"
	for name, c := range map[string]struct{ before, writes, want string }{
		"written first, over another": {earlier, `printf '%s\n' "$t" > "$HOME/.config/gh/hosts.yml"`, earlier},
		"written first, over none":    {"", `printf '%s\n' "$t" > "$HOME/.config/gh/hosts.yml"`, "none"},
		"not written":                 {earlier, ":", earlier},
		// A sign-in gh renewed meanwhile is newer than the copy: it stays.
		"renewed meanwhile": {earlier, `echo renewed > "$HOME/.config/gh/hosts.yml"`, "renewed\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			if c.before != "" {
				if err := os.MkdirAll(filepath.Join(home, ".config", "gh"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(home, ".config", "gh", "hosts.yml"), []byte(c.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ok, out := tokenLogin(t, home, strings.Replace(refuse, "%s", c.writes, 1), "made-up-token")
			if ok || !strings.Contains(out, "Bad credentials") {
				t.Errorf("signed in %v: %s", ok, out)
			}
			if got := hosts(home); got != c.want {
				t.Errorf("hosts.yml is now %q, want %q", got, c.want)
			}
			if b, _ := os.ReadFile(filepath.Join(home, "calls")); strings.Contains(string(b), "setup-git") {
				t.Error("git was set up all the same")
			}
		})
	}
}

// A remote device sees which repos are held back, and no login.
func TestARemoteDeviceSeesThePushProblem(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "gh", ghAnswering(`{"data":{"r0":{"viewerPermission":"READ"}}}`, "0"))
	r := f.ssh().Check(context.Background(), "box", needed()).ForRemote("box")
	b, _ := json.Marshal(r)
	if len(r.Problems) != 1 || !slices.Equal(r.Problems[0].Repos, []string{"o/a"}) || strings.Contains(string(b), "octocat") {
		t.Errorf("a remote device sees %s", b)
	}
}

// A GitHub that never answers is given up on: the check goes on, and nothing is held back.
func TestAGitHubThatDoesntAnswerHoldsNothingBack(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "gh", `[ "$1 $2" = "api user" ] && { echo octocat; exit 0; }
[ "$1 $2" = "api graphql" ] && exec /bin/sleep 60
exit 0`)
	f.tool("box", "sleep", "exec /bin/sleep 1") // the wait, made short
	start := time.Now()
	r := f.ssh().Check(context.Background(), "box", needed())
	if r.Status != workers.Ready || len(r.Accounts) != 2 {
		t.Errorf("readiness %+v, want ready", r)
	}
	wantProblems(t, r)
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the check took %s", took)
	}
}
