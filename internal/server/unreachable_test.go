package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A worker that drops off: its jobs are kept, marked unreachable, and catch up when it is back. The fake ssh
// stops getting through (Server.WorkerDown) while the worker's sessions carry on there.

type unreachableJob struct {
	workerJob
	Unreachable string `json:"unreachable"` // since when its worker can't be reached
}

func unreachableNow(t *testing.T, s *testharness.Server, id string) unreachableJob {
	t.Helper()
	var st struct {
		Jobs     []unreachableJob `json:"jobs"`
		NeedsYou []struct {
			ID string `json:"id"`
		} `json:"needsYou"`
	}
	s.StateNow(&st)
	if slices.ContainsFunc(st.NeedsYou, func(n struct {
		ID string `json:"id"`
	}) bool {
		return n.ID == id
	}) {
		t.Errorf("job %s is in Needs you", id)
	}
	for _, j := range st.Jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("no job %s in the state", id)
	return unreachableJob{}
}

func workerStatus(t *testing.T, s *testharness.Server, alias string) string {
	t.Helper()
	var v struct {
		Workers []struct {
			Alias     string `json:"alias"`
			Readiness *struct {
				Status string `json:"status"`
			} `json:"readiness"`
		} `json:"workers"`
	}
	s.GetJSON("/api/workers", &v)
	for _, w := range v.Workers {
		if w.Alias == alias && w.Readiness != nil {
			return w.Readiness.Status
		}
	}
	return ""
}

