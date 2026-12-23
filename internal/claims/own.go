package claims

import "regexp"

// own is how the claim and release comments start (Claim, Release), after a hidden marker or without one.
var own = regexp.MustCompile("^\\s*(?:<!--[^>]*-->\\s*)?Code Factory (?:claimed this for job|released this: job) `")

// IsOwn says whether a comment's body is a claim or a release comment: the dispatcher's bookkeeping, which says
// nothing new about the issue.
func IsOwn(body string) bool { return own.MatchString(body) }
