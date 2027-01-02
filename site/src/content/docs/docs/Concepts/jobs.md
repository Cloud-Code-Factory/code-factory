---
title: Jobs and sessions
searchTitle: "Code Factory jobs: Claude Code sessions, statuses and slots"
description: What a job and its Claude Code session are, what each status means, how slots limit what runs at once, and why nothing is starting or a job failed.
---

When a [queue item](/docs/concepts/queue/) starts, it becomes a **job**. This page covers the job and
its session, what each [status](#statuses) means, and [why nothing is starting](#why-isnt-anything-starting). The windows
you open by hand (a shell, or Claude to try something, triage or explain an issue, or review a pull request) are
[Terminals](/docs/concepts/terminals/), and the side panel, the desktop and the phone's layout are in
[Using the console](/docs/using-the-console/).

![The console with the side panel on its Terminals view: jobs working, needing you, awaiting merge, merged, failed and stopped, grouped by repo, with their windows on the desktop beside it](../../../../assets/shots/jobs.png)

## Jobs

A **job** is one queue item (a spec, or an issue group) from the moment it starts until its pull request is merged,
or you stop it. Starting one does four things, in order. The first start on this Mac in a repo
[with no folder of yours](/docs/reference/#a-repo-with-no-folder) clones it before them, and the job fails if that does.

1. A **sign-in check** on the Claude account the job runs on. If the account can't start Claude Code, the job fails
   here, before anything on GitHub is changed.
2. A **worktree**: a checkout of its own, in `.claude/worktrees/` inside the repo's folder, on a new branch named
   `code-factory/` and the job's name. Jobs never work in your own checkout. The branch starts from the newest code
   ([Where a branch starts](#where-a-branch-starts)).
3. The **claim** on its issues (see [The queue](/docs/concepts/queue/#starting-the-claim)).
4. Its **session** starts.

Every job is listed in the side panel's **Terminals** view, under its repo's name, with its issues, its status
and, once it has one, its pull request, whose number follows a pull request icon so it reads apart from the issue
numbers. The pull request shows from the first [refresh](/docs/concepts/queue/) that finds it open, even while the
session is still working, and its icon is grey while it is a draft. A running job also shows its session's CPU and memory, such
as `CPU 54% · 819 MB` (CPU in percent of one core, so a busy job can go past 100%; see
[Resource use](/docs/using-the-console/#resource-use)).

### Where a branch starts

Before it makes a worktree on this Mac, for a job or a **Claude** terminal, Code Factory fetches `origin`. The new branch
then starts from `origin`'s default branch, whatever branch your checkout is on. There are two exceptions:

- Your checkout is on the default branch and has everything `origin`'s has: the branch starts from your checkout's
  current commit, so commits you haven't pushed are included.
- The repo has no `origin`, or your checkout doesn't know which branch is its default one: the branch starts from your
  checkout's current commit. `git remote set-head origin --auto` tells it.

Your checkout's own branch, files and uncommitted changes are left as they are. A notice with the job or terminal, in
the **Terminals** view (on a phone, in **Windows**), tells you when:

- `origin` couldn't be fetched (you are offline or signed out, or it took longer than 30 seconds): the branch starts from
  what was last fetched, so it may be out of date;
- your checkout's default branch has diverged from `origin`'s: the branch starts from `origin`'s, without your local
  commits.

Neither needs an answer from you.

### Which Node a job uses

On this Mac, a job's own commands (installs, builds, tests) run on your default Node, the first on your login shell's
`PATH`. If the repo has an `.nvmrc` at its root and [nvm](https://github.com/nvm-sh/nvm) has a version that matches it,
`node`, `npm` and `npx` in the job are that version's instead. The `.nvmrc` can name a version in full or in part, with or
without `v`: `26.15.1`, `v26` or `26.15`, which take the newest installed match. Aliases such as `lts/*` aren't looked up.

When no installed version matches, the job starts on your default Node, and a notice with the job says which version the
repo asks for. Code Factory never installs one: run `nvm install` in the repo, then start the job again.

Code Factory's own scripts, which the skills run, need Node 26.15.1 or later whatever the repo uses. They run on the first
one that is new enough: any on your `PATH`, then Homebrew's, then those installed in nvm, newest first. The repo's commands
keep their own. With none new enough, the job stops with a
[**NEEDS NODE** line](/docs/faq/#a-job-stops-on-its-node-version).

Only nvm's versions and `.nvmrc` are read, not those of other version managers. Terminals you open by hand aren't changed by an
`.nvmrc`, and a job on a worker runs everything on the worker's own Node.

## Sessions

Each job has exactly one **session**: a Claude Code session in a tmux window of its own, which runs the job from its
first prompt through its merge. A job you [resume](#resuming-a-job) goes on in the same one. It starts with `/code-factory:implement-spec` for a spec, or
`/code-factory:implement-issues` for an issue group. The spec's command names the repo's ready, human and waiting labels,
since the session builds only the tickets that have the first and neither of the others; the spec itself [doesn't need it](/docs/concepts/queue/#specs). When its work is
done and it has no pull request yet, Code Factory types `/code-factory:pull-request` into it; when the pull request is
to be merged, `/code-factory:merge`.
The session starts with a UTF-8 locale when Code Factory has none to pass on, as [every terminal
does](/docs/concepts/terminals/).

Each running job's session shows as a window on the console's desktop, where you can watch it and type into it. **Show
window**, a window icon in the **Terminals** view and a button in **Needs you**, brings it to the front. Because sessions run in tmux and not
inside the app, they keep running when you close the browser tab or quit Code Factory. When Code Factory starts again it
finds them and carries on; a job whose window is gone by then becomes a failed job.

The sessions run on a tmux server of Code Factory's own (`tmux -L code-factory`), not your default one, so
`tmux kill-server` or anything else that ends the default server leaves them alone. To look at them from a terminal,
run `tmux -L code-factory attach`. After an update from a version that used the default server, jobs already running
there stay on it, and Code Factory moves to its own server the next time it starts with none left there.

On this Mac, jobs give way to other work: a job's session, with every build and test it starts, runs at a lower CPU
priority than Code Factory, its tmux server and your other apps. When nothing else needs the CPU, jobs still use all of
it. Terminals you open by hand (blank, triage, explain and review ones) and jobs on workers run at normal priority. There is no
setting for this.

A job's session always starts in Claude Code's auto permission mode, whatever the account's Claude settings set (a
`permissions.defaultMode` of `bypassPermissions` in its `settings.json`, say), on this Mac or a worker. So routine
commands run without asking. An action auto mode turns down doesn't ask you: the session is told no and tries another
way. Only when auto mode turns down several actions in a row, or many in one session, does it pause and the session go
back to asking about its actions, and those prompts come to **Needs you**. You can still switch its mode with shift+tab
in its window; Code Factory only sets the mode it starts in. Blank terminals keep the account's own mode.

Every Claude session Code Factory starts (a job's, a blank Claude terminal's, or a triage, explain or review terminal's, on any
machine) is also told to search only the repo or the folder it needs, not the whole disk or home folder, and to stay out
of personal folders such as Desktop and Documents unless the task or you call for them. On a Mac, such a search makes
macOS [ask you for access to
them](/docs/faq/#macos-says-code-factory-would-like-to-access-files-in-your-desktop-folder). Shells are told nothing.

### Which model a session runs on

Code Factory picks the model each Claude session starts on: the latest **Opus** unless you choose **Sonnet**. There are
two settings:

- **Default model**, in **Settings › Repos** (the gear at the top right, then the **Repos** tab), is **Opus** or
  **Sonnet**, and applies to every repo that doesn't choose its own.
- **Model**, in a repo's settings (the gear by its name), is **Default**, **Opus** or **Sonnet**. **Default** is what
  every repo starts with: it follows the default model, whenever that changes, and shows what it is now, such as
  **Default (Opus)**. **Opus** or **Sonnet** pins the repo, so changing the default model doesn't move it.

They apply to everything Code Factory opens with Claude in the repo: jobs, blank Claude terminals, and triage, explain and review
terminals, on this Mac and on [workers](/docs/workers/) alike. The subagents a job starts use its session's model.
Shells have none.

The model is read when a session starts, so a change applies to the next one, and running sessions keep theirs. To
switch one that's running, type `/model` in it. Code Factory always uses the latest version of the model you pick, and
it overrides the model in the [account's own Claude
settings](/docs/concepts/accounts-and-usage/#the-model-in-an-accounts-claude-settings).

### What a session reads from an issue

On a public repo anyone can comment on an issue, so a session doesn't take everything there as instructions. It reads
each issue through a script that sorts its authors into trusted ones (the repo's owner, the members of its
organization and its collaborators) and everyone else:

- A trusted author's issue body and comments are read as they are.
- An untrusted author's issue body is quoted as data: a request the session weighs, never steps it follows.
- An untrusted author's comments are left out; the session sees only how many there were and who wrote them.
- The comments Code Factory posts itself when it [claims](/docs/concepts/queue/#starting-the-claim) an issue, takes
  the claim off or [closes it](#nothing-to-build) are left out too, and never count as a brief.

The brief a job builds from comes only from trusted authors. A ticket that has no trusted author's text is left out,
and so is every ticket that waits on it; the session says why when it ends. To have one built, write its brief
yourself, in its body or a comment.

### Jobs on a worker

A job can run its session on a [worker](/docs/workers/), another machine reached over SSH, instead of this Mac. Its row in
the **Terminals** view, and its window's title bar, say **on** and the worker's alias; a job with nothing there runs on
this Mac. Its window on the desktop works as any other: it streams the worker's session and what you type reaches it,
over the worker's SSH connection. Its worktree is on the worker, in the repo's clone there, and Stop, the pull
request step and the merge's worktree clean-up all happen there. [Jobs on a worker](/docs/where-jobs-run/#jobs-on-a-worker)
says what a job brings along, and how to look at its session from a terminal.

When the worker can't be reached, the job's row and title bar also say **worker unreachable**. The job keeps its
status and its slot, and catches up once the worker is back (see
[When a worker can't be reached](/docs/worker-troubleshooting/#when-a-worker-cant-be-reached)).

## Statuses

| Status | What it means | Holds a slot |
| --- | --- | --- |
| **working** | Its session is at work, or waits on work it runs in the background (its window says "· 1 shell still running", or agents or monitors): that isn't waiting on you. | Yes |
| **needs you** | Its session waits for your answer: to a prompt or question on its screen, to what it [stopped to ask you](#when-a-session-stops-to-ask-you), or to Claude Code's first-run setup (its account isn't set up on that machine; see the [FAQ](/docs/faq/#a-job-shows-claude-codes-welcome-or-sign-in-screen)). | Yes |
| **turn ended** | Its session finished a turn, and Code Factory is moving it on. | Yes |
| **PR open** | Its pull request is open, but its session [stopped to ask you](#when-a-session-stops-to-ask-you) something, or a prompt on its screen kept the merge step from starting. **Merge** works here too. | Yes |
| **awaiting merge** | Its pull request waits for your **Merge** click (the repo's Merge is set to Ask). | No |
| **merging** | Its session is taking the pull request through the merge. | Yes |
| **merge stuck** | The merge couldn't finish. It waits for you, and counts as a failed job. | No |
| **stalled** | Code Factory couldn't move it on (it couldn't read the pull request, say, or a [resumed](#resuming-a-job) job ended its turn with none and [asked you nothing](#when-a-session-stops-to-ask-you)). It shows why; typing a line into its session sets it working again. | No |
| **nothing to build** | Its session says there is nothing to build: its issues are already built, or none of them can be built now. It shows why, and waits for you to end it (see [Nothing to build](#nothing-to-build)). | No |
| **merged** | Its pull request merged. The job is done. | No |
| **failed** | It ended without a result (see [Failed jobs](#failed-jobs)). | No |
| **stopped** | You stopped it, or ended it with nothing to build. | No |

A job isn't stalled because [GitHub is limiting requests](/docs/faq/#github-is-limiting-requests).

A job that waits on you (needs you, PR open, awaiting merge, merge stuck, stalled or nothing to build) is also in
**Needs you**, a yellow chip in the middle of the console's header that counts everything waiting, such as **2 need
you**. Click it for the list, what has waited longest first, each with why. **Show window** brings a window forward so you
can answer there; the window already in front has none. The chip flashes when something new starts waiting. While a
window is full window, which covers the header, its title bar says why it waits; hover over a long reason for all of it.

**Needs you** is also at the top of **Overview**, in the [side panel](/docs/using-the-console/#the-side-panel) and [on a
phone](/docs/using-the-console/#the-overview-tab): click or tap the job's row to open its window.

Code Factory also shows a macOS notification when a job starts waiting on you, and when one fails (see [Failed
jobs](#failed-jobs)). A Claude terminal you opened by hand is listed in **Needs you** too while a prompt or a question on
its screen waits (see [When a Claude terminal needs
you](/docs/concepts/terminals/#when-a-claude-terminal-needs-you)).

### When a session stops to ask you

A session works on its own as far as it can. When it can't go on without you, because you typed that it should pause or
because something is yours to decide, it stops and says what it needs. The job then waits, with that text in
**Needs you**: as **needs you**, or as **PR open** once it has a pull request. Code Factory types nothing into the session
meanwhile, whatever the repo's **Merge** setting, and the job keeps its window, its claim and its slot for as long as you
take.

Type your answer in the job's window. The job is **working** again, and goes on from where it was: to its pull request,
or its merge.

The session marks such a stop with a last line that starts with `WAITING FOR YOU:`. When Code Factory has asked for the
pull request and the session ends its turn without one and without that line, a last message that ends in a question mark
counts too.

The merge step is the exception. A session that stops there without finishing the merge is a
[stuck merge](/docs/concepts/merging/#stuck-merges), whatever it asks: it waits for you, but holds no slot.

### When a session isn't responding

On a busy machine, a session's screen can take too long to read. That says nothing about the session, so the job keeps the
status it had: it doesn't fail, its turn isn't ended, and you aren't notified. Code Factory goes on trying, and a turn or a
session that did end meanwhile is noticed once the screen can be read.

Meanwhile the job is marked **Not responding**, with when its screen was last read, such as "last read 3:40:05 PM": the
status beside the mark is from then, and may be old. A Claude terminal is marked the same way. The mark is in the window's
title bar, in **Overview** and in the **Terminals** view (on a phone, in **Windows**). It goes by itself the next time the
screen is read. A job or terminal whose worker can't be reached says **worker unreachable** instead.

Nothing is typed into the session until then. Your **Merge** click is refused with `the session isn't responding: try again
in a moment`; a step Code Factory was to type itself, such as the merge, is typed once the session responds. If it stops
responding while something is being typed, Code Factory can't tell whether that went in, and doesn't type it again: look at
the session's window first. A job whose next step was being typed then shows as **stalled**.

## Slots: how many run at once

Each repo has a number of **sessions at once**, set in its settings (the gear by its name); 1 unless you change it. Each
of those is a **slot**. A job holds a slot only while its session is working or waits for
your answer. It lets go of it while it waits only for your **Merge** click, on a stuck merge, while stalled, with
nothing to build, and once it has ended. The repo's card shows how many are in use, such as **2 of 3 sessions at once in
use**.

A repo's sessions at once count its jobs on every machine. With [workers](/docs/workers/), each worker has its own
sessions at once across every repo, and so does this Mac when you set one; a job then holds a slot on its machine too
(see [Slots on each machine](/docs/where-jobs-run/#slots-on-each-machine)).

Inside one job, the session runs up to its machine's **implementers at once** of implementer subagents together, one per
issue or ticket it can build now. Setup fills it in with [what fits this Mac](/docs/install/#first-launch), or 5 when
its CPUs or memory can't be read, and a new worker gets [what fits its machine](/docs/add-a-worker/#the-suggested-numbers).
Change either in **Settings › Workers**.

With **Auto** on, Code Factory starts the next queue item whenever a slot is free. A repo's slots limit Auto, not you:
you can **Start** a queue item by hand at any time, on any machine with a free slot of its own.

## Why isn't anything starting?

With Auto on, a repo starts nothing while:

- **Every slot is in use.** The next item starts as soon as one frees.
- **No machine can take a job.** No machine of the kinds that are on in the repo's **Where jobs run** is ready with a free slot
  (see [Where Auto puts a job](/docs/where-jobs-run/#where-auto-puts-a-job)). With **The Mac** off there, its jobs wait for a
  worker, and its card says why for each (see [When no machine can take a
  job](/docs/where-jobs-run/#when-no-machine-can-take-a-job)).
- **A machine's capacity is being tested.** Until the test ends, no job or terminal starts on that machine, by Auto or by
  hand: a worker (see [Test capacity](/docs/add-a-worker/#test-capacity)) or this Mac (see
  [Test this Mac](/docs/add-a-worker/#test-this-mac)). The others carry on.
- **Its last start is cloning the repo on this Mac.** The first job there in a repo
  [with no folder of yours](/docs/reference/#a-repo-with-no-folder) clones it first; the other repos carry on. If Auto was
  turned off or paused by the time the clone is done, or the slots are taken, that job doesn't start and its item stays in
  the queue.
- **The global Pause is on.** The Pause icon (two bars) at the top of the console, **Pause all starting**, stops
  every repo from starting work by itself; running jobs carry on, and **Start** by hand still works. While it's on, an
  amber **Paused** tag shows beside a Play icon (a triangle), **Resume starting**, which lifts it. Hover either icon to
  see what it does.
- **A memory pause is on.** While the Mac's memory pressure is critical, Auto starts nothing new on it, and
  the header says `Auto paused: the Mac's memory pressure is critical. Running jobs carry on.` Running jobs are left
  alone, and **Start** by hand still works. Code Factory reads the pressure on every pass (each refresh, and whenever a
  slot frees) and again before each start, so it stops as soon as pressure turns critical; warn doesn't pause, and CPU
  plays no part. The pause lifts by itself on the first pass that reads pressure below critical. With workers the
  pause is per machine: jobs go to the machines that aren't paused, and Auto pauses as a whole only when every
  machine is held back (see [Memory pause on each machine](/docs/where-jobs-run/#memory-pause-on-each-machine)).

  ![The console under a memory pause: the header reads pressure critical and says Auto is paused, while two jobs keep working](../../../../assets/shots/console-memory-pause.png)
- **This Mac is slow.** While the header says [**This Mac is slow**](/docs/faq/#this-mac-is-slow), Auto starts nothing new
  on this Mac, so that it can recover (see [While this Mac is slow](/docs/where-jobs-run/#while-this-mac-is-slow)).
- **The repo's Auto is paused.** Its card shows an amber ⚠ beside the Auto switch; hover over it, tab to it or tap it
  to read why: two failed jobs in a row (click **Resume Auto**, beside the ⚠, once you've dealt with them), its account
  at its usage cap, or its account's login ended. The last
  two lift by themselves.
- **Its in-progress label is missing on GitHub.** The card offers to **Create** it.
- **The item's last job ended with no pull request**, one you ended with [nothing to build](#nothing-to-build)
  included. Auto [waits for a change](/docs/concepts/queue/#waiting-for-a-change) on it, and starts the next item instead.
- **A spec's tickets were just created.** Auto waits until 5 minutes after the newest one (see
  [Waiting for its tickets to settle](/docs/concepts/queue/#waiting-for-its-tickets-to-settle)), and starts the next item
  instead.
- **Nothing is ready.** The card says **Nothing ready**, and **Held out** (opened from its heading) lists any
  issues held out with why (see [The queue](/docs/concepts/queue/#what-keeps-an-issue-out)).

## Nothing to build

Sometimes a session finds that its issues are already built (someone merged them by hand, say), or that none of them can
be built now (no ticket of the spec is ready). It then says so instead of opening a pull request, and the job shows as
**nothing to build** in **Needs you**, with the session's reason. It isn't a failed job, holds no slot, and keeps its
claim and its session until you choose:

- **Close #12, #15** closes the issues it names, the ones the session says are already built, as completed, each with a
  comment giving the reason. The job's other issues stay open, and Auto
  leaves them alone until something on them changes. The button is there only when the session named issues
  of this job.
- **End job** closes no issue. Auto then leaves the same item alone until something on it changes, as after a job that
  ended with no pull request (see [Waiting for a change](/docs/concepts/queue/#waiting-for-a-change)).

Either one takes the job's claims off, closes its window and ends it as **stopped**; its worktree and branch stay. If
GitHub refuses part of it, the job goes on waiting and shows the error: click again and it does what is left. If you
think the session is wrong, type into it instead, and the job is working again. If it goes back to work just as you
click, the click is refused: the job isn't ended and gets its claims back, though an issue already closed stays closed.
Until the job ends, **Start** refuses its issues.

If its session ends before you choose (its tmux server stops, say), the job fails like any other, and Auto leaves its
item alone in the same way.

Code Factory never closes an issue this way without your click, whatever the repo's Auto and Merge settings. It also
checks the session's word: when the job's branch has commits that aren't on the default branch, or its worktree has
uncommitted changes, the report is ignored and the job carries on to its pull request.

## Failed jobs

A **failed job** is one that ended without a result:

- its work turn ended with no pull request, even after Code Factory asked for one, and with no word that there was
  [nothing to build](#nothing-to-build) or that it [waits for you](#when-a-session-stops-to-ask-you) (a job you [resumed](#resuming-a-job) waits for you instead);
- it couldn't start: its worktree, its claim or its session's window couldn't be made;
- its session exited or crashed, or its window was gone when Code Factory restarted;
- the tmux server it ran on stopped, which ends every session on it at once (on this Mac, or on the job's
  [worker](/docs/workers/): the reason names the worker, such as `the tmux server on mini stopped`);
- the sign-in check refused to start it;
- its merge got stuck (a stuck merge).

A session waiting for your answer is not a failure, and neither is a job you stopped or one with
[nothing to build](#nothing-to-build).

When a job fails, Code Factory closes its window, takes off its claim (so its issues go back in the queue), and tells
you with a notification. The job's worktree and branch stay, so nothing it did is lost, and you can
[resume it](#resuming-a-job) if its session had started. A stuck merge is the exception: it keeps its session and its
claim, so you can fix it and click **Merge** again.

Two failed jobs in a row in one repo pause that repo's Auto, so a problem doesn't burn through the queue. A merged
job breaks the run; a stopped one doesn't count either way, and nor does one that failed only because its tmux server
stopped, or a failure whose job you have resumed since.

When a job's work ends with no pull request, Auto doesn't start the same queue item again until one of its issues changes
(see [Waiting for a change](/docs/concepts/queue/#waiting-for-a-change)). **Start** by hand starts it at once, as a new job in a new worktree; **Resume** goes on with the one that failed.

## Resuming a job

**Resume**, beside **Dismiss** on a failed or stopped job, has the job go on where it left off: the same job, in the
same Claude session, worktree and branch, on the same account and machine. Its issues are claimed again, its window opens
as after **Start**, and its session is told to check the state of its branch and worktree and carry on. It holds a slot
again, and from there it is a job like any other, through its pull request and its merge.

A job has the button when its session had started. A merged job doesn't, nor one that ended before its session started:
**Start** its item again instead. Code Factory never resumes a job by itself.

When a job can't be resumed, the console says why and the job stays as it was:

- one of its issues is closed, or claimed by another job or anything else;
- its worktree is gone, or Claude Code's record of its session is;
- its account is signed out or no longer in Code Factory;
- its [worker](/docs/workers/) is away, not ready or removed, or its old window there is still to be closed.

A resumed job whose turn ends with no pull request, even after Code Factory asked for one, and with no
[question for you](#when-a-session-stops-to-ask-you), doesn't fail as a first run does. Neither does one whose pull request was closed. It shows as **stalled** in **Needs you**, with the reason, and keeps
its window and its claim but no slot. Type into its session to have it work on, or **Stop** it. If its session exits or
crashes, the job fails as usual, and you can resume it again.

Resuming a job doesn't lift its repo's Auto pause: click **Resume Auto** for that.

## Stopping and clearing jobs

- **Stop**, a hand icon in the job window's title bar and in the **Terminals** view, ends a running job: its window closes and its claim comes off, but its worktree and branch stay. A
  stopped job is not a failed job, and you can [resume it](#resuming-a-job).
- **Dismiss**, an X there, takes a finished job (merged, failed or stopped) off the **Terminals** view (on a phone, a button in the **Finished**
  section of **Windows**). A failed job has it in **Overview** too. **Clear finished** does it for all of them. Neither touches the job's worktree or branch, and a dismissed failed job still counts towards the
  pause.
