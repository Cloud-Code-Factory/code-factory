package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// macLate is how long a tmux call takes before it is late in these tests: well over what one takes on a loaded machine.
const macLate = 1500 * time.Millisecond

// macSlow is whether the console shows the Mac as slow.
func macSlow(s *testharness.Server) bool {
	var st struct {
		MacSlow bool `json:"macSlow"`
	}
	s.GetJSON("/api/state", &st)
	return st.MacSlow
}

// With no job running, a Mac whose tmux hangs becomes slow, and recovers once every call has been in time for a while.
// The log has one line for each, and none for the calls that timed out meanwhile.
func TestAMacWhoseTmuxHangsIsSlowUntilItKeepsUp(t *testing.T) {
	testharness.Parallel(t)
	const limit, recovery = 2 * macLate, 4 * time.Second
	s, _ := widgets(t, testharness.Options{BreakableTmux: true, TmuxLimit: limit, TmuxLate: macLate, SlowRecovery: recovery})
	awaitTmuxRead()
	if macSlow(s) {
		t.Fatal("slow before any call was late")
	}
	s.HangTmux()
	s.WaitFor("a slow Mac", func() bool { return macSlow(s) })
	time.Sleep(2 * limit) // calls time out
	mended := time.Now()
	s.MendTmux()
	s.WaitFor("the Mac to recover", func() bool { return !macSlow(s) })
	if took := time.Since(mended); took < recovery {
		t.Errorf("recovered after %v, want at least %v of calls in time", took, recovery)
	}
	log := s.KillAndLog()
	for line, n := range map[string]int{"the Mac is slow": 1, "the Mac is no longer slow": 1, "reading the tmux server's pid": 0, "deadline exceeded": 0} {
		if got := strings.Count(log, line); got != n {
			t.Errorf("%q is in the log %d times, want %d:\n%s", line, got, n, log)
		}
	}
}

// Calls that do answer, but late, make it slow too. Started again, Code Factory doesn't take the Mac for slow.
func TestASlowMacIsForgottenOnARestart(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{BreakableTmux: true, TmuxLate: macLate, SlowRecovery: time.Hour})
	s.DelayTmux(macLate + time.Second)
	s.WaitFor("a slow Mac", func() bool { return macSlow(s) })
	s.MendTmux()
	awaitTmuxRead()
	if !macSlow(s) {
		t.Error("no longer slow as soon as tmux answers in time")
	}
	s.Restart()
	awaitTmuxRead()
	if macSlow(s) {
		t.Error("slow after a restart, with every call in time")
	}
}

// A slow GitHub is no slow Mac.
func TestASlowGitHubIsNoSlowMac(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{GhDelay: macLate + 500*time.Millisecond, TmuxLate: macLate, SlowRecovery: time.Hour})
	time.Sleep(4 * macLate)
	if macSlow(s) {
		t.Error("slow as GitHub is")
	}
}
