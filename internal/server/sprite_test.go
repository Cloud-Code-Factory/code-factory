package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A Fly Sprite worker sleeps while it has no jobs: code-factory makes no connection to it, so it can suspend,
// and shows it asleep; a job's start checks it first, and once its last job ends its shared connection is closed.

// sshLog is every line the fake worker's ssh logged so far: each call, its script on the lines after.
func sshLog(s *testharness.Server) []string {
	b, _ := os.ReadFile(filepath.Join(s.WorkerHome, "..", "ssh.log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// connections are the calls among log that reach the worker: not ssh -G (it reads the ssh config here) nor ssh -O
// (it talks to the shared connection here).
func connections(log []string) []string {
	var out []string
	for _, c := range log {
		if c != "" && !strings.HasPrefix(c, "-G") && !strings.Contains(c, " -G ") && !strings.Contains(c, "-O ") {
			out = append(out, c)
		}
	}
	return out
}

// quiet waits through a few monitor ticks, a sample of the workers' use and a pass of the scheduler (a refresh), and
// returns the connections made to the worker meanwhile.
func quiet(t *testing.T, s *testharness.Server) []string {
	t.Helper()
	before := len(sshLog(s))
	if code, b := s.Post("/api/refresh", `{}`); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	time.Sleep(6 * time.Second)
	if code, b := s.Post("/api/refresh", `{}`); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	log := sshLog(s)
	return connections(log[min(before, len(log)):])
}

func TestASpriteWithNoJobsSleepsAndWakesForAJob(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{WorkerHostname: "cf-test.sprites.dev"})
	s.WaitFor("the worker to show asleep", func() bool { return workerStatus(t, s, "cf-test") == "asleep" })
	if got := quiet(t, s); len(got) != 0 {
		t.Fatalf("connections to an asleep Sprite: %q", got)
	}
	if st := workerStatus(t, s, "cf-test"); st != "asleep" {
		t.Fatalf("status %q, want asleep", st)
	}

	// A job's start checks it first (the readiness probe), and the job starts; with a job it is checked as before.
	before := len(sshLog(s))
	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	started := connections(sshLog(s)[before:])
	if !strings.Contains(strings.Join(started, "\n"), "claude-begin") {
		t.Errorf("the start ran no readiness check: %q", started)
	}
	s.WaitFor("the worker to show Ready while it has a job", func() bool { return workerStatus(t, s, "cf-test") == "ready" })

	// Its last job ends: its shared connection is closed, and it sleeps again with no connections.
	before = len(sshLog(s))
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("the shared connection to be closed", func() bool {
		for _, c := range sshLog(s)[before:] {
			if strings.Contains(c, "-O stop") && strings.HasSuffix(c, "-- cf-test") {
				return true
			}
		}
		return false
	})
	s.WaitFor("the worker to show asleep again", func() bool { return workerStatus(t, s, "cf-test") == "asleep" })
	if got := quiet(t, s); len(got) != 0 {
		t.Fatalf("connections after its last job ended: %q", got)
	}

	// A check by hand runs at once and shows its result; then it is asleep again.
	code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`)
	var r struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(b, &r); err != nil || code != http.StatusOK || r.Status != "ready" {
		t.Fatalf("check: %d %s", code, b)
	}
	if st := workerStatus(t, s, "cf-test"); st != "asleep" {
		t.Errorf("after the check: %q, want asleep", st)
	}
}

// A job on a Sprite holds it awake: its start gives the Sprite a token minted from fly here, narrowed to it,
// readable only by the Sprite's user, and starts the hold loop there, which holds it awake with that token. Its row
// has no note, as it can hold itself awake.
func TestAJobOnASpriteHoldsItAwake(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{WorkerHostname: "cf-test.sprites.dev", WorkerUser: "cf-test--default--myorg"})
	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	s.WaitFor("the hold", func() bool {
		return slices.Contains(s.FlyLog(), "fm2_harness sprites keep-awake --for 1h cf-test")
	})
	if got := s.FlyLog(); !slices.Contains(got, " tokens create sprites --org myorg --sprite cf-test --name code-factory-cf-test") {
		t.Errorf("fly: %q", got)
	}
	tok := filepath.Join(s.WorkerHome, ".code-factory", "sprite-token")
	if b, err := os.ReadFile(tok); err != nil || string(b) != "fm2_harness\n" {
		t.Errorf("token %q %v", b, err)
	}
	if fi, err := os.Stat(tok); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("token file %v %v", fi, err)
	}
	if strings.Contains(strings.Join(sshLog(s), "\n"), "fm2_harness") {
		t.Error("the token on an ssh command line")
	}
	if out, err := s.WorkerTmux.Run(context.Background(), "has-session", "-t", "=code-factory-hold"); err != nil {
		t.Errorf("no hold session on the worker: %v %s", err, out)
	}
	s.WaitFor("the worker to show Ready while it has a job", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	var v struct {
		Workers []struct {
			Alias     string `json:"alias"`
			Readiness *struct {
				Notes []string `json:"notes"`
			} `json:"readiness"`
		} `json:"workers"`
	}
	s.GetJSON("/api/workers", &v)
	for _, w := range v.Workers {
		if w.Alias == "cf-test" && (w.Readiness == nil || len(w.Readiness.Notes) != 0) {
			t.Errorf("notes %q", w.Readiness.Notes)
		}
	}
}

// refuseHold ends the hold loop on the worker and leaves its token stale and marked refused, as the loop does with one
// revoked before the job started. The loop is ended first, so a hold of its that took can't clear the mark meanwhile.
func refuseHold(t *testing.T, s *testharness.Server) {
	t.Helper()
	_, _ = s.WorkerTmux.Run(context.Background(), "kill-session", "-t", "=code-factory-hold")
	for name, body := range map[string]string{"sprite-token": "fm2_revoked\n", "keep-awake.refused": ""} {
		if err := os.WriteFile(filepath.Join(s.WorkerHome, ".code-factory", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A token refused while a job runs is replaced with no other job started: the read of the Sprite's jobs finds the mark,
// and the Sprite holds itself awake with a new token. The token is in neither Code Factory's log nor ssh's.
func TestASpritesRefusedTokenIsReplacedWhileItsJobRuns(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{WorkerHostname: "cf-test.sprites.dev", WorkerUser: "cf-test--default--myorg"})
	if j := startOnWorker(t, s); j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	const hold = "fm2_harness sprites keep-awake --for 1h cf-test"
	holds := func() (n int) {
		for _, c := range s.FlyLog() {
			if c == hold {
				n++
			}
		}
		return n
	}
	s.WaitFor("the hold", func() bool { return holds() == 1 })
	refuseHold(t, s)
	s.WaitFor("a hold with a new token", func() bool { return holds() == 2 })
	if b, err := os.ReadFile(filepath.Join(s.WorkerHome, ".code-factory", "sprite-token")); err != nil || string(b) != "fm2_harness\n" {
		t.Errorf("token %q %v", b, err)
	}
	s.WaitFor("the refused mark to go", func() bool { // fly logs a hold before it is done, and the mark goes after
		_, err := os.Stat(filepath.Join(s.WorkerHome, ".code-factory", "keep-awake.refused"))
		return errors.Is(err, os.ErrNotExist)
	})
	if strings.Contains(strings.Join(sshLog(s), "\n")+s.KillAndLog(), "fm2_harness") {
		t.Error("the token in a log")
	}
}

// While a refused token can't be replaced, though fly here is signed in, the worker's row has the note that its jobs pause
// while the Mac sleeps. Check again doesn't hide it, and has a token tried again at once.
func TestASpritesRowSaysItsRefusedTokenCantBeReplaced(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{WorkerHostname: "cf-test.sprites.dev", WorkerUser: "cf-test--default--myorg"})
	if j := startOnWorker(t, s); j.Status != "working" {
		t.Fatalf("job %+v", j)
	}
	const hold = "fm2_harness sprites keep-awake --for 1h cf-test"
	s.WaitFor("the hold", func() bool { return slices.Contains(s.FlyLog(), hold) })
	noted := func() bool {
		var all json.RawMessage
		s.GetJSON("/api/workers", &all)
		return strings.Contains(string(all), "can't hold itself awake")
	}
	if noted() {
		t.Error("the note with a token that works")
	}
	s.FlyMintsNoTokens(true)
	refuseHold(t, s)
	s.WaitFor("the note", noted)

	before := len(s.FlyLog())
	if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != http.StatusOK || !strings.Contains(string(b), "can't hold itself awake") {
		t.Errorf("Check again: %d %s", code, b)
	}
	s.WaitFor("another try", func() bool {
		return slices.ContainsFunc(s.FlyLog()[before:], func(c string) bool { return strings.Contains(c, "tokens create") })
	})
	s.FlyMintsNoTokens(false)
	s.WaitFor("a hold with a new token", func() bool {
		if code, b := s.Post("/api/worker/check", `{"alias":"cf-test"}`); code != http.StatusOK {
			t.Fatalf("Check again: %d %s", code, b)
		}
		return slices.Contains(s.FlyLog()[before:], hold)
	})
}

// A sign-in keeps a Sprite awake as a job does: it isn't shown asleep while the operator signs it in to GitHub, and is
// again, its shared connection closed, once the sign-in is over.
func TestASpriteIsAwakeDuringASignIn(t *testing.T) {
	testharness.Parallel(t)
	s := gitHubWorker(t, testharness.Options{WorkerGhSignedOut: true, WorkerHostname: "cf-test.sprites.dev"})
	s.WaitFor("the worker to show asleep", func() bool { return workerStatus(t, s, "cf-test") == "asleep" })

	startGitHubSignIn(t, s)
	waitGitHubSignIn(t, s, "waiting")
	if st := workerStatus(t, s, "cf-test"); st == "asleep" {
		t.Error("shown asleep while a sign-in runs on it")
	}

	before := len(sshLog(s))
	s.ApproveGitHubCode("octocat")
	waitGitHubSignIn(t, s, "done")
	if st := workerStatus(t, s, "cf-test"); st != "asleep" {
		t.Errorf("once signed in it shows %q, want asleep", st)
	}
	s.WaitFor("the shared connection to be closed", func() bool {
		return slices.ContainsFunc(sshLog(s)[before:], func(c string) bool {
			return strings.Contains(c, "-O stop") && strings.HasSuffix(c, "-- cf-test")
		})
	})
}
