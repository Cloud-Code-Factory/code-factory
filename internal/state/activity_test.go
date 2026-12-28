package state

import (
	"path/filepath"
	"testing"
	"time"
)

// Each kind of activity is kept with its time, and what isn't activity leaves the time as it was.
func TestActivity(t *testing.T) {
	now := time.Date(2026, 3, 10, 2, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := openAt(path, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if !s.LastActivity().IsZero() {
		t.Fatalf("a new state has activity: %v", s.LastActivity())
	}
	step := func(what string, active bool, change func() error) {
		t.Helper()
		now = now.Add(time.Minute)
		before := s.LastActivity()
		if err := change(); err != nil {
			t.Fatal(err)
		}
		if got := s.LastActivity(); active && !got.Equal(now) || !active && !got.Equal(before) {
			t.Errorf("%s at %v: last active %v, before it %v", what, now, got, before)
		}
	}
	put := func(id string, to Status) func() error {
		return func() error { return s.Put(Job{ID: id, Status: to}) }
	}
	move := func(id string, to Status) func() error {
		return func() error {
			_, _, err := s.Update(id, func(j *Job) bool { j.Status = to; return true })
			return err
		}
	}
	step("a job starting", true, put("a", Working))
	step("it going on running", false, move("a", Working))
	step("its turn ending", false, move("a", TurnEnded))
	step("it working again", false, move("a", Working))
	step("it starting to need you", true, move("a", NeedsYou))
	step("the wait going on", false, move("a", NeedsYou))
	step("the wait becoming another", false, move("a", Stalled))
	step("the wait answered", false, move("a", Working))
	step("its pull request waiting", true, move("a", AwaitingMerge))
	step("the merge clicked", false, move("a", Merging))
	step("the merge done", true, move("a", Merged))
	step("dismissing it", false, func() error {
		_, _, err := s.Update("a", func(j *Job) bool { j.Dismissed = true; return true })
		return err
	})
	step("another starting", true, put("b", Working))
	step("it failing", true, move("b", Failed))
	step("it being resumed", true, move("b", Working))
	step("it failing again", true, move("b", Failed))
	step("one that fails to start", true, put("c", Failed))
	step("a third", true, put("d", AwaitingMerge))
	step("its merge getting stuck", true, move("d", MergeStuck))
	step("it being stopped", true, move("d", Stopped))

	wait := func(kind string) func() error {
		return func() error {
			_, err := s.UpdateTerminal("t", func(x *Terminal) { x.WaitKind = kind })
			return err
		}
	}
	step("a terminal opening", false, func() error { return s.PutTerminal(Terminal{ID: "t", Kind: TermClaude}) })
	step("it starting to need you", true, wait("trust"))
	step("its wait going on", false, wait("screen"))
	step("its wait answered", false, wait(""))
	step("it needing you again", true, wait("screen"))

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.LastActivity().Equal(s.LastActivity()) {
		t.Errorf("after a restart: %v, want %v", again.LastActivity(), s.LastActivity())
	}
}
