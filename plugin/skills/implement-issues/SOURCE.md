# Source of `implement-issues`

The maintainer wrote the source skills in those repos, so this one is kept as is rather than rewritten.

Started from the repos' own `.claude/skills/implement-issues/SKILL.md`:

| Repo | Commit |
| --- | --- |
| an internal repo (B) | 7ca7317503a379be2f72c9cf1d7325c274ad7b69 |
| trip-eagle | febf0410d56a88c5485816ca9083ae8aba703a51 |
| an internal repo (A) | ef6e7ceed98c954fb0ff4bdf4369335566c96d72 |

Changed for code-factory: the group is taken exactly as named (no search mode, no assignee filter, no cap question, no blockers pulled in); a blocker inside the group is an edge, never a reason to drop an issue; spec sub-issues are always left out, found by `scripts/issue-place.ts` (a spec is the lowest level with sub-issues, as the dispatcher reads it, not a label); the dispatcher holds the claims, so the skill writes no labels or comments; install and check commands come from each repo's `CLAUDE.md` and `docs/agents`; the pull request goes through `/code-factory:pull-request`, and the merge is left to `/code-factory:merge`; the integration branch is the one the dispatcher started the session on (it finds the pull request by it), and `issues/<a>-<b>-<c>` only when started on the default branch by hand; a group of one is built in the session itself, with no subagent, `issue/<n>` branch or merge; how many implementer subagents run at once comes from `--implementers <n>` (1 to 10), which the dispatcher passes from the implementers at once of the machine the job runs on, and is 5 without it (the repos' fixed 5), so each machine can run as many as it can take. Repo A's `spec:<n>` mode is left out. Every issue is now read through `scripts/issue-context.ts`, not `gh issue view`: only trusted authors' text (owner, members, collaborators) is instructions, an untrusted author's body is quoted as data, and an issue with no trusted brief is left out (`docs/agents/trust.md`). Blockers are read as repos, numbers and states only, and merge messages and pull request titles use issue numbers and the session's own words, never an issue's title. It ends, when there is nothing to build, on a `NOTHING TO BUILD` line that names the issues already built, if any, with the reason: the dispatcher reads it and lets the job wait for the user, where a job with no pull request would fail (#89).

A session that stops to wait for the user ends on a `WAITING FOR YOU` line with what it needs: the dispatcher reads
it and lets the job wait in Needs you, where it would be moved on or failed (#277).

Every script is run through `scripts/run.sh`, never with `node`: a job's own `node` is its repo's, from its `.nvmrc`,
and may be too old for them (#280).

While building, implementers and mergers run the tests a change affects, where the repo's docs say how to choose them,
in place of its full commands; the full suite then runs once, in the pull-request skill (#328).
