package server_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// cloudWorkerServer is a server whose fake worker, cf-test, is a cloud worker of a fake Code Factory Cloud signed in
// here, with the Code Factory GitHub App on acme/widgets, and no gh sign-in on the worker: its jobs reach GitHub
// only through their grants.
func cloudWorkerServer(t *testing.T) (*testharness.Server, *testharness.Cloud) {
	t.Helper()
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.SignInAfter(0)
	fake.InstallApp("acme/widgets")
	s, _ := onWorker(t, testharness.Options{Workers: []testharness.Worker{}, Remote: fake.CloudConfig(), WorkerGhSignedOut: true})
	fake.ServeGitHub(s)
	if code, b := s.Post("/api/cloud/sign-in", ""); code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", code, b)
	}
	s.WaitFor("the sign-in", func() bool {
		var cs struct{ SignedIn bool }
		s.GetJSON("/api/cloud", &cs)
		return cs.SignedIn
	})
	if code, b := s.Post("/api/workers/cloud", `{"name":"cf-test","sessionsAtOnce":2}`); code != http.StatusOK {
		t.Fatalf("add cloud worker: %d %s", code, b)
	}
	s.WaitFor("the cloud worker to be ready, with no gh sign-in there", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	// Its check can be in a moment before Code Factory has marked it made.
	s.WaitFor("its setup to be finished", func() bool {
		code, _ := s.Post("/api/worker/finish", `{"alias":"cf-test"}`)
		return code == http.StatusOK
	})
	return s, fake
}

// shell has the job's session run script in its window, as Claude's Bash tool would, and returns what it printed
// and its exit status.
func shell(t *testing.T, s *testharness.Server, j workerJob, script string) string {
	t.Helper()
	n := strings.Count(s.ShellOutput(j.SessionID), "\n$ ")
	s.TypeIntoWorker(j.Name, "!sh "+script)
	var out string
	s.WaitFor("the session's command: "+script, func() bool {
		out = s.ShellOutput(j.SessionID)
		parts := strings.Split(out, "\n$ ")
		return len(parts) > n+1 && strings.Contains(parts[n+1], "\nexit ")
	})
	parts := strings.Split(out, "\n$ ")
	return parts[n+1]
}

// A job on a cloud worker reaches GitHub through its grant: its start gets a grant for the worker, the job and
// its repo, placed owner-only in the job's folder there; its clone, and gh and git in its window, use tokens the worker
// exchanges it for, with no gh sign-in on the worker. When the job ends, the grant is revoked and the folder is gone.
// Neither the grant nor a token is ever on a command line, in the log, or in what the console is sent.
func TestAJobOnACloudWorkerReachesGitHubThroughItsGrant(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	saysKind(t, s, "cf-test", "cloud")
	grants := fake.Grants()
	if len(grants) != 1 || grants[0] != (testharness.CloudGrant{Worker: "cf-test", Job: j.ID, Repo: "acme/widgets"}) {
		t.Fatalf("grants %+v", grants)
	}
	folder := filepath.Join(s.WorkerHome, ".code-factory", "grants", j.ID)
	for f, mode := range map[string]os.FileMode{folder: 0o700 | fs.ModeDir, filepath.Join(folder, "grant.json"): 0o600} {
		if fi, err := os.Stat(f); err != nil || fi.Mode() != mode {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}
	if len(fake.MintedTokens()) == 0 {
		t.Error("the clone used no token from the grant")
	}

	out := shell(t, s, j, "gh pr create --repo acme/widgets --head "+j.Branch+" --title Gears --body Built")
	if !strings.Contains(out, "https://github.com/acme/widgets/pull/") || !strings.HasSuffix(out, "exit 0\n") {
		t.Errorf("gh pr create in the job: %q", out)
	}
	if prs := s.Pulls("acme/widgets"); len(prs) != 1 || prs[0].Head != j.Branch {
		t.Errorf("pull requests %+v", prs)
	}
	out = shell(t, s, j, "printf 'protocol=https\\nhost=github.com\\npath=acme/widgets.git\\n\\n' | git credential fill")
	minted := fake.MintedTokens()
	if !strings.Contains(out, "password="+minted[len(minted)-1]+"\n") {
		t.Errorf("git's credential for github.com: %q", out)
	}
	if repo, ok := fake.GitHubToken(minted[len(minted)-1]); !ok || repo != "acme/widgets" {
		t.Errorf("git's token works for %q (%t)", repo, ok)
	}

	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("the grant revoked and its folder gone", func() bool {
		_, err := os.Stat(folder)
		g := fake.Grants()
		return os.IsNotExist(err) && len(g) == 1 && g[0].Revoked
	})
	for _, tok := range fake.MintedTokens() {
		if _, ok := fake.GitHubToken(tok); ok {
			t.Errorf("a token still works once the job ended")
		}
	}

	secrets := append(fake.GrantSecrets(), fake.MintedTokens()...)
	_, state := s.Do(s.Request("GET", "/api/state", nil))
	sshLog, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	var stateFiles strings.Builder
	_ = filepath.WalkDir(s.Dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			stateFiles.Write(b)
		}
		return nil
	})
	var envs strings.Builder
	for _, r := range s.ClaudeRuns() {
		for k, v := range r.Env {
			envs.WriteString(k + "=" + v + "\n")
		}
		envs.WriteString(strings.Join(r.Args, " "))
	}
	log := s.KillAndLog()
	for _, sec := range secrets {
		for where, text := range map[string]string{"the log": log, "a command line": string(sshLog), "the console's state": string(state),
			"code-factory's folder": stateFiles.String(), "the session's environment or arguments": envs.String()} {
			if strings.Contains(text, sec) {
				t.Errorf("a grant or token is in %s", where)
			}
		}
	}
	for _, c := range s.Calls() {
		if slices.ContainsFunc(c, func(a string) bool { return slices.Contains(secrets, a) }) {
			t.Errorf("a grant or token on gh's command line: %q", c)
		}
	}
}

