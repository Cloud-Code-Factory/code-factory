package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A worker's tmux server is watched as the Mac's is: a job on it that went fails naming it, the restart check
// goes over the jobs on each worker it can reach, and the windows there that nothing owns are listed with their
// worker. These follow the Mac's cases (stop_test.go, auto_test.go), against the fake ssh.

// serverLostOnDisk is whether the state file has job id failed because its tmux server went (state.Job.ServerLost):
// the page doesn't show it, the failed-jobs pause reads it.
func serverLostOnDisk(t *testing.T, s *testharness.Server, id string) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.Dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Jobs []struct {
			ID         string `json:"id"`
			ServerLost bool   `json:"serverLost"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	for _, j := range st.Jobs {
		if j.ID == id {
			return j.ServerLost
		}
	}
	t.Fatalf("no job %s in the state file", id)
	return false
}

// failedNotes are the notifications that said job name failed.
func failedNotes(s *testharness.Server, name string) int {
	n := 0
	for _, a := range s.Notifications() {
		if strings.Contains(strings.Join(a, " "), name+" failed") {
			n++
		}
	}
	return n
}

// workerPane is the pane of the worker job's window, as the worker's tmux has it.
func workerWindow(t *testing.T, s *testharness.Server, name string) (id, pane string) {
	t.Helper()
	ws, err := s.WorkerTmux.Windows(context.Background(), "code-factory")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		if w.Name == name {
			return w.ID, w.Pane
		}
	}
	t.Fatalf("no window %s on the worker: %+v", name, ws)
	return "", ""
}

// When a worker's tmux server goes, and another takes its place at once with a window whose pane has the job's pane
// id, the job on it fails naming the worker's lost server, once: the new server's pane isn't taken for its window. A
// job on the Mac runs on, and the Mac's server is never given as why.
func TestAWorkersTmuxServerGoingFailsItsJobAsServerLost(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	mac := startMacJob(t, s)
	// The screen check and the spool watch see the worker's server with the job on it, as they would long before a
	// server went for real.
	time.Sleep(1500 * time.Millisecond)
	window, pane := workerWindow(t, s, j.Name)
	sock := s.WorkerTmux.Socket
	// The server goes, and another takes its place, with as many windows as give one the job's pane and window ids. They
	// are made in one tmux command, so they are all there before code-factory can see any. kill-server returns
	// before the server has exited, and a new-session that reaches it on its way out fails ("server exited
	// unexpectedly"), so the script waits (up to 10s) for its process to go.
	n, err := strconv.Atoi(strings.TrimPrefix(pane, "%"))
	if err != nil || window != "@"+strconv.Itoa(n) {
		t.Fatalf("the job's window is %s and its pane %s", window, pane)
	}
	script := fmt.Sprintf(`old=$(tmux -L %[1]s display-message -p '#{pid}') || exit 1
tmux -L %[1]s kill-server
i=0
while kill -0 "$old" 2>/dev/null; do
	i=$((i+1)); [ $i -gt 1000 ] && { echo "the old server, $old, is still running"; exit 1; }
	sleep 0.01
done
tmux -L %[1]s -f /dev/null new-session -d -s code-factory -n other sleep 600%[2]s`, sock,
		strings.Repeat(` \; new-window -d -t code-factory: -n other sleep 600`, n))
	if out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("a new server with the job's pane id: %v %s", err, out)
	}
	s.WaitFor("the job to fail", func() bool { return workerJobNow(t, s, j.ID).Status == "failed" })
	got := workerJobNow(t, s, j.ID)
	if !strings.Contains(got.Error, "the tmux server on cf-test stopped") {
		t.Errorf("failed with %q, want the worker's tmux server named", got.Error)
	}
	if !serverLostOnDisk(t, s, j.ID) {
		t.Error("the job doesn't count as lost with its server: it would count towards the failed-jobs pause")
	}
	time.Sleep(3 * testharness.ScreenCheck)
	if n := failedNotes(s, j.Name); n != 1 {
		t.Errorf("%d notifications that it failed, want 1: %q", n, s.Notifications())
	}
	if m := workerJobNow(t, s, mac.ID); m.Status != "working" {
		t.Errorf("the Mac's job: %+v", m)
	}
	// The new server's windows aren't the job's: code-factory leaves them alone.
	ws, _ := s.WorkerTmux.Windows(context.Background(), "code-factory")
	if len(ws) != n+1 || !slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.ID == window }) {
		t.Errorf("the new server has %+v, want its %d windows, %s among them", ws, n+1, window)
	}
}

// When the Mac's tmux server goes, a job on a worker runs on: the Mac's lost server isn't why it would fail.
func TestTheMacsTmuxServerGoingLeavesAWorkersJobAlone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	mac := startMacJob(t, s)
	time.Sleep(3 * testharness.ScreenCheck)
	if err := s.Tmux.Command(context.Background(), "kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the Mac's job to fail", func() bool { return workerJobNow(t, s, mac.ID).Status == "failed" })
	if got := workerJobNow(t, s, mac.ID); !strings.Contains(got.Error, "the tmux server stopped") || strings.Contains(got.Error, "cf-test") {
		t.Errorf("the Mac's job failed with %q", got.Error)
	}
	time.Sleep(1500 * time.Millisecond)
	if got := workerJobNow(t, s, j.ID); got.Status != "working" {
		t.Errorf("the worker's job: %+v", got)
	}
}

// startMacJob starts #5 on the Mac.
func startMacJob(t *testing.T, s *testharness.Server) workerJob {
	t.Helper()
	for _, is := range withTickets(testharness.Issue{Number: 5, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/widgets", is)
	}
	if code, b := s.Post("/api/refresh", `{}`); code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":5}`)
	var out struct {
		Job workerJob `json:"job"`
	}
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		t.Fatalf("start on the Mac: %d %s", code, b)
	}
	return out.Job
}

