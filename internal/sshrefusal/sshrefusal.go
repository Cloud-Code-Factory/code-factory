// Package sshrefusal recognizes an SSH session that a worker's SSH side refused, as a cloud worker's does over its rate
// limit: the shared connection stands, but the command never ran. ssh then exits with a status that is otherwise the
// command's own (1), so only what it said tells. internal/workers and internal/tmux both go by it.
package sshrefusal

import (
	"regexp"
	"strings"
)

// Error is a session the worker's SSH side refused, with the reason it gave, such as rate_limited.
type Error struct{ Reason string }

func (e Error) Error() string { return "SSH session rejected: " + e.Reason }

// start is how a refusal begins.
const start = "SSH session rejected:"

var (
	refused = regexp.MustCompile(`^` + start + ` ?(.*)$`)
	// closing is ssh's own line after a session with a terminal.
	closing = regexp.MustCompile(`^(Shared c|C)onnection to .* closed\.$`)
	unsafe  = regexp.MustCompile(`[^ -~]+`)
)

// maxReason is the longest reason kept: it goes in a WebSocket's close reason, which holds 123 bytes.
const maxReason = 60

// In is the refusal in what an ssh that has ended printed; false when there is none. It is the last thing ssh says, on a
// line of its own, and nothing came from a command: stdout is what did ("" when the two weren't told apart).
func In(stdout, stderr string) (Error, bool) {
	if stdout != "" {
		return Error{}, false
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || closing.MatchString(l) {
			continue
		}
		m := refused.FindStringSubmatch(l)
		if m == nil {
			return Error{}, false
		}
		reason := strings.TrimSpace(unsafe.ReplaceAllString(m[1], " "))
		if len(reason) > maxReason {
			reason = reason[:maxReason]
		}
		if reason == "" {
			reason = "no reason given"
		}
		return Error{reason}, true
	}
	return Error{}, false
}

// Said is whether said, all that an ssh that failed printed, its command's output among it, is a refusal (In).
func Said(said string) bool {
	_, ok := In("", said)
	return ok
}

// Begins is whether said, the first of what an ssh prints, may be a refusal's start: what comes next, or the end, tells.
func Begins(said string) bool {
	said = strings.TrimLeft(said, "\r\n ")
	return strings.HasPrefix(said, start) || strings.HasPrefix(start, said)
}
