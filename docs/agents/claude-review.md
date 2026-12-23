# The Claude review on pull requests

[.github/workflows/claude-review.yml](../../.github/workflows/claude-review.yml) runs the Claude Code
GitHub Action (`anthropics/claude-code-action`) as a second, independent reader on pull requests. It
posts comments only: it never approves, requests changes, pushes or merges, and it is not a required
GitHub check. Ported from an internal repo (which ported it from another); the maintainer wrote it, and
it has nothing to do with the employer's work, so it is kept as is.

This file is also the switch: code-factory's `pull-request` skill requests the review only in a repo
that has `docs/agents/claude-review.md` (`plugin/scripts/request-claude-review.ts` prints
`not-configured` otherwise).

## What it does

- **On an `@claude review` comment** on a ready pull request, the `Review` job runs the
  [pr-review-ci](../../.claude/skills/pr-review-ci/SKILL.md) skill. It posts one summary comment,
  whose first line is the verdict (`✅ Ready to approve` or `⚠️ Changes needed`), with three sections
  kept apart:
  - **Correctness**: the built-in `/code-review` at `medium`, invoked through the Skill tool,
    report-only.
  - **Standards**: the root `CLAUDE.md`, `docs/agents/`, the ADRs and the glossary, plus Fowler's
    code smells as labelled judgement calls that never change the verdict. It includes the **Site
    docs** rule: a change users see whose page in `site/` wasn't updated is flagged.
  - **Spec**: the diff against the issue its first `Closes`/`Fixes`/`Resolves #N` links, fetched
    every time.

  Standards and Spec each run in a subagent of their own. Inline comments go only on Correctness
  findings and clear rule breaks. The footer's `Passes:` line marks each pass ✓ or ✗ with why, and
  names the head it reviewed (``Reviewed at `<sha>` ``).
- **Pushes don't re-review.** For a fresh one, comment `@claude review` (alone, or followed by a
  space and more words).
- **Any other `@claude` comment** on a pull request, or on one of its review threads, gets a reply
  (the `Reply` job). It reads and answers only: edits, commits and pushes are denied.
- **Skipped:** drafts, Dependabot's pull requests, comments from bots, and anyone who isn't a
  trusted author (`author_association` `OWNER`, `MEMBER` or `COLLABORATOR`): both jobs' `if:`
  checks it, so a stranger's comment starts no run and spends nothing (`docs/agents/trust.md`).
- **Limits:** Sonnet 5.6, `--max-turns 60` (30 for a reply), a 25-minute job timeout (15 for a
  reply), one review per pull request at a time. When the `Passes:` line shows a ✗ for a refused
  tool, see [What the review may run](#what-the-review-may-run).
- **The action is pinned to a commit** (`anthropics/claude-code-action@<sha> # v1.x.y`). To take a
  newer release, resolve its tag to a commit and update both `uses:` lines and their comments.

The action restores `.claude/` and the root `CLAUDE.md` before Claude starts, from the default branch
on a comment's run, so the skill and its guard come from `main`: a pull request that edits
`pr-review-ci` is reviewed with `main`'s version.

## What the review may run

A call has to pass two checks: the `Review` job's `--allowedTools`, and a guard
([guard.mjs](../../.claude/skills/pr-review-ci/guard.mjs), its rules in
[rules.mjs](../../.claude/skills/pr-review-ci/rules.mjs)) that runs before every tool call, a
subagent's included. The guard allows only this:

- **One comment command:** `gh pr comment N --body-file -` for the pull request under review, its body
  in a heredoc with a quoted delimiter (`<<'EOF'`) and nothing after it. Inline comments go through the
  action's own tool, which is tied to the same pull request.
- **GitHub reads:** `gh pr view N` and `gh pr diff N` for that pull request, and `gh issue view M`.
  None takes another repo, and a `--jq` can't read the environment.
- **Git reads:** `git diff`, `log`, `show`, `blame`, `status`, `rev-parse`, `merge-base` and
  `ls-files`, with the options listed in `rules.mjs`, each by its full name. None that writes a file
  (`--output`), compares or reads files outside the checkout (`--no-index`, `--contents`) or starts a
  program (`--ext-diff`, `--textconv`) is on the list.
- **Shell reads:** `cat`, `head`, `tail`, `sed -n '<lines>p'`, `grep`, `ls`, `wc`, `sort`, `uniq`,
  `cut`, `nl`, `tr` and `echo`, alone or after a `|`. A recursive `grep` needs `--exclude-dir=.git`.
- **File reads:** Read, Glob, Grep and LS, on paths inside the checkout once links are followed.
- **The rest of the skill:** the `code-review` skill, subagents in the same checkout, the task list
  and `ReportFindings`.

Paths outside the checkout are refused everywhere, and so is `.git`, whose config holds the job's
token. So are variables, substitution, unquoted globs, background jobs and redirects to anything but
`/dev/null`. The output of a long command is saved outside the checkout, so the review reads a long
diff in parts.

The pull request can't change any of it. The guard is in `.claude/`, which comes from `main` (below),
and the hook that runs it is set in the workflow file, which a comment's run also takes from `main`. A
guard that is missing, crashes or times out refuses the call (`onFailure: "block"`, which needs Claude
Code 2.1.295 or later; the pinned action installs 2.1.345).

**To allow something more**, add it to `rules.mjs` with a case in
`plugin/tests/review-guard.test.mjs`, and to `--allowedTools` when it's a command Claude Code asks
about. Both take effect once merged.

## How code-factory treats it

The plugin's `pull-request` skill requests the review once per pull request after marking it ready
(`plugin/scripts/request-claude-review.ts`; only a trusted author's earlier `@claude review` counts as
the request), and its merge gate waits for the summary
(`plugin/scripts/claude-review.ts`): a `⚠️` is fixed, or answered in a trusted author's
later comment, before merging, and a stale one (commits after
the head it names) is reported but doesn't block. A review still on its way (just requested, its run
queued or running) is waited for; one that can't come (its run finished with no summary, or the
request started no run) doesn't block either: the gate prints a `missing: claude-review` line and the
merge report says it merged without one. See the **Merge gate** and
**Claude review** entries in [GLOSSARY.md](../../GLOSSARY.md).

## The token

- A `claude setup-token` token from the maintainer's Max plan, stored as the repository secret
  `CLAUDE_CODE_OAUTH_TOKEN`. Runs count against that plan's limits, not API billing.
- The action posts as the **Claude GitHub App**, installed on the `Cloud-Code-Factory` organization;
  the workflow's `id-token: write` is how it gets the app's token.

**Setting or rotating it:** run `claude setup-token`, then
`gh secret set CLAUDE_CODE_OAUTH_TOKEN --repo Cloud-Code-Factory/code-factory` and paste the token at
the prompt (never as an argument). When rotating, revoke the old token.

**If the plan's limits get in the way:** switch the two `claude_code_oauth_token:` inputs to
`anthropic_api_key: ${{ secrets.ANTHROPIC_API_KEY }}`, with a capped API key.

## Turning it off

- **For a while:** `gh workflow disable claude-review.yml --repo Cloud-Code-Factory/code-factory`.
  `@claude review` then starts no run, so pull requests merge without a review (each merge report
  says it was missing) until it's re-enabled.
- **For good:** delete the workflow, this file, the `pr-review-ci` skill and the secret.

## Credit

The `pr-review-ci` skill's Standards and Spec passes and smell baseline are adapted from Matt
Pocock's `code-review` skill (MIT).
