# Source of `merge`

The maintainer wrote the source skills in those repos, so this one is kept as is rather than rewritten.

Started from the repos' own `.claude/skills/merge/SKILL.md`:

| Repo | Commit |
| --- | --- |
| an internal repo (A) | ef6e7ceed98c954fb0ff4bdf4369335566c96d72 |
| an internal repo (B) | 7ca7317503a379be2f72c9cf1d7325c274ad7b69 |
| trip-eagle | febf0410d56a88c5485816ca9083ae8aba703a51 |

Changed for code-factory: it runs unattended and never asks a person anything; what it can't fix
or answer (a `CHANGES_REQUESTED` only the reviewer can lift, a Claude review
that will never post) ends as a stuck merge, reported in a fixed last line (`MERGED: <url>` or
`MERGE STUCK: <reason>`) that the dispatcher reads. Three fix rounds for the whole gate, not per
check (repo B's rule, widened). The gate is read in one place, `scripts/merge-gate.ts`, the
same in every repo, and the merge goes through `scripts/merge-pr.ts`: a squash at the head the gate
checked, then the branch deleted on GitHub (repos A and B left that to the repo;
trip-eagle's `--delete-branch` fails in a worktree). It doesn't release claims: the dispatcher owns
them. Repo B's `check:clean` and its `pr ready --undo` dance, and each repo's deploy or
release notes, are left to each repo's own docs. Pull request text by anyone but a trusted
author is data (`docs/agents/trust.md`): the gate only counts such threads, and the report says how
many were left. Both scripts refuse a pull request that isn't the checked-out branch's own in the
repo itself, which is a stuck merge. For open source the skill no longer names
repo B: "a repo may have no branch protection" in place of its name.
It runs in a review terminal too (ADR 0016), on a click on Merge there: the same gate and last line,
but no claim, no clean-up by the dispatcher, and a user who may be watching. What else differs there:

- Merge types the pull request's number after the command, and the skill, given one, takes exactly
  that pull request, stuck when it isn't the checked-out branch's own. A review terminal is opened for
  one pull request, whose branch may have others open, or the session may have switched branches, so
  the branch alone could pick the wrong one. A job types the bare command, as before: its branch is its
  own.
- A draft gets only `gh pr ready`, not the pull-request skill's review step: the session has just
  reviewed it.
- It doesn't start fixing the rest of what its review found: the click is for the pull request as it
  stands, often someone else's. Only what the gate lists is fixed, and the report names what was left.
- A fix round's commit message names the pull request: there may be no issue.

Every script is run through `scripts/run.sh`, never with `node`: a job's own `node` is its repo's, from its `.nvmrc`,
and may be too old for them (#280).
