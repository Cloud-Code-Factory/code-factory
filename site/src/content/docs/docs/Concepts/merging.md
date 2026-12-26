---
title: Merging
description: When a job's pull request merges, what it must pass first, and what to do when a merge gets stuck.
---

Every job ends in a pull request. Code Factory merges it for you, but only once it passes the **merge gate**, and only
when the repo's **Merge** setting says it may. This page covers both, [merging from a review
terminal](#merge-from-a-review-terminal), and what to do when a merge gets stuck.

![The Code Factory console: one job's pull request awaiting merge, one merge stuck in Needs you, and one job merging](../../../../assets/shots/console-merging.png)

## From finished work to a pull request

When a job's session finishes its work, Code Factory has the same session open the pull request: as a draft first,
then reviewed and fixed with Claude Code's `/code-review`, then marked ready. Where the repo has a Claude review, the
session asks for it once. A job whose work ends with no pull request is a failed job, unless its
session says there is [nothing to build](/docs/concepts/jobs/#nothing-to-build): it then waits for you.

A job's pull request is always one from its own branch in the repo itself. One opened from a fork is never taken for
it, even when the fork's branch has the same name. The merge step holds to that too: it checks, merges and deletes the
branch of that pull request only, and refuses any other.

## Ask or Auto

Each repo has a **Merge** setting, in its settings (the gear beside its name). The repo's card shows which one is on.

- **Ask: wait for my Merge click** (the default). Once the pull request is open, the job shows as **awaiting merge**
  in **Needs you**, with a **Merge** button; its window's title bar has one too. While the window in front needs you,
  **Needs you** is [hidden](/docs/concepts/jobs/#statuses) and that window says why. Nothing merges until you click it.
- **Auto: merge once the gate passes.** Code Factory starts the merge step by itself as soon as the pull request is
  open. If a prompt on the session's screen is in the way, the job shows as **PR open** in **Needs you**: answer
  the prompt, or click **Merge** there.

Either way, the merge step runs in the job's own session (the job shows as **merging**), and the merge gate is the
same. Ask only adds your click before it.

A job awaiting merge doesn't hold a slot: while it waits for your click, the repo can start another job.

## The merge gate

The merge gate is what a pull request must pass before Code Factory merges it, under Ask or Auto alike:

- **Every check that ran is green.** A repo with no checks on pull requests passes this.
- **Every review finding is fixed or answered.** Each review comment is fixed, or answered with why not, and
  resolved. A reviewer who requested changes must have their points handled. Only comments by a trusted author or the Claude review count
  (see [Comments from people outside the repo](#comments-from-people-outside-the-repo)).
- **The Claude review, where the repo has one, has posted or can't come.** A review that asks for changes has them
  fixed, or answered in a comment on the pull request by a trusted author. A review that can't come doesn't hold the merge up (see below).
- **The repo's own check, where it has one, has nothing left to fix or wait for** (see
  [Add your own check](#add-your-own-check)).

A conflict with the base branch is merged in on the way. The merge step waits for checks and the Claude review to
finish, then reads the gate. When something is left to fix, it fixes it on the branch and pushes: that's one round.
It gets **three rounds**. Then it squash-merges exactly the commit that passed the gate, and deletes the branch.

Code Factory never takes the session's word that it merged: only GitHub's. Once GitHub says the pull request is
merged, the job shows as **merged**, its claim comes off, its terminal closes, and its worktree is removed when
nothing in it is unsaved (otherwise it's kept, and the job says so).

## Merge from a review terminal

A [review terminal](/docs/concepts/terminals/#review-terminals) can merge the pull request it was opened for, whoever wrote
it: a teammate, a bot, or an earlier job. Its window has **Merge** at the top while the pull request is open and the
session is idle, with no permission prompt or dialog on its screen and nothing still running in the background. It works on
a draft too, which is marked ready on the way.

**Merge** runs the same merge step as a job's, in the terminal's session, through the same merge gate. So it can push
**up to three rounds of fixes to the pull request's branch**, even when that is someone else's.

**It then deletes that branch on GitHub, whichever it is.** For a pull request from a long-lived branch, such as one from
`develop` into `main`, that means `develop` goes. Merge that one on GitHub instead. The **Merge** button's tooltip
says this too.

- **Only your click merges.** The repo's **Merge** setting is for jobs: under **Auto**, a review terminal still waits
  for you.
- **A pull request from a fork is never merged this way,** nor is one that was closed, or whose branch was deleted. Code
  Factory reads the pull request again when you click, and says why when it refuses.
- **A branch with `#`, `%`, `?` or `{` in its name has no Merge,** as Code Factory can't safely delete a branch by such a
  name. Merge its pull request on GitHub.
- **It merges only the pull request the terminal was opened for.** If the session has switched to another branch, the
  merge is stuck, and says so.
- **When it can't go through,** the session says why in the terminal, on a last line that starts with `MERGE STUCK:`.
  It isn't a failed job. Fix it there or on GitHub, and click **Merge** again.
- **After the merge** the terminal stays open, marked **merged**, so you can read the report. Code Factory marks it once
  GitHub says the pull request is merged, wherever you merged it. **Close** then removes its worktree and
  the local branch (one you already had stays), unless they hold changes that aren't saved or commits that were never pushed.

## Comments from people outside the repo

On a public repo, anyone can comment on a pull request. The merge step takes a review thread as something to fix only
when the repo's owner, a member of its organization, a collaborator or the Claude review opened it. Unresolved threads
that anyone else opened never block the merge and never use up a round. The merge step doesn't answer them: its report
says how many were left, with none of their text, so you can read them on GitHub and decide.

The same people are the only ones who can answer a Claude review that asks for changes, or whose `@claude review`
counts as the request for one (see [The Claude review](#the-claude-review)).

## Add your own check

A repo can add a check of its own to the merge gate, for something the rules above miss: a security scanner whose
check is green while its findings are still open, say. This is the **repo gate check**. It can block a merge, but it
can't allow one that the rest of the gate blocks.

To add one, commit an executable script at `.code-factory/merge-gate` and merge it to the default branch. Code Factory
runs it with the pull request's number and head commit each time the merge step reads the gate. For example, this one
blocks while GitHub code scanning has open alerts on the pull request:

```sh
#!/bin/sh
# .code-factory/merge-gate <pull request number> <head commit>
set -e
gh api "repos/{owner}/{repo}/code-scanning/alerts?state=open&pr=$1" --paginate \
  --jq '.[] | "fix: \(.rule.id) \(.html_url)"'
```

- **What it prints** decides. Nothing means it has nothing to add. `fix: <text>` is something to fix: the merge step
  reads it and fixes it on the branch, within the same three rounds, so say what is wrong and include a link.
  `wait: <text>` is something still on its way. It can print any number of either, and nothing else.
- **It must exit 0 within 2 minutes.** If it fails, takes longer or prints anything else, nothing merges: the merge step
  tries once more, then the merge is stuck, with the reason.
- **If it needs to wait, wait inside the script** when you can. The same `wait:` line three times running is a stuck
  merge.
- **A change to it takes effect only once merged.** Code Factory always runs the default branch's version, so a pull
  request can't weaken the check it has to pass. That version runs as a single file, so keep everything it needs in
  it, and start it with a `#!` line. It runs from the job's checkout, so any other file it reads there is the pull
  request's.
- **It runs with your access,** in the job's session on the machine the job runs on: `gh` is signed in, and any other
  tool it uses must be installed there.

The merge step never dismisses or waives what the check finds. A finding only a person can clear is a stuck merge.

## The Claude review

The Claude review is the review a repo's CI runs when a comment on a pull request says `@claude review`, followed by the
commit to review. A repo has one when its docs describe it (`docs/agents/claude-review.md` in the repo). Code Factory
asks for it **once per pull request**, naming the head commit it pushed; it never asks again by itself, since each
review spends someone's Claude plan.

The review covers the commit the comment names, even when a later one has been pushed since. The commit must be one of
the pull request's: with any other, the review's run stops with a notice and posts nothing. A comment with no commit
gets a review of the latest commit, but only on a pull request from the repo itself. On one from a fork, name the
commit you read.

A review that later commits made stale doesn't block the merge: the merge step reports that it's stale, and asking
for a fresh one is up to you (comment `@claude review <commit>` on the pull request).

A review that can't come doesn't block it either. The merge step waits while the review is on its way (just asked
for, or its run queued or running). When the review's run finished without posting a review (a missing secret, an
expired token, plan limits, a commit that isn't the pull request's), or the `@claude review` comment started no run at
all (the workflow is off), it merges without the review and says so plainly in its report, with a link to the run or
the comment. Code Factory still never asks for the review a second time.

When the review asks for changes, only a later comment by the repo's owner, a member of its organization or a
collaborator counts as the answer. Code Factory's own answer is posted from your GitHub account, so it counts. Anyone
else's comment leaves the review to be fixed or answered.

Only the repo's owner, the members of its organization and its collaborators can start one: the review workflow
checks who wrote the comment (GitHub's `author_association`), and anyone else's `@claude review` starts nothing and
spends nothing. Code Factory's request comes from your own GitHub account, so it counts. When
someone else has already written `@claude review`, Code Factory still posts its own request, and the merge step never
waits because of theirs. That's how Code Factory's own
review workflow (`.github/workflows/claude-review.yml`) works, and a repo that copies it gets the same check.

## Stuck merges

A merge is stuck when the merge step can't get the pull request through the gate on its own:

- the gate still fails after three rounds of fixes;
- a check never finishes;
- a finding needs a decision only you can make (a review thread it can't settle, or a reviewer who still requests
  changes, or a finding of the repo gate check that a person must sign off);
- the repo gate check failed twice in a row;
- the pull request was closed, or GitHub refused the merge twice;
- the pull request isn't the one from the branch checked out in the job's worktree (the session switched branches, say);
- the merge step stopped without saying it merged or got stuck, its pull request still open. **Needs you**, or its window while
  that is in front, then says so; the job's window shows where it stopped. A merge step that is waiting on the checks or the Claude review in the
  background hasn't stopped: its window says "· 2 shells still running" (or agents), and the job stays **merging**
  until it's done.

The job then shows as **merge stuck** in **Needs you**, with the reason in one line (or under its window's title bar, while that window is in
front). It keeps its session, so you can
see what was tried. A stuck merge counts as a failed job, and it doesn't hold a slot. Two failed jobs in a row in a
repo pause its Auto; click **Resume Auto** once you've dealt with them.

To get a stuck merge moving, pick one:

- **Fix it and merge again.** Click **Show window** to bring the job's terminal forward, and tell the session what to
  do, or fix the problem on GitHub. Then click **Merge**: the merge step runs again, with three fresh rounds.
- **Merge it yourself** on GitHub. Code Factory sees the merge on its next refresh and finishes the job as if the
  session had merged it.
- **Stop the job.** Its terminal closes and its claim comes off; its worktree and branch stay, and so does the pull
  request.

A job can also show as **stalled**: Code Factory couldn't move it on for a reason that's no prompt on its screen
(GitHub couldn't be read, say). **Needs you** says why, or its window does while it's in front. Typing anything into its session sets it working again.
