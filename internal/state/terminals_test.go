package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A state file from before terminals could wait on you loads, its terminals waiting on nothing; a wait saved since is
// there after a restart, and one that ended leaves nothing in the file.
func TestATerminalsWaitIsKeptInTheStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	old := `{"jobs":[],"terminals":[{"id":"t1","repo":"acme/widgets","kind":"claude","name":"widgets-triage-9","window":"@1","pane":"%1","created":"2026-12-17T12:00:00Z","issue":9}]}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() (*Store, Terminal) {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := s.Terminal("t1")
		if !ok || got.Name != "widgets-triage-9" || got.Issue != 9 {
			t.Fatalf("the terminal: %+v %v", got, ok)
		}
		return s, got
	}
	s, got := open()
	if got.Waiting != "" || got.WaitKind != "" || !got.WaitSince.IsZero() {
		t.Errorf("an old file's terminal waits: %+v", got)
	}
	since := time.Date(2026, 12, 17, 12, 30, 0, 0, time.UTC)
	if _, err := s.UpdateTerminal("t1", func(x *Terminal) { x.Waiting, x.WaitKind, x.WaitSince = "a prompt", "screen", since }); err != nil {
		t.Fatal(err)
	}
	s, got = open()
	if got.Waiting != "a prompt" || got.WaitKind != "screen" || !got.WaitSince.Equal(since) {
		t.Errorf("after a restart: %+v", got)
	}
	if _, err := s.UpdateTerminal("t1", func(x *Terminal) { x.Waiting, x.WaitKind, x.WaitSince = "", "", time.Time{} }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "wait") {
		t.Errorf("an ended wait is still in the file: %s", b)
	}
}

// What a review terminal was opened to do, and whether its branch was there before it, hold after a restart.
func TestAReviewTerminalsFixAndBranchAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutTerminal(Terminal{ID: "t1", PullRequest: 20, Fix: true, HadBranch: true}); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Terminal("t1"); !ok || !got.Fix || !got.HadBranch {
		t.Errorf("after a restart: %+v %v", got, ok)
	}
}
