package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// macReads are the repeated reads of the Mac's tmux, by words only that call has: the check of its server, a job's
// screen, and the windows (the terminals' check and the background read list them).
var macReads = map[string]string{"the server": "-p #{pid}", "a job's screen": "#{pane_dead} #{pid}", "the windows": "list-windows"}

// readsOf is how many calls so far have words in them.
func readsOf(s *testharness.Server, words string) (n int) {
	for _, c := range s.TmuxCalls() {
		if strings.Contains(c, words) {
			n++
		}
	}
	return n
}

// aJobOnEach is a Code Factory with a breakable tmux, and a job on the Mac and one on the fake worker, both at work.
func aJobOnEach(t *testing.T, o testharness.Options) (s *testharness.Server, mac job, worker workerJob) {
	t.Helper()
	o.BreakableTmux, o.FakeWorker, o.Me = true, true, "worker"
	o.Workers = []testharness.Worker{{Alias: "cf-test", SessionsAtOnce: 2}}
	o.Repos = []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, SessionsAtOnce: 2}}
	o.Clones = map[string]string{"acme/widgets": testharness.GitRepo(t)}
	o.Issues = map[string][]testharness.Issue{"acme/widgets": specs(3, 5)}
	s = testharness.Start(t, o)
	worker = startOnWorker(t, s)
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":5}`)
	if code != http.StatusOK {
		t.Fatalf("start on the Mac: %d %s", code, msg)
	}
	s.WaitFor("both sessions", func() bool { return len(s.ClaudeRuns()) == 2 })
	return s, j, worker
}

// followed fails the test unless a prompt that comes up in job j's session on the worker, and goes again, is seen
// within a few of the usual checks.
func followed(t *testing.T, s *testharness.Server, j workerJob) {
	t.Helper()
	for _, step := range []struct{ typed, want string }{{"!ask-quiet", "needs-you"}, {"1", "working"}} {
		s.TypeIntoWorker(j.Name, step.typed)
		typed := time.Now()
		s.WaitFor("the worker's job to be "+step.want, func() bool { return jobByID(s, j.ID).Status == step.want })
		if took := time.Since(typed); took > 5*time.Second {
			t.Errorf("%s on the worker was seen after %v", step.want, took)
		}
	}
}

// While the Mac's tmux answers late, every read of it thins out, and the job on the worker is followed as ever. The
// first call in time brings the Mac's checks back to their usual pace.
func TestTheMacIsCheckedLessOftenWhileItIsLate(t *testing.T) {
	testharness.Parallel(t)
	s, mac, worker := aJobOnEach(t, testharness.Options{TmuxLate: macLate, SlowRecovery: time.Hour})
	bt := openBlank(t, s, "acme/widgets", "claude")
	awaitTmuxRead()

	s.DelayTmux(macLate + 200*time.Millisecond)
	// The longest time between two of each read. At the usual pace it would be some 5 seconds, as a round of the Mac's
	// checks is a few late calls.
	last, seen, gap := map[string]time.Time{}, map[string]int{}, map[string]time.Duration{}
	const thin = 8 * time.Second
	for end := time.Now().Add(90 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		done := true
		for what, words := range macReads {
			now := time.Now()
			if n := readsOf(s, words); n != seen[what] || last[what].IsZero() {
				seen[what], last[what] = n, now
			}
			gap[what] = max(gap[what], now.Sub(last[what]))
			done = done && gap[what] >= thin
		}
		if done {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the longest times between two reads: %v, want each at least %v", gap, thin)
		}
	}
	if !macSlow(s) {
		t.Error("the Mac isn't slow")
	}
	followed(t, s, worker)
	if st := jobByID(s, mac.ID).Status; st != "working" {
		t.Errorf("the Mac's job is %s", st)
	}

	s.MendTmux()
	time.Sleep(macLate + time.Second) // the calls under way
	// A call of any kind that is answered in time: here, closing the terminal.
	if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	before := map[string]int{}
	for what, words := range macReads {
		before[what] = readsOf(s, words)
	}
	time.Sleep(5 * time.Second)
	for what, words := range macReads {
		if n := readsOf(s, words) - before[what]; n < 8 {
			t.Errorf("%s was read %d times in the 5 seconds after the Mac answered in time, want one every %v or so", what, n, testharness.ScreenCheck)
		}
	}
	s.TypeInto(mac.Name, "!ask-quiet")
	s.WaitFor("the prompt on the Mac", func() bool { return jobByID(s, mac.ID).Status == "needs-you" })
}

// When the check of the Mac's tmux server times out, the Mac's jobs' screens aren't read in that round, and the job on
// the worker is followed meanwhile. No job fails for it.
func TestARoundWhoseServerCheckTimesOutEndsThere(t *testing.T) {
	testharness.Parallel(t)
	s, mac, worker := aJobOnEach(t, testharness.Options{TmuxLimit: slowLimit, TmuxLate: macLate, SlowRecovery: time.Hour})
	awaitTmuxRead()
	s.HangTmux()
	hung := readsOf(s, macReads["the server"])
	s.WaitFor("a round that starts while tmux hangs", func() bool { return readsOf(s, macReads["the server"]) > hung })
	screens := readsOf(s, macReads["a job's screen"])
	followed(t, s, worker)
	s.WaitFor("two more rounds", func() bool { return readsOf(s, macReads["the server"]) > hung+2 })
	if n := readsOf(s, macReads["a job's screen"]); n != screens {
		t.Errorf("the Mac's job's screen was read %d times after the server's check timed out", n-screens)
	}
	if st := jobByID(s, mac.ID).Status; st != "working" {
		t.Errorf("the Mac's job is %s", st)
	}
	s.MendTmux()
	if _, err := s.Tmux.Run(context.Background(), "list-windows"); err != nil {
		t.Fatal(err)
	}
	s.TypeInto(mac.Name, "!ask-quiet")
	s.WaitFor("the prompt on the Mac", func() bool { return jobByID(s, mac.ID).Status == "needs-you" })
	for _, n := range s.Notifications() {
		if strings.Contains(strings.Join(n, " "), "failed") {
			t.Errorf("notified: %q", n)
		}
	}
}
