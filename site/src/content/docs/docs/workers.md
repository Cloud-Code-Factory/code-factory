---
title: Workers
description: What a worker is, whether you want one, and the pages on adding a Mac or Linux machine, where jobs run, its sign-ins and its problems.
---

A **worker** is another machine that runs jobs' sessions for the Mac: a spare Mac mini, a Linux server, a box behind
Tailscale, or a hosted sandbox such as a Fly Sprite. Code Factory reaches it over plain SSH, with your own keys, and runs no
daemon there (a Fly Sprite's [keep-awake loop](#a-sprite-stays-awake-while-it-has-jobs) runs only while it has jobs). This Mac
keeps the queue, Auto and the console; the worker only runs sessions.

You don't need one: with no workers, every job runs on this Mac. Add one when you want:

- **More jobs at once** than this Mac has the memory and CPUs for, or to keep their builds and tests off it.
- **Running jobs to carry on while this Mac sleeps.** Their sessions are on the worker, and Code Factory
  [catches up](#when-a-worker-cant-be-reached) once the Mac wakes. New jobs start only while it is awake.
- **Jobs on Linux**, for a repo that builds there.

It takes a Mac or Linux machine you can sign in to over SSH, with a few tools the console can install for you. The worker is
signed in to GitHub and to Claude on its own, and jobs run there with those sign-ins, so read
[what a worker holds](#what-a-worker-holds) before you choose one. Code Factory copies its own files there when it opens a job
or a terminal, and installs a tool only when you click **Install**.

- **[Add a worker](/docs/add-a-worker/)**: from the machine's address to its first job, with its capacity, setting it up by
  hand and the CLI.
- **[Where jobs run](/docs/where-jobs-run/)**: which repos use workers, the tools they need there, slots, Auto's choice, the
  **Machine** menu, and what a job does on a worker.
- **Sign-ins**, below: [GitHub](#github-on-a-worker), [Claude accounts](#accounts-on-a-worker), and
  [what a worker holds](#what-a-worker-holds).
- **When something is wrong**, below: [the list of machines](#the-list-of-machines) and their
  [problems](#problems-and-warnings), [a worker that can't be reached](#when-a-worker-cant-be-reached), and
  [readiness](#readiness).
- **[Fly Sprites](#fly-sprites)**, below: a hosted sandbox that sleeps when it has no jobs.
- **[Cloud workers](/docs/code-factory-cloud/#cloud-workers)**, which Code Factory Cloud will run for you, aren't available
  yet.

## GitHub on a worker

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
Mac offers the sign-in or shows the login; a remote device does neither.

### Sign in with a token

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
where GitHub Actions reports its results. A job may then be unable to read its pull request's checks, and so to merge.
If that happens, sign in with the code, or with a classic token, which needs the `repo` and `read:org` scopes, and
`workflow` for jobs that change workflows. Both reach every repo the account does, so use an account that reaches only
the repos the worker needs.
:::

### Repos it can't push to

The [readiness check](#readiness) asks GitHub whether the worker's sign-in can push to each repo that may run on workers.
One it can't push to is a **warning** that names the repo, such as **The GitHub sign-in can't push to acme/api: none of its
jobs run here**, with the same **Sign in** button. It holds back that repo's jobs on that worker, and nothing else: the
worker takes the other repos' jobs, and terminals still open there.

When GitHub doesn't answer, or doesn't say, nothing is held back. GitHub also doesn't say what a fine-grained token itself
may do in a repo, only what its owner may. So a token with **Contents** set to **Read-only**, or one that leaves out a
public repo you can push to, isn't noticed: a job finds out when it pushes.

## Accounts on a worker

A repo's **Start on** picks its account, and each account is a Claude Code config folder. A job on a worker runs on
that account's config folder **on the worker**: the same folder under the worker's home as under this Mac's, so an
account at `~/.claude-work` on this Mac is `~/.claude-work` on the worker, and the default account is `~/.claude`. A
folder outside your home is the same full path there.

A worker needs only the accounts of the repos that [may run on
workers](/docs/where-jobs-run/#which-jobs-run-on-a-worker). An account that is signed out there, or whose first-run
setup isn't finished, holds back only its own repos' jobs: the worker takes the others, and the account's
[problem](#problems-and-warnings) names the repos it holds back. With no usable account among those it needs, the worker
is [Not ready](#readiness). With no repo allowed on workers it needs no account, and its details say that no repo may
run there. Moving a repo to another account, or allowing it on workers, changes what each worker needs at once, with no
restart. An account that hasn't been looked at there yet says **not checked yet**: a worker that is awake is checked
within seconds, and an asleep Fly Sprite isn't woken for it, but at the next job's start or **Check again**.

Nothing is copied: each folder is signed in on the worker on its own. The simplest way is the **Sign in** button
beside a signed-out account in **Settings › Workers** (below). To do it by hand instead, sign in the default account
with `claude auth login` over `ssh -t`, and a named one with its folder set. Code Factory searches the extra folders
above itself, but a command you run over ssh doesn't, so give claude's full path: an SSH session's `PATH` often leaves
out `~/.local/bin`, where claude's installer puts it. These commands name an alias from your `~/.ssh/config`; for a worker
added [by its address](/docs/add-a-worker/), start them with `ssh -F ~/.config/code-factory/ssh_config`, as those the console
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
- **Check the host key you confirm.** Adding a machine [by its address](/docs/add-a-worker/) shows its host key's fingerprint
  before anything is sent to it, and from then on Code Factory connects only to a machine with that key.
- **For an alias, `StrictHostKeyChecking accept-new` trusts the first host key it shows.** Code Factory connects with
  `BatchMode=yes`, so it can't answer the prompt to accept a new host key. With `accept-new`, the first connection
  takes whatever key the host shows and later ones refuse a different key; without it, connect once by hand in a
  terminal and check the key before you add the worker.

A worker with a [wall display](/docs/wall-display/#on-a-worker-from-settings) set up from Settings also holds the **display
token**, which its sessions can read. It shows the titles of all your repos' work, and can't change anything.

## The list of machines

**Settings › Workers** lists this Mac first, as **The Mac**, then your workers, a line each: the machine's name, its
state, its OS and CPU, and its jobs beside its sessions at once, such as **1 job, 5 at once**. A machine with
[problems](#problems-and-warnings) says so on its line: **2 problems stop its jobs**, or **1 warning** for one that
doesn't stop them. The state is one of:

- **Ready**: it can take jobs.
- **Needs you**: it takes no jobs until you do something. Open it to see what. It is
  [Not ready](#readiness).
- **Setting up**: a worker whose [setup](/docs/add-a-worker/#the-setup-checklist) isn't finished, with the step that
  needs you on its line, or **Ready to finish**. It takes no jobs.
- **Unreachable**: SSH doesn't connect (see [When a worker can't be reached](#when-a-worker-cant-be-reached)).
- **Asleep**: a [Fly Sprite](#fly-sprites) with no jobs.
- **Not checked yet**: its first check since Code Factory started hasn't finished.

![The console's Workers settings: the Mac, a ready Mac mini open with its account, its job and its two numbers, a Linux box that needs you, and an asleep Fly Sprite](../../../assets/shots/workers-settings.png)

Click a line to open the machine's details, and again to close them; one machine is open at a time. A worker being set
up shows its [checklist](/docs/add-a-worker/#the-setup-checklist). Any other worker's details start with [what needs
you](#problems-and-warnings), then show its GitHub login, its accounts and its jobs, then:

- **Sessions at once** and **Implementers at once**, its [capacity](/docs/add-a-worker/#capacity),
  with one **Save**, which shows once you change either. The **?** beside each says what it means.
- **Wall display**, on a Linux worker of your own, shows what Code Factory is doing on the worker's screen: see [On a worker,
  from Settings](/docs/wall-display/#on-a-worker-from-settings).
- **Check again** runs the readiness check now.
- **Remove**, apart from the rest, takes the worker out. It is refused while the worker still has jobs or open
  terminals, naming them: stop or finish the jobs and close the terminals first. A terminal you closed while the worker
  couldn't be reached doesn't hold it: it is forgotten with the worker, and its window there is left as it is. For a worker
  with a wall display it offers to remove the display first, which it can't do later; **Remove only the worker** leaves the
  display there, and works when the worker can't be reached.

This Mac's details have its jobs and the same two numbers. Leave its **Sessions at once** empty for no cap, which is the
default if you didn't take the [suggested numbers](/docs/add-a-worker/#the-suggested-numbers); its **Implementers at
once** is then 5. Its details also show the numbers suggested for it, and [Test
capacity](/docs/add-a-worker/#test-this-mac). A repo's own sessions at once still caps its jobs across every machine.

### Problems and warnings

A worker's details start with what needs you, each problem once, in a short sentence, with the button that fixes it where
there is one:

- Under **Takes no jobs until this is fixed**: what keeps every job off the worker, such as **tmux isn't installed**, or
  its accounts when none of them is usable. The worker's state is **Needs you**, and above it is the step of the
  [setup checklist](/docs/add-a-worker/#the-setup-checklist) that needs you, with a button that opens it.
- Marked **Warning**: what doesn't, such as **work: not signed in, which holds back acme/api**, an account signed in as
  another login than on this Mac, a repo the GitHub sign-in [can't push to](#repos-it-cant-push-to), or a repo's tool that
  isn't there. The worker stays **Ready** and takes other jobs.

gh's sign-in and an account's have a **Sign in** button, and an account's unfinished first-run setup has **First run**.

![A worker's details in the console: under Takes no jobs until this is fixed, tmux isn't installed; then as warnings, the work account not signed in, with the repos it holds back, Sign in and Show command, the ci account's unfinished first-run setup with First run and its command shown, and that the client account is signed in to another organization than on the Mac, and the default account's one line](../../../assets/shots/workers-problems.png)

[Readiness](#readiness) lists what is checked. After a fix made on the worker itself, click **Check again**.

## When a worker can't be reached

A worker can drop off: the network goes, the worker sleeps, or this Mac does. Its jobs are kept, never failed for it.
Their sessions carry on on the worker, and each job:

- shows a **worker unreachable** badge beside **on** and the worker's alias. It isn't in **Needs you**: nothing waits
  on you.
- keeps its slot on the worker and in its repo.

The worker's line in **Settings › Workers** shows **Unreachable**, and its details what ssh said. Code Factory tries the
worker again, first after a second and then less often, up to every 30 seconds, until it answers. Then it catches up:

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
  [problem](#problems-and-warnings): `tmux`, `git`, `gh` or Claude Code isn't installed; gh isn't signed in to GitHub,
  or its sign-in has expired; Node isn't installed, is older than 26.15.1 (with the version found), or doesn't run, as
  Node's arm64 build doesn't without `libatomic1`; none of the accounts it needs is signed in with its first-run setup
  finished; an OS or CPU Code Factory doesn't run on; or a **locked Keychain** (below). It takes no jobs. `code-factory
  workers list` and `test` print the same items in words of their own, such as `gh sign-in` and `node >=26.15.1 (this is
  v20.11.1)`, and an account's with its folder on the worker and the command that fixes it, such as `ssh -t mini
  'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'`.
- **Unreachable**: SSH didn't connect, the key needs a prompt, or the host key isn't the one you confirmed. Its details
  show what ssh said. A worker that stops answering a job's commands shows it at once, and is checked again until it
  answers (see [When a worker can't be reached](#when-a-worker-cant-be-reached)).
- **Asleep**: a [Fly Sprite](#fly-sprites) with no jobs. It isn't checked, so it can suspend; it is checked when a job
  is about to start on it. Its details keep what its last check found. **Check again** still checks it at once. One
  whose last check found it not ready shows **Needs you**, and takes no jobs until you fix it and press **Check again**:
  checking it on a timer would keep it awake.

A ready worker can also show a **warning**: an account that isn't signed in there or hasn't finished its first-run
setup, with the repos whose jobs it holds back. Or an account signed in there as another login than on this Mac. Auto
then starts none of that account's jobs there, but the worker takes the jobs of other accounts (see [Accounts on a
worker](#accounts-on-a-worker)). Or a repo's tool it lacks, such as **acme/api needs go**: none of that repo's jobs run
there until you install it (see [Tools a repo needs](/docs/where-jobs-run/#tools-a-repo-needs)). Or an SSH connection
that uses [outdated encryption](#outdated-encryption): the worker still takes every job.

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

## Fly Sprites

A Fly Sprite suspends itself when nothing has been connected to it for its idle timeout (`auto_idle`), and wakes when
SSH connects. When the worker's SSH host is a Sprite (`sprites.dev`), Code Factory lets it sleep: while it has no jobs
it shows **Asleep** and gets no checks or readings, and its shared SSH connection is closed once its last job ends. The
next job's start checks it first, which wakes it; that can take a few seconds. While it has jobs it is checked like any
worker.

Keep the Sprite's idle suspend on (`auto_idle`, with `--idle-timeout 1h` as in step 2 below), so it sleeps once its
jobs are done.

### A Sprite stays awake while it has jobs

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

### Set up a Sprite as a worker

A Sprite needs no SSH server or key copy: Fly runs SSH for it, and its default image already has tmux, git, gh and
Claude Code. Node may be missing or older than 26.15.1: step 8 checks it. The examples call the Sprite `cf-sprite`, in
the Fly organization `myorg`; use your own names.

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

   Install your repos' [tools](/docs/where-jobs-run/#tools-a-repo-needs) the same way.
9. **Install fly on the Sprite**, so it can [hold itself awake](#a-sprite-stays-awake-while-it-has-jobs) while it has
   jobs. Check `ssh cf-sprite 'command -v fly || ls ~/.fly/bin/fly'`; if neither finds it:

   ```sh
   ssh cf-sprite 'curl -fsSL https://fly.io/install.sh | sh'
   ```

   It goes in `~/.fly/bin`, where Code Factory looks. You don't sign in to fly there: Code Factory gives the Sprite its
   own token. Sign in to fly on this Mac instead (`fly auth login`), if you haven't.
10. **[Add the worker](/docs/add-a-worker/#use-an-ssh-alias-instead)** by its alias: in **Settings › Workers**, then
    **Finish** its setup, or `code-factory workers add cf-sprite`.

The first job in each repo on the Sprite asks Claude Code's **Trust this folder?** once; it shows in **Needs you**.

A job on a named account may say that `~/.claude/CLAUDE.md` no longer loads because `CLAUDE_CONFIG_DIR` is set. On a
Sprite that file is Fly's own guidance, which jobs don't need. To load it anyway:
`ssh cf-sprite 'echo "@~/.claude/CLAUDE.md" >> ~/.claude-work/CLAUDE.md'`.
