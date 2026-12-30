package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// accountsView is what Settings › Workers reads of a worker's accounts.
type accountsView struct {
	Status, LastStatus string
	Notes              []string
	Problems           []struct {
		Kind, Account string
		Blocks        bool
		Repos         []string
	}
	Accounts []struct {
		Name                string
		SignedIn, Unchecked bool
	}
}

// names are the accounts' names, joined; the default one is "default".
func (v accountsView) names() string {
	var out []string
	for _, a := range v.Accounts {
		out = append(out, map[bool]string{true: "default", false: a.Name}[a.Name == ""])
	}
	return strings.Join(out, " ")
}

func workerAccountsNow(t *testing.T, s *testharness.Server) accountsView {
	t.Helper()
	var v struct {
		Workers []struct{ Readiness *accountsView }
	}
	s.GetJSON("/api/workers", &v)
	if len(v.Workers) != 1 || v.Workers[0].Readiness == nil {
		return accountsView{}
	}
	return *v.Workers[0].Readiness
}

// twoAccounts is a worker where the default account (acme/widgets) is ready and the work account (acme/gadgets) hasn't
// finished its first-run setup; the ci account's repo, acme/private, may not run on workers.
func twoAccounts(t *testing.T, o testharness.Options) *testharness.Server {
	t.Helper()
	work, ci := t.TempDir(), t.TempDir()
	for _, dir := range []string{work, ci} {
		if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"numStartups": 1}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o.Accounts = []testharness.Account{{Name: "work", ConfigDir: work}, {Name: "ci", ConfigDir: ci}}
	o.Repos = []testharness.Repo{
		{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
		{Name: "acme/gadgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, Account: "work"},
		{Name: "acme/private", Folder: testharness.GitRepo(t), Account: "ci"},
	}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": specs(3), "acme/gadgets": specs(7)}
	o.FakeWorker, o.Me = true, "worker"
	o.Workers = []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 4}}
	o.Clones = map[string]string{"acme/widgets": testharness.GitRepo(t), "acme/gadgets": testharness.GitRepo(t)}
	return testharness.Start(t, o)
}

// An account that isn't ready on a worker holds back only its own repos: placement, a start by hand, a Claude terminal
// and the CLI all say so, naming the account, and the other account's jobs run there. A repo that may not run on workers
// asks nothing of it.
func TestAnAccountThatIsntReadyHoldsBackOnlyItsReposOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	workerChecked(t, s)
	r := workerAccountsNow(t, s)
	if r.Status != "ready" || r.names() != "default work" {
		t.Errorf("readiness %+v, want ready with the default and work accounts", r)
	}
	if len(r.Problems) != 1 || r.Problems[0].Kind != "first-run" || r.Problems[0].Blocks || r.Problems[0].Account != "work" ||
		!slices.Equal(r.Problems[0].Repos, []string{"acme/gadgets"}) {
		t.Errorf("problems %+v", r.Problems)
	}

	for _, repo := range placementNow(t, s).Repos {
		m := repo.Machines[1]
		switch repo.Name {
		case "acme/widgets":
			if !m.Pick || m.Why != "" {
				t.Errorf("acme/widgets on the worker: %+v", m)
			}
		case "acme/gadgets":
			if m.Pick || !strings.Contains(m.Why, "the work account") {
				t.Errorf("acme/gadgets on the worker: %+v", m)
			}
		}
	}
	refused := func(what string, code int, b []byte) {
		t.Helper()
		if code != http.StatusConflict || !strings.Contains(string(b), "isn't ready for acme/gadgets") || !strings.Contains(string(b), "the work account") {
			t.Errorf("%s: %d %s", what, code, b)
		}
	}
	code, b := s.Post("/api/start", `{"repo":"acme/gadgets","number":7,"worker":"cf-test"}`)
	refused("start by hand", code, b)
	code, b = s.Post("/api/terminal", `{"repo":"acme/gadgets","kind":"claude","worker":"cf-test"}`)
	refused("a Claude terminal", code, b)
	openOn(t, s, `{"repo":"acme/gadgets","kind":"shell","worker":"cf-test"}`)
	if j := startOnWorker(t, s); j.Worker != "cf-test" {
		t.Errorf("acme/widgets's job: %+v", j)
	}

	code, out := s.Workers("test", "cf-test")
	if code != 0 || !strings.Contains(out, "cf-test: Ready") || strings.Count(out, "which holds back acme/gadgets") != 1 || !strings.Contains(out, "finish it there with: ssh -t cf-test") {
		t.Errorf("workers test: %d\n%s", code, out)
	}
	if code, out := s.Workers("list"); code != 0 || !strings.Contains(out, "Ready (") || !strings.Contains(out, "which holds back acme/gadgets") || strings.Contains(out, "the ci account") {
		t.Errorf("workers list: %d\n%s", code, out)
	}
}

// What a worker needs follows the repos' settings with no restart: a repo's other account, one allowed on workers, and
// none allowed, which it says.
func TestWhatAWorkerNeedsFollowsTheReposSettings(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{})
	workerChecked(t, s)
	edit := func(body string) {
		t.Helper()
		if code, b := s.Post("/api/repo", body); code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, code, b)
		}
	}
	edit(`{"name":"acme/gadgets","account":""}`)
	if r := workerAccountsNow(t, s); r.names() != "default" || len(r.Problems) != 0 {
		t.Errorf("with every repo on the default account: %+v", r)
	}
	edit(`{"name":"acme/private","autoRunsOn":["my-workers","mac"],"neverUseWorkers":false}`)
	s.WaitFor("the worker to be checked for the ci account", func() bool {
		r := workerAccountsNow(t, s)
		return r.names() == "default ci" && len(r.Problems) == 1 && r.Problems[0].Account == "ci" &&
			slices.Equal(r.Problems[0].Repos, []string{"acme/private"})
	})
	for _, repo := range []string{"widgets", "gadgets", "private"} {
		edit(`{"name":"acme/` + repo + `","autoRunsOn":["mac"],"neverUseWorkers":true}`)
	}
	r := workerAccountsNow(t, s)
	if r.Status != "ready" || len(r.Accounts) != 0 || len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "No repo may run on workers") {
		t.Errorf("with no repo on workers: %+v", r)
	}
	if code, out := s.Workers("list"); code != 0 || !strings.Contains(out, "no repo may run on workers") {
		t.Errorf("workers list: %d\n%s", code, out)
	}
}

// A repo allowed on workers shows the account it needs on an asleep Fly Sprite, as not checked yet, and doesn't wake it.
func TestARepoAllowedOnWorkersWakesNoSprite(t *testing.T) {
	testharness.Parallel(t)
	s := twoAccounts(t, testharness.Options{WorkerHostname: "cf-test.sprites.dev"})
	if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("check: %d %s", code, b)
	}
	before := len(sshLog(s))
	if code, b := s.Post("/api/repo", `{"name":"acme/private","autoRunsOn":["my-workers","mac"],"neverUseWorkers":false}`); code != http.StatusOK {
		t.Fatalf("allowing it: %d %s", code, b)
	}
	r := workerAccountsNow(t, s)
	if r.Status != "asleep" || r.names() != "default work ci" || !r.Accounts[2].Unchecked {
		t.Errorf("readiness %+v", r)
	}
	quiet(t, s)
	if got := connections(sshLog(s)[before:]); len(got) != 0 {
		t.Errorf("connections to the asleep Sprite: %q", got)
	}
}
