package server_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// A job's session on the Mac runs at nice 10, and so does what it starts; everything else keeps the priority
// Code Factory was started with. These tests may run in a job themselves, at nice 10 already: so each looks at what the
// test has too.

// jobNice is the nice value a job's processes have.
const jobNice = 10

// niceOf is the nice value of the process pid.
func niceOf(t *testing.T, pid int) int {
	t.Helper()
	out, err := exec.Command("ps", "-o", "nice=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("ps %d: %v", pid, err)
	}
	return niceIn(t, string(out))
}

func niceIn(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		t.Fatalf("a nice value: %v", err)
	}
	return n
}

// childNice is the nice value of a command the session sessionID, in the window name, runs now.
func childNice(t *testing.T, s *testharness.Server, name, sessionID string) int {
	t.Helper()
	runs := strings.Count(s.ShellOutput(sessionID), "\nexit ")
	s.TypeInto(name, "!sh ps -o nice= -p $$")
	s.WaitFor("the session's command", func() bool { return strings.Count(s.ShellOutput(sessionID), "\nexit ") > runs })
	out := s.ShellOutput(sessionID)
	out = out[strings.LastIndex(out, "$ "):]
	_, out, _ = strings.Cut(out, "\n")
	out, _, _ = strings.Cut(out, "\nexit ")
	return niceIn(t, out)
}

func tmuxPID(t *testing.T, s *testharness.Server) int {
	t.Helper()
	pid, err := s.Tmux.ServerPID(context.Background())
	if err != nil || pid == 0 {
		t.Fatalf("the tmux server: %d %v", pid, err)
	}
	return pid
}

// What a job's session starts runs at the lower priority, once resumed too. The tmux server and a blank terminal's
// commands, opened before the job or after it, don't.
func TestAJobsProcessesGiveWayToTheRest(t *testing.T) {
	testharness.Parallel(t)
	own := niceOf(t, os.Getpid())
	lower := max(own, jobNice)
	s, j := startedJobOnAnAccount(t)
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	if n := childNice(t, s, j.Name, j.SessionID); n != lower {
		t.Errorf("a job's command runs at nice %d, want %d", n, lower)
	}
	if n := niceOf(t, tmuxPID(t, s)); n != own {
		t.Errorf("the tmux server runs at nice %d, want %d", n, own)
	}
	shell := openBlank(t, s, "acme/widgets", "shell")
	file := filepath.Join(t.TempDir(), "nice")
	s.TypeInto(shell.Name, fmt.Sprintf("sh -c 'ps -o nice= -p $$' > %s.part; mv %s.part %s", file, file, file))
	s.WaitFor("the shell's command", func() bool { _, err := os.Stat(file); return err == nil })
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if n := niceIn(t, string(b)); n != own {
		t.Errorf("a blank shell's command runs at nice %d, want %d", n, own)
	}

	hadATurn(s, j)
	stopJob(t, s, j.ID)
	runs := len(s.ClaudeRuns())
	code, r, body := resume(t, s, j.ID)
	if code != http.StatusOK {
		t.Fatalf("resume: %d %s", code, body)
	}
	s.WaitFor("the resumed session", func() bool { return len(s.ClaudeRuns()) > runs })
	if n := childNice(t, s, r.Name, r.SessionID); n != lower {
		t.Errorf("a resumed job's command runs at nice %d, want %d", n, lower)
	}
}

// A Claude terminal opened by hand, to triage an issue too, keeps its priority.
func TestAClaudeTerminalKeepsItsPriority(t *testing.T) {
	testharness.Parallel(t)
	own := niceOf(t, os.Getpid())
	s, _ := widgets(t, testharness.Options{})
	for _, body := range []string{
		`{"repo":"acme/widgets","kind":"claude"}`,
		`{"repo":"acme/widgets","kind":"claude","issue":4}`,
	} {
		term := openOn(t, s, body)
		s.WaitFor("claude", func() bool { return strings.Contains(s.Screen(term.Name), "fake claude: session") })
		w, ok := jobWindow(t, s, term.Name)
		if !ok {
			t.Fatalf("no window for %s", body)
		}
		pids, err := s.Tmux.PanePIDs(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n := niceOf(t, pids[w.Pane]); n != own {
			t.Errorf("%s runs at nice %d, want %d", body, n, own)
		}
	}
}

// A job on a worker keeps its priority.
func TestAJobOnAWorkerKeepsItsPriority(t *testing.T) {
	testharness.Parallel(t)
	own := niceOf(t, os.Getpid())
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	s.WaitFor("the session", func() bool { return len(s.ClaudeRuns()) == 1 })
	ctx := context.Background()
	ws, err := s.WorkerTmux.Windows(ctx, "code-factory")
	i := slices.IndexFunc(ws, func(w tmux.Window) bool { return w.Name == j.Name })
	if err != nil || i < 0 {
		t.Fatalf("the worker's windows: %+v %v", ws, err)
	}
	pids, err := s.WorkerTmux.PanePIDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := niceOf(t, pids[ws[i].Pane]); n != own {
		t.Errorf("job %s on a worker runs at nice %d, want %d", j.Name, n, own)
	}
}

// When the priority can't be set the job runs all the same, and the log says so, naming it. Here the tmux server has
// been given a lower priority than a job's, which only root may raise again.
func TestAJobWhosePriorityCantBeSetStartsAnyway(t *testing.T) {
	testharness.Parallel(t)
	if os.Geteuid() == 0 {
		t.Skip("root may set any priority")
	}
	s, _ := widgets(t, testharness.Options{})
	openBlank(t, s, "acme/widgets", "shell") // starts the tmux server
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, tmuxPID(t, s), 19); err != nil {
		t.Fatal(err)
	}
	j := startedIn(t, s, "acme/widgets")
	if n := childNice(t, s, j.Name, j.SessionID); n != 19 {
		t.Skipf("this user may raise a priority: the job runs at nice %d", n)
	}
	s.WaitFor("the problem to be logged", func() bool { // its file goes once it is
		files, _ := filepath.Glob(filepath.Join(s.Dir, "launch", "*"))
		return len(files) == 0
	})
	if got, _ := status(s, j.ID); got != "working" {
		t.Errorf("the job is %q", got)
	}
	log := s.KillAndLog()
	if strings.Count(log, "lower priority") != 1 || !strings.Contains(log, "job="+j.Name) {
		t.Errorf("log:\n%s", log)
	}
}
