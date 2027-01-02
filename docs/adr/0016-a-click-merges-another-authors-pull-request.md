# A review terminal can merge a pull request it didn't write, on your click

Until now a session judged and merged only its own work: the pull request of the branch its job made. A **review terminal** is opened by hand on any open pull request, and its window has Merge. So a session can now merge a pull request that a teammate, a bot or an earlier job wrote.

- **The branch must be in the repo itself.** Pushing one there takes write access, so whoever wrote it could already change the repo. A review terminal checks that branch out, with its `CLAUDE.md`, hooks and settings, for the same reason.
- **Your click is the go-ahead.** Merge types `/code-factory:merge` into the terminal, as it does for a job, with the pull request's number after it: the branch checked out there may have another one open. Nothing opens a review terminal or merges from one on its own, and a repo's Merge Auto doesn't apply to it.
- **The merge gate is the same.** The gate and the merge script still refuse any pull request but the checked-out branch's. What changes is how that branch came to be checked out, not what they check.
- **A fork's pull request is never merged this way.** Its review terminal works from the default branch and reads the changes only as a diff, as data. Checking it out would load a stranger's instructions and hooks into a session with the operator's credentials.

## Considered options

- **Only pull requests you opened:** keeps the old rule nearly whole, but leaves out teammates' and bots' pull requests, which are much of what waits for a review.
- **Forks too:** the gate and the merge script refuse forks on purpose, and the session would have to run with a stranger's files.
- **A direct squash-merge on GitHub:** needs no checkout, but skips the merge gate, leaving only what branch protection the repo has.
- **The gate with no fixes:** never pushes to someone else's branch, but is a second way to merge, with its own rules to keep in step.

## Consequences

- Merge can push up to three rounds of fixes to a branch someone else is working on.
- The merge deletes the pull request's branch on GitHub, as a job's does, even a long-lived one such as `develop`. The Merge button's tooltip says so.
- The merge script puts the branch's name in the path it deletes it by, so a pull request whose branch name has a `#`, `%`, `?` or `{` has no Merge: you merge it on GitHub.
- A review terminal needs code-factory's plugin, for `/code-factory:merge`; other blank terminals run without it, but for an explain terminal, whose first prompt is one of its skills.
- A review terminal opened while another worktree has the pull request's branch checked out has no Merge: it is on a branch of its own at the same commit, which the gate would refuse.
- `docs/agents/trust.md` says a session merges only its own work. It changes in the pull request that builds this.
