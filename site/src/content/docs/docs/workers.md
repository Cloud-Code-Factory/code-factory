---
title: Workers
description: Add another Mac or Linux machine as a worker, reached over SSH by its address, or a cloud worker that Code Factory Cloud runs for you, to run jobs' sessions on its compute.
---

A **worker** is another machine that runs jobs' sessions for the Mac: a spare Mac mini, a Linux server, a box behind
Tailscale, a hosted sandbox such as a Fly Sprite, or a [cloud worker](#cloud-workers) that Code Factory Cloud runs
for you. This Mac keeps the queue, Auto and the console; the worker only
runs sessions. Code Factory reaches a worker over plain SSH, by its address and user or by an alias from your
`~/.ssh/config`. It copies what a job or a terminal needs each time it opens one, installs a tool there only when you
[click **Install**](#install-the-tools), and runs no daemon on the worker (a Fly Sprite's
[keep-awake loop](#a-sprite-stays-awake-while-it-has-jobs) runs only while it has jobs).

With no workers, nothing changes: every job runs on this Mac, as before. With workers, each repo chooses whether its
jobs may run on them (see [Which jobs run on a worker](#which-jobs-run-on-a-worker)).

## Add a worker

In the console on this Mac, open **Settings › Workers** (the gear at the top right, then the **Workers** tab) and click
**Add a machine**:

1. Give it a **Name** (lowercase letters, digits and hyphens, such as `mini`), its **Address** (a host name or an IP
   address), the **User** you sign in to it as, and its **Port** if that isn't 22. Click **Connect**.
2. Code Factory reads the machine's SSH host key, before it sends anything else, and shows its fingerprint. To check it,
   run the command under it on the machine itself: the two should be the same. Then click **Yes, connect**.
3. Code Factory connects with your own SSH keys and agent, never a password, and checks the machine. It opens in the
   list as **Setting up**, with its [setup checklist](#the-setup-checklist).
4. Go through the steps that need you, then click **Finish**. Until then it takes no jobs and opens no terminals.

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
(`~/.config/code-factory/ssh_config`), which includes your `~/.ssh/config`. Yours is never written. The entry connects straight to
the address; the rest of your `Host *` settings, such as which keys to use, still apply. The commands the console and the
CLI show for such a worker name that file with `-F`. If the worker's host key changes later, as when you reinstall the
machine, it shows **Unreachable** and says so: remove it and add it again. Removing a worker removes its entry and its
saved host key.

### The setup checklist

A new worker's details are a checklist. Each step is **Done**, **Needs you**, or **Waiting** for an earlier one, as the
last [readiness check](#readiness) found it: what the machine already has is done without asking you anything. The first
step that needs you is open, and the next opens once that one is done. Click any step to open or close it.

![A new worker's setup checklist in the console: Connect and Repos done, Tools open with tmux, git and Claude Code missing and the commands Install would run, those that use sudo marked, and GitHub and Claude accounts waiting for Tools](../../../assets/shots/workers-setup.png)

- **Connect**: Code Factory reaches the machine over SSH, and its OS and CPU are ones it runs on. If not, it says why.
- **Repos**: each repo's [**Where jobs run**](#which-jobs-run-on-a-worker), the same setting as in the repo's own
  settings. It decides which tools and accounts a worker needs, and covers every worker, not only this one.
- **Tools**: what [a worker needs](#what-a-worker-needs) and this one lacks, your repos' own tools included. **Install**
  [installs them](#install-the-tools). What it can't is listed for you to install on the machine yourself: click
  **Check again** once you have.
- **GitHub**: [signs the worker in to GitHub](#github-on-a-worker).
- **Claude accounts**: a row for each [account](#accounts-on-a-worker) those repos use, with **Sign in**, then **First
  run**, until it is **Ready**.
- **Capacity**: its **sessions at once** and **implementers at once**, filled in with the pair
  [suggested](#the-suggested-numbers) from its memory and CPUs, which the step names. Change them if you like; once they differ from the pair,
  **Use the suggested numbers** puts it back. A remote device shows the numbers, but only the Mac's console changes them.

**Finish** shows once the worker is [Ready](#readiness), even if a step still needs you for something that holds back only
some repos, such as one more account. From then on the worker takes jobs.

You can stop halfway: close Settings, or quit Code Factory, and the checklist is where you left it, as each step is checked
on the machine again. **Remove** takes out a machine you don't want to finish.

#### The suggested numbers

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

#### Test capacity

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

A worker that has jobs or open terminals can't be tested, and one being tested takes no jobs or terminals until the test
ends. **Cancel the test** ends it. However it ends, its processes and its folder, in `~/.code-factory/capacity` on the
worker, are removed; if the worker can't be reached then, Code Factory removes them once it can. If they can't be removed,
the result names the folder for you to delete.

The test isn't offered on a cloud worker or a Fly Sprite, which are billed by use, and only the Mac's own console can run
one.

#### Test this Mac

This Mac's details in **Settings › Workers** have **Test capacity** too, and the getting-started guide links to it. It is
optional, and the same test with the same result, except that:

- It runs on the Mac you are using, so the Mac is slow for a few minutes.
- It stops when less than 25% of the memory would be left available, not 15%.
- It measures the Mac with the apps you have open at the time. Closing some may change the result.
- It needs `node` and `git` on the Mac, and says which is missing or too old.
- It is refused while the Mac has jobs or open terminals, and names them. While it runs, no job or terminal starts on the
  Mac, by Auto or by hand, and the top of the console says so. Jobs on workers carry on, and Auto still starts jobs there.

![This Mac's details in the console: its two numbers, the suggestion from its 8 CPUs and 16 GB of memory with Use the suggested numbers, and a finished capacity test with its rounds, the note about the apps open at the time, and Use these numbers and Ignore](../../../assets/shots/mac-capacity.png)

If you quit Code Factory during the test, or it crashes, the test's processes end and its folder in
`~/.code-factory/capacity` is removed, at the latest when Code Factory starts again.

When a worker stops being ready later, its details name the step that needs you, with a button that opens the checklist
there. **Open the setup checklist** opens it at any other time.

A worker added [with the CLI](#from-the-cli) has no setup to finish: it takes jobs as soon as it is ready.

### Install the tools

The **Tools** step's **Install** button installs what the machine lacks: what Code Factory itself needs (tmux, git, gh, Node,
also when it is too old, and Claude Code), and [your repos' own tools](#tools-a-repo-needs) that it knows, such as Go and
`make`.

1. Click **Install**. It shows the exact commands, and nothing has run yet. Those that use sudo, and so run as root, are
   marked.
2. Click **Run these commands**. Code Factory checks the machine again, runs them there one after the other, and shows
   their output as it comes.
3. When they have ended, the machine is checked again, and the next step opens.

Node and Claude Code go under `~/.local` in your user's home on the worker, without root. Node is the version Code Factory
needs, for the machine's OS and CPU, from [nodejs.org](https://nodejs.org/en/download), and is checked against the checksums
published there: a download that doesn't match installs nothing. Claude Code comes through its own installer, from
claude.ai. Go goes under `~/.local` too, from [go.dev](https://go.dev/dl/), checked against the checksum published with it.
The machine needs a way out to those sites (Go's downloads come from dl.google.com). A tool that is already good enough isn't touched.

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

Docker is never among them unless you tick **Install Docker too**, which is [a choice of its own](#docker-on-a-worker).

A repo's tool that Code Factory doesn't know is listed under **Install by hand** too, with the repo that needs it. Only the console on this Mac can
install on a worker.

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

## What a worker needs

- **SSH turned on, with your key and no prompt.** You give Code Factory the machine's address and user, and it connects
  with your own SSH keys and agent. When the machine doesn't have your key yet, the console shows the command that puts
  it there. Code Factory connects with `BatchMode=yes`, so a key whose passphrase has to be typed in never connects:
  load it in your SSH agent (or the macOS Keychain) first. The address can be on your LAN, on Tailscale or a forwarded
  port. A machine that needs more of SSH, such as a jump host, is added by
  [an alias](#use-an-ssh-alias-instead) from your `~/.ssh/config`.
- **macOS or Linux, on amd64 (Intel) or arm64 (Apple silicon, Graviton, Ampere).**
- **tmux, git and gh**, which the console can [install](#install-the-tools), with gh signed in to GitHub: the console can [do that for you](#github-on-a-worker). A
  [cloud worker](#cloud-workers) needs no gh sign-in: its jobs and terminals reach GitHub through the Code Factory
  GitHub App.
- **Node 26.15.1 or later**, which the console can [install](#install-the-tools): `node --version` runs on the worker. A job's skills run their scripts (placing issues,
  requesting the Claude review, waiting for checks, merging) with it, and stop when it is missing or too old.
- **Each repo's own tools**, such as `go` or `make`, when the repo lists them under **Commands its jobs need on a
  worker** (see [Tools a repo needs](#tools-a-repo-needs)). The console can [install](#install-the-tools) Go and the
  common ones; the others are yours to install.
- **Claude Code**, which the console can [install](#install-the-tools) too, signed in for the account of each repo that [may run on workers](#which-jobs-run-on-a-worker):
  `claude auth status` reports a claude.ai sign-in. The accounts of other repos aren't needed. See
  [Accounts on a worker](#accounts-on-a-worker).

Code Factory looks for these on the worker's `PATH`, and in `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` and
Linuxbrew's folder, since an SSH session's `PATH` often leaves those out.

### GitHub on a worker

A job on a worker clones, pushes and opens its pull requests with the worker's own gh sign-in. When it is missing, or has
expired or been revoked, the worker's details in **Settings › Workers** say **gh isn't signed in to GitHub**, with a
**Sign in** button:

1. Click **Sign in**. Code Factory runs `gh auth login` on the worker over its SSH connection, and shows a one-time code
   with a **Copy** button. No browser opens on the worker.
2. Click **Open GitHub's sign-in page**, which opens in this Mac's browser, enter the code and approve GitHub CLI.
3. Code Factory sets git on the worker to use gh for GitHub over HTTPS, and checks the worker again.

![A worker's details in the console while it signs in to GitHub: what the sign-in gives the worker, the one-time code with Copy, the link to GitHub's sign-in page, and Cancel sign-in](../../../assets/shots/workers-github.png)

This gives the worker everything your GitHub account can reach. To give it less, [paste a
token](#sign-in-with-a-token) instead.

**Cancel sign-in** stops it, on the worker too. A worker has one sign-in under way at a time. One you don't finish ends by
itself after 14 minutes, just before GitHub's code expires, and one that fails says why, such as what ssh said of a worker
it can't reach. A worker with `GH_TOKEN` or `GITHUB_TOKEN` in its environment uses that token, and gh refuses to sign in
until you take it out.

Once it is signed in, the worker's details show the login: **GitHub: signed in as** your login. Only the console on this
Mac offers the sign-in or shows the login; a remote device does neither. A [cloud worker](#cloud-workers) needs no
sign-in, so it has no button.

#### Sign in with a token

A fine-grained personal access token lets the worker reach only the repos you choose. Make one in GitHub's
[**Fine-grained tokens**](https://github.com/settings/personal-access-tokens) settings:

- **Resource owner**: the account or organization that owns the repos. A token covers one owner, and an organization may
  have to approve it before it works.
- **Repository access**: **Only select repositories**, with the repos that may run on workers.
- **Repository permissions**:

  | Permission | Access | What a job does with it |
  | --- | --- | --- |
  | **Contents** | Read and write | Clones, pushes its branch, merges and deletes the branch |
  | **Pull requests** | Read and write | Opens, updates, comments on and merges its pull request |
  | **Issues** | Read and write | Reads the issues it builds, and comments |
  | **Actions** | Read and write | Reads a failed run's log, and runs it again |
  | **Commit statuses** | Read-only | Reads the pull request's checks |
  | **Workflows** | Read and write | Only for jobs that change files in `.github/workflows` |

  GitHub adds **Metadata** (Read-only) itself.

Then click **Use a token instead** beside **Sign in**, paste the token and click **Sign in with the token**. The token goes
to gh's standard input on the worker, which keeps it as its sign-in there. Code Factory never shows it again, writes it to
a log or keeps it on this Mac. A token GitHub refuses says so, and leaves the sign-in the worker had as it was.

![A worker's details in the console: a warning that the GitHub sign-in can't push to acme/api, with Sign in, and under Use a token instead the box to paste a token in](../../../assets/shots/workers-token.png)

:::caution[Fine-grained tokens and checks]
GitHub [doesn't let a fine-grained token use its Checks
API](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens#fine-grained-personal-access-tokens-limitations),
where GitHub Actions reports its results. A job may then be unable to read its pull request's checks, and so to merge. If
that happens, sign in with the code, or with a classic token, which needs the `repo` and `read:org` scopes, and `workflow`
for jobs that change workflows. Both reach every repo the account does, so use an account that reaches only the repos the
worker needs.
:::

#### Repos it can't push to

The [readiness check](#readiness) asks GitHub whether the worker's sign-in can push to each repo that may run on workers.
One it can't push to is a **warning** that names the repo, such as **The GitHub sign-in can't push to acme/api: none of its
jobs run here**, with the same **Sign in** button. It holds back that repo's jobs on that worker, and nothing else: the
worker takes the other repos' jobs, and terminals still open there.

When GitHub doesn't answer, or doesn't say, nothing is held back. GitHub also doesn't say what a fine-grained token itself
may do in a repo, only what its owner may. So a token with **Contents** set to **Read-only**, or one that leaves out a
public repo you can push to, isn't noticed: a job finds out when it pushes. Cloud workers aren't checked, as their jobs use
the Code Factory GitHub App.

### Accounts on a worker

A repo's **Start on** picks its account, and each account is a Claude Code config folder. A job on a worker runs on
that account's config folder **on the worker**: the same folder under the worker's home as under this Mac's, so an
account at `~/.claude-work` on this Mac is `~/.claude-work` on the worker, and the default account is `~/.claude`. A
folder outside your home is the same full path there.

A worker needs only the accounts of the repos that [may run on workers](#which-jobs-run-on-a-worker). An account that is signed out there, or
whose first-run setup isn't finished, holds back only its own repos' jobs: the worker takes the others, and the account's
[problem](#problems-and-warnings) names the repos it holds back. With no usable account among those it needs, the worker is
[Not ready](#readiness). With no repo allowed on workers it needs no account, and its details say that no repo may run
there. Moving a repo to another account, or allowing it on workers, changes what each worker needs at once, with no
restart. An account that hasn't been looked at there yet says **not checked yet**: a worker that is awake is checked
within seconds, and an asleep Fly Sprite isn't woken for it, but at the next job's start or **Check again**.

Nothing is copied: each folder is signed in on the worker on its own. The simplest way is the **Sign in** button
beside a signed-out account in **Settings › Workers** (below). To do it by hand instead, sign in the default account
with `claude auth login` over `ssh -t`, and a named one with its folder set. Code Factory searches the extra folders
above itself, but a command you run over ssh doesn't, so give claude's full path: an SSH session's `PATH` often leaves
out `~/.local/bin`, where claude's installer puts it. These commands name an alias from your `~/.ssh/config`; for a worker
added [by its address](#add-a-worker), start them with `ssh -F ~/.config/code-factory/ssh_config`, as those the console
shows do.

```sh
ssh -t mini '~/.local/bin/claude auth login'                                  # the default account, ~/.claude
ssh -t mini 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login' # the work account
```

Then finish Claude Code's first-run setup (the theme, then the login method) for each account: click **First run** in the
worker's details once it is added (below), or run `claude` once in a terminal yourself, finish the setup, and type
`/exit`. `claude auth login` signs a folder in but leaves that setup undone, and until it is done every Claude
Code session in the folder opens on the welcome screen, so a job's prompt never runs. The readiness check reads each
signed-in account's `.claude.json` (`~/.claude.json` for the default account, `.claude.json` in a named account's
folder) and reports that **Claude's first-run setup isn't finished** until it is done. Code Factory only reads that
file: it never finishes the setup for you.

```sh
ssh -t mini '~/.local/bin/claude'                                  # the default account
ssh -t mini 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude' # the work account
```

Sign each folder in to the **same login** as on this Mac. A job's usage counts toward the login it runs as, so an
account signed in as another login on the worker would spend that login's usage, not the one its [usage
cap](/docs/concepts/accounts-and-usage/) watches. The readiness check compares each account's login on the worker (its
email and organization, from `claude auth status --json`) with this Mac's, and shows a **warning** when they differ,
with only the part that does: **work: signed in to Acme, the Mac uses Globex** when the email is the same. Until they
match, Code Factory leaves that account's usage on the worker out of its usage figures, and Auto starts none of that
account's jobs on the worker. The worker still takes jobs of repos on its other accounts, and **Start** by hand can
still pick it.

Open a worker in **Settings › Workers** to see each account it needs, as its last check found it. An account that is
fine takes one line, with the login it is signed in as. One that isn't is among the worker's
[problems](#problems-and-warnings): signed out, or signed in as another login than on this Mac, it has a **Sign in**
button, so you can sign it in as the same login. **Show command** beside it shows the account's folder on the worker and
the command that does the same by hand, with claude's path on the worker as the check found it, and a **Copy** button. An
account whose first-run setup isn't finished has a **First run** button, with the command that opens claude there behind
its **Show command**.

**Sign in** runs `claude auth login` on the worker, over its SSH connection, for that account's folder there (made if it
is missing), the same way **Sign in** works for an account on this Mac: a link to the claude.ai sign-in page opens in a
new tab, and once you have signed in there, claude.ai shows a code. Paste it in the **Code** box and click **Send
code**. **Cancel sign-in** stops it, on the worker too. Once it is signed in, the worker is checked again at once, and
it shows what it still lacks: after a first sign-in, that is the account's first-run setup, which **First run**
finishes. If SSH can't reach the worker, the sign-in fails with what ssh said. A sign-in on a worker
is separate from one on this Mac, and from one on another worker, even for the same folder. A worker whose Keychain is
locked (below) shows no **Sign in**: unlock it first. A remote device shows **Sign in** only when the live terminal is
allowed for other devices (see [remote access](/docs/remote-access/#what-a-remote-device-can-and-cant-do)); otherwise
the problem says to sign in on this Mac. It is never shown a login or a command.

**First run** opens a terminal in the account's row, running `claude` on the worker with that account's folder. Go through
the setup there: Code Factory reads every few seconds whether claude has written that it is finished, and once it has, the
terminal closes by itself and the worker is checked again. The terminal belongs to no repo: it isn't in the **Windows**
list, and doesn't keep the worker from being removed. **Close terminal**, or closing Settings, ends claude on the worker,
as does Code Factory quitting, and so does a lost connection, within about a minute. The empty folder it ran in goes with
it. You can open it again: the setup then starts from the beginning. Only this Mac's console has **First run**: a remote
device sees what is unfinished, and that you finish it from here.

![The first-run setup in the console: a terminal in the ci account's row, showing Claude Code's theme picker on the worker, with Close terminal under it](../../../assets/shots/workers-first-run.png)

## What a worker holds

A worker holds two sign-ins: each account's **Claude sign-in** (its config folder there) and a **GitHub sign-in**
(gh's). A job's session runs with both, and so does anyone who gets into the worker. Keep what they can reach to what
the jobs need:

- **Scope the GitHub sign-in to the repos that may run on workers.** The console's
  [**Sign in**](#github-on-a-worker) gives the worker everything the GitHub account you approve it with can reach. For
  less, approve it as an account that reaches only those repos, or [paste a fine-grained
  token](#sign-in-with-a-token) that does.
- **Keep agent forwarding off for the alias.** Leave `ForwardAgent` out of its `Host` in `~/.ssh/config` (it is off
  unless set). A forwarded agent lets the worker use your SSH keys while you're connected. Code Factory's own
  connections to a worker never forward anything, whatever the alias says: each turns off agent and X11 forwarding
  and clears the alias's port forwardings on its own command line. A plain `ssh <alias>` of your own still follows the
  alias.
- **Check the host key you confirm.** Adding a machine [by its address](#add-a-worker) shows its host key's fingerprint
  before anything is sent to it, and from then on Code Factory connects only to a machine with that key.
- **For an alias, `StrictHostKeyChecking accept-new` trusts the first host key it shows.** Code Factory connects with
  `BatchMode=yes`, so it can't answer the prompt to accept a new host key. With `accept-new`, the first connection
  takes whatever key the host shows and later ones refuse a different key; without it, connect once by hand in a
  terminal and check the key before you add the worker.

A worker with a [wall display](/docs/remote-access/#on-a-worker-from-settings) set up from Settings also holds the **display
token**, which its sessions can read. It shows the titles of all your repos' work, and can't change anything.

## Set up a worker by hand

The [setup checklist](#the-setup-checklist) takes you through this in the console. Here is all of it, from a fresh machine
to one Code Factory can use, in order, with the commands to do each step yourself. The examples call the worker `mini`, reached as the user
`me` at `mini.local`; use your own names.

### 1. Turn on SSH on the worker

- **macOS**: System Settings › General › Sharing, then turn on **Remote Login**.
- **Linux**: install and start the OpenSSH server. On Debian and Ubuntu:

  ```sh
  sudo apt install openssh-server
  sudo systemctl enable --now ssh
  ```

  Other distros name the package and the service a little differently (often `sshd`).

### 2. Add it in the console

[Add the worker](#add-a-worker) by its address and user. If it doesn't have your SSH key yet, the console shows the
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
[Tools a repo needs](#tools-a-repo-needs)).

Then install Claude Code with its installer, which puts `claude` in `~/.local/bin`:

```sh
curl -fsSL https://claude.ai/install.sh | bash
```

Code Factory finds the tools in the folders [What a worker needs](#what-a-worker-needs) lists, so an SSH session whose
`PATH` leaves them out is fine.

### 4. Sign in on the worker

The checklist's **GitHub** step has a **Sign in** button for [GitHub](#github-on-a-worker), and its **Claude accounts**
step one for each [account](#accounts-on-a-worker) the worker needs, then a **First run** button for Claude Code's
first-run setup.

To sign in by hand instead, sign gh in, then Claude Code for the account of each repo that may run on workers: the default
account, and each named one with its config folder set, the same folder as on this Mac (see
[Accounts on a worker](#accounts-on-a-worker)). For gh, choose GitHub.com, HTTPS and to authenticate Git with your GitHub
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
[Keychain locked](#keychain-locked-macos-workers).

### 5. Check it and finish

Open the worker in **Settings › Workers** and click **Check again**, or run `code-factory workers test mini` on this
Mac. It is ready when nothing is left that [stops its jobs](#problems-and-warnings). Then click **Finish**.

## The list of machines

**Settings › Workers** lists this Mac first, as **The Mac**, then your workers, a line each: the machine's name, its
state, its OS and CPU, and its jobs beside its sessions at once, such as **1 job, 5 at once**. A
[cloud worker's](#cloud-workers) line adds its usage this month. A machine with [problems](#problems-and-warnings) says so
on its line: **2 problems stop its jobs**, or **1 warning** for one that doesn't stop them. The state is one of:

- **Ready**: it can take jobs.
- **Needs you**: it takes no jobs until you do something. Open it to see what. It is
  [Not ready](#readiness), or a cloud worker that couldn't be made or [takes no jobs](#billing-usage-and-the-spend-cap).
- **Setting up**: a worker whose [setup](#the-setup-checklist) isn't finished, with the step that needs you on its line, or
  **Ready to finish**. It takes no jobs. Also a cloud worker being made or checked for the first time.
- **Unreachable**: SSH doesn't connect (see [When a worker can't be reached](#when-a-worker-cant-be-reached)).
- **Asleep**: a [Fly Sprite](#fly-sprites) with no jobs.
- **Not checked yet**: its first check since Code Factory started hasn't finished.

![The console's Workers settings: the Mac, a ready Mac mini open with its account, its job and its two numbers, a Linux box that needs you, and an asleep Fly Sprite](../../../assets/shots/workers-settings.png)

Click a line to open the machine's details, and again to close them; one machine is open at a time. A worker being set up
shows its [checklist](#the-setup-checklist). Any other worker's details start with [what needs you](#problems-and-warnings), then show its GitHub login, its accounts and its jobs, then:

- **Sessions at once** and **Implementers at once**, with one **Save**, which shows once you change either. **Sessions
  at once** is how many jobs hold a slot on the machine, across every repo. **Implementers at once** is how many
  implementer subagents a job on that machine runs together, 1 to 10. A new worker starts with the numbers [suggested](#the-suggested-numbers) for its machine. The **?** beside each says what it means.
- **Wall display**, on a Linux worker of your own, shows what Code Factory is doing on the worker's screen: see [On a worker,
  from Settings](/docs/remote-access/#on-a-worker-from-settings).
- **Check again** runs the readiness check now.
- **Remove**, apart from the rest, takes the worker out. It is refused while the worker still has jobs or open
  terminals, naming them: stop or finish the jobs and close the terminals first. A terminal you closed while the worker
  couldn't be reached doesn't hold it: it is forgotten with the worker, and its window there is left as it is. For a worker
  with a wall display it offers to remove the display first, which it can't do later; **Remove only the worker** leaves the
  display there, and works when the worker can't be reached.

This Mac's details have its jobs and the same two numbers. Leave its **Sessions at once** empty for no cap, which is
the default if you didn't take the [suggested numbers](#the-suggested-numbers); its **Implementers at once** is then 5. Its
details also show the numbers suggested for it, and [Test capacity](#test-this-mac). A repo's own sessions at once still caps its jobs across every machine.

### A suggestion after real jobs

Once 3 jobs have run on a worker at its current numbers and ended, its details may suggest a change, such as *Memory peaked at 55%:
try 3 implementers*:

- **One more** implementer at once, when the most memory in use while jobs ran there stayed under 60% of the worker's.
- **One fewer**, when it went over 90%, or when the worker was [memory-paused](#memory-pause-on-each-machine) while jobs
  ran.

**Use 3 implementers** saves the number, and **Dismiss** hides that suggestion until you change either of the worker's
numbers; the opposite one still shows if later jobs call for it. Nothing changes until you click, and it never suggests fewer than 1 or more than 10. Only this Mac's console shows it.

Code Factory reads the memory in the same pass that checks each worker's memory pressure, so it opens no connection of its own
and never wakes an asleep Fly Sprite. Changing either number, in the console or with the CLI, starts the count again:
a job that started before the change doesn't count, nor does the memory in use while it works. What it has counted
survives a restart, and goes when you remove the worker. This Mac and [cloud workers](#cloud-workers) get no suggestion from their jobs.

### Problems and warnings

A worker's details start with what needs you, each problem once, in a short sentence, with the button that fixes it where
there is one:

- Under **Takes no jobs until this is fixed**: what keeps every job off the worker, such as **tmux isn't installed**, or
  its accounts when none of them is usable. The worker's state is **Needs you**, and above it is the step of the
  [setup checklist](#the-setup-checklist) that needs you, with a button that opens it.
- Marked **Warning**: what doesn't, such as **work: not signed in, which holds back acme/api**, an account signed in as
  another login than on this Mac, a repo the GitHub sign-in [can't push to](#repos-it-cant-push-to), or a repo's tool that
  isn't there. The worker stays **Ready** and takes other jobs.

gh's sign-in and an account's have a **Sign in** button, and an account's unfinished first-run setup has **First run**.

![A worker's details in the console: under Takes no jobs until this is fixed, tmux isn't installed; then as warnings, the work account not signed in, with the repos it holds back, Sign in and Show command, the ci account's unfinished first-run setup with First run and its command shown, and that the client account is signed in to another organization than on the Mac, and the default account's one line](../../../assets/shots/workers-problems.png)

[Readiness](#readiness) lists what is checked. After a fix made on the worker itself, click **Check again**.

### From the CLI

```sh
code-factory workers add mini            # an alias in ~/.ssh/config; both numbers suggested from its memory and CPUs
code-factory workers add box -sessions 2 # implementers at once then fit 2 sessions there
code-factory workers list                # each worker, checked now
code-factory workers test mini
code-factory workers set mini -sessions 6
code-factory workers set mini -implementers 3 # implementer subagents a job there runs together
code-factory workers remove box
code-factory workers machine -sessions 4 # this Mac's own cap; 0 for none
code-factory workers machine -implementers 8
```

A running Code Factory takes the CLI's changes in within seconds. A [cloud worker](#cloud-workers) is removed in
Settings, not with `workers remove`, which refuses one: Settings deletes it at Code Factory Cloud too.

## Cloud workers

:::note[Not available yet]
Code Factory Cloud isn't open yet, so there is no account to sign in to and no cloud worker to add. Until it opens, the
console doesn't show either. This section describes how cloud workers work once it is.
:::

A **cloud worker** is a worker that Code Factory Cloud runs for you: a Fly Sprite in Code Factory Cloud's own Fly
organization, ready for jobs. There is no machine to set up, no Fly account, no SSH key to approve, no
`~/.ssh/config` entry and no gh sign-in on it. Once it is added, it is a worker like any other: it takes jobs of the
repos whose **Where jobs run** allows workers, has its own sessions at once and implementers at once, shows as `@ <name>`
in job titles, and opens terminals. Everything else on this page applies to it, except where this section says
otherwise.

Cloud workers come with a [Code Factory Cloud](/docs/remote-access/) account that includes them. Without one, nothing
changes: Code Factory never contacts Code Factory Cloud, and your own workers work as they always have.

### Add a cloud worker

Sign this Mac in to Code Factory Cloud first, in **Settings › Cloud** (see [Signing in to Code Factory
Cloud](/docs/remote-access/#signing-in-to-code-factory-cloud)). The tab then says whether your
account includes cloud workers, and how many you may have at once.

Then, in **Settings › Workers** on this Mac:

1. Click **Add a machine** and, under the form for your own machines, type a **Name**: lowercase letters, digits and hyphens, such as `forge`. The name is
   its alias in the console, the taskbar and job titles.
2. Click **Add cloud worker**. It opens in the list as **Setting up**, with **Creating** in its details while Code
   Factory Cloud makes it, then **Checking** while the usual [readiness check](#readiness) runs, then its readiness.
   Until it is made, nothing connects to it: **Check again** is refused. If Code Factory restarts meanwhile, it carries on waiting for it.
   Its [setup checklist](#the-setup-checklist) is the same as any worker's, without **GitHub**, as it needs no gh sign-in.
3. Sign the account of each repo that may run on workers in on it, with the **Sign in** button in its details, as on any worker (see
   [Accounts on a worker](#accounts-on-a-worker)). Jobs on a cloud worker run on your own Claude subscriptions, so sign
   each one in as the same login as on this Mac. Then finish each account's first-run setup, as the readiness check
   asks, with its **First run** button. The command behind its **Show command** does the same in a terminal on this Mac
   (it names Code Factory's own SSH config with `-F`, since the cloud worker isn't in your `~/.ssh/config`).
4. Install the [Code Factory GitHub App](#the-code-factory-github-app) on the repos that may run there.
5. Click **Finish**. Until then it takes no jobs.

![Cloud workers in the console's Workers settings: forge ready and running a job, with its usage this month, anvil being set up, and Add a machine open with Add cloud worker in it](../../../assets/shots/workers-cloud.png)

A cloud worker comes with Node and the tools every job needs. A repo's own tools are checked on it as on any worker (see
[Tools a repo needs](#tools-a-repo-needs)).

Adding one is refused, with the reason, when the account doesn't include cloud workers or already has as many as it
may. **Remove** deletes the cloud worker and its disk at Code Factory Cloud, and is refused while it has jobs or
terminals, as for any worker. A cloud worker is removed in Settings, not with `code-factory workers remove`. Only the
console on this Mac can add or remove one: a remote device sees cloud workers and whether they take jobs, but can't
add, remove or change them, and doesn't see their usage.

### Billing, usage and the spend cap

A cloud worker is billed by use to your Code Factory Cloud account: what it uses while it runs, not a fixed price per
worker. It sleeps when it has no jobs, so an idle cloud worker costs little, and [stays awake while it has
jobs](#a-sprite-stays-awake-while-it-has-jobs), even with this Mac asleep, so jobs run overnight. Its keep-awake token
comes from Code Factory Cloud, limited to that one worker, so you need no `fly` login on this Mac.

This is separate from Claude usage: a job on a cloud worker runs on your own Claude account, which counts its usage
toward that account's limits and its [usage cap](/docs/concepts/accounts-and-usage/#usage-and-the-usage-cap) as it does on
this Mac.

Each cloud worker's line in **Settings › Workers** shows its usage this month, such as **$18.40 this month**. **Settings
› Cloud** shows the total against your **spend cap**, the monthly
limit on cloud worker charges (**Cloud workers used $23.15 of your $50.00 spend cap this month.**), with a link to
**Your account**, where you change the cap, your plan, or cancel. Both are read from your account while Settings is
open, and again before each job starts on a cloud worker.

![The console's Cloud settings: what is paid, and an account that includes up to 3 cloud workers, their usage this month against a $50 spend cap, and the repos the Code Factory GitHub App is installed on](../../../assets/shots/cloud-settings.png)

Once the spend cap is reached, no new job starts on a cloud worker, by Auto or by **Start**, and each cloud
worker shows **Needs you**, with **Takes no jobs** and the reason in its details; jobs already running there finish. Cloud workers take no jobs either
while this Mac is signed out of Code Factory Cloud or the account doesn't include them, and their details say which.
Jobs go to your other workers and, unless their repo is on **Workers only**, this Mac meanwhile, which none of this affects. Signing out leaves the cloud workers
in your account, and signing back in brings them back; they are deleted only by **Remove** or by closing the account.

### The Code Factory GitHub App

Jobs and terminals on a cloud worker reach GitHub only through the **Code Factory GitHub App**, acting as you; a
cloud worker holds no gh sign-in of its own. So a repo's jobs run, and its **Shell**, **Claude**, **Start triage** and **Review**
terminals open, on cloud workers only once the App is installed on that repo: without it, a terminal there is refused,
saying so. Once
your account includes cloud workers, **Settings › Cloud** says where it is installed, with a link to install it
(**Install the Code Factory GitHub App**) or to change its repos (**Change its repos**) on GitHub.

**Install it on as few repos as you can: only the repos whose jobs should run on cloud workers.** A job's access
reaches every repo the App is installed on, not only the job's own repo, so a repo you add widens what every job on a
cloud worker can reach.

Each job there gets GitHub access of its own when it starts, for as long as it runs, even with this Mac asleep: gh and
git in the job use short-lived tokens the worker gets for it, so its pushes, pull requests, comments, review requests
and merges are yours, marked as made through Code Factory, and the Claude review and your repos' rules treat them as
yours. The access ends when the job ends, and nothing that can reach GitHub is left on the worker. If it can't be
renewed (the App uninstalled, or its access lapsed), gh in the job fails and says why. To cut cloud workers off from
GitHub without Code Factory, uninstall the App, or remove a repo from it, in your GitHub settings.

A terminal on a cloud worker gets GitHub access of its own the same way, when it opens: its clone or worktree, and gh
and git in it, use it, and it ends when the terminal is closed.

A repo whose **Where jobs run** allows workers, but without the App, keeps its jobs off cloud workers: they still run on
your own workers and, unless it is set to **Workers only**, on this Mac. Its settings say so beside **Where jobs run**,
with an **Install the Code Factory GitHub App on it** link. Your own workers keep using their own gh sign-in and need no App.

### Cloud workers and your own machines

| | A cloud worker | A worker of your own |
| --- | --- | --- |
| **Setting up** | A name and a click, then each account's sign-in | A machine, its address and your SSH key, and its tools ([Set up a worker by hand](#set-up-a-worker-by-hand)) |
| **Cost** | Billed by use to Code Factory Cloud, up to your spend cap | Your own machine, or what your host charges |
| **GitHub** | The Code Factory GitHub App, per job or terminal, ending with it | gh's own sign-in on the worker, for as long as it lasts |
| **Repos it can reach** | Only those the App is installed on | Whatever its gh sign-in reaches |
| **Claude accounts** | Your own, signed in on it | Your own, signed in on it |
| **Asleep when idle** | Yes, and awake while it has jobs | A Fly Sprite of your own, with `fly` signed in on this Mac; other machines are always on |
| **Needs** | A Code Factory Cloud account that includes cloud workers | Nothing beyond the machine |

Choose a cloud worker for more parallel jobs, or jobs that run while this Mac is closed, without a machine to keep.
Choose your own when you already have spare compute, need tools or access a cloud worker doesn't have, or would rather
not pay for compute by use. Both kinds sit side by side, and Auto spreads jobs over them and this Mac alike (see
[Where Auto puts a job](#where-auto-puts-a-job)).

### How Code Factory reaches a cloud worker

Over SSH, like any other worker, with a key of its own (`cloud_worker_key` in Code Factory's folder, made once,
owner-only; only its public half is sent to Code Factory Cloud) and a `Host` entry in its own ssh config file
(`ssh_config` in its folder), which includes your `~/.ssh/config`. Your `~/.ssh/config` is never written, and your own
aliases keep working.

When Code Factory Cloud names a new cloud worker's SSH host keys, Code Factory keeps them in a file of that worker's
own and connects only to a host that has one of them, from the first connection on; any other is refused. When it
names none, the first connection takes the key the host shows, and later ones refuse a different one.

Signed out of Code Factory Cloud, a cloud worker gets no keep-awake token and shows the
keep-awake note; after a refused hold, the next job's start gets a new token from Code Factory Cloud.

## Which jobs run on a worker

**Where jobs run**, in a repo's settings (the gear by its name), says where Auto starts the repo's jobs:

- **The Mac only**, the default: its jobs always run on this Mac.
- **Workers first, then the Mac**: Auto puts each job on a worker that can take it, and on this Mac when none can.
- **Workers only**: Auto starts its jobs on workers and never on this Mac. When no worker can take one, it
  [waits in the queue](#when-jobs-wait-for-a-worker).

The setting shows once you have a worker. If you remove the last one, a repo set to use workers keeps its choice and
still shows the setting. It replaces the **May run on workers** box: a repo that had the box on is set to **Workers
first, then the Mac**, and one that had it off to **The Mac only**, so its jobs run where they did.

### Tools a repo needs

A repo whose jobs need more than every worker has (its build and test commands, such as `go` and `make`) lists them
in its settings, under **Commands its jobs need on a worker**: command names, separated by spaces or commas.
Code Factory sends the repo's jobs only to workers that have all of them. Each worker is checked for them as for its other tools. A worker that lacks
one runs none of that repo's jobs, and says so: the worker's details in **Settings › Workers** warn that the repo needs
the tool there, and the repo's **Machine** menu says which tool that worker lacks. The worker still takes other repos'
jobs. Leave the list empty, the default, when the jobs need nothing else: it then asks for nothing more.

Saving the list installs nothing. The **Tools** step of a worker's [setup checklist](#the-setup-checklist) does, when you
click **Install**, for the repos that [may run on workers](#which-jobs-run-on-a-worker):

- **`go`** is installed at the version in the repo's `go.mod` (its `toolchain` line, when that is newer), as this Mac's
  checkout of the repo has it. When repos ask for different versions, the highest is installed, and when none can be read,
  a recent one. The step says which, and why. A Go that is already new enough isn't touched. An older one is a warning that
  keeps no job off the worker, and **Install** puts the newer one in `~/.local`, which jobs find first.
- **Common commands** come from the machine's package manager: `cmake`, `curl`, `g++`, `gcc`, `git-lfs`, `jq`, `make`, `ninja`,
  `pip3`, `pkg-config`, `psql`, `python3`, `rg`, `rsync`, `shellcheck`, `sqlite3`, `tree`, `unzip`, `wget`, `xz`, `zip` and
  `zstd`. On a Mac, `make`, `gcc` and `g++` come with Apple's command line tools (`xcode-select --install`), and `psql`,
  `sqlite3`, `unzip` and `zip` aren't installed for you either.
- **`docker`** is there only while its daemon answers, and is installed only if you choose it: see
  [Docker on a worker](#docker-on-a-worker).
- **Any other command** is listed under **Install by hand**, with the repo that needs it: Code Factory doesn't guess where
  it comes from. Install it on the worker, then click **Check again**.

![A repo's settings with workers: Where jobs run on Workers first, then the Mac, and Commands its jobs need on a worker set to go and make, under it the hint that jobs go only to workers that have them, and that the setup checklist installs the ones it knows](../../../assets/shots/repo-settings.png)

### Docker on a worker

A repo whose build or tests use Docker lists `docker` among those commands. A worker then counts as having it only when
`docker version` works there over SSH, for the user Code Factory connects as: a `docker` whose daemon is stopped, refuses
that user or doesn't answer within 10 seconds isn't enough, and the warning says which it is. As with any other command, only
the jobs of repos that list it are held back. When no repo that [may run on workers](#which-jobs-run-on-a-worker) lists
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

It is yours to install by hand where sudo needs a password, on another distro, when you sign in to the machine as root (which
rootless mode refuses), and on a [cloud worker](#cloud-workers).

On Linux, Docker's packages also bring the usual daemon. Code Factory turns it off before they go in, by masking `docker.service`,
`docker.socket` and `containerd.service`, so it never runs, even when the install is canceled halfway. If you want that daemon
on the machine later, first run `sudo systemctl unmask docker.service docker.socket containerd.service` there.

A Docker that is already on the machine, or part of one such as `containerd`, is never replaced or changed. When its daemon can't be used,
the step shows the command that should fix it, such as `brew services restart colima`, or a link to the guide. Run it on the worker, then click
**Check again**.

In rootless mode, limits on a container's memory and CPU need cgroup v2 and systemd, and memory limits need the kernel's memory cgroup,
which some systems, such as Raspberry Pi OS, leave off. Builds and containers without limits work all the same.

### Slots on each machine

A job holds a slot on its repo and a slot on its machine, for as long as the
[slot rule](/docs/concepts/jobs/) says:

- **A repo's sessions at once** caps its jobs across every machine: a repo set to 3, with 2 jobs on a worker and 1 on
  this Mac, starts nothing more.
- **A worker's sessions at once** caps the jobs on it across every repo.
- **The Mac's sessions at once** does the same for this Mac, when you set it. It is no cap by default.
- **Implementers at once**, on each machine, isn't a slot: it caps how many implementer subagents one job on that
  machine runs together. The job is told its machine's value when it starts.

### Where Auto puts a job

For a repo whose [Where jobs run](#which-jobs-run-on-a-worker) allows workers, Auto fills the workers first. It puts each job on a worker that is **ready**
(its last readiness check passed) and has a free slot of its own, choosing the one with the most free slots, and by
alias when two have as many. With **Workers first, then the Mac**, it uses this Mac only when no worker can take the job:
every worker is full, not ready, unreachable, not checked yet, memory-paused, lacks one of the repo's
[tools](#tools-a-repo-needs), or its sign-in for the repo's [account](#accounts-on-a-worker) isn't ready. With **Workers
only**, it never uses this Mac. When no machine can take a job, Auto starts nothing more in that repo
until a slot frees, and the log says why for each machine.

### When jobs wait for a worker

While a **Workers only** repo has jobs to start and no worker can take one, its card says so, with why for each worker,
such as `Waiting for a worker: box's 1 session at once is in use; mini is unreachable`. The jobs stay in the queue, and
Auto starts them by itself once a worker can take them. Other repos carry on meanwhile.

With no workers at all, the card says that nothing can start: add a worker, or change **Where jobs run**. The repo doesn't
go back to this Mac by itself. You can still start a job on this Mac by hand (see [Start by hand](#start-by-hand)).

### Memory pause on each machine

Each machine has its own [memory pause](/docs/concepts/jobs/#why-isnt-anything-starting). On every pass Code Factory reads
the memory pressure of this Mac and of each ready worker, over its connection. A machine whose pressure is critical
takes no new Auto jobs; its running jobs carry on, and the other machines go on taking jobs. Only when every machine
is at critical pressure does Auto pause as a whole. The header then names the machines it places nothing new on, such
as `Auto places nothing new on box: its memory pressure is critical. Jobs go to the other machines; running jobs carry
on.` **Start** by hand still works on any machine.

How a worker's pressure is read:

- **macOS**: the same measure as this Mac's (`kern.memorystatus_vm_pressure_level`).
- **Linux**: the kernel's pressure stall information. In a container with a memory limit, it reads the container's
  own memory and pressure (its cgroup's `memory.max` and `memory.pressure`), not the whole host's. Pressure is
  **critical** when every task was stalled on memory for 10% or more of the last 10 seconds (`full avg10`), or when
  less than 5% of the memory is available. It is **warn** when some task was stalled for 10% or more (`some avg10`),
  or when less than 10% is available. Warn doesn't pause. On a VM with a memory balloon (a Fly Sprite, say), the
  memory the balloon holds counts as available, both in the header's figure and for pressure: the VM takes it back
  when it needs it, so an idle VM doesn't read as full.

A worker whose pressure can't be read isn't paused, and the log says so once.

![The console with two workers: the header's Machines chip, red and naming box, opened to each machine's CPU and memory, box in red at critical pressure; the header says Auto places nothing new on box, and each job's window names the machine it runs on](../../../assets/shots/workers-memory-pause.png)

### Start by hand

With workers, a repo's card has a **Machine** menu beside **Start**: **The Mac** and each worker. It starts on
the machine Auto would pick, until you pick another. The menu is only for **Start** by hand and terminals: Auto doesn't
follow it, but the repo's [Where jobs run](#which-jobs-run-on-a-worker). For a **Workers only** repo it shows a worker even
when Auto can use none, or **No worker: terminals open on the Mac** when there are none; pick **The Mac** to start a job there all the same. A machine that can't take a job now says why: its sessions at
once are in use, it is still [being set up](#the-setup-checklist), it is unreachable or not ready, the repo's account isn't ready there, the GitHub sign-in there can't push to
the repo, or the repo may not run on workers (it names the repo's **Where
jobs run** setting, **The Mac only** by default). A worker that is unreachable or being set up is greyed out, and so is every worker
of a repo that may not run on workers: no terminal opens on any of them. You can still pick any other, as terminals open there, but **Start**
waits until the machine picked can take the job. **Start** then starts the job on the machine picked. A start by hand
isn't held to the repo's sessions at once, but it is held to the machine's.

The **?** icon beside the **Machine** menu says, when you hover, focus or tap it, that **Start on** (shown with more
than one account) picks the account and **Machine** picks where a job you start runs, and where
**Shell**, **Claude**, **Start triage**, **Review** and **Review & fix** open, and that Auto follows **Where jobs run**
instead. The job uses that account's own sign-in on that machine (see [Accounts on a worker](#accounts-on-a-worker)).

A worker that went down or stopped being ready since its last check refuses the start: no job fails for it, nothing
is claimed, and the item stays in the queue. Auto then places the item on another machine that the repo's **Where jobs
run** allows, and tries that worker
again at its next pass.

![A repo's card on a Mac with two workers: its Machine menu on mini, Auto's pick, above the queue; a job already runs on mini and another on this Mac](../../../assets/shots/workers-placement.png)

Blank, triage and review terminals open on the machine the **Machine** menu shows too, and hold no slot there (see
[Blank terminals on a worker](/docs/concepts/jobs/#blank-terminals-on-a-worker)).

## Jobs on a worker

With workers, the console's header shows one **Machines** chip in place of each machine's figures: this Mac's CPU
and memory, then how many workers there are, such as `CPU 22%  15 GB / 32 GB  · 2 workers`. The chip turns amber
when any machine is at warn and red when any is at critical, and names that machine, such as `box: critical`. Click it for a
list of every machine's figures, this Mac first, then each worker by name, each coloured by its own level; a worker
whose figures can't be read is listed and says so. Escape or a click outside closes it (see
[Resource use](/docs/concepts/jobs/#resource-use)). A job's row shows its share of the machine it runs on.

On a phone, or any screen 900 pixels wide or less, the figures condense to a small chip of this Mac's CPU and memory in
use as percents, then `+` and the number of workers, such as `22% · 46% · +2` (without workers, just `22% · 46%`). It
turns amber or red as the Machines chip does; a screen reader hears what the numbers are and which worker is the worst.
Tap it for the same list of every machine's full figures, and tap outside to close it.

When a job starts on a worker, Code Factory first runs the readiness check for the job's account; a worker where that
account or the machine isn't ready, or that can't be reached, refuses the job's start and says what is missing, naming the
account. Then, over the worker's SSH connection:

- **The repo's clone.** The first job of a repo on a worker clones it with the worker's `gh` into
  `~/code-factory/<owner>/<repo>` there; later jobs fetch it. The job's worktree and branch are made in that clone,
  from the repo's default branch, at `.claude/worktrees/<job>` as on this Mac. A first clone that fails fails the
  job, with the end of what `gh` and `git` said as its reason.
- **Code Factory's own files.** Its binary, built for the worker's OS and CPU at this Mac's version, and its plugin go
  to `~/.code-factory` on the worker, each copied once per version. A job's start installs nothing.
- **Your `mattpocock-skills`.** Every Claude session on a worker (a job, or a blank, triage or review terminal) also gets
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
- **Your CLAUDE.md.** A job on a named account gets the worker's own `~/.claude/CLAUDE.md` and `~/.claude/rules`
  only when the account's **… on workers** switch is on (see
  [Your CLAUDE.md on a named account](/docs/concepts/accounts-and-usage/#your-claudemd-on-a-named-account)). Those files
  are the worker's, read there as the job starts: this Mac's aren't copied. On a host that comes from an image, such
  as a Fly Sprite, `~/.claude/CLAUDE.md` is the image's (on a Sprite, Fly's guidance on its own tools), so leave the
  switch off unless you want that in every job.
- **Usage.** The job's status line saves the account's usage under `~/.code-factory/usage` on the worker, and Code
  Factory reads it every few seconds while the worker has jobs running, so a job on a worker counts toward its
  account's [usage cap](/docs/concepts/accounts-and-usage/) as a job on this Mac does. Usage is the account's, not the
  machine's: the newest reading, from this Mac or any worker, is what the cap goes by. A reading from
  a worker whose clock is more than a minute ahead of this Mac's is left out, and the log says so.
- **Hooks.** A job's hooks don't call back to this Mac: each appends its event to a file for the job under
  `~/.code-factory/spool` on the worker, and Code Factory reads that file over SSH every second or so. It needs no
  port forwarding (`ssh -R`) and no open port on either machine, so hosts that refuse forwarding work too.

The job's row in the console says **on** and the worker's alias (see
[Jobs on a worker](/docs/concepts/jobs/#jobs-on-a-worker)). Its window streams the worker's session, and you type into it
as into any other. To watch it from a terminal instead: `ssh -t <alias> tmux -L code-factory attach`.
For a worker added by its address, whose name is only in Code Factory's own SSH config, that is
`ssh -F ~/.config/code-factory/ssh_config -t <name> tmux -L code-factory attach`.

## When a worker can't be reached

A worker can drop off: the network goes, the worker sleeps, or this Mac does. Its jobs are kept, never failed for it.
Their sessions carry on on the worker, and each job:

- shows a **worker unreachable** badge beside **on** and the worker's alias. It isn't in **Needs you**: nothing waits
  on you.
- keeps its slot on the worker and in its repo.

The worker's line in **Settings › Workers** shows **Unreachable**, and its details what ssh said. Code Factory tries the worker again, first
after a second and then less often, up to every 30 seconds, until it answers. Then it catches up:

- **Hooks fired meanwhile.** Each job's spool file kept them, and Code Factory reads each one on from where it last
  read, so a turn that ended while the worker was away moves the job on, in order.
- **A turn with nothing in the spool.** As for a lost Stop hook on this Mac, a session that has sat idle for a while
  has ended its turn. Code Factory reads the session's screen, and its transcript on the worker, to tell.
- **The terminal.** An open job window says the worker can't be reached, and connects again once it's back, on the
  same screen.

You can still **Stop** a job whose worker can't be reached: the job is stopped and its claims are released at once,
and its window on the worker is closed once the worker answers again.

A worker that was off for long enough may have lost its tmux server (a reboot): its jobs then fail once Code Factory
reaches it again, each saying the tmux server on that worker stopped. As on this Mac, a job that failed only because its
tmux server went doesn't count towards the pause after two failed jobs in a row.

When Code Factory restarts, it goes over the jobs on each worker it can reach, as it does on this Mac: a job whose
window on the worker is gone, or whose session there has ended, fails and its claims are released, and a live one
carries on. The jobs on a worker it can't reach are left as they are, and gone over once the worker answers.

### A worker you can reach from a terminal

A worker on your local network can show **Unreachable** with `No route to host`, such as
`ssh: connect to host mini.local port 22: No route to host`, while ssh reaches it from a terminal on the same
Mac. macOS decides app by app which may connect to devices on the local network, so it can block Code Factory and still
let your terminal through.

Open **System Settings › Privacy & Security › Local Network** and turn on **Code Factory**. Then open the
worker in **Settings › Workers** and click **Check again**.

Its details suggest this below ssh's message when the worker's host is on the local network (a `.local` name, a name with
no dots, or a private IP address) and isn't reached through a jump host or proxy. It is only a possible cause, since a
worker that is off can give the same error. A remote device doesn't show it, nor what ssh said.
`code-factory workers test` doesn't suggest it: run in a terminal, it normally has the terminal's permission, so it can
find a worker **Ready** that the console can't reach.

## Readiness

Code Factory checks each worker when it is added, when you click **Check again**, and every few minutes. A worker is:

- **Ready**: SSH connects, the tools and the GitHub sign-in are there, and so is at least one account it needs. An account
  that isn't ready, or a GitHub sign-in that [can't push](#repos-it-cant-push-to) to a repo, is a warning that names the
  repos it holds back, and `code-factory workers list` and `test` name them
  after **Ready**.
- **Not ready**: SSH connects, but something is missing. Its line shows **Needs you**, and its details name every
  [problem](#problems-and-warnings): `tmux`, `git`, `gh` or Claude Code isn't installed; gh isn't signed in to GitHub, or its sign-in has expired; Node
  isn't installed, is older than 26.15.1 (with the version found), or doesn't run, as Node's arm64 build doesn't without
  `libatomic1`; none of the accounts it needs is signed in with its first-run setup finished; an OS or CPU Code Factory doesn't run
  on; or a **locked Keychain** (below). It takes no jobs.
  `code-factory workers list` and `test` print the same items in words of their own, such as `gh sign-in` and
  `node >=26.15.1 (this is v20.11.1)`, and an account's with its folder on the worker and the command that fixes it, such as
  `ssh -t mini 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'`.
- **Unreachable**: SSH didn't connect, the key needs a prompt, or the host key isn't the one you confirmed. Its details show what ssh said. A worker that stops
  answering a job's commands shows it at once, and is checked again until it answers (see
  [When a worker can't be reached](#when-a-worker-cant-be-reached)).
- **Asleep**: a [Fly Sprite](#fly-sprites) with no jobs. It isn't checked, so it can suspend; it is checked when a job
  is about to start on it. Its details keep what its last check found. **Check again** still checks it at once. One whose last
  check found it not ready shows **Needs you**, and takes no jobs until you fix it and press **Check again**: checking it on a timer would keep it awake.

A ready worker can also show a **warning**: an account that isn't signed in there or hasn't finished its first-run setup,
with the repos whose jobs it holds back. Or an account signed in there as another login than on this Mac. Auto then
starts none of that account's jobs there, but the worker takes the jobs of other accounts (see
[Accounts on a worker](#accounts-on-a-worker)). Or a repo's tool it lacks, such as **acme/api needs go**: none
of that repo's jobs run there until you install it (see [Tools a repo needs](#tools-a-repo-needs)). Or an SSH
connection that uses [outdated encryption](#outdated-encryption): the worker still takes every job.

Every check goes over one shared SSH connection per worker (`ControlMaster`), kept open for a few minutes, so a check
or a command after the first doesn't connect again. Only reading which encryption the connection uses takes a short
connection of its own.

### Outdated encryption

Jobs, sign-ins and code reach a worker over its SSH connection, so Code Factory warns when that connection uses
encryption that is no longer considered safe. The warning names what is outdated, such as:

> The SSH connection uses an outdated key exchange (diffie-hellman-group14-sha256)

| Part of the connection | Warned about | Setting in `~/.ssh/config` |
| --- | --- | --- |
| Key exchange | `diffie-hellman-*` | `KexAlgorithms` |
| Host key | `ssh-rsa` (SHA-1 signatures) and `ssh-dss` | `HostKeyAlgorithms` |
| Cipher | CBC ciphers, such as `aes128-cbc` and `3des-cbc` | `Ciphers` |

It is only a warning: the worker stays ready and jobs run there. To fix it:

1. Update the SSH server on the worker (`openssh-server` on most Linux systems, a macOS update on a Mac), and look in
   its `/etc/ssh/sshd_config` for the same settings holding it to old algorithms.
2. If the server is up to date, look in `~/.ssh/config` on this Mac for the setting in the table, under the worker's
   `Host` or a `Host *`, and remove it.
3. Click **Check again**. The warning goes once the connection uses current encryption.

Code Factory reads this when you add a worker, when you click **Check again**, and about once a day; an asleep Fly Sprite is
never woken for it. Behind a `ProxyJump`, only the worker's own connection counts, not the jump host's.

### Keychain locked (macOS workers)

On macOS, Claude Code keeps its sign-in in the login Keychain, not in a file. Over SSH that Keychain is often locked,
above all for a user with no one logged in at the screen, and claude then reads as signed out. Code Factory tells the
two apart: when `security show-keychain-info` says the login Keychain is locked, the worker shows **The login
Keychain is locked** in place of a missing sign-in. To fix it, either:

- keep your user logged in at the worker's screen (Fast User Switching keeps the session, and its Keychain, open), or
- unlock the Keychain for SSH sessions, for instance by running `security unlock-keychain ~/Library/Keychains/login.keychain-db`
  in the SSH session before you check again.

Code Factory never asks for, stores or sends your Keychain password.

### Fly Sprites

A Fly Sprite suspends itself when nothing has been connected to it for its idle timeout (`auto_idle`), and wakes when
SSH connects. When the worker's SSH host is a Sprite (`sprites.dev`), Code Factory lets it sleep: while it has no jobs
it shows **Asleep** and gets no checks or readings, and its shared SSH connection is closed once its last job ends. The
next job's start checks it first, which wakes it; that can take a few seconds. While it has jobs it is checked like any
worker.

Keep the Sprite's idle suspend on (`auto_idle`, with `--idle-timeout 1h` as in step 2 below), so it sleeps once its
jobs are done.

#### A Sprite stays awake while it has jobs

A job's session doesn't count as a connection, so on its own a Sprite would suspend once this Mac had been asleep for
its idle timeout, and its jobs would pause until Code Factory connected again. So while a Sprite has jobs, it holds
itself awake with `fly sprites keep-awake`, and its jobs keep running while this Mac sleeps, overnight included:

- When a job starts on a Sprite, Code Factory starts a small loop there, in a tmux session of its own
  (`code-factory-hold`). While any job's window is running, it holds the Sprite awake for an hour at a time and renews
  the hold every 20 minutes. Once no job is left, it releases the hold and ends, and the Sprite sleeps at its idle
  timeout as before.
- The loop needs `fly` on the Sprite (step 9 below) and a Sprites API token there. The first job's start puts one in
  `~/.code-factory/sprite-token` on the Sprite, readable only by the Sprite's user: a token `fly` on this Mac mints
  from your login (`fly tokens create sprites`), limited to that one Sprite and named `code-factory-<sprite>` in your
  organization's Sprites tokens. Only when `fly` here can't mint one is `SPRITE_TOKEN`, if Code Factory runs with it
  set, copied there instead: jobs on the Sprite can read that file, so prefer the `fly` login over an
  organization-wide token. The token never goes in a log or the console. When the Sprites API refuses three holds in a row (you
  revoked the token, or it expired), the next job's start has `fly` here mint the Sprite a new one; without a `fly` login
  here its details have the note (`SPRITE_TOKEN` isn't copied again, as it may be the token refused).

When the Sprite can't hold itself awake, the worker's details have a note saying so: it stays ready and takes jobs, but a
job there pauses once this Mac has been asleep for the Sprite's idle timeout, and carries on when it wakes. The note
shows when `fly` isn't on the Sprite, when the alias's user isn't `NAME--default--ORG`, or when the Sprite has no token
yet and this Mac can't give it one (`fly` isn't signed in here: run `fly auth login`, and no `SPRITE_TOKEN`). Fix
that, then click **Check again**.

#### Set up a Sprite as a worker

A Sprite needs no SSH server or key copy: Fly runs SSH for it, and its default image already has tmux, git, gh and
Claude Code. Node may be missing or older than 26.15.1: step 8 checks it. The examples call the Sprite `cf-sprite`, in the Fly organization `myorg`; use your own
names.

1. **Put the organization on Sprites 2.** On Sprites 1, SSH accepts your key and then closes every session without a
   word. To tell which one an organization is on, run `fly sprites ssh-keys list -o myorg`: Sprites 1 refuses it. To
   turn Sprites 2 on, open the organization in the Fly.io dashboard, then its **Sandboxes** section, and click
   **Turn on Sprites 2** (org admins only). Sprites made before stay on Sprites 1: destroy and recreate them.
2. **Create the Sprite** with flyctl's `fly sprites` (the older `sprite` CLI doesn't work on Sprites 2):

   ```sh
   fly sprites create cf-sprite -o myorg --max-cpus 4 --max-ram-gb 8 --idle-timeout 1h --skip-console
   ```

3. **Add an alias on this Mac**, in `~/.ssh/config`. The user is `NAME--default--ORG`: the Sprite's name, then the
   organization's slug as `fly` printed it ("in organization …"), which can differ from the name `fly orgs list`
   shows (such as `personal`).

   ```
   Host cf-sprite
     HostName sprites.dev
     User cf-sprite--default--myorg
     IdentityFile ~/.ssh/id_ed25519
     IdentitiesOnly yes
     StrictHostKeyChecking accept-new
   ```

   `StrictHostKeyChecking accept-new` lets the first connection from Code Factory, which asks for nothing, take
   sprites.dev's host key; without it, that connection fails with `Host key verification failed`.
4. **Approve the key once, in a terminal.** The first `ssh cf-sprite` says
   `first-time key: run "ssh myorg@sprites.dev" once to approve this key`. Run that command: it prints a code and a
   link; open the link and enter the code. You do this once for the organization, not for each Sprite.
5. **Sign in, in a terminal**, or leave it for the **Sign in** buttons in the worker's details once it is added
   (step 10). gh first: choose GitHub.com, HTTPS and a web browser. The Sprite has no browser, so open
   https://github.com/login/device on this Mac and enter the code, then wait for "Logged in as …" (stopping earlier
   saves nothing). Then Claude Code, for the account of each repo that may run on workers (see
   [Accounts on a worker](#accounts-on-a-worker)):

   ```sh
   ssh -t cf-sprite gh auth login
   ssh cf-sprite gh auth status                                          # check
   ssh -t cf-sprite claude auth login                                    # the default account, ~/.claude
   ssh -t cf-sprite 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login' # a named account, ~/.claude-work
   ```

6. **Run Claude Code once for each account, in a terminal**, or leave it for the **First run** buttons in the worker's
   details, such as
   `ssh -t cf-sprite 'CLAUDE_CONFIG_DIR=~/.claude-work claude'`. Pick a theme, sign in again if it shows
   **Select login method** (the first option, with the link and code), then type `/exit`. `claude auth login` alone
   leaves this first-run setup unfinished, and a job would then sit on Claude Code's welcome screen.
7. **Set your git author**, if you want jobs' commits to carry it: the image sets `Sprite <noreply@sprites.dev>`.

   ```sh
   ssh cf-sprite 'git config --global user.name "Your Name" && git config --global user.email you@example.com'
   ```

8. **Check Node**: `ssh cf-sprite node --version` must print v26.15.1 or later. If it doesn't, install Node's Linux
   tarball into `~/.local`, where Code Factory looks:

   ```sh
   ssh cf-sprite 'mkdir -p ~/.local && curl -fsSL https://nodejs.org/dist/v26.15.1/node-v26.15.1-linux-x64.tar.xz | tar -xJ -C ~/.local --strip-components=1'
   ```

   Install your repos' [tools](#tools-a-repo-needs) the same way.
9. **Install fly on the Sprite**, so it can [hold itself awake](#a-sprite-stays-awake-while-it-has-jobs) while it has
   jobs. Check `ssh cf-sprite 'command -v fly || ls ~/.fly/bin/fly'`; if neither finds it:

   ```sh
   ssh cf-sprite 'curl -fsSL https://fly.io/install.sh | sh'
   ```

   It goes in `~/.fly/bin`, where Code Factory looks. You don't sign in to fly there: Code Factory gives the Sprite its
   own token. Sign in to fly on this Mac instead (`fly auth login`), if you haven't.
10. **[Add the worker](#use-an-ssh-alias-instead)** by its alias: in **Settings › Workers**, then **Finish** its setup, or
    `code-factory workers add cf-sprite`.

The first job in each repo on the Sprite asks Claude Code's **Trust this folder?** once; it shows in **Needs you**.

A job on a named account may say that `~/.claude/CLAUDE.md` no longer loads because `CLAUDE_CONFIG_DIR` is set. On a
Sprite that file is Fly's own guidance, which jobs don't need. To load it anyway:
`ssh cf-sprite 'echo "@~/.claude/CLAUDE.md" >> ~/.claude-work/CLAUDE.md'`.
