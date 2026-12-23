---
title: Accounts and usage
description: Running Code Factory's jobs on more than one Claude account, the usage cap that pauses Auto, and the Auto rate, typical job length, work left and finish estimate.
---

Every job runs Claude Code on a Claude account, and every account has usage limits. Code Factory lets you spread repos
over several accounts, pauses Auto before an account runs out, and estimates when each repo's work will be done.

![The Code Factory console: a repo whose Auto paused at its account's usage cap, with its warning icon's popover open, a repo's Auto rate and finish estimate, and a repo with Auto off and its running jobs' finish, and the chip with all repos' finish, its popover open](../../../../assets/shots/console-accounts.png)

## Accounts

An account is a Claude Code login, kept in a config folder of its own.

- **The default account** is the login `claude` already has on this Mac: the one you get when `CLAUDE_CONFIG_DIR`
  isn't set. It's always there, and it's the account a repo uses until you pick another.
- **A named account** is another config folder, such as `~/.claude-work`, signed in once to a different claude.ai
  login. `~/.claude` itself can't be a named account: it's the default account's folder, so a repo that should run
  there uses the default account. Two accounts can't share a config folder: a config that has two on one folder
  (however it's spelled, or capitalized) doesn't load, and the error names both accounts.

### Adding an account

In **Settings › Accounts** (the gear at the top right, then the **Accounts** tab), or in the setup wizard, click
**Add account** (**Add another account** in the wizard) and give it a name, such as `work`. That's all it asks for:
the account's config folder is `~/.claude-<name>` (`~/.claude-work`), and the form shows it. Click **Add**, and the
console adds the account and starts its [sign-in](#signing-an-account-in) at once.

- If `~/.claude-<name>` is already there and Claude Code is signed in to it, the account is added signed in, and
  there's no sign-in to do.
- If you cancel the sign-in, or it fails, the account stays added, not signed in, with **Sign in** beside it to try
  again.

Already using another folder through `CLAUDE_CONFIG_DIR`? Tick **Use a folder that's already signed in** and type
that folder in **Config folder**, or pick it with **Choose…**.

Adding an account, and changing its **Config folder**, are done on this Mac only: another device (through
[remote access](/docs/remote-access/#what-a-remote-device-can-and-cant-do)) doesn't offer **Add account** and shows the
folder read-only.

### Signing an account in

**Sign in** signs an account in from the console, with nothing to type in a terminal. It starts by itself when you
add an account by its name, and shows beside an account whose login ended, that isn't signed in, or that is signed in some other way than
claude.ai, such as an API key (in **Settings › Accounts**), and in
the setup wizard, for your Claude login (`~/.claude`) and for each account you add there. A config folder that doesn't
exist yet is created.

1. Click **Sign in**. Code Factory runs Claude Code's sign-in for that account's config folder, in the background on
   this Mac, and the console shows a link to the claude.ai sign-in page.
2. Open the link and sign in to the claude.ai account it should be.
   - On this Mac, that's all: the sign-in finishes by itself.
   - On another device (through [remote access](/docs/remote-access/)), claude.ai shows a code instead. Paste it into
     **Code** and click **Send code**. Another device offers **Sign in** only when the live terminal is allowed for
     other devices; otherwise it says to sign in on this Mac.
3. The console says **Signed in** (after a moment checking the account), and the account shows its plan and when its
   login ends. A repo Auto paused for the
   login resumes by itself.

### Finishing a new account's setup

Signing in isn't all a new config folder needs. Until Claude Code has run once in a terminal with that folder, every
session in it opens on Claude Code's welcome screen (the theme, then the login method), so a job's prompt would never
run. Code Factory reads the account's `.claude.json` (in its config folder, or `~/.claude.json` for the default
account) and, while it says the setup isn't finished, **Settings › Accounts** shows **claude setup not finished**
beside the account and Auto starts nothing on it. To finish it, run `claude` once in a terminal on this Mac with the
account's folder, go through the setup, and type `/exit`:

```sh
CLAUDE_CONFIG_DIR=~/.claude-work claude
```

The message lifts, and Auto resumes, at the next check, within a minute. Code Factory never writes `.claude.json`
itself: the file is Claude Code's.

**Cancel sign-in** stops it. A sign-in that fails, or isn't finished within 10 minutes, says why, with Claude Code's
own message, and **Sign in** is there to try again. Only one sign-in runs per config folder: clicking **Sign in** again,
in another place in the console, shows the one already running.

Each job needs a claude.ai login; an account signed in with an API key runs no jobs. Before each job starts,
Code Factory checks that its account is signed in. A job that fails this check is a failed job, and says why.

You can edit a named account's name and folder, or remove it, from **Settings › Accounts**. Renaming an account
leaves its folder where it is: `work` renamed `job` keeps `~/.claude-work`. An account that repos still use
can't be renamed or removed until they move to another one.

### Your CLAUDE.md on a named account

A named account runs Claude Code with `CLAUDE_CONFIG_DIR` set to its config folder. Claude Code then doesn't load
`~/.claude/CLAUDE.md` or the files in `~/.claude/rules`, and each job's window shows a warning such as:

> ⚠ ~/.claude/CLAUDE.md and ~/.claude/rules no longer load here because CLAUDE_CONFIG_DIR is set

Code Factory doesn't change that on its own: a separate account is often there to keep your personal instructions out
of it. To give a named account's jobs those instructions anyway, tick its switch in **Settings › Accounts**:

- **Also load ~/.claude/CLAUDE.md on the Mac**: jobs on this Mac.
- **… on workers**: jobs on a [worker](/docs/workers/), each reading the worker's own files, not this Mac's.

Both are off until you tick them, and the default account has neither: it loads those files already. With the switch
for where a job runs on, the job's Claude Code starts with the text of `~/.claude/CLAUDE.md`, then each
`~/.claude/rules/*.md` in name order, added to its system prompt. They are read on that machine as the job starts, so
a change applies to jobs started after it.

- `@` imports inside those files aren't followed: only the files' own text is added.
- A missing file is skipped. One that can't be read is skipped too, and the job still starts.
- Only jobs get them: terminals, and your own `claude` sessions on the account, are as before (the warning stays
  there). Code Factory writes nothing to the account's config folder or to any `CLAUDE.md`; to load your instructions
  in every session on the account, add `@~/.claude/CLAUDE.md` to the account's own `CLAUDE.md` yourself.

## Which account a job runs on

Each repo has an account, in its settings (the gear beside its name). Auto and **Start** both start the repo's jobs
on it. With more than one account, the repo's card also has **Start on**: picking an account there makes it the
repo's account, as its settings would.

A change of account applies to jobs started after it. Jobs already running keep the account they started on.

### The model in an account's Claude settings

Code Factory's own model settings override the `model` in an account's Claude settings (`settings.json` in its config
folder). Every job and Claude terminal starts on the repo's model, which is the latest Opus unless you change it, even
where the account's settings name another. To run on Sonnet, change the **Default model** or the repo's **Model** (see
[Which model a session runs on](/docs/concepts/jobs/#which-model-a-session-runs-on)). Your own `claude` sessions, outside
Code Factory, keep the account's setting.

## Usage and the usage cap

Claude limits each account's use over two windows: a **5-hour** window and a **weekly** one. **Settings ›
Accounts** (the gear at the top right) shows, for each account, its plan, when its login ends, and how much of each window it has used,
such as `5-hour 38%, weekly 52%`. The figures come from the status line of the account's own jobs, on this Mac and
on any [worker](/docs/workers/) signed in there as the same login as on this Mac, the newest reading winning, so an account that hasn't run a job yet has none, and says
nothing caps it. A window past its reset counts as 0%. When a reading leaves a window out, the last figure for it is
kept for 15 minutes after the reading that last had it, then dropped, so an old figure can't hold Auto paused.

### A job's status line

A job's window shows the status line you set up in Claude Code for its account: the `statusLine` command in
`~/.claude/settings.json` for the default account, or in the account's config folder's `settings.json` for a named
one. It runs as Claude Code runs it, in the job's folder. Code Factory reads it when the job starts, so a change applies
to jobs started after it. Only the account's own `settings.json` counts: a `statusLine` in a repo's `.claude/settings.json`
or `.claude/settings.local.json` isn't used in job windows. Anything the command leaves running in the background is
stopped once it has printed its line.

Without one, or when it fails, prints nothing or takes more than 3 seconds, the line is Code Factory's own: the model,
the context used, and the 5-hour and weekly use, such as `Opus · ctx 12% · 5h 38% · 7d 52%`. Either way, Code Factory
saves the account's usage first, so the usage cap works whatever line you use. A job on a [worker](/docs/workers/) saves it
there, and Code Factory brings it back with every refresh: the usage cap covers jobs on every machine.

The **usage cap** is the used percentage of either window at which Auto pauses a repo on that account. It's
**70%** unless you set another, per account, in **Settings › Accounts** (any whole number from 1 to 100).
When the 5-hour or the weekly window reaches the cap:

- Auto starts nothing more in the repos on that account. Each shows an amber **⚠** beside its Auto switch. Hover over
  it, tab to it, or tap it on a phone to read why: **Auto paused**, with the window, its use and when that was read
  (`as of Dec 19 14:53`), the cap and when the window resets. Tapping elsewhere or pressing Escape closes it.
- **Settings › Accounts** says that Auto pauses at the usage cap, with the window, its use and when it resets.
- Jobs already running carry on, and **Start** by hand still works: the cap holds back only Auto.

The pause lifts by itself once the window's use drops back under the cap. There's no fallback to another account:
to keep a repo going, move it to an account with room, or raise the cap.

The usage cap watches Claude usage only. A job on a [cloud worker](/docs/workers/#cloud-workers) runs on your own
account and counts toward its usage cap like any other; the cloud worker itself is billed by use to your Code Factory
Cloud account, up to a separate monthly spend cap (see
[Billing, usage and the spend cap](/docs/workers/#billing-usage-and-the-spend-cap)).

An account whose login ended pauses Auto the same way, and the pause lifts once it's signed in again with
**Sign in** beside it. So does an account whose [setup isn't finished](#finishing-a-new-accounts-setup), until
it is.

## Auto rate, work left and finish estimate

A repo's card shows how fast it's going and when it should be done. While its Auto is on, that's from its Auto rate
and its work left, such as `1.6 issues/h · ~4:23 PM (in 1h 53m) · +1 held`; while Auto is off, from how long its jobs
usually take and when its running jobs started ([With Auto off](#with-auto-off)).

- **Auto rate** is the issues the repo merged per hour of busy time, shown as issues/h. Busy time is the time since
  Auto was last turned on that at least one of the repo's jobs was running, from a job's start until it merged, failed
  or was stopped (or until now, if it's still running). Two jobs running at once count once. Time with nothing
  running doesn't count, whatever the reason: an empty queue, nothing ready, or a pause, so a quiet stretch doesn't
  slow the rate down. Only merged jobs add issues: a spec counts as 1, an issue group as its number of issues. Failed
  and stopped jobs add none, but their running time still counts.
- **Work left** is the issues in the repo's [queue](/docs/concepts/queue/) that aren't skipped (a spec counts as 1), plus the issues of its
  jobs that haven't merged yet. Held issues aren't work left: they show apart, as `+1 held`.
- The **finish estimate** is now plus the work left divided by the Auto rate. There's none before the repo's first
  merge since Auto was turned on (`estimate after first merge`), while Auto is paused (`paused`), or with no work left
  (`queue empty`).

### With Auto off

Turning a repo's Auto off (to start or merge jobs by hand, say) doesn't take its estimate away. Its card shows when
its running jobs should finish instead, such as `Auto off · jobs take ~55m · running jobs ~8:15 PM (in 38m)`.

- **Typical job length** is the middle (median) time from start to merge of the repo's last 10 merged jobs, however
  long ago they ran, whether Auto or you started them, and whether you dismissed them or not. A job takes about as
  long whatever its number of issues, so they all count the same.
- Each running job should finish at its start plus the typical job length, or now if it's already taken longer. The
  finish estimate is the latest of those. There's none before the repo's first merged job (`no merged job yet`) or
  with no jobs running (`no jobs running`).

### All repos

Beside the Pause icon at the top of the console (**Pause all starting**), a small chip shows when all repos should
finish, such as `~11:17 PM`, with the date first when that isn't today. It covers every repo with Auto on and every
repo with Auto off that has a typical job length, and shows the latest of their finish estimates. Click or tap it for
the details, leaving out what doesn't apply:

- The finish and the time left.
- The Auto rate, in issues an hour: the Auto-on repos' rates added together, those of paused repos included. Repos
  with Auto off have no rate, so it isn't there when every repo's Auto is off.
- How many repos with work left are paused. They aren't counted in the finish time.
- How many repos have Auto off. Only their running jobs count; a repo that has never merged a job is left out.
- How many repos have no estimate yet: no job has merged since Auto was turned on, or the queue hasn't been read or
  can't be read.

With no finish time there is no chip: nothing is running or queued, everything with work left is paused, or no repo
has an estimate yet (no job has merged since Auto was turned on, say). Each repo's card says which. The global Pause and a memory pause don't hold back a repo with
Auto off: nothing of its own starts anyway, and its running jobs carry on.