// With its grant lapsed (or revoked, or the App uninstalled), a cloud worker's job gets no new token: gh there fails,
// saying why.
func TestGhFailsWithTheReasonOnceAJobsGrantLapses(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	fake.TokenLife(5 * time.Minute) // under the shim's 10 minutes: each gh exchanges the grant again
	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	if out := shell(t, s, j, "gh pr list --repo acme/widgets --json number"); !strings.HasSuffix(out, "exit 0\n") {
		t.Fatalf("gh before the grant lapsed: %q", out)
	}
	fake.LapseGrants()
	out := shell(t, s, j, "gh pr list --repo acme/widgets --json number")
	if strings.HasSuffix(out, "exit 0\n") || !strings.Contains(out, "revoked or has lapsed") {
		t.Errorf("gh with the grant lapsed: %q", out)
	}
	fake.UninstallApp()
	out = shell(t, s, j, "gh pr list --repo acme/widgets --json number")
	if strings.HasSuffix(out, "exit 0\n") || !strings.Contains(out, "lapsed") {
		t.Errorf("gh with the App uninstalled too: %q", out)
	}
}

// A job on a self-run worker gets no grant: it keeps the worker's own gh sign-in, even with this Mac signed in
// to Code Factory Cloud.
func TestAJobOnASelfRunWorkerGetsNoGrant(t *testing.T) {
	testharness.Parallel(t)
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.SignInAfter(0)
	fake.InstallApp("acme/widgets")
	s, _ := onWorker(t, testharness.Options{Remote: fake.CloudConfig()})
	if code, b := s.Post("/api/cloud/sign-in", ""); code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", code, b)
	}
	s.WaitFor("the sign-in", func() bool {
		var cs struct{ SignedIn bool }
		s.GetJSON("/api/cloud", &cs)
		return cs.SignedIn
	})
	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	if out := shell(t, s, j, "gh auth status"); !strings.Contains(out, "account worker") {
		t.Errorf("gh in the job: %q", out)
	}
	if g := fake.Grants(); len(g) != 0 {
		t.Errorf("grants %+v", g)
	}
	for _, r := range fake.Requests() {
		if strings.Contains(r.Path, "grant") {
			t.Errorf("asked Code Factory Cloud: %s %s", r.Method, r.Path)
		}
	}
	runs := s.ClaudeRuns()
	if _, ok := runs[len(runs)-1].Env["CODE_FACTORY_GRANT"]; ok {
		t.Error("the session has a grant")
	}
	if _, err := os.Stat(filepath.Join(s.WorkerHome, ".code-factory", "grants")); !os.IsNotExist(err) {
		t.Errorf("a grants folder on the worker: %v", err)
	}
}

