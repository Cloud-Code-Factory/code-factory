package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The Code Factory GitHub App: a repo runs on cloud workers only where the App is installed. Without it, its
// jobs stay off the cloud worker but still go to self-run workers and the Mac, and its worker setting carries the
// note's install link; Settings' Cloud tab shows the App's state and the same link.

// appRig is a console signed in to a fake Code Factory Cloud, with a repo that may run on workers, a cloud worker
// (forge) and a self-run one (mini), both ready.
func appRig(t *testing.T) (*cloudWorkersRig, *testharness.Cloud) {
	t.Helper()
	rig := startCloudWorkers(t, cloudWithWorkers)
	cfgJSON := `{"repos": [{"name": "acme/widgets", "folder": "` + t.TempDir() + `", "sessionsAtOnce": 3, "autoRunsOn":["cloud-workers","my-workers","mac"]}],
		"workers": [{"alias": "forge", "sessionsAtOnce": 4, "cloud": {"id": "cw_1", "host": "sprites.dev", "user": "forge--default--cfc-alice"}},
			{"alias": "mini", "sessionsAtOnce": 1}],
		"remote": ` + string(rig.fake.CloudConfig()) + `}`
	if err := os.WriteFile(rig.path, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	store, err := cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.local)})
	h.CloudDir = rig.dir
	ready := func(string) (workers.Readiness, bool) { return workers.Readiness{Status: workers.Ready}, true }
	h.Sched = &scheduler.Scheduler{Cfg: cfg, Store: store, Placement: &placement.Checker{Cfg: cfg, Store: store, Readiness: ready, GitHubApp: h.GitHubAppWhy}}
	rig.h, rig.store = h, store
	rig.signIn(t)
	return rig, rig.fake
}

type appRepoView struct {
	Name       string              `json:"name"`
	Machines   []scheduler.Machine `json:"machines"`
	AppMissing *server.AppMissing  `json:"appMissing"`
}

func (rig *cloudWorkersRig) appRepo(t *testing.T) appRepoView {
	t.Helper()
	var st struct {
		Repos []appRepoView `json:"repos"`
	}
	if err := json.NewDecoder(rig.do("GET", "/api/state", "").Body).Decode(&st); err != nil || len(st.Repos) != 1 {
		t.Fatalf("GET /api/state: %v %+v", err, st)
	}
	return st.Repos[0]
}

func whyOn(ms []scheduler.Machine, worker string) (string, bool) {
	for _, m := range ms {
		if m.Worker == worker {
			return m.Why, m.Pick
		}
	}
	return "(no such machine)", false
}

func TestARepoWithoutTheGitHubAppStaysOffCloudWorkers(t *testing.T) {
	rig, fake := appRig(t)

	r := rig.appRepo(t)
	if why, _ := whyOn(r.Machines, "forge"); !strings.Contains(why, "Code Factory GitHub App") {
		t.Errorf("forge without the App: why %q", why)
	}
	if why, pick := whyOn(r.Machines, "mini"); why != "" || !pick {
		t.Errorf("mini, self-run: why %q, pick %v", why, pick)
	}
	if why, _ := whyOn(r.Machines, ""); why != "" {
		t.Errorf("the Mac: why %q", why)
	}
	if r.AppMissing == nil || r.AppMissing.InstallURL != testharness.CloudAppInstallURL {
		t.Errorf("the worker setting's note: %+v", r.AppMissing)
	}

	// Installed on the repo, and Settings open (which reads the account again): forge takes its jobs.
	fake.InstallApp("acme/widgets")
	var st server.CloudStatus
	if err := json.NewDecoder(rig.do("GET", "/api/cloud", "").Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.Account == nil || st.Account.App == nil || !st.Account.App.Installed ||
		len(st.Account.App.Repos) != 1 || st.Account.App.Repos[0] != "acme/widgets" || st.Account.App.InstallURL != testharness.CloudAppInstallURL {
		t.Errorf("Settings' App: %+v", st.Account)
	}
	r = rig.appRepo(t)
	if why, pick := whyOn(r.Machines, "forge"); why != "" || !pick {
		t.Errorf("forge with the App: why %q, pick %v", why, pick)
	}
	if r.AppMissing != nil {
		t.Errorf("the note with the App installed: %+v", r.AppMissing)
	}
}

// Signed out, nothing can say the App is installed: the cloud worker takes none of the repo's jobs, and no note
// links an install address the console doesn't know.
func TestSignedOutACloudWorkerTakesNoJobForWantOfTheApp(t *testing.T) {
	rig, fake := appRig(t)
	fake.InstallApp("acme/widgets")
	if resp := rig.do("POST", "/api/cloud/sign-out", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("sign-out: %d", resp.StatusCode)
	}
	r := rig.appRepo(t)
	if why, _ := whyOn(r.Machines, "forge"); why == "" {
		t.Error("forge signed out takes the repo's jobs")
	}
	if why, pick := whyOn(r.Machines, "mini"); why != "" || !pick {
		t.Errorf("mini, self-run: why %q, pick %v", why, pick)
	}
	if r.AppMissing != nil {
		t.Errorf("a note signed out: %+v", r.AppMissing)
	}
}

// Reading the account's App again, once the last answer is old, doesn't hold up the scheduler: while Code Factory
// Cloud is slow to answer, each ask gets the last answer.
func TestASlowAccountReadAnswersTheLastWordMeanwhile(t *testing.T) {
	rig, fake := appRig(t)
	fake.InstallApp("acme/widgets")
	server.StaleGitHubApp(rig.h)
	_ = rig.h.GitHubAppWhy("acme/widgets") // the last answer, not installed, while it is read again
	for deadline := time.Now().Add(5 * time.Second); rig.h.GitHubAppWhy("acme/widgets") != ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the App installed is never seen")
		}
	}
	server.StaleGitHubApp(rig.h)
	fake.Hang()
	for range 3 {
		start := time.Now()
		if why := rig.h.GitHubAppWhy("acme/widgets"); why != "" {
			t.Errorf("while the account is read again: %q", why)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("an ask waited %s for the account", d)
		}
	}
}
