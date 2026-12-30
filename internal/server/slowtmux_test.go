package server_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// stateWithin is the state, which must be answered well within one tmux time limit.
func stateWithin(t *testing.T, s *testharness.Server, limit time.Duration) terminalsState {
	t.Helper()
	var st terminalsState
	start := time.Now()
	s.StateNow(&st)
	if took := time.Since(start); took > limit {
		t.Errorf("the state took %v while tmux hung, want under %v", took, limit)
	}
	return st
}

// While the Mac's tmux gives no answer, the state is answered at once from what was last read, an action stuck on tmux
// beside it or not. Once the reads time out the windows are unknown, and the open terminals stay on the list; a tmux
// that answers again is read again.
func TestTheStateIsAnsweredWhileTmuxHangs(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true, TmuxLimit: 5 * time.Second})
	j := startWorking(t, s)
	shell := openBlank(t, s, "acme/widgets", "shell")
	claude := openBlank(t, s, "acme/widgets", "claude")
	if _, err := s.Tmux.Run(context.Background(), "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the window opened by hand", func() bool { return len(terminalsNow(t, s).UnknownWindows) == 1 })

	s.HangTmux()
	stopped := make(chan int, 1)
	go func() {
		code, _ := s.Post("/api/stop", `{"id":"`+j.ID+`"}`)
		stopped <- code
	}()
	const quick = 2 * time.Second // each tmux call has 5
	sawNull := false
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		st := stateWithin(t, s, quick)
		if len(st.Terminals) != 2 || st.Terminals[0].ID != shell.ID || st.Terminals[1].ID != claude.ID {
			t.Fatalf("terminals while tmux hangs: %+v", st.Terminals)
		}
		if st.UnknownWindows == nil {
			sawNull = true
		} else if len(st.UnknownWindows) != 1 {
			t.Fatalf("unknown windows while tmux hangs: %+v", st.UnknownWindows)
		}
	}
	if !sawNull {
		t.Error("the windows still pass for read after the reads timed out")
	}
	s.MendTmux()
	select {
	case <-stopped:
	case <-time.After(60 * time.Second):
		t.Fatal("Stop never returned")
	}
	s.WaitFor("the windows to be read again", func() bool {
		st := terminalsNow(t, s)
		return len(st.Terminals) == 2 && st.UnknownWindows != nil
	})
}

// A tmux that answers late, as a busy Mac's does, holds up no state read either, and what it says still counts: a
// terminal that ended by itself comes off the list.
func TestATerminalThatEndedComesOffTheListWhileTmuxIsLate(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	bt := openBlank(t, s, "acme/widgets", "shell")
	keep := openBlank(t, s, "acme/widgets", "shell")
	s.DelayTmux(1500*time.Millisecond, "list-windows", "list-panes")
	s.TypeInto(bt.Name, "exit")
	s.WaitFor("the ended terminal to come off the list", func() bool {
		st := stateWithin(t, s, time.Second)
		return len(st.Terminals) == 1 && st.Terminals[0].ID == keep.ID
	})
}

// What an action did to the windows is in the state as soon as it returns, though no read of tmux has come back since:
// a terminal opened and closed, a job stopped, and none of their windows left as unknown ones.
func TestAnActionsWindowsShowBeforeTheNextRead(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	j := startWorking(t, s)
	bt := openBlank(t, s, "acme/widgets", "shell")
	s.WaitFor("both windows to be read", func() bool {
		return resourcesNow(s).Terminals[0].Resources != nil
	})
	s.HangTmux("list-panes") // the background reads stop here, after the windows
	awaitTmuxRead()
	opened := openBlank(t, s, "acme/widgets", "shell")
	if st := terminalsNow(t, s); len(st.Terminals) != 2 || st.Terminals[1].ID != opened.ID || len(st.UnknownWindows) != 0 {
		t.Errorf("after Open: %+v %+v", st.Terminals, st.UnknownWindows)
	}
	if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	st := terminalsNow(t, s)
	if len(st.Terminals) != 1 || st.Terminals[0].ID != opened.ID || st.UnknownWindows == nil || len(st.UnknownWindows) != 0 {
		t.Errorf("after Close and Stop: %+v %+v", st.Terminals, st.UnknownWindows)
	}
}

// notResponding is the reason given for typing nothing into a session that gives no answer.
const notResponding = "the session isn't responding: try again in a moment"

// slowLimit is the time limit on a tmux call in these tests.
const slowLimit = 2 * time.Second