// A blank terminal on a cloud worker reaches GitHub as a job there does: Shell and Claude each get a grant of
// their own, for the worker, the terminal (its id as the job) and its repo, placed before the clone or worktree needs
// it, and gh and git in its window use it. Closing it revokes the grant and removes its folder. Neither the grant nor
// a token is on a command line, in the log or in what the console is sent.
func TestATerminalOnACloudWorkerReachesGitHubThroughItsGrant(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	sh := openOn(t, s, `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	s.WaitFor("the shell to settle in the clone", func() bool { return workerPaneDir(t, s, sh.Name) == workerClone(s) })
	cl := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	s.WaitFor("claude to start on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	grants := fake.Grants()
	want := []testharness.CloudGrant{{Worker: "cf-test", Job: sh.ID, Repo: "acme/widgets"}, {Worker: "cf-test", Job: cl.ID, Repo: "acme/widgets"}}
	if !slices.Equal(grants, want) {
		t.Fatalf("grants %+v, want %+v", grants, want)
	}
	if len(fake.MintedTokens()) == 0 {
		t.Error("the clone used no token from the grant")
	}
	folder := func(id string) string { return filepath.Join(s.WorkerHome, ".code-factory", "grants", id) }
	for _, id := range []string{sh.ID, cl.ID} {
		if fi, err := os.Stat(filepath.Join(folder(id), "grant.json")); err != nil || fi.Mode() != 0o600 {
			t.Errorf("terminal %s's grant: %v %v", id, fi, err)
		}
	}
	run := s.ClaudeRuns()[0]
	if run.Env["CODE_FACTORY_GRANT"] != filepath.Join(folder(cl.ID), "grant.json") || !strings.HasPrefix(run.Env["PATH"], filepath.Join(folder(cl.ID), "bin")+":") {
		t.Errorf("claude's GitHub access: CODE_FACTORY_GRANT %q PATH %q", run.Env["CODE_FACTORY_GRANT"], run.Env["PATH"])
	}

	for _, bt := range []workerTerminal{sh, cl} {
		if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
			t.Fatalf("close %s: %d %s", bt.Kind, code, b)
		}
	}
	s.WaitFor("both grants revoked and their folders gone", func() bool {
		g := fake.Grants()
		for _, id := range []string{sh.ID, cl.ID} {
			if _, err := os.Stat(folder(id)); !os.IsNotExist(err) {
				return false
			}
		}
		return len(g) == 2 && g[0].Revoked && g[1].Revoked
	})

	secrets := append(fake.GrantSecrets(), fake.MintedTokens()...)
	_, state := s.Do(s.Request("GET", "/api/state", nil))
	sshLog, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	log := s.KillAndLog()
	for _, sec := range secrets {
		for where, text := range map[string]string{"the log": log, "a command line": string(sshLog), "the console's state": string(state)} {
			if strings.Contains(text, sec) {
				t.Errorf("a grant or token is in %s", where)
			}
		}
	}
}

// A terminal on a cloud worker for a repo without the Code Factory GitHub App can't reach GitHub, so it is refused,
// saying why, and nothing is left: no grant, no window.
func TestATerminalOnACloudWorkerWithoutTheAppIsRefused(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	fake.UninstallApp()
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "GitHub App") {
		t.Errorf("shell without the App: %d %s", code, b)
	}
	if g := fake.Grants(); len(g) != 0 {
		t.Errorf("grants %+v", g)
	}
	if len(workerTerminalsNow(t, s)) != 0 {
		t.Error("a terminal opened")
	}
}

// A job on a cloud worker that the restart check fails (its window went while code-factory was down) has its grant
// revoked and its folder there removed, as a job that ends any other way.
func TestTheRestartCheckEndsTheGrantOfAJobItFails(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	j := startOnWorker(t, s)
	folder := filepath.Join(s.WorkerHome, ".code-factory", "grants", j.ID)
	if _, err := os.Stat(folder); err != nil {
		t.Fatal(err)
	}
	win, _ := workerWindow(t, s, j.Name)
	s.Kill()
	if err := s.WorkerTmux.KillWindow(context.Background(), win); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if got := workerJobNow(t, s, j.ID); got.Status != "failed" {
		t.Fatalf("the job after the restart: %+v", got)
	}
	s.WaitFor("the grant revoked and its folder gone", func() bool {
		_, err := os.Stat(folder)
		g := fake.Grants()
		return os.IsNotExist(err) && len(g) == 1 && g[0].Revoked
	})
}

// A cloud worker isn't removed while a job starts there. One taken out of the config by hand then takes the job's grant with
// it: no job is left that would end the grant, and the worker is still there at Code Factory Cloud.
func TestTheGrantOfAStartWhoseWorkerWasRemovedIsRevoked(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	over := make(chan int, 1)
	go func() {
		code, _ := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`)
		over <- code
	}()
	s.WaitFor("the start to have its grant", func() bool { return len(fake.Grants()) == 1 })
	s.SetGhDelay(3 * time.Second) // its claim then takes longer than the server takes to read the config again
	if code, b := s.Post("/api/worker/remove", `{"alias":"cf-test"}`); code != http.StatusConflict {
		t.Fatalf("remove while it starts: %d %s", code, b)
	}
	b, err := os.ReadFile(s.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["workers"] = []any{}
	if b, err = json.Marshal(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.ConfigPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := <-over; code != http.StatusConflict {
		t.Fatalf("the start: %d", code)
	}
	if g := fake.Grants(); len(g) != 1 || !g[0].Revoked {
		t.Errorf("grants %+v", g)
	}
}
