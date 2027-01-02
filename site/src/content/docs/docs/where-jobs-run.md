---
title: Where jobs run
searchTitle: Choose which machine runs each Code Factory job
description: "How Code Factory picks the machine for each job: a repo's worker settings and the tools it needs, slots, and Auto's choice, and how to start a job by hand."
---

Without workers, every job runs on this Mac. Once you have [added a worker](/docs/add-a-worker/), each repo says
whether Auto may run its jobs there, and Auto puts each job on a machine that can take it. The **By hand on** menu picks the
machine for what you start yourself.

## Which jobs run on a worker

**Where jobs run** says which kinds of machine Auto may start a repo's jobs on, and in what order:

- **The Mac**: this Mac.
- **My workers**: every worker you set up, a Fly Sprite of your own included.
- **Cloud workers**: those [Code Factory Cloud](/docs/code-factory-cloud/#cloud-workers) runs.

Tick the kinds Auto may use, and move them up or down with the arrows beside them. Auto takes the first kind that has a
machine able to take the job, and in it the machine with the most free slots. When no machine of the kinds that are on can
take it, the job [waits in the queue](#when-no-machine-can-take-a-job). At least one kind stays on. A repo you add has **The
Mac** alone.

The repo's card shows the order beside **Auto**, such as **runs on My workers → The Mac**. Click or tap it to open the
list there: each change is saved at once, and Auto's next job goes by it. The same list is in the repo's settings (the gear
by its name), saved with the rest of them, and in a worker's [setup
checklist](/docs/add-a-worker/#the-setup-checklist).

Two orders to start from, if you use [cloud workers](/docs/code-factory-cloud/#in-a-repos-order):
**Free first** is **My workers**, **Cloud workers**, **The Mac**, and **Fast first** is **Cloud workers**, **My workers**, **The Mac**.

The setting shows once you have a worker. A kind you have no machine of is hidden unless it is on, so a kind that is on still
shows once its last machine is removed. A worker you add later joins its kind by itself.

A repo set before there was an order goes on running where it did: **The Mac only** is now **The Mac**, **Workers first,
then the Mac** (or the older **May run on workers** box) is **My workers** then **The Mac**, and **Workers only** is **My
workers**. If you had a cloud worker at the update, the last two also have [**Cloud workers**](/docs/code-factory-cloud/#in-a-repos-order) on,
right after **My workers**.

**Where jobs run** is for Auto alone. What you [start by hand](#start-by-hand) may use any machine, unless the repo never
uses workers.

### Never use workers

**Never use workers**, in the repo's settings, keeps everything of the repo's on this Mac: Auto's jobs, the jobs you start
and terminals. It is on for a repo you add. While it is on, **Where jobs run** is **The Mac** alone, and the kinds of
worker are greyed out.

To let a repo use workers, turn it off, then turn on the kinds Auto may use. Turning on a kind of worker in a worker's
[setup checklist](/docs/add-a-worker/#the-setup-checklist) turns it off for you. To keep Auto on this Mac but use workers
yourself, turn it off and leave **The Mac** the only kind that is on.

A repo from before this setting has it on if its jobs ran on this Mac only, and off otherwise, so an update sends nothing
new to a worker.

## Tools a repo needs

A repo whose jobs need more than every worker has (its build and test commands, such as `go` and `make`) lists them
in its settings, under **Commands its jobs need on a worker**: command names, separated by spaces or commas.
Code Factory sends the repo's jobs only to workers that have all of them. A worker that lacks
one runs none of that repo's jobs, and says so: the worker's details in **Settings › Workers** warn that the repo needs
the tool there, and the repo's **By hand on** menu says which tool that worker lacks. The worker still takes other repos'
jobs. Leave the list empty, the default, when the jobs need nothing else: it then asks for nothing more.

Under the list, **Your workers already have** names those of `go`, the common commands below and the list itself that every
worker the repo may use has, as each one's last check found.

Saving the list installs nothing. The **Tools** step of a worker's [setup
checklist](/docs/add-a-worker/#the-setup-checklist) does, when you click **Install**, for the repos that [may run on
workers](#which-jobs-run-on-a-worker):

- **`go`** is installed at the version in the repo's `go.mod` (its `toolchain` line, when that is newer), as this Mac's
  checkout of the repo has it (for a clone Code Factory made, the default branch as last fetched there), or its default
  branch on GitHub when there is no checkout on this Mac. GitHub is asked again
  about every half hour. When repos ask for different versions, the highest is installed, and when none can be read,
  a recent one. The step says which, and why. A Go that is already new enough isn't touched. An older one is a warning that
  keeps no job off the worker, and **Install** puts the newer one in `~/.local`, which jobs find first.
- **`gofmt`** comes with Go. Where a Go that is new enough is there but its `gofmt` isn't found, as when only `go` was
  linked into `/usr/local/bin`, list `gofmt` too: **Install** then links it into `~/.local/bin`.
- **Common commands** come from the machine's package manager: `cmake`, `curl`, `g++`, `gcc`, `git-lfs`, `jq`, `make`, `ninja`,
  `pip3`, `pkg-config`, `psql`, `python3`, `rg`, `rsync`, `shellcheck`, `sqlite3`, `tree`, `unzip`, `wget`, `xz`, `zip` and
  `zstd`. On a Mac, `make`, `gcc` and `g++` come with Apple's command line tools (`xcode-select --install`), and `psql`,
  `sqlite3`, `unzip` and `zip` aren't installed for you either.
- **`docker`** is there only while its daemon answers, and is installed only if you choose it: see
  [Docker on a worker](#docker-on-a-worker).
- **Any other command** is installed with the [install command](#your-own-install-commands) you give for it. Without one, it is
  listed under **Install by hand**, with the repo that needs it: Code Factory doesn't guess where it comes from. Install it on
  the worker, then click **Check again**.

![A repo's settings with workers: Where jobs run with My workers first, then The Mac, Never use workers off, and Commands its jobs need on a worker set to just, go, make and protoc, under it the hint that jobs go only to workers that have them and the commands the workers already have; below it the open Install commands section, 1 needed, with a line for just, which has a command, and one for protoc, which mini lacks; and under those the repo's labels, the human and waiting ones with a hint each, its skip labels, Merge and Model](../../../assets/shots/repo-settings.png)

### Your own install commands

Under the list, the repo's settings have an **Install commands** section, folded at first. Its title counts the tools that
need a command from you and have none. A tool needs one when a worker the repo may use lacks it, Code Factory can't
install it on that machine (`make` on a Mac, say, or any tool it doesn't know), and no other repo's command installs it.
Inside, a line for each tool says where it stands:

- **Which workers lack it**, when it needs a command.
- **not checked yet**, when some worker wasn't looked at for it, such as a tool you just added. Workers are looked at once
  you save, and one that is asleep before its next job. You can give a command without waiting. While
  **Never use workers** is on, the line says so: workers aren't looked at for the repo's tools.
- **The repos whose commands differ**, when other repos give different ones for it: none runs until they are the same.
- **has a command**, when you gave one, whatever the workers have.

**Command** opens the box for that tool's command. A tool that every worker has, or that Code Factory or another repo's
command can install, has no line: to give it a command all the same, pick it under **Use your own command for another tool**.

A command is shell, of one line or more, that `/bin/sh` runs on a worker that lacks the tool. One command serves every worker,
whatever its OS: it can check `uname` itself.

- **It runs only when you click.** The **Tools** step's **Install** shows it with the other commands, marked as your own and
  with its repo, and it runs once you click **Run these commands**: never by itself, and never before a job.
- **It is used in place of Code Factory's own**, for `go` and the common commands too. `docker` can't have one, nor can what
  every worker needs: `tmux`, `git`, `gh`, `node`, `npm`, `npx` and `claude`.
- **It runs only for a missing tool**, or a Go that is too old. Code Factory doesn't look at the version of any other, so
  if you need a certain one, have the command install that.
- **Several repos can list the same tool.** One command serves them all when only one repo gives it, or all give the same. When
  they give different ones, none runs, not even Code Factory's own: the tool is under **Install by hand**, with the
  repos to settle it in.
- **sudo** works as in Code Factory's own commands: the command is marked, and where sudo would ask for a password it
  is yours to run, under **Install by hand**. A sudo inside a script it downloads isn't noticed: the command then fails,
  and its output says why.
- **The tool has to end up where Code Factory [looks for it](/docs/add-a-worker/#what-a-worker-needs)**, such as
  `~/.local/bin`. When the command ran and the tool still isn't found, the step says so. Only the last line decides whether
  a command of several lines worked, so join them with `&&`, or start with `set -e`.

Only the console on this Mac sets install commands. Taking a tool off the list drops its command. They are never read from a file in
the repo, as anyone who can push to it could then choose what runs on your workers.

**Put no secret in an install command.** It is stored as plain text in the
[config file](/docs/reference/#a-repos-settings), and devices with [remote access](/docs/remote-access/) show it.

### Example: install pnpm on a worker

pnpm isn't one of the commands Code Factory knows, so a repo whose jobs run it needs an install command:

1. On this Mac, open the repo's settings (the gear by its name) and add `pnpm` to **Commands its jobs need on a worker**, after
   any already there.
2. Open **Install commands** under the list, click **Command** beside `pnpm`, and put:

   ```sh
   npm install -g --prefix ~/.local pnpm
   ```

   npm is on every worker, as it comes with Node. `--prefix ~/.local` puts pnpm in `~/.local/bin`, where Code Factory looks
   for it, without sudo.
3. Save. Nothing is installed yet, and a worker without pnpm takes none of this repo's jobs until it is.
4. In **Settings › Workers**, open the worker. Click **Check again** if it doesn't say yet that the repo needs pnpm, then
   **Open the setup checklist**.
5. In the **Tools** step, click **Install** and read the commands: yours is marked as your own, with the repo's name. Then
   click **Run these commands**.

When they have ended, Code Factory checks the worker again, and once pnpm is found there it can take the repo's jobs. Do
steps 4 and 5 on each worker the repo may use: the command is saved once, and installed per worker.

### Docker on a worker

A repo whose build or tests use Docker lists `docker` among those commands. A worker then counts as having it only when
`docker version` works there over SSH, for the user Code Factory connects as: a `docker` whose daemon is stopped, refuses
that user or doesn't answer within 10 seconds isn't enough, and the warning says which it is. As with any other command, only
the jobs of repos that list it are held back. When no repo that [may run on workers](#never-use-workers) lists
`docker`, Code Factory neither looks for it nor offers it.

**What it lets jobs do.** With Docker, a job can build and run any container, with nobody watching: programs from the
internet that can read, change and delete what your user can on that machine, use its network, and keep running after the
job. The usual Docker daemon runs as root, so using it amounts to being root there. Code Factory installs none like that, and
never adds your user to the `docker` group.

When a worker has no Docker, its **Tools** step shows the commands for it under **Install by hand**. Where Code Factory can
run them itself, there is also a box, **Install Docker too**, off until you tick it. Ticked, Docker's commands join the others:
**Install** shows them first, with those that use sudo marked. The choice is for that worker and that install only.

| The machine | What is installed |
| --- | --- |
| Debian, Ubuntu, Fedora, CentOS or RHEL, with systemd | Docker Engine in [rootless mode](https://docs.docker.com/engine/security/rootless/), with buildx, from Docker's own signed packages. The daemon and its containers run as your user, not as root. It keeps running with nobody signed in, and starts with the machine |
| macOS with Homebrew | [Colima](https://github.com/abiosoft/colima), a Linux virtual machine for Docker, with Docker's command line and buildx. It starts again when you sign in to the Mac |

It is yours to install by hand where sudo needs a password, on another distro, and when you sign in to the machine as
root (which rootless mode refuses).

On Linux, Docker's packages also bring the usual daemon. Code Factory turns it off before they go in, by masking
`docker.service`, `docker.socket` and `containerd.service`, so it never runs, even when the install is canceled halfway.
If you want that daemon on the machine later, first run `sudo systemctl unmask docker.service docker.socket
containerd.service` there.

A Docker that is already on the machine, or part of one such as `containerd`, is never replaced or changed. When its
daemon can't be used, the step shows the command that should fix it, such as `brew services restart colima`, or a link
to the guide. Run it on the worker, then click **Check again**.

In rootless mode, limits on a container's memory and CPU need cgroup v2 and systemd, and memory limits need the kernel's
memory cgroup, which some systems, such as Raspberry Pi OS, leave off. Builds and containers without limits work all the
same.

## Slots on each machine

A job holds a slot on its repo and a slot on its machine, for as long as the
[slot rule](/docs/concepts/jobs/#slots-how-many-run-at-once) says:

- **A repo's sessions at once** caps its jobs across every machine: a repo set to 3, with 2 jobs on a worker and 1 on
  this Mac, starts nothing more.
- **A worker's sessions at once** caps the jobs on it across every repo.
- **The Mac's sessions at once** does the same for this Mac, when you set it. It is no cap by default.
- **Implementers at once**, on each machine, isn't a slot: it caps how many implementer subagents one job on that
  machine runs together. The job is told its machine's value when it starts.

## Where Auto puts a job

Auto goes through the kinds that are on in the repo's [Where jobs run](#which-jobs-run-on-a-worker), in order. In the first
with a machine that can take the job, it chooses the one with the most free slots, and by alias when two have as many. It goes
on to the next kind only when no machine of this one can take the job.

A worker can take a job when it is **ready** (its last readiness check passed) and has a free slot of its own. Auto passes over
one that is full, not ready, unreachable, not checked yet or memory-paused, that lacks one of the repo's
[tools](#tools-a-repo-needs), or whose sign-in for the repo's [account](/docs/worker-sign-ins/#accounts-on-a-worker) isn't
ready. It passes over this Mac while its own slots are all held, it is memory-paused or it is
[slow](#while-this-mac-is-slow).

This Mac has no cap by default, so the kinds below **The Mac** are used only while it is slow or low on memory. The list of
kinds says so under them, with **Set a limit**, a link to the Mac's **sessions at once**: set it, and jobs go on to the next
kind once the Mac is full. When no machine can take a job, Auto starts nothing more in that repo until one can, and the log
says why for each machine of the kinds that are on.

While Auto is on and not paused, the repo's card says where its next job would go, such as `next job: box`. When that isn't a machine of
the first kind, it gives the reason for each machine of the kinds before, such as `next job: The Mac (box: its 1 session at once
is in use; mini: it is unreachable)`. When no machine can take one, it says so, with the reason for every machine of the kinds that
are on. A kind that is on and has no machines is named too, such as `there are no My workers`. A machine of a kind that is
off is never named.

## When no machine can take a job

While **The Mac** is off for a repo that has jobs to start, and no worker of the kinds that are on can take one, its card says
so, with why for each, such as `Waiting for a worker: box's 1 session at once is in use; mini is unreachable`. The jobs stay in the queue, and
Auto starts them by itself once a worker can take them. Other repos carry on meanwhile.

With no workers of the kinds that are on, the card says that nothing can start, and what to change: add a worker, change where Auto
runs, or start a job on this Mac [by hand](#start-by-hand). The repo doesn't go back to this Mac by itself.

## The Machines chip

With workers, the console's header shows one **Machines** chip in place of each machine's figures: this Mac's CPU
and memory, then how many workers there are, such as `CPU 22%  15 GB / 32 GB  · 2 workers`. The chip turns amber
when any machine is at warn and red when any is at critical, and names that machine, such as `box: critical`. Click it for a
list of every machine's figures, this Mac first, then each worker by name, each coloured by its own level; a worker
whose figures can't be read is listed and says so. Escape or a click outside closes it (see
[Resource use](/docs/using-the-console/#resource-use)). A job's row shows its share of the machine it runs on.

On a phone, or any screen 900 pixels wide or less, the figures condense to a small chip of this Mac's CPU and memory in
use as percents, then `+` and the number of workers, such as `22% · 46% · +2` (without workers, just `22% · 46%`). It
turns amber or red as the Machines chip does; a screen reader hears what the numbers are and which worker is the worst.
Tap it for the same list of every machine's full figures, and tap outside to close it.

## Memory pause on each machine

Each machine has its own [memory pause](/docs/concepts/jobs/#why-isnt-anything-starting). A machine whose pressure is critical
takes no new Auto jobs; its running jobs carry on, and the other machines go on taking jobs. Only when every machine
is held back, by its pressure or, for this Mac, by being [slow](#while-this-mac-is-slow), does Auto pause as a whole. The header then names the machines it places nothing new on, such
as `Auto places nothing new on box: its memory pressure is critical. Jobs go to the other machines; running jobs carry
on.` **Start** by hand still works on any machine.

A Mac's pressure is the one macOS reports. On Linux it is **critical** when every task was stalled on memory for 10% or more
of the last 10 seconds, or when less than 5% of the memory is available. It is **warn**, which doesn't pause, when some task
was stalled for 10% or more, or when less than 10% is available. In a container with a memory limit, the container's own memory
and pressure count, not the whole host's. On a VM with a memory balloon (a Fly Sprite, say), the memory the balloon holds
counts as available, both here and in the header's figure, so an idle VM doesn't read as full.

A worker whose pressure can't be read isn't paused, and the log says so once.

![The console with two workers: the header's Machines chip, red and naming box, opened to each machine's CPU and memory, box in red at critical pressure; a red line under it, partly covered, says Auto places nothing new there, and each job's window names the machine it runs on](../../../assets/shots/workers-memory-pause.png)

## While this Mac is slow

While the console says [**This Mac is slow**](/docs/faq/#this-mac-is-slow), Auto places nothing new on it, whatever its memory
pressure. Jobs go on starting on workers that can take them, where the repo's [order](#which-jobs-run-on-a-worker) has them, and
otherwise wait in the queue. With workers, the repo's card says why, such as `next job: no
machine can take one (box: its 1 session at once is in use; The Mac: it is slow)`. Auto uses the Mac again by itself once it
keeps up. **Start** by hand still works there. A worker is never passed over for being slow.

## Start by hand

With workers, a repo's card has a **By hand on** menu beside **Shell** and **Claude**. It picks the machine for them and for
**Start**, **Start triage**, **Explain**, **Review** and **Review & fix**. Its first choice, the default, is **Auto's pick**, with the machine
named: it follows the machine Auto would use, and changes as that does. The machines come next, grouped under the names of
their [kinds](#which-jobs-run-on-a-worker). A group with no machines is left out. A machine you pick stays picked until you
reload the page or choose **Auto's pick** again. Auto never follows this menu, only the repo's [Where jobs run](#which-jobs-run-on-a-worker).

When Auto has no pick, the first choice says so and names the machine used instead, with why Auto passes it over, such as
`Auto's pick: none, so mini (it is unreachable)`. That is this Mac when **The Mac** is on for the repo. Otherwise it is the first
worker, in the repo's order, that can take a job by hand, else the first a terminal can open on, else the first. A worker of
a kind that is off is never used unless you pick it. With no workers of the kinds that are on, the menu says that terminals open
on this Mac; pick **The Mac** to start a job there all the same.

A machine that can't take a job now says why: its sessions at once are in use, it is still
[being set up](/docs/add-a-worker/#the-setup-checklist), it is unreachable or not ready, the repo's account isn't ready
there, the GitHub sign-in there can't push to the repo, or the repo [never uses workers](#never-use-workers).

Hover a disabled button for the reason it is disabled on the machine picked:

- **Start**, and every button that opens a terminal (**Shell**, **Claude**, **Start triage**, **Explain**, **Review** and **Review &
  fix**), while the machine is being set up or runs a [capacity test](/docs/add-a-worker/#test-capacity), or is
  a worker and the repo [never uses workers](#never-use-workers). The menu greys that machine out.
- **Start** alone, while the machine's sessions at once are all in use, or the worker was unreachable at its last check. A
  terminal holds no slot, and an unreachable worker may be back, so you can still try one there. The menu greys out an
  unreachable worker too, but **Auto's pick** may still name it when **The Mac** is off for
  Auto and no worker can take a job.

Any other reason, such as a failed readiness check, a [memory pause](#memory-pause-on-each-machine) or a [slow Mac](#while-this-mac-is-slow), keeps
only Auto off: **Start** stays enabled, and a worker is checked afresh when you press it. **Start** starts the job on the machine
picked. A start by hand isn't held to the repo's sessions at once, but it is held to the machine's.

A job uses the repo's account's own sign-in on the machine it runs on (see [Accounts on a
worker](/docs/worker-sign-ins/#accounts-on-a-worker)).

A worker that went down or stopped being ready since its last check refuses the start: no job fails for it, nothing
is claimed, and the item stays in the queue. Auto then places the item on the next machine by the repo's **Where
jobs run**, and tries that worker
again at its next pass.

![A repo's card on a Mac with two workers: Auto runs on My workers, then The Mac, and its next job goes to mini; By hand on follows Auto's pick, mini, beside Shell and Claude; a job already runs on mini and another on this Mac](../../../assets/shots/workers-placement.png)

Blank, triage, explain and review terminals hold no slot on the machine they open on (see
[Terminals on a worker](/docs/concepts/terminals/#terminals-on-a-worker)).

## Jobs on a worker

When a job starts on a worker, Code Factory first runs the readiness check for the job's account; a worker where that
account or the machine isn't ready, or that can't be reached, refuses the job's start and says what is missing, naming the
account. Then, over the worker's SSH connection:

- **The repo's clone.** The first job of a repo on a worker clones it with the worker's `gh` into
  `~/code-factory/<owner>/<repo>` there; later jobs fetch it. The job's worktree and branch are made in that clone,
  from the repo's default branch, at `.claude/worktrees/<job>` as on this Mac. A first clone that fails fails the
  job, with the end of what `gh` and `git` said as its reason.
- **Code Factory's own files.** Its binary, built for the worker's OS and CPU at this Mac's version, and its plugin go
  to `~/.code-factory` on the worker, each copied once per version. A job's start installs nothing.
- **Your `mattpocock-skills`.** Every Claude session on a worker (a job, or a blank, triage, explain or review terminal) also gets
  the `mattpocock-skills` plugin installed on this Mac in the session's account. Its skills are copied to
  `~/.code-factory` on the worker, once per version, and loaded for that session only: nothing is installed in the
  worker's own accounts, and a worker account that has the plugin already uses this Mac's copy in these sessions. After you
  update the plugin on this Mac, the next session that opens on a worker has the update. If this Mac's account doesn't
  have the plugin, sessions open without it, but **Start triage** on a worker needs it (see
  [The triage queue](/docs/concepts/queue/#the-triage-queue)). Other plugins and skills you have on this Mac aren't copied.
- **The session.** It runs in a window of a `code-factory` tmux session on the worker (`tmux -L code-factory`), on
  the job's account: its config folder there, and the worker's own environment without the variables that would bill
  an API key or another provider. In the Claude app (Remote Control) the session shows as `<job> @ <alias>`, such as
  `widgets-spec-3 @ cf-sprite`, so you can tell it from a job on this Mac; its tmux window, branch and worktree keep
  the plain job name.
- **Status line.** The session shows the account's own status line, as on this Mac: the `statusLine` command in the
  account's `settings.json` on the worker if it has one, otherwise the one on this Mac. When this Mac's command runs a
  script file (such as `~/.claude/statusline.sh`), that one file is copied to `~/.code-factory/statusline` on the
  worker and the command runs the copy; files it sources and tools it needs (`jq`, `node`) aren't copied. With neither,
  or when the command fails or prints nothing, the session shows Code Factory's own line: model, context used, and
  the account's usage. The command is chosen when the job starts.
- **Your CLAUDE.md.** This Mac's isn't copied; to load the worker's own on a named account, see
  [Your CLAUDE.md on a named account](/docs/concepts/accounts-and-usage/#your-claudemd-on-a-named-account). On a host
  that comes from an image, such as a Fly Sprite, `~/.claude/CLAUDE.md` may be the image's own (on a Sprite, it's Fly's
  guidance on its own tools), so import it only if you want that in every session there.
- **Usage.** A job on a worker counts toward its account's [usage cap](/docs/concepts/accounts-and-usage/#usage-and-the-usage-cap) as a job on
  this Mac does, read every few seconds while it runs. Usage is the account's, not the machine's: the newest reading,
  from this Mac or any worker, is what the cap goes by. A reading from a worker whose clock is more than a minute ahead
  of this Mac's is left out, and the log says so.
- **No open ports.** Code Factory follows the job over its own SSH connection to the worker. It needs no port
  forwarding (`ssh -R`) and no open port on either machine, so hosts that refuse forwarding work too.

The job's row in the console says **on** and the worker's alias (see
[Jobs on a worker](/docs/concepts/jobs/#jobs-on-a-worker)). Its window streams the worker's session, and you type into it
as into any other. To watch it from a terminal instead: `ssh -t <alias> tmux -L code-factory attach` (with `tmux` on that machine's `PATH`).
For a worker added by its address, whose name is only in Code Factory's own SSH config, that is
`ssh -F ~/.config/code-factory/ssh_config -t <name> tmux -L code-factory attach`.
