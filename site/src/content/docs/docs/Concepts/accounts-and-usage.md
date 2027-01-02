---
title: Accounts and usage
searchTitle: Use several Claude accounts and a usage cap in Code Factory
description: Run Code Factory's jobs on more than one Claude account, have Auto pause at a usage cap, and see when each repo's work should be done.
---

Every job runs Claude Code on a Claude account, and every account has usage limits. Code Factory lets you spread repos
over several accounts, pauses Auto before an account runs out, and estimates when each repo's work will be done.

![The Code Factory console: a repo whose Auto paused at its account's usage cap, with its warning icon's popover open, a repo's Auto rate and finish estimate, and a repo with Auto off and its running jobs' finish, and the chip with all repos' finish, its popover open](../../../../assets/shots/console-accounts.png)

## Accounts

An account is a Claude Code login, kept in a config folder of its own.

- **The default account** is the login `claude` already has on this Mac: the one you get when `CLAUDE_CONFIG_DIR`
  isn't set. It's always there, and it's the account a repo uses until you pick another.
- **A named account** is a different claude.ai login, signed in once. You give it a name, and Code Factory makes its
  config folder, such as `~/.claude-work`. The folder can't be `~/.claude`, which is the default account's, and two
  accounts can't share one: a config that has two on one folder doesn't load, and the error names both.

### Adding an account

In **Settings › Accounts** (the gear at the top right, then the **Accounts** tab), or in the setup wizard, click
**Add account** (**Add another account** in the wizard) and give it a name, such as `work`. A name is all it needs: the
form shows the config folder Code Factory makes for it, `~/.claude-<name>` (`~/.claude-work`). Click **Add**, and the
console adds the account and starts its [sign-in](#signing-an-account-in) at once.

Add an account by its name too when you've used it until now:

- **by signing out and in again in Claude Code** (`/logout`, then `/login`). Your accounts then share `~/.claude`, which
  holds only the latest login: that one is the default account, and each other one needs adding.
- **only in the Claude desktop app or on claude.ai**.

- If `~/.claude-<name>` is already there and Claude Code is signed in to it, the account is added signed in, and
  there's no sign-in to do.
- If you cancel the sign-in, or it fails, the account stays added, not signed in, with **Sign in** beside it to try
  again.

Already using another folder through `CLAUDE_CONFIG_DIR`? If it's in your home folder and its name starts with `.claude`,
such as `~/.claude-work`, the console finds it and offers it, with a name you can change: click **Add** beside it. For
any other folder, tick **Use a folder that's already signed in** and type it in **Config folder**, or pick it with
**Choose…**. An account added with its folder is ready if Claude Code is signed in there; otherwise, click **Sign in**.

Adding an account, and changing its **Config folder**, are done
[on this Mac only](/docs/remote-access/#what-a-remote-device-can-and-cant-do).

### Signing an account in

Each job needs a claude.ai login. An account signed in with an API key runs no jobs.

**Sign in** signs an account in from the console, with nothing to type in a terminal. It starts by itself when you add an
account by its name. You also find it:

- in **Settings › Accounts**, beside an account that isn't signed in, whose login ended, or that is signed in some other
  way than claude.ai, such as an API key;
- in the setup wizard, for your Claude login (`~/.claude`) and for each account you add there.

1. Click **Sign in**. The console shows a link to the claude.ai sign-in page.
2. Open the link and sign in to the claude.ai account it should be. Your browser may still be signed in to claude.ai as
   another one: switch to the right account there first.
   - On this Mac, that's all: the sign-in finishes by itself.
   - On another device (through [remote access](/docs/remote-access/)), claude.ai shows a code instead. Copy all of
     it, including the `#` in the middle, paste it into **Code** and click **Send code**. Another device offers **Sign in** only when the live terminal is
     [allowed](/docs/remote-access/#what-a-remote-device-can-and-cant-do) for other devices.
3. The console says **Signed in** (after a moment checking the account), and the account shows its plan and when its
   login ends. A repo Auto paused for the login resumes by itself.

**Cancel sign-in** stops it. A sign-in that fails, or isn't finished within 10 minutes, says why, and **Sign in** is
there to try again. Only one sign-in runs per config folder: clicking **Sign in** again, in another place in the console,
shows the one already running.

Before each job starts, Code Factory checks that its account is signed in. A job that fails this check is a failed job,
and says why.

### Finishing a new account's setup

Signing in isn't all a new config folder needs: Claude Code also has a setup of its own (the theme, then the login
method), and until it's done, a job would only open on that welcome screen. While it isn't, **Settings › Accounts** shows
**claude setup not finished** beside the account, and Auto starts nothing on it.

To finish it, run `claude` once in a terminal on this Mac with the account's folder, go through the setup, and type
`/exit`:

```sh
CLAUDE_CONFIG_DIR=~/.claude-work claude
```

The message lifts, and Auto resumes, within a minute.

### Renaming or removing an account

You can edit a named account's name and folder, or remove it, from **Settings › Accounts**. Renaming an account
leaves its folder where it is: `work` renamed `job` keeps `~/.claude-work`. An account that repos still use
can't be renamed or removed until they move to another one.

### Your CLAUDE.md on a named account

Claude Code on a named account doesn't load `~/.claude/CLAUDE.md` or the files in `~/.claude/rules`, and each job's
window shows a warning such as:

> ⚠ ~/.claude/CLAUDE.md and ~/.claude/rules no longer load here because CLAUDE_CONFIG_DIR is set

Code Factory leaves that as it is: a separate account is often there to keep your personal instructions out of it. To
load them on a named account anyway, import the file from the account's own `CLAUDE.md`, the one in its config folder,
such as `~/.claude-work/CLAUDE.md`. Create that file if it isn't there, and add this line:

```md
@~/.claude/CLAUDE.md
```

- It applies to every Claude session on the account that starts after it: jobs, terminals and your own `claude`
  sessions.
- Claude Code loads it without asking: it asks for approval only when a project's own `CLAUDE.md` imports a file from
  outside the project (see
  [its documentation](https://code.claude.com/docs/en/memory#import-additional-files)).
- The line doesn't cover the files in `~/.claude/rules`. Import each one you want on a line of its own, such as
  `@~/.claude/rules/style.md`.
- On a [worker](/docs/workers/), add the line to the `CLAUDE.md` in the account's config folder there. It imports the
  worker's own `~/.claude/CLAUDE.md`, not this Mac's.

## Which account a job runs on

Each repo has an account, in its settings (the gear beside its name). Auto and **Start** both start the repo's jobs
on it. With more than one account, the repo's card also has **Account**: picking one there makes it the
repo's account, as its settings would.

A change of account applies to jobs started after it. Jobs already running keep the account they started on.

### The model in an account's Claude settings

Code Factory's own [model settings](/docs/concepts/jobs/#which-model-a-session-runs-on) override the `model` in an
account's Claude settings (`settings.json` in its config folder). Every job and Claude terminal starts on the repo's
model, which is the latest Opus unless you change it, even where the account's settings name another. To run on Sonnet,
change the **Default model** or the repo's **Model**. Your own `claude` sessions, outside Code Factory, keep the account's
setting.

## Usage and the usage cap

Claude limits each account's use over two windows: a **5-hour** window and a **weekly** one. **Settings ›
Accounts** (the gear at the top right) shows, for each account, its plan, when its login ends, and how much of each window
it has used, such as `5-hour 38%, weekly 52%`.

The figures come from the account's own jobs, on this Mac and on any [worker](/docs/workers/) signed in there as the same
login as on this Mac, the newest reading winning. So an account that hasn't run a job yet has none, and says nothing caps
it. A window past its reset counts as 0%.

The **usage cap** is the used percentage of either window at which Auto pauses the repos on that account. It's
**70%** unless you set another, per account, in **Settings › Accounts** (any whole number from 1 to 100).
When the 5-hour or the weekly window reaches the cap:

- Auto starts nothing more in the repos on that account. Each shows an amber **⚠** beside its Auto switch. Hover over
  it, tab to it, or tap it on a phone to read why: **Auto paused**, with the window, its use and when that was read
  (`as of Dec 19 2:53 PM`), the cap and when the window resets. **Settings › Accounts** says so too.
- Jobs already running carry on, and **Start** by hand still works: the cap holds back only Auto.

The pause lifts by itself once the window's use drops back under the cap. There's no fallback to another account:
to keep a repo going, move it to an account with room, or raise the cap.

An account whose login ended pauses Auto the same way, and the pause lifts once it's
[signed in again](#signing-an-account-in). So does an account whose [setup isn't
finished](#finishing-a-new-accounts-setup), until it is.

The usage cap watches Claude usage only. What [cloud workers](/docs/code-factory-cloud/#billing-usage-and-the-spend-cap)
cost has a cap of its own.

### A job's status line

A job's window shows the status line you set up in Claude Code for its account: the `statusLine` command in
`~/.claude/settings.json` for the default account, or in the account's config folder's `settings.json` for a named
one. It runs in the job's folder.

- Code Factory reads it when the job starts, so a change applies to jobs started after it.
- Only the account's own `settings.json` counts: a `statusLine` in a repo's `.claude/settings.json` or
  `.claude/settings.local.json` isn't used in job windows.
- Anything the command leaves running in the background is stopped once it has printed its line.

Without one, or when it fails, prints nothing or takes more than 3 seconds, the line is Code Factory's own: the model,
the context used, and the 5-hour and weekly use, such as `Opus · ctx 12% · 5h 38% · 7d 52%`. The usage cap works
whatever line you use. [Jobs on a worker](/docs/where-jobs-run/#jobs-on-a-worker) says which line a job there shows.

## Auto rate, work left and finish estimate

A repo's card shows how fast it's going and when it should be done. While its Auto is on, that's from its Auto rate
and its work left, such as `1.6 issues/h · ~4:23 PM (in 1h 53m) · +1 held`; while Auto is off, from how long its jobs
usually take and when its running jobs started ([With Auto off](#with-auto-off)). So is it while Auto is
[paused](#while-auto-is-paused) and jobs run, or while its [running jobs have all the work
left](#when-running-jobs-have-all-the-work-left).

- **Auto rate** is the issues the repo merged per hour of busy time, shown as issues/h.
  - Busy time is the time since Auto was last turned on that at least one of the repo's jobs was running. Two jobs
    running at once count once. Time with nothing running doesn't count, so a quiet stretch doesn't slow the rate down;
    nor does the time between a job's end and its [resume](/docs/concepts/jobs/#resuming-a-job).
  - Only merged jobs add issues: a spec counts as 1, an issue group as its number of issues. Failed and stopped jobs add
    none, but their running time still counts.
- **Work left** is the issues in the repo's [queue](/docs/concepts/queue/) that aren't skipped (a spec counts as 1), plus
  the issues of its jobs that haven't merged yet. Held issues aren't work left: they show apart, as `+1 held`.
- The **finish estimate** is now plus the work left divided by the Auto rate, as long as some of that work isn't in a
  running job yet. There's none before the repo's first merge since Auto was turned on (`estimate after first merge`),
  or with no work left (`queue empty`).

### When running jobs have all the work left

Once every issue of a repo's work left is in a running job, the repo is done when those jobs are. So its finish estimate
is worked out as [with Auto off](#with-auto-off), and its card says so, such as
`0.9 issues/h · running jobs ~10:40 AM (in 41m)`. This needs no Auto rate, so a repo with no merge since Auto was turned
on gets it too, without the rate; one that has never merged a job still says `estimate after first merge`. When more
work joins the queue, the estimate is from the Auto rate again or, before there is one, `estimate after first merge`.

### With Auto off

Turning a repo's Auto off (to start or merge jobs by hand, say) doesn't take its estimate away. Its card shows when
its running jobs should finish instead, such as `Auto off · jobs take ~55m · running jobs ~8:15 PM (in 38m)`.

- **Typical job length** is the middle (median) time from start to merge of the repo's last 10 merged jobs, however
  long ago they ran, on whichever machine, and whether Auto or you started them. A job takes about as long whatever its
  number of issues, so they all count the same.
- Each running job is compared with the repo's merged jobs on its own machine, your Mac or a worker, once at least 5 ran
  there, as one machine can be slower than another. Until then it is compared with those on all machines. The length on
  the card is always the one over all machines.
- It should finish once it has run the median length of the last 10 of the jobs it is compared with. Time between a
  job's end and its resume doesn't count.
- A job that has already run that long should take as long as the longer ones did: the median length of those of the last
  20 of them that ran longer than it has so far. If none did, it should take the median of the last 10 again, from now.
- The **finish estimate** is the latest of those. There's none before the repo's first merged job (`no merged job yet`)
  or with no jobs running (`no jobs running`).

### While Auto is paused

A pause stops new jobs, but running ones carry on. So while a repo's Auto is paused, by its own pauses, the global Pause
or every machine being held back, its finish estimate is for its running jobs only, worked out as
[with Auto off](#with-auto-off), whatever is in its queue. Its card says so beside the Auto rate, if it has one, such as
`1.6 issues/h · paused · running jobs ~8:15 PM (in 38m)`. With no jobs running, or before the repo's first merged job, it
says only `paused`. When the pause lifts, the estimate is as it was before.

### All repos

Beside the Pause icon at the top of the console (**Pause all starting**), a small chip shows when all repos should
finish and the time left, such as `~11:17 PM (in 45m)`, with the date first when that isn't today. On a
[phone](/docs/using-the-console/#on-a-phone) a finish that isn't today is the date and time alone, such as
`~Jan 2, 9:05 AM`. It is the latest finish estimate of every repo with Auto on, and every repo with Auto off that has a
typical job length. Click or tap it for the details, leaving out what doesn't apply:

- The time left, when the chip doesn't show it.
- The Auto rate, in issues/h: the rates of the repos with Auto on and work left added together, those of paused repos
  included.
- How many repos have no Auto rate yet but have a finish, as their running jobs have all their work left.
- How many repos are paused with jobs running. Only those jobs count.
- How many other repos with work left are paused. They aren't counted in the finish time.
- How many repos have Auto off. Only their running jobs count; a repo that has never merged a job is left out.
- How many repos have no estimate yet: they have no Auto rate and no such finish, or the queue hasn't been read or
  can't be read.

With no finish time there is no chip: nothing is running or queued, everything with work left is paused with no finish of
its own, or no repo has an estimate yet. Each repo's card says which. The global Pause, a memory pause and a slow Mac don't hold back a repo with
Auto off: nothing of its own starts anyway, and its running jobs carry on.
