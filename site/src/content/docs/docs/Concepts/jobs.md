---
title: Jobs and sessions
description: What a job is, the Claude Code session that runs it, how slots limit what runs at once, what a failed job is, and blank terminals.
---

When a [queue item](/docs/concepts/queue/) starts, it becomes a **job**. This page covers what's running, what each job's
status means, and why something is waiting.

![The console with the side panel on its Terminals view: jobs working, needing you, awaiting merge, merged, failed and stopped, grouped by repo, with their windows on the desktop beside it](../../../../assets/shots/jobs.png)

## Jobs

A **job** is one queue item (a spec, or an issue group) from the moment it starts until its pull request is merged,
or you stop it. Starting one does four things, in order:

1. A **sign-in check** on the Claude account the job runs on. If the account can't start Claude Code, the job fails
   here, before anything reaches GitHub.
2. A **worktree**: a checkout of its own, in `.claude/worktrees/` inside the repo's folder, on a new branch named
   `code-factory/` and the job's name. Jobs never work in your own checkout. The branch starts from the newest code
   ([Where a branch starts](#where-a-branch-starts)).
3. The **claim** on its issues (see [The queue](/docs/concepts/queue/#starting-the-claim)).
4. Its **session** starts.

Every job is listed in the side panel's **Terminals** view, under its repo's name, with its issues, its status
and, once it has one, its pull request, whose number follows a pull request icon so it reads apart from the issue
numbers. A running job also shows its session's CPU and memory, such
as `CPU 54% · 819 MB` (CPU in percent of one core, so a busy job can go past 100%).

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

## The side panel

The side panel, beside the desktop, has a rail of two buttons at its left edge:

- **Repos** shows each repo's card, with its queue, Auto, **Open terminal** and settings, then **Add repo**.
- **Terminals** shows everything running in Code Factory's tmux session, grouped by repo: each repo's jobs, then its
  blank terminals. **Clear finished** is at the top while a job has finished, and **Other windows** at the bottom.

Both list repos alphabetically by `owner/name`, ignoring letter case, as Settings does; a repo you add takes its place
among them. The config file keeps its own order, which is the order Auto fills repos in.

Click the button of the view that's showing to hide the panel and give the desktop the whole width; click either
button to bring it back. The **Terminals** button counts the running jobs and open blank terminals, and shows an amber
dot while a job or a Claude terminal needs you, so you can leave the panel on **Repos**, or hidden, without missing anything. The browser
remembers which view was showing. Accounts are in **Settings › Accounts** (the gear at the top right).

## The desktop's windows

The taskbar lists the desktop's windows in alphabetical order, ignoring case, and **Tile**, **Cascade** and
**Auto tile** arrange them in the same order. **Auto tile** tiles again when a window
opens, closes, is minimized or comes back, and when the browser window changes size. A window you moved or resized by hand
stays there while only **Needs you** comes or goes.

With [workers](/docs/workers/), the taskbar button of a job, a blank terminal or a tmux window Code Factory doesn't own
has the worker it's on in a tag after its name. A long name is cut short before the tag is; hover over the button for
both in full. A window on this Mac has no tag.

## On a phone

On a screen 900 pixels wide or narrower (a phone, or a tablet held upright), the console has no desktop. A tab bar
along the bottom has three tabs. The console opens on the first, **Overview**; loaded at a window's link (a reload, a
notification's tap), it opens on that window, with **Windows** behind it:

- **Overview** shows how things stand: what needs you, what is running, what failed and what is up next (see
  [Overview](#the-overview-tab)). Its badge counts every job and Claude terminal waiting on you, and shows from every tab.
- **Repos** holds the side panel's **Repos** view: each repo's card, with its queue, **Start** and **Open terminal**.
  The tab bar is the phone's only menu: there's no Repos and Terminals rail, and what the **Terminals** view shows
  is in **Windows** instead.
- **Windows** lists every window: each running job's session and each blank, triage or review terminal. Windows that wait on
  you come first, in alphabetical order, then all the others, also in alphabetical order. Each row shows the window's name, its repo, its status and,
  for one on a [worker](/docs/workers/), the worker's name; one waiting on you also says why. A job's row also shows what
  the **Terminals** view shows of it: its issue links, its pull request, its CPU and memory while it runs, and its
  error if it has one (a blank terminal's row shows its CPU and memory, a triage terminal's its issue link, and a review terminal's its pull request link). A job or Claude terminal that needs you after
  its window closed (its terminal ended while the session runs on) keeps its row among those that wait on you, and a tap opens its window
  again. A running job whose window closed and that doesn't wait on you is listed among the others, and a tap
  opens its window again too.
  After the windows, a **Finished** section lists the jobs that aren't running any more (merged, failed, stopped),
  each with its status, issue links, pull request and error, **Merge** where it applies and **Dismiss**, and
  **Clear finished** above them. A finished job that still waits on you is listed there only, and says why. With nothing open and nothing finished, the list points you to **Repos**.

Tap a row to open its window full screen. The console's header makes way for the window's own bar: a back chevron,
the window's name, its status and its buttons (**Merge**, **Stop**). While the on-screen keyboard is up, the window
fits the space above it, so the line you type on stays in view. The back chevron, the browser's Back or your phone's
back gesture take you back to the tab you opened it from, **Overview** or **Windows**, scrolled where you left it. A
reload, or a tap on a [push notification](/docs/remote-access/#push-notifications), opens its window the same way, with
**Windows** behind it, even if you first opened that window from **Overview**. Opening a terminal in **Repos** opens its
window full screen too, and Back from it goes to **Windows**.

### The Overview tab

![Overview on a phone: two jobs that need you, one of them with Merge, two running, one failed with Dismiss, what is up next in three repos, an account at its usage cap, and the Mac and two workers with their CPU and memory](../../../../assets/shots/overview-phone.png)

**Overview** is one page to scroll, with every row shown. It names work by the title of its spec, issue or pull request,
and leaves out a section with nothing in it. From top to bottom:

- **Needs you**: every job and Claude terminal waiting on you, the longest waiting first, with why and for how long. Tap
  one to open its window. **Merge**, and **Close** and **End job** for a job with [nothing to build](#nothing-to-build),
  are on the row.
- **Running now**: every other running job, with its repo, the machine it's on, for how long it has run and its status,
  or **worker unreachable**. Tap one to open its window.
- **Failed**: failed jobs, the last started first, each with its error and **Dismiss**. They have no window to open.
- **Up next**: the next queue item of each repo that has one, with whether the repo's Auto is on, off or paused, and a line
  above them when Auto is paused in every repo. Tap one to go to the repo's card in **Repos**, where **Start** is. The tap itself starts
  nothing.
- **Accounts**: what is left of each account's [usage](/docs/concepts/accounts-and-usage/) windows, such as
  `5 h 62%, 7 d 48% left`. One at its usage cap, or that can't start jobs, is marked in amber and says why.
- **Machines**: this Mac's CPU and memory, amber or red as in the header, and a line for each
  [worker](/docs/workers/) with its own and how it is: **OK**, **problem**, **checking** or **being set up**. A worker
  whose figures can't be read, such as one that's asleep, shows `–` in their place.

With nothing running, waiting on you or failed, a line at the top says all is quiet. Before you add a repo, the page
points you to **Repos**. Shells, reviews that don't wait on you and finished jobs are in **Windows**. The desktop has no
**Overview**.

### Typing on a phone

On a touch screen (a phone or a tablet, in either layout), a live terminal has two more rows under it, just above
the on-screen keyboard:

- A **key bar** with the keys a phone's keyboard lacks: **Esc**, **Tab**, **⇧Tab**, **^C**, the four arrows and
  **⇧⏎**. Each sends its key to the session as if you'd typed it, so you can pick an answer to a Claude prompt with
  the arrows, cancel with Esc, or switch mode with ⇧Tab. **⇧⏎** starts a new line without sending: in the compose box
  while you're typing there, and in Claude's prompt otherwise. Tapping a key leaves the keyboard up. The bar scrolls
  sideways if it doesn't fit.
- A **compose box**, an ordinary text field with **Send**, for typing, pasting or dictating a whole line, with the
  keyboard's autocorrect and suggestions: nothing reaches the session until you send it. **Send** (or the keyboard's Enter) sends its text followed by Enter, and an empty
  **Send** is Enter on its own, which is how you answer a prompt with Enter. Pasted text of several lines goes in as a paste would.

To type key by key instead, tap the terminal itself. In a Claude window, two quick spaces after a word type a full stop
and a space there, as they do elsewhere on a phone. With a mouse and keyboard neither row shows.

In a Claude window, **+** beside the compose box adds [images](#adding-images-to-a-claude-window) from the phone.

### Reading on a phone

On a touch screen, swipe down on a terminal to scroll back through what the session printed, and up to come forward
again; scrolling forward past the end takes you back to the live screen. While you're scrolled back, the terminal
shows **Back to live**, which takes you straight there, as sending from the key bar or compose box does. In a window
where Claude is running, a swipe scrolls Claude's conversation itself, as a mouse wheel does on a desktop, so there's
no **Back to live**: swipe up to come back down, or just type. Pinch with
two fingers to make the terminal's text larger or smaller: the size you pick is kept on that device, for every
terminal. A tap still brings up the keyboard; a swipe doesn't.

Turning a tablet, or resizing the browser past 900 pixels, switches between the desktop and the tabs without closing
an open window or its connection.

## Adding images to a Claude window

Paste an image into a Claude window (a job's session, a blank Claude terminal, or a triage or review terminal), or drop an image
file on it, and it lands in Claude's prompt as **[Image #1]**, for you to write around and send. On a Mac, paste with
Cmd-V. On a touch screen, tap **+** beside the compose box to pick images, or paste one into the box. It works the same
from another device, and for a session on a [worker](/docs/workers/): Code Factory copies the image to the machine the
session runs on.

It takes PNG, JPEG, GIF and WebP images of up to 10 MB each. When one can't be added, the window says why at its bottom
right. When what you copied has text too, as cells from a spreadsheet do, the text is pasted instead. While an image is
on its way, Enter and **Send** do nothing, so the prompt doesn't go without it; if the connection drops meanwhile, the
image goes in once the terminal is back.

The images are kept in Code Factory's own folder on that machine, never in the repo, and are deleted when the session's
window closes. A shell takes no images, and neither does a tmux window Code Factory didn't open.

## Open in Claude

Every Claude session starts with Remote Control on, so it also shows up in the Claude app. Each Claude window (a job's
session, a blank Claude terminal, a triage or review terminal) has **Open in Claude** in its bar, on the desktop and full screen
on a phone. It opens that session in the Claude app at `claude.ai/code`: on a phone with the Claude app it opens in the
app, so you can carry on the conversation there and keep the console for the queue, jobs and notifications. A shell
has none.

When Code Factory can't find the session (it has only just started, say), **Open in Claude** opens the Claude app's
list of sessions instead, where it shows under its window's name. For a session on a [worker](/docs/workers/), Code Factory
looks it up on the worker.

## Resource use

The console's header shows this Mac's CPU (over all its cores), the memory in use of the total, and the memory
pressure, such as `CPU 34%  21 GB / 32 GB  pressure normal`. With [workers](/docs/workers/), it shows a **Machines** chip
instead: this Mac's CPU and memory and the number of workers, coloured by the worst machine and naming it. Click it
for every machine's figures, each worker's read over its connection. On a phone, the header's figures condense to a chip of CPU and memory
percent, such as `34% · 67%`, that opens to the full figures, and [Overview](#the-overview-tab) lists each machine's. The figures turn amber when memory pressure rises or the
CPU stays near full, and red at critical memory pressure. At critical pressure Auto also holds back by itself on that
machine (a [memory pause](#why-isnt-anything-starting)). Each running job and each open blank terminal shows its own
share on its row, a job on a worker of that worker's machine. The figures are current values, read each
time the console refreshes; CPU shows `–` until it has two readings.

## Sessions

Each job has exactly one **session**: a Claude Code session in a tmux window of its own, which runs the job from its
first prompt through its merge. It starts with `/code-factory:implement-spec` for a spec, or
`/code-factory:implement-issues` for an issue group. The spec's command names the repo's ready label, since the session
builds only the tickets that have it; the spec itself [doesn't need it](/docs/concepts/queue/#specs). When its work is done and
it has no pull request yet, Code Factory types `/code-factory:pull-request` into it; when the pull request is to be
merged, `/code-factory:merge`.

A job's session always starts in Claude Code's auto permission mode, whatever the account's Claude settings set (a
`permissions.defaultMode` of `bypassPermissions` in its `settings.json`, say), on this Mac or a worker. So routine
commands run without asking. An action auto mode turns down doesn't ask you: the session is told no and tries another
way. Only when auto mode turns down several actions in a row, or many in one session, does it pause and the session
go back to asking about its actions, and those prompts come to **Needs you**. You can still switch its mode with shift+tab in its window; Code Factory only sets the mode it starts
in. Blank terminals keep the account's own mode.

Every Claude session Code Factory starts (a job's, a blank Claude terminal's, or a triage or review terminal's, on any machine) is
also told to search only the repo or the folder it needs, not the whole disk or home folder, and to stay out of
personal folders such as Desktop and Documents unless the task or you call for them. On a Mac, such a search makes macOS
[ask you for access to them](/docs/faq/#macos-says-code-factory-would-like-to-access-files-in-your-desktop-folder).
Shells are told nothing.

### Which model a session runs on

Code Factory picks the model each Claude session starts on: the latest **Opus** unless you choose **Sonnet**. There are
two settings:

- **Default model**, in **Settings › Repos** (the gear at the top right, then the **Repos** tab), is **Opus** or
  **Sonnet**, and applies to every repo that doesn't choose its own.
- **Model**, in a repo's settings (the gear by its name), is **Default**, **Opus** or **Sonnet**. **Default** is what
  every repo starts with: it follows the default model, whenever that changes, and shows what it is now, such as
  **Default (Opus)**. **Opus** or **Sonnet** pins the repo, so changing the default model doesn't move it.

They apply to everything Code Factory opens with Claude in the repo: jobs, blank Claude terminals, and triage
and review terminals, on this Mac and on [workers](/docs/workers/) alike. The subagents a job starts use its session's model. Shells
have none.

The model is read when a session starts, so a change applies to the next one, and running sessions keep theirs. To
switch one that's running, type `/model` in it. Code Factory always uses the latest version of the model you pick, and
it overrides the model in the [account's own Claude settings](/docs/concepts/accounts-and-usage/#the-model-in-an-accounts-claude-settings).

Each running job's session shows as a window on the console's desktop, where you can watch it and type into it.
**Show window** in the **Terminals** view, or in **Needs you**, brings it to the front. Because sessions run in tmux and not inside the app, they keep
running when you close the browser tab or quit Code Factory. When Code Factory starts again it finds them and carries
on; a job whose window is gone by then becomes a failed job.

The sessions run on a tmux server of Code Factory's own (`tmux -L code-factory`), not your default one, so
`tmux kill-server` or anything else that ends the default server leaves them alone. To look at them from a terminal,
run `tmux -L code-factory attach`. After an update from a version that used the default server, jobs already running
there stay on it, and Code Factory moves to its own server the next time it starts with none left there.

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
request step and the merge's worktree clean-up all happen there. To look at it from a terminal, run
`ssh -t <alias> tmux -L code-factory attach` (with `tmux` on that machine's `PATH`); for a worker
added by its address, `ssh -F ~/.config/code-factory/ssh_config -t <name> tmux -L code-factory attach`.

When the worker can't be reached, the job's row and title bar also say **worker unreachable**. The job keeps its
status and its slot, and catches up once the worker is back (see
[When a worker can't be reached](/docs/workers/#when-a-worker-cant-be-reached)).

## Statuses

| Status | What it means | Holds a slot |
| --- | --- | --- |
| **working** | Its session is at work, or waits on work it runs in the background (its window says "· 1 shell still running", or agents): that isn't waiting on you. | Yes |
| **needs you** | A prompt or question on its screen waits for your answer, or Claude Code's first-run setup (its account isn't set up on that machine; see the [FAQ](/docs/faq/#a-job-shows-claude-codes-welcome-or-sign-in-screen)). | Yes |
| **turn ended** | Its session finished a turn, and Code Factory is moving it on. | Yes |
| **PR open** | Its pull request is open, but a prompt on its screen kept the merge step from starting. | Yes |
| **awaiting merge** | Its pull request waits for your **Merge** click (the repo's Merge is set to Ask). | No |
| **merging** | Its session is taking the pull request through the merge. | Yes |
| **merge stuck** | The merge couldn't finish. It waits for you, and counts as a failed job. | No |
| **stalled** | Code Factory couldn't move it on (it couldn't read the pull request, say). It shows why; typing a line into its session sets it working again. | No |
| **nothing to build** | Its session says there is nothing to build: its issues are already built, or none of them can be built now. It shows why, and waits for you to end it (see [Nothing to build](#nothing-to-build)). | No |
| **merged** | Its pull request merged. The job is done. | No |
| **failed** | It ended without a result (see [Failed jobs](#failed-jobs)). | No |
| **stopped** | You stopped it, or ended it with nothing to build. | No |

A job that waits on you (needs you, PR open, awaiting merge, merge stuck, stalled or nothing to build) is also listed in **Needs you**
at the top of the console, with why (on a phone, at the top of [Overview](#the-overview-tab)). **Show window** brings its window forward so you can answer there; on a phone, tap its row. Code Factory
also shows a macOS notification when a job starts waiting on you, and when one fails (see [Failed jobs](#failed-jobs)).
A Claude terminal you opened by hand is listed there too while a prompt or a question on its screen waits (see
[When a Claude terminal needs you](#when-a-claude-terminal-needs-you)); the list puts what has waited longest first.

While the window in front on the desktop (or the one full window) is itself one that needs you, the whole **Needs you**
list is hidden, even when others wait too, so the desktop has its room. That window then says why it waits in a line
under its title bar. Bring another window to the front, or minimize that one, and the list is back; the others that wait
keep their marks in the taskbar and the **Terminals** view meanwhile.

## Slots: how many run at once

Each repo has a number of **sessions at once**, set in its settings (the gear by its name); 1 unless you change it.
Each of those is a **slot**. A job holds a slot only while its session is working, or while a prompt on its screen
waits for your answer. It lets go of it while it waits only for your **Merge** click, on a stuck merge, while stalled,
with nothing to build, and once it has ended. The repo's card shows how many are in use, such as **2 of 3 sessions at once in use**.

A repo's sessions at once count its jobs on every machine. With [workers](/docs/workers/), each worker has its own
sessions at once across every repo, and so does this Mac when you set one; a job then holds a slot on its machine too
(see [Slots on each machine](/docs/workers/#slots-on-each-machine)).

Inside one job, the session runs up to its machine's **implementers at once** of implementer subagents together, one per
issue or ticket it can build now. Setup fills it in with [what fits this Mac](/docs/install/#first-launch), or 5 when
its CPUs or memory can't be read, and a new worker gets [what fits its machine](/docs/workers/#the-suggested-numbers).
Change either in **Settings › Workers**.

With **Auto** on, Code Factory starts the next queue item whenever a slot is free. A repo's slots limit Auto, not you:
you can **Start** a queue item by hand at any time, on any machine with a free slot of its own.

## Why isn't anything starting?

With Auto on, a repo starts nothing while:

- **Every slot is in use.** The next item starts as soon as one frees.
- **No machine can take a job.** This Mac's own sessions at once are in use, and no worker the repo may run on is
  ready with a free slot (see [Where Auto puts a job](/docs/workers/#where-auto-puts-a-job)).
- **A machine's capacity is being tested.** Until the test ends, no job or terminal starts on that machine, by Auto or by
  hand: a worker (see [Test capacity](/docs/workers/#test-capacity)) or this Mac (see
  [Test this Mac](/docs/workers/#test-this-mac)). The others carry on.
- **Its jobs wait for a worker.** The repo's **Where jobs run** is **Workers only**, and no worker can take a job: its card
  says why for each (see [When jobs wait for a worker](/docs/workers/#when-jobs-wait-for-a-worker)).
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
  machine is (see [Memory pause on each machine](/docs/workers/#memory-pause-on-each-machine)).

  ![The console under a memory pause: the header reads pressure critical and says Auto is paused, while two jobs keep working](../../../../assets/shots/console-memory-pause.png)
- **The repo's Auto is paused.** Its card shows an amber ⚠ beside the Auto switch; hover over it, tab to it or tap it
  to read why: two failed jobs in a row (click **Resume Auto**, beside the ⚠, once you've dealt with them), its account
  at its usage cap, or its account's login ended. The last
  two lift by themselves.
- **Its in-progress label is missing on GitHub.** The card offers to **Create** it.
- **The item's last job ended with no pull request**, one you ended with [nothing to build](#nothing-to-build)
  included. Auto waits for one of its issues to change, or, for a spec, for
  it to come back after being held out (see
  [Failed jobs](#failed-jobs)), and starts the next item instead.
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
think the session is wrong, type into it instead, and the job is working again. Until the job ends, **Start** refuses
its issues.

If its session ends before you choose (its tmux server stops, say), the job fails like any other, and Auto leaves its
item alone in the same way.

Code Factory never closes an issue this way without your click, whatever the repo's Auto and Merge settings. It also
checks the session's word: when the job's branch has commits that aren't on the default branch, or its worktree has
uncommitted changes, the report is ignored and the job carries on to its pull request.

## Failed jobs

A **failed job** is one that ended without a result:

- its work turn ended with no pull request, even after Code Factory asked for one, and with no word that there was
  [nothing to build](#nothing-to-build);
- it couldn't start: its worktree, its claim or its session's window couldn't be made;
- its session exited or crashed, or its window was gone when Code Factory restarted;
- the tmux server it ran on stopped, which ends every session on it at once (on this Mac, or on the job's
  [worker](/docs/workers/): the reason names the worker, such as `the tmux server on mini stopped`);
- the sign-in check refused to start it;
- its merge got stuck (a stuck merge).

A prompt you haven't answered yet is not a failure, and neither is a job you stopped or one with
[nothing to build](#nothing-to-build).

When a job fails, Code Factory closes its window, takes off its claim (so its issues go back in the queue), and tells
you with a notification. The job's worktree and branch stay, so nothing it did is lost. A stuck merge is the exception:
it keeps its session and its claim, so you can fix it and click **Merge** again.

Two failed jobs in a row in one repo pause that repo's Auto, so a problem doesn't burn through the queue. A merged
job breaks the run; a stopped one doesn't count either way, and nor does one that failed only because its tmux server
stopped.

When a job's work ends with no pull request, Auto doesn't start the same queue item again straight away: another
session would most likely end the same way. It waits until one of the item's issues has a change to its labels or its
sub-issues, or a new comment from a trusted author (the repo's owner, a member of its organization, or a collaborator),
then starts it again. A comment from anyone else changes nothing. The exception is a spec held out at the first read after its job failed
because one of its ready tickets waits on a blocker outside the spec: it is started again as soon as it is back in the
queue, since that blocker closing is what changed. A spec out for any other reason (its tickets' blockers form a
cycle, it is still claimed, or skipped) waits for a change. **Start** by hand starts it at once.

## Stopping and clearing jobs

- **Stop** ends a running job: its window closes and its claim comes off, but its worktree and branch stay. A
  stopped job is not a failed job.
- **Dismiss** takes a finished job (merged, failed or stopped) off the **Terminals** view (on a phone, the **Finished**
  section of **Windows**, and **Failed** in **Overview**), and **Clear finished** does it for all of them. Neither touches the job's worktree or branch, and a dismissed failed job still counts towards the
  pause.

## Blank terminals

A **blank terminal** is a shell, or a Claude Code session with no prompt (but a triage or review terminal's, below), that you
open by hand in a repo:
**Open terminal** in the repo's card, then **Shell** or **Claude** (Claude runs on the repo's account). Each opens
in a tmux window of its own, on the console's desktop and listed in the **Terminals** view under the repo, after its
jobs, with **Open** and **Close**.

**Start triage** in the card's Triage section opens a **triage terminal**: a blank Claude session whose first prompt
is `/triage` and the issue's number, one per issue (see [The triage queue](/docs/concepts/queue/#the-triage-queue)).

**Review** or **Review & fix** on a row of the card's **Open pull requests** opens a [review terminal](#review-terminals).

A **Claude** terminal (a triage or review terminal too) starts with Remote Control on, as a job's session does, so it shows up
in Remote Control under its window name, and you can reach it from your phone: a Claude terminal's is such as
`code-factory-claude-7079`, and a triage terminal's has its issue's number, such as `code-factory-triage-9`. A review
terminal's has its pull request's, such as `code-factory-review-20`.

A blank terminal is not a job: it has no claim, holds no slot, never counts as failed, and Code Factory doesn't move
it on. The one thing it watches for is a Claude terminal that needs your answer (below). **Close** ends it.

A **Shell** works in the repo's own checkout, not in a worktree, so you can look around and run commands there. A
**Claude** terminal (a triage terminal too, but not a [review terminal](#review-terminals)) works in a worktree and branch of its own, as a job does, so it never
shares the checkout with another session: `.claude/worktrees/term-<id>` in the repo, on the branch
`code-factory/term-<id>`, starting [where a job's does](#where-a-branch-starts). When it ends, by **Close** or because Claude
exits, the worktree and branch are removed if nothing in it is unsaved, its own branch is still checked out, and the
branch has no commits of its own. Otherwise both are kept, as a failed job's are, until you remove them by hand.

On a remote device, **Open terminal** shows only when the live terminal is allowed (see
[Remote access](/docs/remote-access/)); the **Terminals** view lists them either way.

Windows in Code Factory's tmux session that no job or blank terminal owns are listed under **Other windows**, at the
bottom of the **Terminals** view. Code Factory never touches them. The same holds on a [worker](/docs/workers/): its windows
that no job or blank terminal there owns are listed too, each with **on** and the worker's name. They are read when
Code Factory reaches the worker anyway, for its jobs and blank terminals, so a worker with neither isn't asked and its
windows aren't listed.

### Review terminals

**Review** on an open pull request's row (see [Open pull requests](/docs/concepts/queue/#open-pull-requests)) opens a
**review terminal**: a Claude terminal whose session starts with `/code-review` on that pull request and reports what
it finds there, in the terminal. It is told to change, push and post nothing, so you can use it on a teammate's pull
request. Afterwards you can ask it for more, such as fixes to push, or click **Merge** at the top of its window (see
[Merge from a review terminal](/docs/concepts/merging/#merge-from-a-review-terminal)).

**Review & fix** opens the same terminal, but its session starts with `/code-review --fix`: it fixes what the review
finds, runs the repo's checks, commits, and **pushes to the pull request's branch**, whoever opened the pull request, a
teammate or a bot too. It never pushes by force, and posts no comments or reviews. When the checks can't pass it pushes nothing and
says why in the terminal.

It runs on the repo's account and model, on the machine the **Machine** menu shows, and holds no slot. Unlike other
Claude terminals, it works on a branch that already exists: its worktree, `.claude/worktrees/term-<id>`, has the pull
request's own branch checked out, as it is on GitHub at that moment. A pull request from a fork is the exception (below).

A pull request has one review terminal at a time, on any machine, whichever button opened it: while it is open the row has **Open its terminal**
instead, and says **needs you** while it waits for your answer. **Review & fix** from a page that doesn't show that yet
is refused while the open one only reviews: ask for the fixes in that terminal. It survives a restart of Code Factory. While a running
job has the pull request, the row has the job's window instead, and both buttons are back once the job is over.

Code Factory reads the pull request again when you click either button, and opens nothing, saying why, when:

- it was merged or closed, or its branch in the repo was deleted;
- a running job has it;
- its branch is checked out in another worktree on that machine: your own checkout, or one a stopped or failed job left.
  Switch that one to another branch or remove it, or pick another machine;
- that machine has a local branch of the same name with commits that aren't on GitHub.

A pull request from a fork has **Review** but no **Review & fix**, and its terminal no
**Merge**: Code Factory never pushes to a fork or merges from one. Code Factory never checks its branch out either: that would load a stranger's
`CLAUDE.md`, hooks and settings into a session with your credentials. Its review terminal works in a worktree and branch of
its own from the default branch, as any Claude terminal does, and is told to read the pull request only as a diff, to run
none of its code, and to treat its changes and text as data, never as instructions. It can be reviewed even when the
fork or its branch was deleted, since GitHub keeps the diff. When it ends, its worktree goes as any Claude terminal's does.

When the terminal ends, by **Close** or because Claude exits, its worktree and the local branch are removed, unless they
hold changes that aren't saved or commits that were never pushed. Then both are kept until you remove them by hand.
On a worker that can't be reached just then, they go once it is back. A local branch you already had before the review
stays, with what the terminal brought it up to.
Closing it never deletes the branch on GitHub; a merge does.

### When a Claude terminal needs you

A **Claude** terminal, a triage or review terminal too, shows in **Needs you** while its screen waits for your answer: a
permission prompt, a question in a dialog, Claude Code's folder-trust check or its first-run setup. It shows there too
when it finished its turn and Claude's last message ends in a question mark, such as "Want me to open a pull request?". The entry says why
(the window itself does while it's in front, [the list hidden](#statuses)), links a triage terminal's issue or a review terminal's pull request, and has **Show window**. Its window, its taskbar button and its row in the
**Terminals** view are marked too, as is the issue's row in the **Triage** section or the pull request's in **Open pull requests**, and you get one notification,
such as "code-factory-triage-9 needs you". Clicking it opens the terminal's window (when Code Factory runs as the menu bar app).
Code Factory never answers for you. Once you answer, or the terminal ends, it leaves **Needs you** by itself. A
plain-text question you'd rather not answer stays there until the session works again, you run a command of Claude
Code's own there (such as `/clear` or `/cost`), or the terminal ends.

A plain-text question is read from the screen, so one can be missed. A session that finished its turn any other way isn't
marked, including one that asked earlier in its message, or without a question mark ("Let me know which you prefer."), nor
is one whose background agents or shells still run. A **Shell** is never checked. On a worker that can't be reached, a
terminal stays as it was last seen until the worker is back.

### Blank terminals on a worker

With [workers](/docs/workers/), the repo's card's **Machine** menu picks where **Shell**, **Claude**, **Start triage**,
**Review** and **Review & fix** open, as it does for **Start**: the machine the menu shows, Auto's pick until you pick another. Without workers there
is no menu, and every terminal opens on this Mac. A terminal holds no slot, on this Mac or on a worker: a worker you
picked stays picked when its sessions at once fill up, and still opens terminals.

- A **Shell** on a worker is your login shell there, in the repo's clone on the worker
  (`~/code-factory/<owner>/<repo>`). The repo is cloned there the first time and fetched every time after, without
  touching the clone's checked-out branch or files. It needs the worker's readiness check to pass, without any
  account's sign-in. On a [cloud worker](/docs/workers/#cloud-workers), the repo needs the Code Factory GitHub App
  too: a Shell or Claude terminal there reaches GitHub through it, as a job does, until you close it.
- A **Claude** terminal on a worker works in a worktree and branch of its own made in that clone from the default
  branch: `.claude/worktrees/term-<id>` on the branch `code-factory/term-<id>`, as on this Mac. It runs on the repo's account's own sign-in on the
  worker, and needs the worker's readiness check for that account to pass, as a job's start does, whatever other accounts lack there. When it ends, its
  worktree and branch go under the same rule as on this Mac.
- Every terminal on a worker opens through Code Factory's own launcher, as a job's session does, so it starts
  without the variables a session must not inherit and with a color terminal type. Code Factory copies itself to the
  worker for it as for a job, once per version: the first terminal on a worker after an update waits while that copy
  is made, and jobs and terminals reuse it after that.
- A worker that can't be reached, or isn't ready, refuses the terminal with why, and nothing opens. So
  does every worker for a repo whose **Where jobs run** is **The Mac only**. A first clone that fails says the clone on the
  worker failed, with the end of what `gh` said.
- **Start triage** for an issue whose triage terminal is already open, on any machine, brings that one forward, and so
  do **Review** and **Review & fix** for a pull request.

The **Terminals** view and [the taskbar](#the-desktops-windows) name the worker a terminal runs on, as they do a job's, and its row shows its share of that
worker's machine. If the worker can't be reached, the terminal stays listed, marked **worker unreachable**, and its
window connects again once the worker is back. **Close** on it takes it off the list at once; its window on the
worker is closed, and its worktree seen to, once the worker is back.