// Killing the connection marks the worker's job unreachable without failing it, and the worker Unreachable;
// restoring it clears the badge.
func TestAJobOnADroppedWorkerIsUnreachableNotFailed(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WorkerDown(true)
	s.WaitFor("the job to show its worker unreachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	s.WaitFor("the worker to show Unreachable", func() bool { return workerStatus(t, s, "cf-test") == "unreachable" })
	// Several screen checks go by: none fails it.
	for range 10 {
		if now := unreachableNow(t, s, j.ID); now.Status != "working" {
			t.Fatalf("the job moved while its worker was away: %+v", now)
		}
		time.Sleep(testharness.ScreenCheck)
	}
	s.WorkerDown(false)
	s.WaitFor("the badge to clear", func() bool { return unreachableNow(t, s, j.ID).Unreachable == "" })
	s.WaitFor("the worker to show Ready", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	if now := unreachableNow(t, s, j.ID); now.Status != "working" {
		t.Errorf("after the worker came back: %+v", now)
	}
}

// A turn that ended while the worker was away is acted on once it is back, from the job's spool: its Stop hook was
// kept there.
func TestATurnThatEndedWhileUnreachableIsActedOnAfterReconnect(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	s.WorkerDown(true)
	s.WaitFor("the job to show its worker unreachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	s.TypeIntoWorker(j.Name, "!stop Built it.")
	time.Sleep(5 * testharness.ScreenCheck)
	if slices.Contains(s.Typed(j.SessionID), "/code-factory:pull-request") {
		t.Fatal("the flow went on while the worker couldn't be reached")
	}
	s.WorkerDown(false)
	s.WaitFor("the flow to type the next step after reconnect", func() bool {
		return slices.Contains(s.Typed(j.SessionID), "/code-factory:pull-request")
	})
}

// Stop on a job whose worker can't be reached stops it and releases its claims at once; its window on the worker is
// killed once the worker is back.
func TestStopAJobOnAnUnreachableWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WorkerDown(true)
	s.WaitFor("the job to show its worker unreachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	before := len(ghWrites(s))
	code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`)
	if code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if now := workerJobNow(t, s, j.ID); now.Status != "stopped" {
		t.Errorf("job: %+v", now)
	}
	if len(ghWrites(s)) == before {
		t.Errorf("no release at the stop: %q", ghWrites(s))
	}
	if !slices.Contains(windowNames(t, s, true), j.Name) {
		t.Fatalf("the window went while the worker couldn't be reached")
	}
	s.WorkerDown(false)
	s.WaitFor("the window on the worker to be killed", func() bool { return !slices.Contains(windowNames(t, s, true), j.Name) })
}

// Without a Stop hook, a worker's job's turn ends on its screen and its transcript, read on the worker: the last line
// comes from the transcript there, as for a lost Stop on the Mac.
func TestALostStopOnAWorkerTakesItsLastLineFromTheTranscriptThere(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Pulls: map[string][]testharness.PR{"acme/widgets": {
			{Number: 12, Head: "code-factory/widgets-spec-3", State: "OPEN", URL: "https://github.com/acme/widgets/pull/12"}}},
	})
	j := startOnWorker(t, s)
	s.TypeIntoWorker(j.Name, "!stop Opened the PR.")
	s.WaitFor("awaiting merge", func() bool { return workerJobNow(t, s, j.ID).Status == "awaiting-merge" })
	if code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.TypeIntoWorker(j.Name, `!stop-lost Three fix rounds spent.\nMERGE STUCK: CI test job still fails after 3 rounds`)
	s.WaitFor("stuck", func() bool { return workerJobNow(t, s, j.ID).Status == "merge-stuck" })
	var st struct {
		NeedsYou []struct {
			Why string `json:"why"`
		} `json:"needsYou"`
	}
	s.StateNow(&st)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != "CI test job still fails after 3 rounds" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

// A worker's job whose Stop hook carries no message takes its last line from the transcript the hook names, read on
// the worker.
func TestAStopWithNoMessageOnAWorkerTakesItsLastLineFromTheTranscriptThere(t *testing.T) {
	s, _ := onWorker(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Pulls: map[string][]testharness.PR{"acme/widgets": {
			{Number: 12, Head: "code-factory/widgets-spec-3", State: "OPEN", URL: "https://github.com/acme/widgets/pull/12"}}},
	})
	j := startOnWorker(t, s)
	s.TypeIntoWorker(j.Name, "!stop Opened the PR.")
	s.WaitFor("awaiting merge", func() bool { return workerJobNow(t, s, j.ID).Status == "awaiting-merge" })
	if code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.TypeIntoWorker(j.Name, `!stop-bare Three fix rounds spent.\nMERGE STUCK: CI test job still fails after 3 rounds`)
	s.WaitFor("stuck", func() bool { return workerJobNow(t, s, j.ID).Status == "merge-stuck" })
	var st struct {
		NeedsYou []struct {
			Why string `json:"why"`
		} `json:"needsYou"`
	}
	s.StateNow(&st)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != "CI test job still fails after 3 rounds" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

// On a worker too, a session with no transcript yet hasn't had a turn to end: a still startup screen keeps its job
// working, and an account that hasn't finished Claude Code's first-run setup there puts it in Needs you with a note
// naming the worker. Once a turn has run, a lost Stop ends it as before.
func TestAWorkerSessionBeforeItsFirstTurnIsntAnEndedTurn(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	j := startOnWorker(t, s)
	s.TypeIntoWorker(j.Name, "!starting")
	time.Sleep(15 * testharness.ScreenCheck)
	if got := workerJobNow(t, s, j.ID); got.Status != "working" || typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Fatalf("a worker session that hadn't started its first turn was taken for an ended one: %+v", got)
	}
	s.TypeIntoWorker(j.Name, "!login")
	s.WaitFor("needs you", func() bool { return workerJobNow(t, s, j.ID).Status == "needs-you" })
	var st struct {
		NeedsYou []struct {
			WaitKind string `json:"waitKind"`
			Why      string `json:"why"`
			Note     string `json:"note"`
		} `json:"needsYou"`
	}
	s.StateNow(&st)
	if n := st.NeedsYou; len(n) != 1 || n[0].WaitKind != "setup" || !strings.Contains(n[0].Why, "cf-test") ||
		!strings.Contains(n[0].Note, "cf-test") {
		t.Errorf("needs you: %+v", n)
	}
	s.TypeIntoWorker(j.Name, "1")
	s.WaitFor("working again", func() bool { return workerJobNow(t, s, j.ID).Status == "working" })
	s.TypeIntoWorker(j.Name, "!stop-lost")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
}

// Usage the status line wrote on a worker counts toward the account's usage, read over ssh: the newest reading wins,
// whichever machine wrote it.
func TestUsageWrittenOnAWorkerCountsTowardTheAccount(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	startOnWorker(t, s)
	resets := time.Now().Add(2 * time.Hour).Unix()
	write := func(path string, pct float64, at time.Time) {
		t.Helper()
		b := fmt.Sprintf(`{"windows":{"five_hour":{"used_percentage":%g,"resets_at":%d}},"at":%d}`, pct, resets, at.Unix())
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(s.Dir, "usage", "default.json"), 10, time.Now().Add(-time.Minute))
	write(filepath.Join(s.WorkerHome, ".code-factory", "usage", "default.json"), 85, time.Now())
	used := func() float64 {
		a, _ := accountNamed(accountsNow(t, s), "")
		if len(a.Usage) == 0 {
			return -1
		}
		return a.Usage[0].UsedPercentage
	}
	s.WaitFor("the worker's usage to count", func() bool { return used() == 85 })
	// One from later than now, as a worker with a fast clock writes, is left out, so the next true one still counts.
	write(filepath.Join(s.WorkerHome, ".code-factory", "usage", "default.json"), 99, time.Now().Add(time.Hour))
	time.Sleep(3 * time.Second)
	if got := used(); got != 85 {
		t.Errorf("usage %v after a reading from later than now, want 85", got)
	}
	// An older reading on the worker doesn't undo a newer one here.
	write(filepath.Join(s.Dir, "usage", "default.json"), 20, time.Now().Add(time.Minute))
	s.WaitFor("the newer reading here to count", func() bool { return used() == 20 })
	// And it still counts after the worker's usage is read again (on each pass of the spool watch, every second).
	time.Sleep(3 * time.Second)
	if got := used(); got != 20 {
		t.Errorf("usage %v, want the newer reading here, 20", got)
	}
}

// A worker signed in to another login for the account than the Mac writes that login's usage: it isn't
// taken into the account's here, however new it is.
func TestUsageFromAWorkerSignedInToAnotherLoginIsLeftOut(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{Auth: authHere, WorkerAuth: authThere})
	s.WaitFor("the different-login warning", func() bool {
		var v workerAccountsView
		s.GetJSON("/api/workers", &v)
		return len(v.Workers) == 1 && v.Workers[0].Readiness != nil && len(v.Workers[0].Readiness.Accounts) == 1 &&
			v.Workers[0].Readiness.Accounts[0].Differs != ""
	})
	startOnWorker(t, s)
	resets := time.Now().Add(2 * time.Hour).Unix()
	write := func(path string, pct float64, at time.Time) {
		t.Helper()
		b := fmt.Sprintf(`{"windows":{"seven_day":{"used_percentage":%g,"resets_at":%d}},"at":%d}`, pct, resets, at.Unix())
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(s.Dir, "usage", "default.json"), 13, time.Now().Add(-time.Minute))
	write(filepath.Join(s.WorkerHome, ".code-factory", "usage", "default.json"), 71, time.Now())
	time.Sleep(3 * time.Second) // several passes of the spool watch, which reads the worker's usage on each
	a, _ := accountNamed(accountsNow(t, s), "")
	if len(a.Usage) != 1 || a.Usage[0].UsedPercentage != 13 {
		t.Errorf("usage %+v, want the Mac's 13%%: the worker's other login's usage was taken in", a.Usage)
	}
}

// The terminal of a job whose worker can't be reached closes saying so (4002, not that the session ended), so the
// page connects again; once the worker is back it streams the session again.
func TestTheTerminalOfAJobOnAnUnreachableWorkerReattaches(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dial := func() *websocket.Conn {
		t.Helper()
		url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?job=" + j.ID + "&cols=100&rows=30"
		c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
			Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	s.WorkerDown(true)
	c := dial()
	_, _, err := c.Read(ctx)
	if got := websocket.CloseStatus(err); got != 4002 {
		t.Fatalf("the terminal closed with %d (%v), want 4002", got, err)
	}
	s.WorkerDown(false)
	c = dial()
	defer c.CloseNow()
	var seen strings.Builder
	for !strings.Contains(seen.String(), "fake claude: session "+j.SessionID) {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading after reconnect: %v (got %q)", err, seen.String())
		}
		seen.Write(data)
	}
}

// A Sprite Fly stopped at its spend limit is a worker that can't be reached, though ssh exits with 1: its job and blank
// terminal are kept, nothing starts on it, and once the limit is raised it is ready again by itself.
func TestAWorkerStoppedAtItsSpendLimit(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	s.WorkerAtSpendLimit(true)
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"cf-test"}`); code != http.StatusConflict || !strings.Contains(string(b), "worker cf-test is unreachable") {
		t.Errorf("a start on it: %d %s", code, b)
	}
	s.WorkerAtSpendLimit(false)
	s.WaitFor("the worker to show Ready", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	j := startOnWorker(t, s)
	if code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("a blank terminal: %d %s", code, b)
	}
	s.WorkerAtSpendLimit(true)
	s.WaitFor("the job to show its worker unreachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable != "" })
	s.WaitFor("the worker to show Unreachable", func() bool { return workerStatus(t, s, "cf-test") == "unreachable" })
	var all json.RawMessage
	if s.GetJSON("/api/workers", &all); !strings.Contains(string(all), "cf-test is stopped at its spend limit. Fly says: This Sprite reached") {
		t.Errorf("the worker doesn't say why: %s", all)
	}
	for range 10 {
		var st struct {
			Terminals []struct{} `json:"terminals"`
		}
		s.StateNow(&st)
		if now := unreachableNow(t, s, j.ID); now.Status != "working" || len(st.Terminals) != 1 {
			t.Fatalf("while its worker was stopped: %+v, %d terminals", now, len(st.Terminals))
		}
		time.Sleep(testharness.ScreenCheck)
	}
	s.WorkerAtSpendLimit(false)
	s.WaitFor("the worker to show Ready", func() bool { return workerStatus(t, s, "cf-test") == "ready" })
	s.WaitFor("the badge to clear", func() bool { return unreachableNow(t, s, j.ID).Unreachable == "" })
	if now := unreachableNow(t, s, j.ID); now.Status != "working" {
		t.Errorf("after the limit was raised: %+v", now)
	}
}
