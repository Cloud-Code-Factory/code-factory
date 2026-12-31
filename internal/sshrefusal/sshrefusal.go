// Package sshrefusal recognizes an SSH session that a worker's SSH side refused, as a cloud worker's does over its rate
// limit: the shared connection stands, but the command never ran. ssh then exits with a status that is otherwise the
// command's own (1), so only what it said tells. So does Fly's answer for a Sprite it stopped at its monthly spend limit.
// internal/workers and internal/tmux both go by it.
package sshrefusal

import (
	"regexp"
	"strings"
)

// Error is a session the worker's SSH side refused, with the reason it gave, such as rate_limited.
type Error struct {
	Reason string
	// SpendLimit says that the worker is a Sprite stopped at its spend limit: Reason is then all Fly said, whose advice is
	// for the owner of the Sprite's organization, so not for a cloud worker's operator.
	SpendLimit bool
}

func (e Error) Error() string {
	if e.SpendLimit {
		return e.Reason
	}
	return start + " " + e.Reason
}

// Stopped is what to tell the operator of worker, a Sprite of their own, of an e at the spend limit. workers.SSH.Stopped
// tells a cloud worker's.
func (e Error) Stopped(worker string) string {
	return worker + " is stopped at its spend limit. Fly says: " + e.Reason
}

// start is how a refusal begins, and spent how one at the spend limit does, after spentStart.
const (
	start      = "SSH session rejected:"
	spentStart = "SSH exec failed: "
	spent      = "This Sprite reached its spend limit"
)

var (
	refused = regexp.MustCompile(`^` + start + ` ?(.*)$`)
	stopped = regexp.MustCompile(`^` + spentStart + `(` + spent + `\b.*)$`)
	// closing is ssh's own line after a session with a terminal.
	closing = regexp.MustCompile(`^(Shared c|C)onnection to .* closed\.$`)
	unsafe  = regexp.MustCompile(`[^ -~]+`)
)

// maxReason is the longest reason kept: it goes in a WebSocket's close reason, which holds 123 bytes. maxSpent is the
// longest kept of what Fly says at the spend limit, which doesn't.
const (
	maxReason = 60
	maxSpent  = 500
)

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
		if m := stopped.FindStringSubmatch(l); m != nil {
			return Error{Reason: clean(m[1], maxSpent), SpendLimit: true}, true
		}
		m := refused.FindStringSubmatch(l)
		if m == nil {
			return Error{}, false
		}
		reason := clean(m[1], maxReason)
		if reason == "" {
			reason = "no reason given"
		}
		return Error{Reason: reason}, true
	}
	return Error{}, false
}

// clean is said in printable ASCII, at most n bytes of it.
func clean(said string, n int) string {
	said = strings.TrimSpace(unsafe.ReplaceAllString(said, " "))
	return said[:min(len(said), n)]
}

// Begins is whether said, the first of what an ssh prints, may be a refusal's start: what comes next, or the end, tells.
func Begins(said string) bool {
	said = strings.TrimLeft(said, "\r\n ")
	for _, s := range []string{start, spentStart + spent} {
		if strings.HasPrefix(said, s) || strings.HasPrefix(s, said) {
			return true
		}
	}
	return false
}