// slowJob is a job at work on a Mac whose tmux can be made to hang.
func slowJob(t *testing.T, repo testharness.Repo) (*testharness.Server, job) {
	t.Helper()
	repo.Name, repo.Folder = "acme/widgets", testharness.GitRepo(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true, TmuxLimit: slowLimit, Repos: []testharness.Repo{repo}})
	return s, startedIn(t, s, "acme/widgets")
}

// hooksIn waits until n hook posts have been answered.
func hooksIn(t *testing.T, s *testharness.Server, n int) {
	t.Helper()
	s.WaitFor("the hook", func() bool { return len(s.HookPosts()) == n })
}

// A turn that ends while tmux hangs isn't ended then, nor is a "needs you" sent for the idle prompt. It ends once the
// screen can be read, after the normal grace: the Stop hook said that the background tasks of the one before were done.
func TestATurnThatEndsWhileTmuxHangsEndsOnceItAnswers(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	s.TypeInto(j.Name, "!stop-bg-unseen")
	hooksIn(t, s, 1)
	s.HangTmux()
	s.TypeInto(j.Name, "!notify idle_prompt")
	hooksIn(t, s, 2)
	s.TypeInto(j.Name, "!stop")
	hooksIn(t, s, 3)
	time.Sleep(2 * slowLimit)
	if got, st := status(s, j.ID); got != "working" || len(st.NeedsYou) != 0 {
		t.Errorf("while tmux hangs: %q %+v", got, st.NeedsYou)
	}
	s.MendTmux()
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	if n := s.Notifications(); len(n) != 0 {
		t.Errorf("notified: %q", n)
	}
}

// The turn's last line is the one its Stop hook gave while the screen couldn't be read, with no transcript to read it from.
func TestATurnThatEndsWhileTmuxHangsKeepsItsLastLine(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{Merge: "auto"})
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
	s.HangTmux()
	s.TypeInto(j.Name, "!stop MERGE STUCK: CI still fails")
	hooksIn(t, s, 2)
	if got := jobByID(s, j.ID).Status; got != "merging" {
		t.Errorf("while tmux hangs: %q", got)
	}
	s.TypeInto(j.Name, "!clear") // nor does the screen have it any more
	s.MendTmux()
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != "CI still fails" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
}

// A session that ends while tmux hangs still fails its job once tmux answers, and a tmux server that stopped is the
// reason given; until then the job keeps its status.
func TestASessionThatEndsWhileTmuxHangsStillFailsItsJob(t *testing.T) {
	testharness.Parallel(t)
	for name, try := range map[string]struct {
		end func(*testharness.Server, job)
		why string
	}{
		"the session": {func(s *testharness.Server, j job) { s.TypeInto(j.Name, "!exit") }, "its session ended"},
		"the server": {func(s *testharness.Server, _ job) {
			if _, err := s.Tmux.Run(context.Background(), "kill-server"); err != nil {
				t.Error(err)
			}
		}, "the tmux server stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			s, j := slowJob(t, testharness.Repo{})
			time.Sleep(4 * testharness.ScreenCheck) // its server's pid has been read
			s.HangTmux()
			try.end(s, j)
			time.Sleep(2 * slowLimit)
			if got := jobByID(s, j.ID).Status; got != "working" {
				t.Errorf("while tmux hangs: %q", got)
			}
			s.MendTmux()
			s.WaitFor("the job to fail", func() bool { return jobByID(s, j.ID).Status == "failed" })
			if got := workerJobNow(t, s, j.ID).Error; !strings.Contains(got, try.why) {
				t.Errorf("why: %q, want %q", got, try.why)
			}
		})
	}
}

// Send types nothing into a session that isn't responding, and says so; tried again once it responds, it goes in once.
func TestSendIsRefusedWhileTmuxHangs(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	s.HangTmux()
	body := `{"id":"` + j.ID + `","text":"add-tests"}`
	if code, b := s.Post("/api/send", body); code != http.StatusConflict || !strings.Contains(errorOf(t, b), notResponding) {
		t.Errorf("send while tmux hangs: %d %s", code, b)
	}
	s.MendTmux()
	if code, b := s.Post("/api/send", body); code != http.StatusOK {
		t.Fatalf("send: %d %s", code, b)
	}
	s.WaitFor("the line", func() bool { return typed(s, j.SessionID, "add-tests") })
	time.Sleep(4 * testharness.ScreenCheck)
	if n := timesTyped(s, j.SessionID, "add-tests"); n != 1 {
		t.Errorf("typed %d times", n)
	}
}

