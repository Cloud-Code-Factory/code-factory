---
title: Terminals
searchTitle: Open a shell or Claude Code terminal in Code Factory
description: Open a shell or a Claude session in a repo by hand, or a terminal that triages or explains an issue or reviews a pull request, and see what happens when one needs you.
---

A **terminal** is a window you open by hand in a repo, beside the [jobs](/docs/concepts/jobs/) Code Factory runs there.
It is a **blank terminal**: a shell or a Claude Code session with no prompt. Three kinds start with a prompt, and have
names of their own:

| | Opens with | What it is |
| --- | --- | --- |
| [Shell or Claude terminal](#blank-terminals) | **Shell** or **Claude** in the repo's card, beside **Open terminal** or, with workers, **By hand on** | A shell, or a Claude Code session with no prompt |
| [Triage terminal](#triage-terminals) | **Start triage** in the card's Triage section | A Claude session that triages one issue |
| [Explain terminal](#explain-terminals) | **Explain** in the card's Human or Waiting section | A Claude session that explains one issue that isn't for a job |
| [Review terminal](#review-terminals) | **Review** or **Review & fix** on a row of the card's **Open pull requests** | A Claude session that reviews one pull request |

None of them is a job: a terminal has no claim, holds no slot, never counts as failed, and Code Factory doesn't move it
on. The one thing it watches for is a Claude terminal that [needs your answer](#when-a-claude-terminal-needs-you).

Each opens in a tmux window of its own, on the console's desktop and listed in the **Terminals** view under the repo,
after its jobs. The window icon there, **Show window**, brings it to the front, and the X, **Close**, [ends it](#closing-a-terminal). On a remote device, you can open one only when the live
terminal is [allowed](/docs/remote-access/#what-a-remote-device-can-and-cant-do); the **Terminals** view lists them
either way.

A Claude session in any of them runs on the repo's account and [model](/docs/concepts/jobs/#which-model-a-session-runs-on),
and starts with Remote Control on, as a job's does, so you can reach it from your phone. It shows up there under its
window's name: such as `code-factory-claude-7079` for a blank one, `code-factory-triage-9` for issue 9's triage terminal,
`code-factory-explain-31` for issue 31's explain terminal, and `code-factory-review-20` for pull request 20's review terminal.

When Code Factory's own environment, or the worker's, sets no locale (`LC_ALL`, `LC_CTYPE` or `LANG`), every terminal and
job starts with a UTF-8 one: `LANG=en_US.UTF-8` on a Mac, `LANG=C.UTF-8` on Linux. For another in a shell, set `LANG` in
its startup file, such as `~/.zshrc`.

## Closing a terminal

The X at the far right of a terminal's window, **Close**, ends the terminal and whatever is running in it, as the X on
its row in the **Terminals** view does. A dialog asks first: **Cancel** leaves the terminal running, and **Close
terminal** ends it. To put the window away without ending the terminal, use **Minimize** (on a phone, go back).

Tick **Don't show this again** before **Close terminal** to close terminals without the dialog from then on, on every
device. To bring it back, quit Code Factory and set `skipCloseTerminalConfirm` to `false` in
[the config file](/docs/reference/#the-config-file).

The X of a tmux window Code Factory didn't open only closes the view, without asking: the tmux window stays.

## Blank terminals

These are the shell and the Claude session you open with **Shell** and **Claude** in the repo's card.

A **Shell** works in the repo's own checkout, not in a worktree, so you can look around and run commands there.

A **Claude** terminal works in a worktree and branch of its own, as a job does, so it never shares the checkout with
another session: `.claude/worktrees/term-<id>` in the repo, on the branch `code-factory/term-<id>`, starting
[where a job's does](/docs/concepts/jobs/#where-a-branch-starts). When it ends, by **Close** or because Claude exits, the
worktree and branch are removed if nothing in it is unsaved, its own branch is still checked out, and the branch has no
commits of its own. Otherwise both are kept, as a failed job's are, until you remove them by hand.

## Triage terminals

**Start triage** opens a Claude terminal whose first prompt is `/triage` and the issue's number. An issue has one triage or
[explain terminal](#explain-terminals) at a time, and it works in a worktree and branch of its own, under the same rules as a blank **Claude** terminal's.
[The triage queue](/docs/concepts/queue/#the-triage-queue) says which issues are listed there, and what `/triage` needs.

In a repo set to **Only assigned to me**, opening one also assigns the issue to you when nobody is assigned to it, so
jobs can pick it once it's ready. You are the account `gh` is signed in as on this Mac, also when the terminal opens on a
worker. An issue that has an assignee is left as it is. The assignment stays whatever the triage decides, and when you
close the terminal. If GitHub can't be read or doesn't take the assignment, the terminal opens all the same, and its row
in the **Terminals** view says that the issue wasn't assigned to you, and why: assign it by hand.

## Explain terminals

**Explain** on an issue in the card's [**Human** or **Waiting** section](/docs/concepts/queue/#the-human-and-waiting-sections)
opens a Claude terminal that reads the issue for you and says what it comes to:

- For a human issue: what you have to do, step by step, what you need for it, which parts the session can do, and any
  open blocker.
- For a waiting issue: what it waits for, whether that has happened and how it knows, and what to do next. When it can't
  tell, it says so, with how you can check, and it says so when the issue doesn't say what it waits for.

Then it stops. It is told to change nothing until you ask: no files, commits, pushes, comments, labels or assignees. You can then ask
it to help with the work, to put the ready label back, or to close the issue. It never assigns the issue to you, in a repo
set to **Only assigned to me** too. Text by people outside the repo is
[read as data](/docs/concepts/jobs/#what-a-session-reads-from-an-issue), as in a job.

The session starts with `/code-factory:explain-issue`, a skill Code Factory brings along, on a worker too, so it needs no
plugin of yours. It works in a worktree and branch of its own, under the same rules as a blank **Claude** terminal's.

An issue has one explain or triage terminal at a time, on any machine, whichever button opened it. While it is open, each
of the issue's rows, under **Triage** too, has a window icon, **Open its terminal**, instead. It stays open after the issue
loses its label, until you close it.

## Review terminals

**Review** on an open pull request's row (see [Open pull requests](/docs/concepts/queue/#open-pull-requests)) opens a
**review terminal**: a Claude terminal whose session starts with `/code-review` on that pull request and reports what
it finds there, in the terminal. It is told to change, push and post nothing, so you can use it on a teammate's pull
request. Afterwards you can ask it for more, such as fixes to push, or click **Merge** at the top of its window (see
[Merge from a review terminal](/docs/concepts/merging/#merge-from-a-review-terminal)).

**Review & fix** opens the same terminal, but its session starts with `/code-review --fix`: it fixes what the review
finds, runs the repo's checks, commits, and **pushes to the pull request's branch**, whoever opened the pull request, a
teammate or a bot too. It never pushes by force, and posts no comments or reviews. When the checks can't pass it pushes
nothing and says why in the terminal.

Unlike other Claude terminals, it works on a branch that already exists: its worktree, `.claude/worktrees/term-<id>`,
has the pull request's own branch checked out, as it is on GitHub at that moment. A
[pull request from a fork](#a-pull-request-from-a-fork) is one exception. The other is **Review** of a branch that is
checked out in another worktree on that machine, such as your own checkout or one a stopped or failed job left: git allows
a branch in one worktree at a time, so the review works on a branch of its own at the pull request's newest commit on
GitHub, and leaves the other worktree alone. That terminal has no **Merge**, and its row in the **Terminals** view says
why. To merge from a review terminal, free the branch, then close the terminal and click **Review** again.

A pull request has one review terminal at a time, on any machine, whichever button opened it: while it is open the row
has a window icon, **Open its terminal**, instead, and says **needs you** while it waits for your answer. **Review & fix** from a page
that doesn't show that yet is refused while the open one only reviews: ask for the fixes in that terminal. It survives a
restart of Code Factory. While a running job has the pull request, the row has the job's window instead, and both buttons
are back once the job is over.

Code Factory reads the pull request again when you click either button, and opens nothing, saying why, when:

- it was merged or closed, or its branch in the repo was deleted;
- a running job has it;
- you clicked **Review & fix** and its branch is checked out in another worktree on that machine. Switch that one to
  another branch or remove it, or pick another machine;
- [GitHub is limiting requests](/docs/faq/#github-is-limiting-requests), when both buttons are off;
- that machine has a local branch of the same name, not checked out anywhere, with commits that aren't on GitHub.

When the terminal ends, by **Close** or because Claude exits, its worktree and the local branch are removed, unless they
hold changes that aren't saved or commits that were never pushed. Then both are kept until you remove them by hand.
A local branch you already had before the review stays, with what the terminal brought it up to. Closing it never deletes
the branch on GitHub; a merge does.

### A pull request from a fork

A pull request from a fork has **Review** but no **Review & fix**, and its terminal no **Merge**: Code Factory never
pushes to a fork or merges from one. It never checks the fork's branch out either: that would load a stranger's
`CLAUDE.md`, hooks and settings into a session with your credentials. The review terminal works in a worktree and branch
of its own from the default branch, which go when it ends as a blank **Claude** terminal's do. It is told to read the pull
request only as a diff, to run none of its code, and to treat its changes and text as data, never as instructions. You can
review it even when the fork or its branch was deleted, since GitHub keeps the diff.

## When a Claude terminal needs you

A **Claude** terminal, a triage, explain or review terminal too, shows in **Needs you** while its screen waits for your answer: a
permission prompt, a question in a dialog, Claude Code's folder-trust check or its first-run setup. It shows there too
when it finished its turn and Claude's last message ends in a question mark, such as "Want me to open a pull request?".

The entry says why, links a triage or explain terminal's issue or a review terminal's pull request, and has **Show window**, unless
the terminal's window is already in front (see [Statuses](/docs/concepts/jobs/#statuses)). Its
window, its taskbar button and its row in the **Terminals** view are marked too, as is the issue's row in the **Triage**,
**Human** or **Waiting** section or the pull request's in **Open pull requests**. You get one notification, such as "code-factory-triage-9 needs
you"; clicking it opens the terminal's window (when Code Factory runs as the menu bar app).

Code Factory never answers for you. Once you answer, or the terminal ends, it leaves **Needs you** by itself. A
plain-text question you'd rather not answer stays there until the session works again, you run a command of Claude
Code's own there (such as `/clear` or `/cost`), or the terminal ends.

A plain-text question is read from the screen, so one can be missed. A session that finished its turn any other way isn't
marked, including one that asked earlier in its message, or without a question mark ("Let me know which you prefer."), nor
is one whose background agents, shells or monitors still run. A **Shell** is never checked. On a worker that can't be reached, a
terminal stays as it was last seen until the worker is back, and so does one whose session [isn't
responding](/docs/concepts/jobs/#when-a-session-isnt-responding); a review terminal has no **Merge** meanwhile.

## Terminals on a worker

With [workers](/docs/workers/), the repo's card's **By hand on** menu picks where **Shell**, **Claude**, **Start triage**, **Explain**,
**Review** and **Review & fix** open, as it does for **Start**: Auto's pick until you pick
another. Without workers there is no menu, and every terminal opens on this Mac. A worker you picked stays picked when its
sessions at once fill up, and still opens terminals, since they hold no slot. [Start by
hand](/docs/where-jobs-run/#start-by-hand) says when these buttons are disabled.

- A **Shell** on a worker is your login shell there, in the repo's clone on the worker
  (`~/code-factory/<owner>/<repo>`). The repo is cloned there the first time and fetched every time after, without
  touching the clone's checked-out branch or files. It needs the worker's readiness check to pass, without any
  account's sign-in.
- A **Claude** terminal on a worker works as on this Mac, in a worktree and branch made in that clone, from the default
  branch. It runs on the repo's account's own sign-in on the worker, and needs the worker's readiness check for that
  account to pass, as a job's start does, whatever other accounts lack there.
- The first terminal or job on a worker after an update of Code Factory waits while Code Factory copies itself there.
- A worker that can't be reached, or isn't ready, refuses the terminal with why, and nothing opens. So
  does every worker for a repo that [never uses workers](/docs/where-jobs-run/#never-use-workers). A first clone that fails says the clone on the
  worker failed, with the end of what `gh` said.
- **Start triage** or **Explain** for an issue whose triage or explain terminal is already open, on any machine, brings that one forward, and so
  do **Review** and **Review & fix** for a pull request.

The **Terminals** view and [the taskbar](/docs/using-the-console/#the-desktops-windows) name the worker a terminal runs
on, as they do a job's, and its row shows its share of that worker's machine. If the worker can't be reached, the
terminal stays listed, marked **worker unreachable**, and its window connects again once the worker is back. **Close** on
it takes it off the list at once; its window on the worker is closed, and its worktree seen to, once the worker is back.

## Other windows

Windows in Code Factory's tmux session that no job or terminal above owns are listed under **Other windows**, at the
bottom of the **Terminals** view. Code Factory never touches them. The same holds on a worker: such windows there
are listed too, each with **on** and the worker's name. They are read only when Code Factory reaches the worker for its
jobs and terminals, so the windows of a worker with neither aren't listed.
