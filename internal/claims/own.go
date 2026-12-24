package claims

import (
	"regexp"
	"strings"
)

// The whole of a claim or release comment as worded before Marker, under the app's name then and now. Each is one line
// with a fixed set of reasons, so a comment that says anything more isn't one. The issue reader
// (plugin/scripts/issue-context.ts, UNMARKED_CLAIM and UNMARKED_RELEASE) has the same two: change them in both.
var (
	unmarkedClaim   = regexp.MustCompile("^(?:Code Factory|code-factory) claimed this for job `[^`\\n]+`, in the worktree `[^`\\n]+`\\.$")
	unmarkedRelease = regexp.MustCompile("^(?:Code Factory|code-factory) released this: job `[^`\\n]+` " +
		`(?:was stopped|was merged: \S+|failed to start its session|failed: (?:` +
		`its turn ended with no pull request from \S+(?: or \S+)*|its pull request #\d+ was closed|its session ended|` +
		`its session had ended when (?:Code Factory|code-factory) restarted|` +
		`its tmux (?:server or session|window)(?: on \S+)? was gone when (?:Code Factory|code-factory) restarted|` +
		`the tmux server(?: on \S+)? stopped \(pid \d+\), ending its session))\.$`)
)

// IsOwn says whether a comment's body is a claim, release or closing comment: the dispatcher's bookkeeping, which says
// nothing new about the issue. One a person wrote that only starts like it, and goes on to say more, isn't.
func IsOwn(body string) bool {
	body = strings.TrimSpace(body)
	return strings.HasPrefix(body, Marker) || unmarkedClaim.MatchString(body) || unmarkedRelease.MatchString(body)
}
