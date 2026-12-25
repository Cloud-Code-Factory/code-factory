package login

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
)

// Killing a login whose claude has already gone is no error: the exit it had stands.
func TestKillingAGoneProcessGroupIsProcessDone(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if err := killGroup(cmd.Process.Pid); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("killGroup of a gone process: %v, want os.ErrProcessDone", err)
	}
}

// claude exiting 0 is a sign-in, even when the timeout or a Cancel fired as it exited and Wait says so.
func TestAnExitZeroIsSignedInWhateverWaitSays(t *testing.T) {
	ok := exec.Command("true")
	if err := ok.Run(); err != nil {
		t.Fatal(err)
	}
	for _, waitErr := range []error{nil, context.DeadlineExceeded, errors.New("no such process")} {
		if why := failure("claude auth login", waitErr, ok.ProcessState, "the sign-in timed out"); why != "" {
			t.Errorf("exit 0, Wait %v: failed %q, want signed in", waitErr, why)
		}
	}
	bad := exec.Command("false")
	err := bad.Run()
	if why := failure("claude auth login", err, bad.ProcessState, ""); why == "" {
		t.Error("exit 1: signed in, want failed")
	}
	if why := failure("claude auth login", context.DeadlineExceeded, nil, "the sign-in timed out"); why != "the sign-in timed out" {
		t.Errorf("killed at the timeout: %q, want the timeout", why)
	}
}
