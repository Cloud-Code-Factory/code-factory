package server_test

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A session that ends on its own (it exited, or crashed) is a failed job: its window goes and its claims are
// released, so the spec is back in the queue.
func TestASessionThatEndsIsAFailedJob(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!exit")
	s.WaitFor("a failed job", func() bool { return jobByID(s, j.ID).Status == "failed" })
	got := jobByID(s, j.ID)
	if !got.Failed || got.Live || !strings.Contains(got.Error, "ended") {
		t.Errorf("job: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("claims not released: %q", ghWrites(s))
	}
	if _, ok := jobWindow(t, s, j.Name); ok {
		t.Error("its window is still there")
	}
}

// A session that ended while code-factory was down is a failed job once it is back.
func TestRestartFailsAJobWhoseSessionEnded(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.Kill()
	s.TypeInto(j.Name, "!exit")
	s.WaitFor("the session to end", func() bool { w, ok := jobWindow(t, s, j.Name); return ok && w.Dead })
	s.Restart()

	got := jobByID(s, j.ID)
	if got.Status != "failed" || !strings.Contains(got.Error, "ended") {
		t.Errorf("job after restart: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("claims not released: %q", ghWrites(s))
	}
}

// Send types a line into a running job's session and presses Enter. A job that isn't there is 404; nothing is
// typed into a session showing a prompt (409), and an empty line is refused (400).
func TestSendTypesALineIntoTheSession(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"please add tests"}`); code != 200 {
		t.Fatalf("send: %d %s", code, b)
	}
	s.WaitFor("the line typed", func() bool { return strings.Contains(s.Screen(j.Name), "got: please add tests") })

	if code, b := s.Post("/api/send", `{"id":"nope","text":"hi"}`); code != 404 {
		t.Errorf("unknown job: %d %s", code, b)
	}
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"  "}`); code != 400 {
		t.Errorf("empty line: %d %s", code, b)
	}
	s.TypeInto(j.Name, "!ask-quiet")
	s.WaitFor("the prompt", func() bool { return strings.Contains(s.Screen(j.Name), "Do you want to proceed?") })
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"proceed-anyway"}`); code != 409 {
		t.Errorf("send into a prompt: %d %s", code, b)
	}
	if typed(s, j.SessionID, "proceed-anyway") {
		t.Error("typed into the prompt")
	}
}
