package server_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// sessionsOpened is how many SSH sessions the fake worker's ssh was asked for so far: every command but those that only
// read the ssh config here or talk to the shared connection (connections). A call's script is on the lines after it.
func sessionsOpened(s *testharness.Server) int {
	n := 0
	for _, c := range connections(sshLog(s)) {
		if strings.Contains(c, "BatchMode=yes") {
			n++
		}
	}
	return n
}

// With two live jobs on a worker and no terminal open, at the pace a real Code Factory reads, few SSH sessions are
// opened there: a cloud worker's SSH side refuses those over its rate limit.
func TestTwoJobsOnAWorkerOpenFewSSHSessions(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{ScreenCheck: 2 * time.Second, Refresh: 3 * time.Minute})
	startOnWorker(t, s)
	for _, is := range withTickets(testharness.Issue{Number: 5, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/widgets", is)
	}
	if code, b := s.Post("/api/refresh", `{}`); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":5,"worker":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("the second job: %d %s", code, b)
	}
	s.WaitFor("both sessions", func() bool { return len(s.ClaudeRuns()) == 2 })
	time.Sleep(8 * time.Second) // past the screen check's grace after a start
	const window = 20 * time.Second
	before := sessionsOpened(s)
	time.Sleep(window)
	n := sessionsOpened(s) - before
	t.Logf("%d SSH sessions in %v with two live jobs", n, window)
	var st struct {
		Jobs []workerJob `json:"jobs"`
	}
	s.StateNow(&st)
	for _, j := range st.Jobs {
		if j.Status != "working" {
			t.Errorf("not live all that time: %+v", j)
		}
	}
	if n > 20 {
		t.Errorf("%d SSH sessions in %v, want at most 20", n, window)
	}
	if n < 5 {
		t.Errorf("%d SSH sessions in %v: the worker isn't read", n, window)
	}
}

// While a worker refuses SSH sessions, an opening terminal closes as unreachable, saying why, and connects once they are
// accepted; the job, a blank terminal and their windows stay as they were.
func TestATerminalOnARefusingWorkerConnectsOnceItAccepts(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"cf-test"}`)
	if code != http.StatusOK {
		t.Fatalf("a blank terminal: %d %s", code, b)
	}
	s.WaitFor("the session", func() bool { return len(s.ClaudeRuns()) == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	dial := func() error {
		url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?job=" + j.ID + "&cols=100&rows=30"
		c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
			Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		_, _, err = c.Read(ctx)
		return err
	}
	s.WorkerRefuses(true)
	for range 3 {
		var closed websocket.CloseError
		if err := dial(); !errors.As(err, &closed) || closed.Code != 4002 || !strings.Contains(closed.Reason, "rate_limited") {
			t.Fatalf("a terminal opened while its worker refuses sessions: %v", err)
		}
		time.Sleep(3 * testharness.ScreenCheck)
	}
	var st struct {
		Jobs      []workerJob `json:"jobs"`
		Terminals []struct {
			ID string `json:"id"`
		} `json:"terminals"`
	}
	s.StateNow(&st)
	if len(st.Jobs) != 1 || st.Jobs[0].Status != "working" || len(st.Terminals) != 1 {
		t.Errorf("while the worker refused sessions: %+v", st)
	}
	s.WorkerRefuses(false)
	if err := dial(); err != nil {
		t.Errorf("the terminal once sessions are accepted: %v", err)
	}
	s.WaitFor("the job reachable", func() bool { return unreachableNow(t, s, j.ID).Unreachable == "" })
	if now := unreachableNow(t, s, j.ID); now.Status != "working" {
		t.Errorf("after the refusals: %+v", now)
	}
	if len(windowNames(t, s, true)) != 3 { // home too
		t.Errorf("windows on the worker: %q", windowNames(t, s, true))
	}
}
