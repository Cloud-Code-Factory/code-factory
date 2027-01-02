---
title: Add a worker
searchTitle: Add a Mac or Linux machine as a Code Factory worker
description: Take a Mac or Linux machine from its address to its first job, step by step, with its capacity, setting it up by hand and the CLI.
---

This page takes a machine from its address to its first job, in the console on this Mac. [Workers](/docs/workers/) says what
a worker is and whether you want one. A Fly Sprite has [steps of its own](/docs/fly-sprites/#set-up-a-sprite-as-a-worker).

You need to give Code Factory only the machine's address and a way in over SSH. The [setup checklist](#the-setup-checklist)
then finds what else is missing, and does most of it for you. To do it all yourself, see
[Set up a worker by hand](#set-up-a-worker-by-hand).

## What a worker needs

- **SSH turned on, with your key and no prompt.** You give Code Factory the machine's address and user, and it connects
  with your own SSH keys and agent. When the machine doesn't have your key yet, the console shows the command that puts
  it there. Code Factory connects with `BatchMode=yes`, so a key whose passphrase has to be typed in never connects:
  load it in your SSH agent (or the macOS Keychain) first. The address can be on your LAN, on Tailscale or a forwarded
  port. A machine that needs more of SSH, such as a jump host, is added by
  [an alias](#use-an-ssh-alias-instead) from your `~/.ssh/config`.
- **macOS or Linux, on amd64 (Intel) or arm64 (Apple silicon, Graviton, Ampere).**
- **tmux, git and gh**, with gh [signed in to GitHub](/docs/worker-sign-ins/#github-on-a-worker).
- **Node 26.15.1 or later**: `node --version` runs on the worker. A job's skills run their scripts (placing issues,
  requesting the Claude review, waiting for checks, merging) with it, and stop when it is missing or too old.
- **Each repo's own tools**, such as `go` or `make`, when the repo lists them under **Commands its jobs need on a
  worker** (see [Tools a repo needs](/docs/where-jobs-run/#tools-a-repo-needs)).
- **Claude Code**, signed in for the account of each repo that [may run on
  workers](/docs/where-jobs-run/#never-use-workers): `claude auth status` reports a claude.ai sign-in. The
  accounts of other repos aren't needed. See [Accounts on a worker](/docs/worker-sign-ins/#accounts-on-a-worker).

The console can [install the tools](#install-the-tools) and [sign the worker in](#sign-it-in).
Code Factory looks for the tools on the worker's `PATH`, and in `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` and
Linuxbrew's folder, since an SSH session's `PATH` often leaves those out.

## Connect the machine

In the console on this Mac, open **Settings › Workers** (the gear at the top right, then the **Workers** tab) and click
**Add a machine**:

1. Give it a **Name** (lowercase letters, digits and hyphens, such as `mini`), its **Address** (a host name or an IP
   address), the **User** you sign in to it as, and its **Port** if that isn't 22. Click **Connect**.
2. Code Factory reads the machine's SSH host key, before it sends anything else, and shows its fingerprint. To check it,
   run the command under it on the machine itself: the two should be the same. Then click **Yes, connect**.
3. Code Factory connects with your own SSH keys and agent, never a password, and checks the machine. It opens in the
   list as **Setting up**, with its [setup checklist](#the-setup-checklist).
4. Go through the steps that need you, as the next sections describe, then click **Finish**. Until then it takes no jobs
   and opens no terminals.

![Add a machine in the console: a name, an address and a user filled in, and under them the machine's ED25519 host key fingerprint to confirm, with Yes, connect and Cancel](../../../assets/shots/workers-connect.png)

When it can't be added, the form says why, and nothing is saved:

- **It didn't answer**: check the address and the port, and that SSH is on there.
- **It refused your key**: run the command shown in a terminal on this Mac, then click **Try again**. It is an
  `ssh-copy-id`, which asks for the machine's password there, after an `ssh-keygen` when you have no key yet.
- **Its host key isn't the one you confirmed**: another machine may be answering at that address. **Try again** shows
  the key it has now.
- **An OS or CPU Code Factory doesn't run on.**
- **The name is already a `Host` in your `~/.ssh/config`**: use that alias, or another name.

Code Factory keeps the worker's address, user, port and host key, and writes its entry in its own SSH config
(`~/.config/code-factory/ssh_config`), which includes your `~/.ssh/config`. Yours is never written. The entry connects
straight to the address; the rest of your `Host *` settings, such as which keys to use, still apply. The commands the
console and the CLI show for such a worker name that file with `-F`. If the worker's host key changes later, as when you
reinstall the machine, it shows **Unreachable** and says so: remove it and add it again. Removing a worker removes its
entry and its saved host key.

### Use an SSH alias instead

A machine your `~/.ssh/config` already names, or one that needs a jump host or other SSH settings, is added by its alias.
Check first that `ssh <alias> true` returns without asking for anything. Then, in **Add a machine**, click **Use an SSH
alias instead**:

1. Type or pick the **SSH alias** (the list offers the `Host`s in your `~/.ssh/config`) and click **Check**. Code
   Factory connects, and says what the worker has and what it lacks.
2. Click **Add worker**. The readiness check runs again, and the new worker opens in the list, with its
   [setup checklist](#the-setup-checklist).

Only the console on this Mac can add, change or remove a worker, because adding one lets Code Factory run commands on
another machine. A console opened through [remote access](/docs/remote-access/) shows the machines, their details and
each setup step's state, but can't change them.

## The setup checklist

A new worker's details are a checklist. Each step is **Done**, **Needs you**, or **Waiting** for an earlier one, as the
last [readiness check](/docs/worker-troubleshooting/#readiness) found it: what the machine already has is done without asking you
anything. The first step that needs you is open, and the next opens once that one is done. Click any step to open or
close it.

![A new worker's setup checklist in the console: Connect and Repos done, Tools open with tmux, git and Claude Code missing and the commands Install would run, those that use sudo marked, and GitHub and Claude accounts waiting for Tools](../../../assets/shots/workers-setup.png)

- **Connect**: Code Factory reaches the machine over SSH, and its OS and CPU are ones it runs on. If not, it says why.
- **Repos**: each repo's [**Where jobs run**](/docs/where-jobs-run/#which-jobs-run-on-a-worker), the same list as in
  the repo's settings: tick **My workers** and move it where you want it. It covers every worker of yours, not only this
  one, and each change is saved at once. Turning on a kind of worker here turns the repo's [**Never use
  workers**](/docs/where-jobs-run/#never-use-workers) off. A worker needs the tools and accounts of the repos that may use
  workers.
- **Tools**: what [a worker needs](#what-a-worker-needs) and this one lacks, your repos' own tools included. **Install**
  [installs them](#install-the-tools). What it can't is listed for you to install on the machine yourself: click
  **Check again** once you have.
- **GitHub**: [signs the worker in to GitHub](/docs/worker-sign-ins/#github-on-a-worker).
- **Claude accounts**: a row for each [account](/docs/worker-sign-ins/#accounts-on-a-worker) those repos use, with **Sign in**,
  then **First run**, until it is **Ready**.
- **Capacity**: how much it runs at once, filled in with [suggested numbers](#capacity).

You can stop halfway: close Settings, or quit Code Factory, and the checklist is where you left it, as each step is checked
on the machine again. **Remove** takes out a machine you don't want to finish.

When a worker stops being ready later, its details name the step that needs you, with a button that opens the checklist
there. **Open the setup checklist** opens it at any other time.

## Install the tools

The **Tools** step's **Install** button installs what the machine lacks: what Code Factory itself needs (tmux, git, gh,
Node, also when it is too old, and Claude Code), and [your repos' own tools](/docs/where-jobs-run/#tools-a-repo-needs)
that it knows, such as Go and `make`, or that you gave [an install command](/docs/where-jobs-run/#your-own-install-commands)
for.

1. Click **Install**. It shows the exact commands, and nothing has run yet. Those that use sudo, and so run as root, are
   marked.
2. Click **Run these commands**. Code Factory checks the machine again, runs them there one after the other, and shows
   their output as it comes.
3. When they have ended, the machine is checked again. With everything there, the next step opens. When a command ran without
   failing but its tool still isn't found, or Go is still too old, the step says so and offers **Install again**.

Node and Claude Code go under `~/.local` in your user's home on the worker, without root. Node is the version Code
Factory needs, for the machine's OS and CPU, from [nodejs.org](https://nodejs.org/en/download), and is checked against
the checksums published there: a download that doesn't match installs nothing. Claude Code comes through its own
installer, from claude.ai. Go goes under `~/.local` too, from [go.dev](https://go.dev/dl/), checked against the checksum
published with it. The machine needs a way out to those sites (Go's downloads come from dl.google.com). A tool that is
already good enough isn't touched.

tmux, git and gh come from the machine's package manager, and so do `curl`, which the downloads use, and `libatomic1`,
which Node needs on arm64 Linux, when they are missing:

| The machine | Installs with |
| --- | --- |
| Debian, Ubuntu and others with **apt** | `sudo apt-get` |
| Fedora, RHEL, AlmaLinux, Rocky Linux and others with **dnf** | `sudo dnf` |
| macOS with **Homebrew** | `brew`, never with sudo |
| Linux with another package manager, macOS without Homebrew | you install them |

On a Linux without glibc, such as Alpine, Node is yours to install too: nodejs.org's builds don't run there. So is
Claude Code while the machine has no `bash`, which its installer runs in.

Where the distro has no gh package, gh's own repository (cli.github.com) is added first.

Code Factory never asks for your password. Install runs sudo only where it asks for none, as on most cloud servers. Where
sudo needs a password, or Homebrew belongs to another user of the Mac, those commands are listed under **Install by hand**
to copy and run in a terminal on the machine, and **Install** still does the rest. When `curl` is among them, run them
first, then click **Check again**. When you sign in to the machine as root, the commands need no sudo, and all of them run
as root.

- **Cancel the install** ends it on the worker too. So does quitting Code Factory.
- **When a command fails**, the step names it and shows its output, until a check finds what it was installing there. **Install
  again** has only what is still missing.
- **When the machine has changed** since the commands were shown, nothing runs, and you get the new commands to look at.

Docker is never among them unless you tick **Install Docker too**, which is [a choice of its
own](/docs/where-jobs-run/#docker-on-a-worker).

A repo's tool that Code Factory doesn't know, and that has no install command of yours, is listed under **Install by hand**
too, with the repo that needs it. The **Install commands** section of the repo's settings says which tools those are, and
[Install pnpm on a worker](/docs/where-jobs-run/#example-install-pnpm-on-a-worker) goes through giving one a command. Only
the console on this Mac can install on a worker.

## Sign it in

- **GitHub**: click **Sign in**, then enter the one-time code it shows on GitHub's page. Jobs clone, push and open pull
  requests with this sign-in. [GitHub on a worker](/docs/worker-sign-ins/#github-on-a-worker) has the details, and how to give
  it less with a token.
- **Claude accounts**: click **Sign in** beside each account, sign in to the same login as on this Mac on the claude.ai page
  that opens, and paste the code it shows. Then click **First run** and go through Claude Code's setup. See
  [Accounts on a worker](/docs/worker-sign-ins/#accounts-on-a-worker).

## Capacity

The checklist's **Capacity** step has two numbers, which are in the worker's details later:

- **Sessions at once**: how many jobs hold a slot on the machine, across every repo.
- **Implementers at once**: how many implementer subagents one job there runs together, 1 to 10.

They are filled in with the pair suggested from the machine's memory and CPUs, which the step names. Change them if you
like; once they differ from the pair, **Use the suggested numbers** puts it back. A remote device shows the numbers, but
only the Mac's console changes them. [Slots on each machine](/docs/where-jobs-run/#slots-on-each-machine) says how they
work with a repo's own number.

### The suggested numbers

A new worker starts with the sessions and implementers at once that fit its machine together, so a small one isn't
overloaded:

- **CPUs**: no more implementers working at once, over all its sessions, than it has CPUs.
- **Memory**: 1 GB set aside for each session and 1 GB for the builds and tests of each implementer, with a quarter of
  the machine's memory left to its system. In a container with a memory limit, the limit counts, not the machine's
  memory.

A session gets about 3 implementers before the worker gets another session. The least is 1 session with 1 implementer.

| Machine | Sessions at once | Implementers at once |
| --- | --- | --- |
| 2 CPUs, 4 GB | 1 | 1 |
| 4 CPUs, 8 GB | 1 | 4 |
| 8 CPUs, 16 GB | 2 | 4 |
| 10 CPUs, 32 GB | 3 | 3 |
| 16 CPUs, 64 GB | 5 | 3 |

It is a starting point: how much a build takes differs by repo. Code Factory sets the numbers once, when it first reads the
machine, and never changes them afterwards by itself. Workers you already have keep theirs. Once jobs
have run there, the worker's details may [suggest a change](#a-suggestion-after-real-jobs).

This Mac's numbers are suggested by the same rule, but with half of its memory left free instead of a quarter, as your own
apps are open on it: 2 sessions of 3 implementers with 8 CPUs and 16 GB. The [setup wizard](/docs/install/#first-launch)
fills them in. If you set Code Factory up before it did, your numbers stay as they are: the suggestion is in this Mac's
details, and **Use the suggested numbers** saves it.

### Test capacity

To see what a worker really keeps up with, press **Test capacity** in the **Capacity** step, or in the worker's details
later. One click starts it, with nothing to enter. You can skip it.

Code Factory runs a small workload of its own on the worker: one copy, then two at once, and so on, each as busy as one
implementer. A copy keeps about one CPU busy, fills 1 GB of memory, and commits and clones a small git repo it makes
itself. So the test measures the machine, not your repos: how much memory their own builds take shows
[once jobs have run there](#a-suggestion-after-real-jobs).

The test needs only the Node and git every worker has, no repo and no GitHub sign-in. It downloads nothing and uses no
Claude usage. The time and the memory in use show for each number of copies. After 10 copies it goes up in bigger steps. It
stops at the first of these:

- Less than 15% of the machine's memory would be left available, after 1 GB is set aside for each session. Copies that
  wouldn't fit aren't started.
- The machine comes under memory pressure.
- A copy fails.
- The copies take over 1.5 times as long as one alone.
- It has tried the most copies: 1.5 for each CPU, and at least 10.
- It has run for 10 minutes. The worker may then manage more than the result says.

![A finished capacity test in a worker's details in the console: that the worker keeps up with 6 copies at once, the time and memory of one to seven copies, that it stopped at 7 copies as they took over 1.5 times as long as one alone, and the suggested numbers with Use these numbers and Ignore](../../../assets/shots/workers-capacity.png)

It then says how many copies the worker keeps up with, and suggests sessions and implementers at once from that. **Use these
numbers** saves them, **Ignore** doesn't, and you can put in others yourself: nothing changes without a click.

- **It says Node or git is missing, or Node is too old**: install it in the [Tools](#install-the-tools) step first.
- **Not even one copy fits in memory**: nothing is suggested. Something else on the machine may be using its memory.
- **A copy fails**: the output shows why, such as a full disk.
- **A copy was killed** (exit code 137): the machine may have run out of memory faster than the test could see.

A worker that has live jobs or open terminals can't be tested, and one being tested takes no jobs or terminals until the test
ends. **Cancel the test** ends it. However it ends, its processes and its folder, in `~/.code-factory/capacity` on the
worker, are removed; if the worker can't be reached then, Code Factory removes them once it can. If they can't be removed,
the result names the folder for you to delete.

The test isn't offered on a Fly Sprite, which is billed by use, and only the Mac's own console can run
one.

### Test this Mac

This Mac's details in **Settings › Workers** have **Test capacity** too, and the getting-started guide links to it. It is
optional, and the same test with the same result, except that:

- It runs on the Mac you are using, so the Mac is slow for a few minutes.
- It stops when less than 25% of the memory would be left available, not 15%.
- It measures the Mac with the apps you have open at the time. Closing some may change the result.
- It needs `node` and `git` on the Mac, and says which is missing or too old. It finds Node as
  [a job's scripts do](/docs/concepts/jobs/#which-node-a-job-uses), so an older default is fine.
- It is refused while the Mac has jobs or open terminals, and names them. While it runs, no job or terminal starts on the
  Mac, by Auto or by hand, and the top of the console says so. Jobs on workers carry on, and Auto still starts jobs there.

![This Mac's details in the console: its two numbers, the suggestion from its 8 CPUs and 16 GB of memory with Use the suggested numbers, and a finished capacity test with its rounds, the note about the apps open at the time, and Use these numbers and Ignore](../../../assets/shots/mac-capacity.png)

If you quit Code Factory during the test, or it crashes, the test's processes end and its folder in
`~/.code-factory/capacity` is removed, at the latest when Code Factory starts again.

### A suggestion after real jobs

Once 3 jobs have run on a worker at its current numbers and ended, its details may suggest a change, such as *Memory
peaked at 55%: try 3 implementers*:

- **One more** implementer at once, when the most memory in use while jobs ran there stayed under 60% of the worker's.
- **One fewer**, when it went over 90%, or when the worker was
  [memory-paused](/docs/where-jobs-run/#memory-pause-on-each-machine) while jobs ran.

**Use 3 implementers** saves the number, and **Dismiss** hides that suggestion until you change either of the worker's
numbers; the opposite one still shows if later jobs call for it. Nothing changes until you click, and it never suggests
fewer than 1 or more than 10. Only this Mac's console shows it.

Counting never wakes an asleep Fly Sprite. Changing either number, in the console or with the CLI, starts the count again:
a job that started before the change doesn't count, nor does the memory in use while it works. What it has counted
survives a restart, and goes when you remove the worker. This Mac gets no suggestion from its jobs.

## Finish, and run a first job

1. Click **Finish** in the checklist. It shows once the worker is [Ready](/docs/worker-troubleshooting/#the-list-of-machines), even if a step
   still needs you for something that holds back only some repos, such as one more account. From then on the worker
   takes jobs.
2. Check that a repo may use it: [**Never use workers**](/docs/where-jobs-run/#never-use-workers), in the repo's settings,
   is off. For Auto to use it, [**Where jobs run**](/docs/where-jobs-run/#which-jobs-run-on-a-worker), in the same
   settings, also has **My workers** on.
3. With Auto on, and **My workers** above **The Mac**, the repo's next job goes to a worker that can take it. To start one yourself, pick the worker in the
   **By hand on** menu on the repo's card, in the side panel's **Repos** view, then click **Start** beside a queue item (see [Start by
   hand](/docs/where-jobs-run/#start-by-hand)).

The job's row says **on** and the worker's name. The first job of a repo there takes longer, as it clones the repo, and
Claude Code may ask [whether to trust the folder](/docs/faq/#a-job-asks-whether-to-trust-its-folder) and [whether to use
its full-screen renderer](/docs/faq/#a-job-asks-whether-to-use-the-full-screen-renderer): answer both in the job's window.

## Set up a worker by hand

The steps above, from a fresh machine to one Code Factory can use, with the commands to do each one yourself. The
examples call the worker `mini`, reached as the user `me` at `mini.local`; use your own names.

### 1. Turn on SSH on the worker

- **macOS**: System Settings › General › Sharing, then turn on **Remote Login**.
- **Linux**: install and start the OpenSSH server. On Debian and Ubuntu:

  ```sh
  sudo apt install openssh-server
  sudo systemctl enable --now ssh
  ```

  Other distros name the package and the service a little differently (often `sshd`).

### 2. Add it in the console

[Add the worker](#connect-the-machine) by its address and user. If it doesn't have your SSH key yet, the console shows the
command to run in a terminal on this Mac: `ssh-copy-id`, which asks for the worker's password this once, after
`ssh-keygen` when you have no key. The worker's checklist then shows what it still needs, which the next steps install.

If your key has a passphrase, store it in the macOS Keychain once, so Code Factory's `BatchMode=yes` connects without a
prompt:

```sh
ssh-add --apple-use-keychain ~/.ssh/id_ed25519
```

and have ssh load it from there, in `~/.ssh/config` on this Mac:

```
Host *
  AddKeysToAgent yes
  UseKeychain yes
```

### 3. Install the tools on the worker

The checklist's **Install** button [puts these there for you](#install-the-tools). To do it all by hand, install
tmux, git, gh and Node on the worker:

- **macOS**: with [Homebrew](https://brew.sh), `brew install tmux git gh node`.
- **Linux**: with the distro's package manager, such as `sudo apt install tmux git gh`. Where the distro has no `gh`
  package, add gh's own repository first, as [gh's install guide](https://github.com/cli/cli#installation) shows.
  A distro's `nodejs` is usually older than 26.15.1: install Node from [nodejs.org](https://nodejs.org/en/download)'s
  Linux tarball instead. It needs no root when unpacked into `~/.local` (use `linux-arm64` on an arm64 worker, which
  also needs the distro's `libatomic1`):

  ```sh
  curl -fsSL https://nodejs.org/dist/v26.15.1/node-v26.15.1-linux-x64.tar.xz | tar -xJ -C ~/.local --strip-components=1
  ```

Install the commands your repos list under **Commands its jobs need on a worker** too (see
[Tools a repo needs](/docs/where-jobs-run/#tools-a-repo-needs)).

Then install Claude Code with its installer, which puts `claude` in `~/.local/bin`:

```sh
curl -fsSL https://claude.ai/install.sh | bash
```

Code Factory finds the tools in the folders [What a worker needs](#what-a-worker-needs) lists, so an SSH session whose
`PATH` leaves them out is fine.

### 4. Sign in on the worker

The checklist's **GitHub** step has a **Sign in** button for [GitHub](/docs/worker-sign-ins/#github-on-a-worker), and its
**Claude accounts** step one for each [account](/docs/worker-sign-ins/#accounts-on-a-worker) the worker needs, then a **First
run** button for Claude Code's first-run setup.

To sign in by hand instead, sign gh in, then Claude Code for the account of each repo that may run on workers: the
default account, and each named one with its config folder set, the same folder as on this Mac (see [Accounts on a
worker](/docs/worker-sign-ins/#accounts-on-a-worker)). For gh, choose GitHub.com, HTTPS and to authenticate Git with your GitHub
credentials. Run these on the worker:

```sh
gh auth login
~/.local/bin/claude auth login                                  # the default account, ~/.claude
CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login # a named account, ~/.claude-work
```

Then finish Claude Code's first-run setup for each account: run `claude` once in a terminal with the same folder,
go through the theme and login method, and type `/exit`.

```sh
~/.local/bin/claude
CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude
```

On a macOS worker, claude's sign-in lives in the login Keychain, which is often locked over SSH: see
[Keychain locked](/docs/worker-troubleshooting/#keychain-locked-macos-workers).

### 5. Check it and finish

Open the worker in **Settings › Workers** and click **Check again**, or run `code-factory workers test mini` on this
Mac. It is ready when nothing is left that [stops its jobs](/docs/worker-troubleshooting/#needs-you). Then [click
**Finish**](#finish-and-run-a-first-job).

## From the CLI

```sh
code-factory workers add mini            # an alias in ~/.ssh/config; both numbers suggested from its memory and CPUs
code-factory workers add box -sessions 2 # implementers at once then fit 2 sessions there
code-factory workers list                # each worker, checked now
```

[Reference](/docs/reference/#code-factory-workers) has the rest: testing a worker, changing its numbers or this Mac's, and
removing one.

A running Code Factory takes the CLI's changes in within seconds. A worker added with the CLI has no setup to finish: it
takes jobs as soon as it is ready.
