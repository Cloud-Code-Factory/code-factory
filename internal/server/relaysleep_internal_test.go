package server

import (
	"testing"
	"time"
)

// A tick that comes on time is no sleep; one whose wall clock jumped well past it is.
func TestSleptByTheWallClock(t *testing.T) {
	last := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	if slept(last, last.Add(sleepCheck+time.Second), sleepCheck) {
		t.Error("a late tick counted as sleep")
	}
	if !slept(last, last.Add(20*time.Minute), sleepCheck) {
		t.Error("20 minutes gone between ticks didn't count as sleep")
	}
}