// The merge step, due while tmux hangs, is typed once tmux answers, and only once.
func TestTheNextStepIsTakenOnceTmuxAnswers(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	s.HangTmux()
	setMerge(t, s, "acme/widgets", "auto")
	time.Sleep(2 * slowLimit)
	if got := jobByID(s, j.ID).Status; got != "awaiting-merge" {
		t.Errorf("while tmux hangs: %q", got)
	}
	s.MendTmux()
	s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
	time.Sleep(4 * testharness.ScreenCheck)
	if n := timesTyped(s, j.SessionID, "/code-factory:merge"); n != 1 {
		t.Errorf("the merge step was typed %d times", n)
	}
}

// A step whose typing got no answer may have gone in: the job waits for you, and it isn't typed again.
func TestAStepThatMayHaveBeenTypedIsntTypedAgain(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	s.HangTmux("send-keys")
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("stalled", func() bool { return jobByID(s, j.ID).Status == "stalled" })
	s.MendTmux()
	time.Sleep(10 * testharness.ScreenCheck)
	if got, st := status(s, j.ID); got != "stalled" || len(st.NeedsYou) != 1 || !strings.Contains(st.NeedsYou[0].Why, "stopped responding") {
		t.Errorf("after tmux answers: %q %+v", got, st.NeedsYou)
	}
	if typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Errorf("typed again: %q", s.Typed(j.SessionID))
	}
}

// A review terminal whose screen can't be read stays as it was, but for Merge, which isn't offered until it can.
func TestMergeIsntOfferedWhileTmuxHangs(t *testing.T) {
	testharness.Parallel(t)
	s, rt, _, _ := reviewed(t, testharness.Options{BreakableTmux: true, TmuxLimit: slowLimit}, gears)
	s.HangTmux("capture-pane")
	s.WaitFor("no Merge", func() bool { return !mergeViewOf(t, s, rt.ID).CanMerge })
	if code, b := clickMerge(t, s, rt.ID); code != http.StatusConflict || !strings.Contains(errorOf(t, b), notResponding) {
		t.Errorf("the click: %d %s", code, b)
	}
	nothingWaits(t, s)
	s.MendTmux()
	canMerge(t, s, rt.ID)
	if n := mergesTyped(s); n != 0 {
		t.Errorf("the merge line was typed %d times", n)
	}
}

// An open terminal stays open while tmux hangs, whatever is typed and wherever else its window is opened: it answers
// pings all the while, and types again once tmux answers.
func TestAnOpenTerminalStaysOpenWhileTmuxHangs(t *testing.T) {
	testharness.Parallel(t)
	s, j := slowJob(t, testharness.Repo{})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/api/term?cols=100&rows=30&job="+j.ID,
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}}, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	pongs, drawn := make(chan struct{}, 100), make(chan struct{}, 1)
	go func() {
		defer close(pongs)
		for {
			typ, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				select {
				case drawn <- struct{}{}:
				default:
				}
			} else if strings.Contains(string(b), "pong") {
				pongs <- struct{}{}
			}
		}
	}()
	<-drawn
	send := func(typ websocket.MessageType, what string) {
		t.Helper()
		if err := c.Write(ctx, typ, []byte(what)); err != nil {
			t.Fatal(err)
		}
	}
	ping := func() {
		t.Helper()
		send(websocket.MessageText, `{"type":"ping"}`)
		select {
		case _, open := <-pongs:
			if !open {
				t.Fatal("the terminal closed")
			}
		case <-time.After(slowLimit / 2):
			t.Error("no answer to a ping")
		}
	}

	s.HangTmux()
	send(websocket.MessageBinary, "lost\r")
	time.Sleep(100 * time.Millisecond) // tmux has been asked
	ping()
	if code, status := closedWith(t, s, "job="+j.ID); code != 0 || status != http.StatusServiceUnavailable {
		t.Errorf("opened again while tmux hangs: closed with %d, refused with %d; want a 503", code, status)
	}
	s.MendTmux()
	s.HangTmux("list-windows") // the window is found, and then its view can't be looked for
	if code, _ := closedWith(t, s, "job="+j.ID); code != websocket.StatusTryAgainLater {
		t.Errorf("its view couldn't be looked for: closed with %d", code)
	}
	s.MendTmux()
	s.FailTmux("list-windows")
	if code, _ := closedWith(t, s, "job="+j.ID); code != 4001 {
		t.Errorf("its view couldn't be read: closed with %d", code)
	}
	s.MendTmux()
	ping()
	send(websocket.MessageBinary, "hello\r")
	s.WaitFor("what is typed", func() bool { return slices.Contains(s.Typed(j.SessionID), "hello") })
}
