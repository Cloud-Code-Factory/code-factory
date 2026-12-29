package slowness_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/slowness"
)

// call makes one tmux call that takes as long as took.
func call(m *slowness.Mac, took time.Duration, answered bool) {
	ended := m.Begin()
	time.Sleep(took)
	ended(answered)
	synctest.Wait()
}

func want(t *testing.T, m *slowness.Mac, slow bool, when string) {
	t.Helper()
	synctest.Wait()
	if m.Slow() != slow {
		t.Errorf("slow is %v %s", !slow, when)
	}
}

func TestTwoLateCallsInARowMakeTheMacSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := logtest.Capture(t)
		m := &slowness.Mac{}
		call(m, 6*time.Second, true)
		call(m, 4*time.Second, true)
		call(m, 6*time.Second, false)
		want(t, m, false, "after late calls with one in time between them")
		call(m, time.Second, false) // given up by its caller: neither late nor in time
		ended := m.Begin()
		time.Sleep(4 * time.Second)
		want(t, m, false, "before the second call in a row is late")
		time.Sleep(2 * time.Second)
		want(t, m, true, "once it is, though it hasn't ended")
		ended(false)
		call(m, 20*time.Second, false)
		if all := log.All(); len(all) != 1 {
			t.Errorf("logged: %v", all)
		}
	})
}

func TestAMinuteOfCallsInTimeEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := logtest.Capture(t)
		m := &slowness.Mac{}
		call(m, 6*time.Second, true)
		call(m, 6*time.Second, true)
		time.Sleep(50 * time.Second)
		call(m, 0, true)
		want(t, m, true, "50 seconds after the last late call")
		stuck := m.Begin()
		time.Sleep(20 * time.Second)
		call(m, 0, true)
		want(t, m, true, "while a late call hasn't ended")
		stuck(false)
		time.Sleep(59 * time.Second)
		call(m, 0, true)
		want(t, m, true, "59 seconds after another late call")
		time.Sleep(2 * time.Second)
		want(t, m, true, "with no call in time since the minute was up")
		call(m, 0, true)
		want(t, m, false, "after a minute of calls in time")
		if all := log.All(); len(all) != 2 {
			t.Errorf("logged: %v", all)
		}
	})
}

// Whoever asked is told once as the Mac becomes slow and once as it recovers, when Slow already says so.
func TestAChangeIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &slowness.Mac{}
		var told []bool
		m.OnChange(func() { told = append(told, m.Slow()) })
		for range 3 {
			call(m, 6*time.Second, true)
		}
		time.Sleep(time.Minute)
		call(m, 0, true)
		call(m, 0, true)
		if !slices.Equal(told, []bool{true, false}) {
			t.Errorf("told %v, want slow, then not", told)
		}
	})
}
