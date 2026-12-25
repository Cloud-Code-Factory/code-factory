package login_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
)

// gh's one-time code is read in each way gh prints it, bold or not, and never from half of it.
func TestOneTimeCode(t *testing.T) {
	for out, want := range map[string]string{
		"\n! First copy your one-time code: ABCD-1234\n":                                   "ABCD-1234",
		"\x1b[0;33m!\x1b[0m First copy your one-time code: \x1b[0;1;39mABCD-1234\x1b[0m\n": "ABCD-1234",
		"! One-time code (ABCD-1234) copied to clipboard\n":                                "ABCD-1234",
		"! First copy your one-time code: ABCD-12":                                         "",
		"! First copy your one-time code: \nWXYZ-9876":                                     "",
		"Welcome to HOST-0001\n":                                                           "",
	} {
		if got := login.OneTimeCode(out); got != want {
			t.Errorf("OneTimeCode(%q) = %q, want %q", out, got, want)
		}
	}
}

// A sign-in nobody finishes ends by itself, saying so: with no code from GitHub, or with the code never entered.
func TestAGitHubSignInTimesOut(t *testing.T) {
	for name, c := range map[string]struct {
		script        string
		timeout, link time.Duration
		want          string
	}{
		"no code":     {"sleep 30", time.Minute, 200 * time.Millisecond, "gh gave no one-time code within 200ms"},
		"not entered": {"echo 'one-time code: ABCD-1234'; sleep 30", time.Second, time.Minute, "the sign-in timed out"},
	} {
		t.Run(name, func(t *testing.T) {
			m := &login.Manager{GitHub: true, Timeout: c.timeout, LinkTimeout: c.link, Remote: func(ctx context.Context, _, _ string) *exec.Cmd {
				return exec.CommandContext(ctx, "/bin/sh", "-c", c.script)
			}}
			defer m.Close()
			at := login.Target{Worker: "mini"}
			if _, err := m.StartAt(at); err != nil {
				t.Fatal(err)
			}
			var st login.State
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && st.Phase != login.Failed; time.Sleep(20 * time.Millisecond) {
				st, _ = m.StateAt(at)
			}
			if st.Phase != login.Failed || strings.TrimSpace(st.Error) != c.want {
				t.Errorf("%+v, want failed: %s", st, c.want)
			}
		})
	}
}