// At a restart, a job on a worker whose window went while code-factory was down fails, and its claim is released;
// a live one keeps running, and its window follows its latest client again.
func TestRestartGoesOverTheJobsOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	win, _ := workerWindow(t, s, j.Name)
	ctx := context.Background()
	s.Kill()
	if _, err := s.WorkerTmux.Run(ctx, "set-option", "-w", "-u", "-t", win, "window-size"); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if got := workerJobNow(t, s, j.ID); got.Status != "working" {
		t.Fatalf("a live job on the worker after a restart: %+v", got)
	}
	if out, _ := s.WorkerTmux.Run(ctx, "show-options", "-w", "-v", "-t", win, "window-size"); strings.TrimSpace(out) != "latest" {
		t.Errorf("window-size %q after the restart, want latest", strings.TrimSpace(out))
	}

	s.Kill()
	if err := s.WorkerTmux.KillWindow(ctx, win); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	got := workerJobNow(t, s, j.ID)
	if got.Status != "failed" || !strings.Contains(got.Error, "tmux window on cf-test was gone when Code Factory restarted") {
		t.Errorf("a job on the worker whose window went: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off: %q", ghWrites(s))
	}
	time.Sleep(3 * testharness.ScreenCheck)
	if got2 := workerJobNow(t, s, j.ID); got2.Error != got.Error {
		t.Errorf("it failed again: %q, then %q", got.Error, got2.Error)
	}
}

// At a restart, a job on a worker that can't be reached is left as it is, and looked at once the worker is back: its
// window gone, it fails then, once, with one reason.
func TestRestartLeavesAnUnreachableWorkersJobsUntilItIsBack(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session on the worker", func() bool { return len(s.ClaudeRuns()) == 1 })
	win, _ := workerWindow(t, s, j.Name)
	s.Kill()
	if err := s.WorkerTmux.KillWindow(context.Background(), win); err != nil {
		t.Fatal(err)
	}
	s.WorkerDown(true)
	s.Restart()
	if got := workerJobNow(t, s, j.ID); got.Status != "working" {
		t.Fatalf("a job on an unreachable worker after a restart: %+v", got)
	}
	time.Sleep(1500 * time.Millisecond)
	if got := workerJobNow(t, s, j.ID); got.Status != "working" {
		t.Fatalf("a job on an unreachable worker, a while after a restart: %+v", got)
	}
	s.WorkerDown(false)
	s.WaitFor("the job to fail once its worker is back", func() bool { return workerJobNow(t, s, j.ID).Status == "failed" })
	got := workerJobNow(t, s, j.ID)
	time.Sleep(1500 * time.Millisecond)
	if again := workerJobNow(t, s, j.ID); again.Error != got.Error || strings.Count(got.Error, ";") > 0 {
		t.Errorf("its reason: %q, then %q", got.Error, again.Error)
	}
	if n := failedNotes(s, j.Name); n != 1 {
		t.Errorf("%d notifications that it failed, want 1: %q", n, s.Notifications())
	}
}

type unknownWindow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Worker string `json:"worker"`
}

