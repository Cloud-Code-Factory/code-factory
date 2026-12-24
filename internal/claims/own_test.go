package claims

import "testing"

func TestIsOwn(t *testing.T) {
	for body, want := range map[string]bool{
		Marker + "\nCode Factory claimed this for job `x`.":                                                                    true,
		Marker + "\r\nCode Factory released this: job `x` was stopped.":                                                        true,
		"Code Factory claimed this for job `x`, in the worktree `/w/my repos/x`.":                                              true,
		Marker + "\nCode Factory closed this: job `x` found it already built. Merged in #7; nothing is left.":                  true,
		"code-factory released this: job `x` was stopped.":                                                                     true,
		"Code Factory released this: job `x` was merged: https://github.com/acme/widgets/pull/12.":                             true,
		"Code Factory released this: job `x` failed: its turn ended with no pull request from a or b.\n":                       true,
		"Code Factory released this: job `x` failed: the tmux server on mini stopped (pid 41), ending its session.":            true,
		"Code Factory released this: job `x` failed: the tmux server stopped (pid 41), ending its session.":                    true,
		"Code Factory released this: job `x` failed: its pull request #12 was closed.":                                         true,
		"Code Factory released this: job `x` failed: its session had ended when Code Factory restarted.":                       true,
		"Code Factory released this: job `x` failed: its tmux server or session on mini was gone when Code Factory restarted.": true,

		"Code Factory released this: job `x` was stopped. Build it with a queue instead.":                           false,
		"Code Factory released this: job `x` was stopped.\n\nBuild it with a queue instead.":                        false,
		"Code Factory released this: job `x` failed: its session ended. Build it with a queue instead.":             false,
		"Code Factory released this: job `x` failed: its turn ended with no pull request from a or b. Use a queue.": false,
		"Code Factory claimed this for job `x`, in the worktree `/w/x`. Build it with `queue`.":                     false,
		"Code Factory claimed this for job `x` but it stalled. Use a queue.":                                        false,
		"> Code Factory released this: job `x` was stopped.\n\nStart it again.":                                     false,
		"Start the comment with `" + Marker + "`.":                                                                  false,
		"": false,
	} {
		if got := IsOwn(body); got != want {
			t.Errorf("IsOwn(%q) = %v, want %v", body, got, want)
		}
	}
}
