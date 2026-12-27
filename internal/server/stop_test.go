package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

func startWorking(t *testing.T, s *testharness.Server) job {
	t.Helper()
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	return j
}

func jobWindow(t *testing.T, s *testharness.Server, name string) (tmux.Window, bool) {
	t.Helper()
	ws, err := s.Tmux.Windows(context.Background(), "code-factory")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ws, func(w tmux.Window) bool { return w.Name == name })
	if i < 0 {
		return tmux.Window{}, false
	}
	return ws[i], true
}

func released(s *testharness.Server, number string) bool {
	for _, w := range ghWrites(s) {
		if slices.Equal(w, []string{"issue", "edit", number, "--repo", "acme/widgets", "--remove-label", "in-progress"}) {
			return true
		}
	}
	return false
}

// releaseComments is the body of each comment posted on the issue that says a claim came off.
func releaseComments(s *testharness.Server, number string) []string {
	var out []string
	for _, w := range ghWrites(s) {
		if w[1] == "comment" && w[2] == number && strings.Contains(flagValue(w, "--body"), "released this") {
			out = append(out, flagValue(w, "--body"))
		}
	}
	return out
}

func stateJob(t *testing.T, s *testharness.Server, id string) (job, jobsState) {
	t.Helper()
	var st jobsState
	s.GetJSON("/api/state", &st)
	i := slices.IndexFunc(st.Jobs, func(j job) bool { return j.ID == id })
	if i < 0 {
		t.Fatalf("no job %s in %+v", id, st.Jobs)
	}
	return st.Jobs[i], st
}

// Stop kills the job's window and takes in-progress off its spec, which goes back in the queue; the worktree and
// branch stay. A stopped job isn't a failed one.
func TestStopKillsTheWindowAndReleasesTheClaim(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	if _, ok := jobWindow(t, s, j.Name); !ok {
		t.Fatal("no window before Stop")
	}

	code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`)
	if code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if _, ok := jobWindow(t, s, j.Name); ok {
		t.Error("the job's window is still there")
	}
	want := "<!-- code-factory:claim -->\nCode Factory released this: job `" + j.Name + "` was stopped."
	if got := releaseComments(s, "3"); !slices.Equal(got, []string{want}) {
		t.Errorf("release comments %q, want %q", got, want)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off: %q", ghWrites(s))
	}
	got, st := stateJob(t, s, j.ID)
	if got.Status != "stopped" || got.Error != "" {
		t.Errorf("job after Stop: %+v", got)
	}
	if len(st.Repos[0].Queue) != 1 || st.Repos[0].Queue[0].Number != 3 {
		t.Errorf("the spec isn't back in the queue: %+v", st.Repos[0].Queue)
	}
	if _, err := os.Stat(j.Worktree); err != nil {
		t.Errorf("worktree gone: %v", err)
	}
	if err := exec.Command("git", "-C", folder, "rev-parse", "--verify", "--quiet", "refs/heads/"+j.Branch).Run(); err != nil {
		t.Errorf("branch %s gone: %v", j.Branch, err)
	}

	// Stopping it again, or a job that isn't there, is refused and touches nothing.
	writes := len(ghWrites(s))
	code, b = s.Post("/api/stop", `{"id":"`+j.ID+`"}`)
	refusals.Check(t, "stopNotRunning", code, b)
	if code, b := s.Post("/api/stop", `{"id":"nope"}`); code != http.StatusNotFound {
		t.Errorf("unknown job: %d %s", code, b)
	}
	if n := len(ghWrites(s)); n != writes {
		t.Errorf("gh writes after refused stops: %q", ghWrites(s)[writes:])
	}
}

// When the server and the job's window both die, the restarted server marks the job failed and releases its claim.
func TestRestartFailsAJobWhoseWindowIsGone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	w, _ := jobWindow(t, s, j.Name)
	s.Kill()
	if err := s.Tmux.KillWindow(context.Background(), w.ID); err != nil {
		t.Fatal(err)
	}
	s.Restart()

	got, st := stateJob(t, s, j.ID)
	if got.Status != "failed" || got.Error == "" {
		t.Errorf("job after restart: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off: %q", ghWrites(s))
	}
	if len(st.Repos[0].Queue) != 1 {
		t.Errorf("the spec isn't back in the queue: %+v", st.Repos[0].Queue)
	}
}

// Restarting the server while a job's window is alive keeps the job running and shown, its claim on. A window the
// server doesn't know about is listed in the state, and never touched: not by the restart, not by Stop.
func TestRestartKeepsLiveJobsAndLeavesUnknownWindowsAlone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	if _, err := s.Tmux.Run(context.Background(), "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	writes := len(ghWrites(s))
	s.Restart()

	got, _ := stateJob(t, s, j.ID)
	if got.Status != "working" {
		t.Errorf("job after restart: %+v", got)
	}
	if w := ghWrites(s); len(w) != writes {
		t.Errorf("gh writes on restart: %q", w[writes:])
	}
	if w, ok := jobWindow(t, s, j.Name); !ok || w.Dead {
		t.Errorf("the job's window: %+v %v", w, ok)
	}

	var st struct {
		UnknownWindows []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"unknownWindows"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.UnknownWindows) != 1 || st.UnknownWindows[0].Name != "by-hand" {
		t.Errorf("unknown windows: %+v", st.UnknownWindows)
	}

	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if w, ok := jobWindow(t, s, "by-hand"); !ok || w.Dead {
		t.Errorf("the unknown window was touched: %+v %v", w, ok)
	}
	s.Restart()
	if _, ok := jobWindow(t, s, "by-hand"); !ok {
		t.Error("the unknown window didn't survive a restart")
	}
}

// When tmux can't be read, the state says so (unknownWindows null) rather than listing no windows, so the page
// doesn't take a failed read for every window gone. Read again, the windows are back; none at all is [].
func TestUnknownWindowsAreNullWhenTmuxCantBeRead(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true})
	unknown := func() string {
		var st map[string]json.RawMessage
		s.GetJSON("/api/state", &st)
		return string(st["unknownWindows"])
	}
	if got := unknown(); got != "[]" {
		t.Errorf("unknown windows with none: %s", got)
	}
	startWorking(t, s)
	if _, err := s.Tmux.Run(context.Background(), "new-window", "-d", "-t", "=code-factory:", "-n", "by-hand", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	s.BreakTmuxReads(true)
	if got := unknown(); got != "null" {
		t.Errorf("unknown windows when tmux can't be read: %s", got)
	}
	s.BreakTmuxReads(false)
	var st struct {
		UnknownWindows []struct {
			Name string `json:"name"`
		} `json:"unknownWindows"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.UnknownWindows) != 1 || st.UnknownWindows[0].Name != "by-hand" {
		t.Errorf("unknown windows once tmux reads again: %+v", st.UnknownWindows)
	}
}

// A Stop whose claims GitHub refused names each issue it refused, and only those; the job has stopped all the same.
func TestStopNamesTheClaimsGitHubRefused(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedGroup(t, testharness.Options{})
	s.Refuse("acme/widgets", 12, false, true)
	s.Refuse("acme/widgets", 13, false, true)
	_, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`)
	for n, named := range map[string]bool{"#11:": false, "#12:": true, "#13:": true} {
		if strings.Contains(string(b), n) != named {
			t.Errorf("stop said %s; names %s: want %v", b, n, named)
		}
	}
	if got, _ := stateJob(t, s, j.ID); got.Status != "stopped" {
		t.Errorf("job after Stop: %+v", got)
	}
	if _, ok := jobWindow(t, s, j.Name); ok {
		t.Error("the job's window is still there")
	}
}