func unknownNow(s *testharness.Server) []unknownWindow {
	var st struct {
		UnknownWindows []unknownWindow `json:"unknownWindows"`
	}
	s.GetJSON("/api/state", &st)
	return st.UnknownWindows
}

// A worker's windows that no job or blank terminal there owns are listed with their worker, read on the round trips
// code-factory makes to the worker anyway, and never touched; the Mac's read as before. A worker with nothing on it
// isn't asked, so its windows aren't listed.
func TestAWorkersUnknownWindowsAreListedWithTheirWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	mac := startMacJob(t, s)
	ctx := context.Background()
	if _, err := s.WorkerTmux.Run(ctx, "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand-there", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tmux.Run(ctx, "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand-here", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	want := func(ws []unknownWindow) bool {
		return slices.ContainsFunc(ws, func(w unknownWindow) bool { return w.Name == "by-hand-there" && w.Worker == "cf-test" }) &&
			slices.ContainsFunc(ws, func(w unknownWindow) bool { return w.Name == "by-hand-here" && w.Worker == "" })
	}
	s.WaitFor("both unknown windows", func() bool { return want(unknownNow(s)) })
	for _, w := range unknownNow(s) {
		if w.Name == j.Name || w.Name == mac.Name || w.Name == "home" {
			t.Errorf("listed as unknown: %+v", w)
		}
	}
	// Reading the state makes no round trip to the worker: with the worker unreachable, its windows are still those
	// the last round trip read.
	s.WorkerDown(true)
	for range 3 {
		if ws := unknownNow(s); !want(ws) {
			t.Errorf("unknown windows with the worker unreachable: %+v", ws)
		}
	}
	s.WorkerDown(false)

	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if !slices.Contains(windowNames(t, s, true), "by-hand-there") {
		t.Error("the worker's unknown window was touched")
	}
	if ws := unknownNow(s); slices.ContainsFunc(ws, func(w unknownWindow) bool { return w.Name == j.Name }) {
		t.Errorf("the stopped job's window is listed: %+v", ws)
	}
	// Nothing on the worker now: it isn't asked for its windows, and they aren't listed.
	s.WaitFor("the worker's windows to come off the list", func() bool {
		return !slices.ContainsFunc(unknownNow(s), func(w unknownWindow) bool { return w.Worker != "" })
	})
	for _, c := range quiet(t, s) {
		if strings.Contains(c, "list-windows") || strings.Contains(c, "display-message") {
			t.Errorf("the tmux of a worker with nothing on it was read: %q", c)
		}
	}
}

// A worker's unknown window opens as a terminal on its worker (GET /api/term?window=<its id>&worker=<alias>): what is
// typed reaches it there. The same id without the worker is the Mac's, and isn't it.
func TestTerminalOnAWorkersUnknownWindow(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	startOnWorker(t, s)
	bg := context.Background()
	if _, err := s.WorkerTmux.Run(bg, "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand-there", "cat"); err != nil {
		t.Fatal(err)
	}
	var w unknownWindow
	s.WaitFor("the worker's unknown window", func() bool {
		for _, x := range unknownNow(s) {
			if x.Name == "by-hand-there" {
				w = x
				return true
			}
		}
		return false
	})
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	dial := func(q string) (*websocket.Conn, *http.Response, error) {
		h := http.Header{"Origin": {s.URL}}
		return websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/api/term?cols=100&rows=30&"+q,
			&websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	}
	if code, status := closedWith(t, s, "window="+url.QueryEscape(w.ID)); code != 4000 && status != http.StatusNotFound {
		t.Errorf("the worker's window without its worker: closed with %d, refused with %d", code, status)
	}
	if code, status := closedWith(t, s, "worker=cf-test&window="+url.QueryEscape("@999")); code != 4000 {
		t.Errorf("no such window on the worker: closed with %d, refused with %d; want 4000", code, status)
	}
	s.WorkerDown(true)
	if code, status := closedWith(t, s, "worker=cf-test&window="+url.QueryEscape("@999")); code != 4002 {
		t.Errorf("a window not listed on a worker that can't be reached: closed with %d, refused with %d; want 4002", code, status)
	}
	s.WorkerDown(false)
	c, _, err := dial("window=" + url.QueryEscape(w.ID) + "&worker=cf-test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	if err := c.Write(ctx, websocket.MessageBinary, []byte("typed-there\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for strings.Count(seen.String(), "typed-there") < 2 { // the echo, then cat's copy
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading: %v (got %q)", err, seen.String())
		}
		seen.Write(data)
	}
}
