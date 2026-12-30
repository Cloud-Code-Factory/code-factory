# Source of `pull-request`

The maintainer wrote the source skills in those repos, so this one is kept as is rather than rewritten.

Started from the repos' own `.claude/skills/pull-request/SKILL.md`:

| Repo | Commit |
| --- | --- |
| an internal repo (A) | ef6e7ceed98c954fb0ff4bdf4369335566c96d72 |
| an internal repo (B) | 7ca7317503a379be2f72c9cf1d7325c274ad7b69 |
| trip-eagle | febf0410d56a88c5485816ca9083ae8aba703a51 |

Changed for code-factory: it starts from a branch the implement skill already committed (no
branching, no claiming: the dispatcher holds the claim and the skill writes no labels); it never
opens a second pull request; check commands come from each repo's `CLAUDE.md`; the Claude review is
requested only where `docs/agents/claude-review.md` exists, and at most once; `wait-for-checks` is
code-factory's own, repo-agnostic script; the source's Wiz step is gone (a scanner specific to
one setup, not a general step); what was the
user's call stays theirs, and the job waits under Needs you for it; it never merges
(`/code-factory:merge`). Repo A's step 7 (`claude-review.ts`) is kept here so the
pull request is ready for the merge gate. The review thread listing selects only trusted authors'
threads and the Claude review's (`docs/agents/trust.md`). The title is the session's own summary, never
an issue's title: anyone can write one, and it would land in a quoted command. trip-eagle's preview and app-flows steps and
repo B's `pull-request-review` checklist are left to each repo's own docs. When the session found nothing to
build, it opens no pull request and repeats the implement skill's `NOTHING TO BUILD` line, which the
dispatcher reads to let the job wait for the user instead of failing (#89).

A session that stops to wait for the user ends on a `WAITING FOR YOU` line with what it needs: the dispatcher reads
it and lets the job wait in Needs you, where it would be moved on or failed (#277).

Every script is run through `scripts/run.sh`, never with `node`: a job's own `node` is its repo's, from its `.nvmrc`,
and may be too old for them (#280).

Step 2 is a job's one run of the full suite. A later fix gets the tests it affects, where the repo's docs say how to
choose them, and the repo's full commands otherwise (#328).
