# The queue is read from GitHub with gh's token, kept in memory

Code Factory reached GitHub only by running `gh`, so it never held a GitHub credential on the Mac. But a pass over the queues started a `gh` process for every read (each repo's issues, sub-issues, labels and open pull requests, the blockers of every issue that could be picked, and the pull request of each job and review terminal), again every few minutes, and on a busy Mac those processes are both slow to start and part of the load. So the Mac's code-factory now makes its routine reads itself, over HTTPS (`internal/github`), and holds gh's token to do it.

- **gh's sign-in stays the only one.** code-factory asks gh where its GitHub is (`gh api /`) for its token (`gh auth token`) and for the Unix socket it reaches GitHub through, if any (`gh config get http_unix_socket`), so an environment variable, the Keychain, GitHub Enterprise Server and a change of account in gh all count as they do for gh. There is nothing new to sign in to, nor to sign out of.
- **The token is kept in memory only.** It is never saved, logged, put in an error or sent to the console, and no session, hook or worker gets it. It goes in one header, to the address gh gave, over HTTPS: a redirect or a list's next page on another host is refused.
- **It is read again** after an hour, on the console's **Refresh**, and once when GitHub refuses it, before that is reported. The login goes with the token it was read with, so another token means another lookup, and "only assigned to me" never goes by the last account's login. When gh can't be asked for a reason other than the sign-in, the last token known is used.
- **Every change goes through gh still**: claims, labels, comments, closing issues, and also clones, sign-in and the update check. Those are few, and gh is what knows how to make them. The module only reads: its one POST is a GraphQL query's.
- **A read says and shows what it did through gh.** Its errors are in gh's words, naming the `gh api` call that makes the same read, so what you read about them still applies. The one exception is GitHub's rate limit, which gets words of its own, with GitHub's answer in the log (below). As gh does, it writes out the control characters in an answer, which anyone can put in an issue's title.
- **GitHub's rate limit stops every read, for every repo** (added with #398). The limit is on the sign-in, not on a repo, and asking on while it holds can lengthen it. So once GitHub refuses a read for it, the module sends nothing until the time GitHub gives (`Retry-After`, or `X-RateLimit-Reset` when nothing remains), or else for a minute, doubled each time the next try is refused too, up to 15. Until then a read fails at once with an error that says when GitHub is asked again. That error means "wait", not "broken": the last queue read stays on show, a job's next step waits instead of stalling, and a pass runs when the wait ends. The wait is in memory only. What gh does itself (claims, labels) is still tried.
- **Workers are unchanged.** They have a gh sign-in or a grant of their own (ADR [0007](0007-workers-over-plain-ssh.md), [0013](0013-cloud-workers-are-ordinary-workers.md)).

## Considered options

- **Go on running gh for reads:** holds no credential, but costs a process a read, which is what a slow Mac has least room for.
- **A sign-in or GitHub App of Code Factory's own:** its token could be limited to reading, but it is a second sign-in to set up and keep, and could see other repos than gh does.
- **Read gh's own files or the Keychain:** starts no gh at all, but depends on where gh keeps things, and newer versions renew tokens that expire, which only gh can do.
- **Keep the token on disk between starts:** saves two gh calls a start, and leaves a credential in a file.

## Consequences

- A process on the Mac that can read code-factory's memory can read the token. One that runs as you could already ask gh for it.
- `gh auth logout` alone doesn't stop the reads at once: the token goes on being used until it is read again, within the hour or on **Refresh**. A token revoked on GitHub stops at once.
- The tests' GitHub answers over HTTP too, from the same data as the fake gh (`internal/testharness/fakegithub`), and records a read as the `gh api` call that makes the same one.
