# Source of the plugin's scripts

The maintainer wrote the copied scripts below in that repo, and they have nothing to do with the employer's
work, so they are kept as is rather than rewritten.

Copied from an internal repo (repo A below) at commit `ef6e7ceed98c954fb0ff4bdf4369335566c96d72`
(`git show ef6e7ce:<path>` there), each with its tests:

| File here | Path there |
| --- | --- |
| `request-claude-review.ts`, `request-claude-review.test.ts` | `.claude/skills/pull-request/` |
| `claude-review.ts`, `claude-review.test.ts` | `.claude/skills/merge/` |
| `testdata/claude-review.yml` | `.github/workflows/claude-review.yml` |
| `testdata/pr-review-ci.SKILL.md` | `.claude/skills/pr-review-ci/SKILL.md` |

The copied tests passed here unchanged apart from paths, before anything else changed: the import
of `claude-review.ts` (now beside them) and the two contract tests, which read the workflow and the
`pr-review-ci` skill the scripts were written against from `testdata/` (copies from the same
commit) instead of the repo around them. Usage lines name `${CLAUDE_PLUGIN_ROOT}/scripts/`.

Since then they are no longer the same text, for open source: names of internal repos and
pull requests were swapped for neutral ones in a sample URL (`claude-review.test.ts`), a sample
rule link (`testdata/pr-review-ci.SKILL.md`, so that copy no longer matches its source byte for
byte), a test's name and a comment (`request-claude-review.test.ts`), and
two comments (`request-claude-review.ts`). No assertion or behaviour changed.

Changed for code-factory after that, test first (`request-claude-review.ts` only):

- It asks at most once per pull request: one `@claude review` comment, never a second when the
  first starts no run (`not-started`); and none when one is already on the pull request
  (`already-requested`).
- `not-configured`: in a checkout without `docs/agents/claude-review.md` it reads and posts nothing.
- It counts runs the pull request's own events started (repo B's workflow also runs on
  `ready_for_review`), matched by branch, so asking after `gh pr ready` doesn't queue a second
  review there.
- For the merge gate: its run lookup is exported as `reviewRuns()` (and `isRequest`), so
  `merge-gate.ts` reads runs the same way without posting; `gh run list` passes `--all`, so a
  disabled review workflow reads as runs that never start rather than an error; a run whose Review
  job was cancelled is `cancelled`, not `done` (a replaced run isn't a failed review); and the
  `failed` / `not-started` notes say the merge goes ahead without the review.

- It asks with the pull request's head commit (`@claude review <commit>`), waiting up to 15 seconds for GitHub to
  show the head this checkout pushed. The review runs on the commit its request names, so a push meanwhile can't change
  what is reviewed. A request counts with or without a commit, since a person may leave it out.
- Only a trusted author's `@claude review` counts as a request (`docs/agents/trust.md`), and a run an
  untrusted author's comment started isn't taken for a review on its way.
- A `pull_request` run counts only when its head is in the repo itself: anyone can open a pull request
  from a fork's branch of the same name, and its failed run would read as this one's.
- `skipped`: a request whose own run skipped its Review job on a pull request that was no draft then means the repo's
  workflow doesn't review it, so nothing waits for a summary (#303). Every comment's run skips that job, so runs are
  paired with comments (`skippedOwnRun()`), and whether it was a draft is read from its timeline (`wasDraftAt()`).
  `merge-gate.ts` uses both.
- A request counts only as the workflow reads it: `isRequest()` no longer trims the comment. The workflow compares it
  untrimmed, so one with a line break after it skips on every pull request, which would now read as the workflow not
  reviewing this one; the script posts a request of its own instead (#303).
- It reads up to 256 MiB from `gh`, not Node's 1 MiB, so a stranger's long comments can't stop it.

`claude-review.ts` changed too: its header and its `verdict: none` note name a pull request the workflow skips as a reason
for no summary (#303); it reads up to 256 MiB from `gh` for the same reason, each comment carries its author's association, and its `verdict: none` note no longer says a merge stops there,
since the merge gate now decides whether a missing review is still coming or can't come. It takes summaries from
`github-actions[bot]` as well as `claude[bot]` (`REVIEWERS`), since this repo's review posts with the workflow's own token
and other repos keep the Claude GitHub App. When there are several, the newest one that covers the head counts
(`currentSummary`), since a request can name an older commit and its review mustn't hide the head's.

The usage lines of both name `run.sh` (written fresh here), which runs every script here on the node `needs-node.sh`
picks: a job's own `node` is its repo's, from its `.nvmrc`, and may be too old for them (#280).

Written fresh here: `wait-for-checks.ts` (repo A's and trip-eagle's `wait-for-checks.sh`
were untested and named their own CI workflow and jobs; this one watches whatever checks the head
commit has), with `wait-for-checks.test.ts` and the fake `gh` in `testdata/`.

Written fresh here for `/code-factory:merge`, with their tests against the fake `gh`:
`merge-gate.ts` (the merge gate read once at one head: checks, conflicts, review threads (trusted
authors' and the Claude review's; anyone else's only counted, `docs/agents/trust.md`), a review
requesting changes, and the Claude review through
`claude-review.ts`'s, plus its review runs through `request-claude-review.ts`'s
`reviewRuns()`, to tell a review on its way from one that can't come, plus the lines of the repo's own
repo gate check, where it has one; ADR 0014) and `merge-pr.ts` (a squash merge at the gate's head, then the branch deleted
on GitHub), which share `own-pull-request.ts` (both refuse any pull request but the checked-out
branch's own in the repo itself).

Written fresh here for `/code-factory:implement-issues`, with its tests against the
fake `gh`: `issue-place.ts` (where each issue sits among sub-issues, by the rule code-factory's
queue reads in `internal/tracker/places.go`, so the skill leaves out what a spec builds).

Written fresh here for the implement skills, and used by explain-issue too, with its tests against the fake `gh`:
`issue-context.ts` (an issue as a session reads it: trusted authors' text as is, an untrusted
author's body quoted as data, untrusted authors' comments left out; `docs/agents/trust.md`).
