---
title: Worker troubleshooting
description: What a worker's state, problems and warnings mean and how to fix each one, from Needs you, Unreachable and Asleep to outdated encryption and a locked Keychain.
---

When a [worker](/docs/workers/) takes no jobs, or you wonder why it doesn't, open **Settings › Workers** and look at its
line. Then go to what you see:

- **[Needs you](#needs-you)**: something stops all its jobs, such as a missing tool or a [locked
  Keychain](#keychain-locked-macos-workers).
- **[Ready, with a warning](#ready-with-a-warning)**: something holds back some repos' jobs, its [jobs can't be
  read](#jobs-that-cant-be-read), or the connection uses [outdated encryption](#outdated-encryption).
- **[Unreachable](#unreachable)**, or a job with a **worker unreachable** badge: SSH doesn't connect, sometimes [though it
  does from a terminal](#no-route-to-host-but-ssh-works-in-a-terminal).
- **[Asleep](#asleep)**: a Fly Sprite with nothing running there.

After a fix made on the worker itself, click **Check again** in its details.

## The list of machines

**Settings › Workers** lists this Mac first, as **The Mac**, then your workers, a line each: the machine's name, its
state, its OS and CPU, and its jobs beside its sessions at once, such as **1 job, 5 at once**. A machine with problems
says so on its line: **2 problems stop its jobs**, or **1 warning** for one that doesn't stop them. The state is one of:

- **Ready**: it can take jobs. SSH connects, the tools and the GitHub sign-in are there, and so is at least one account it
  needs.
- **[Needs you](#needs-you)**: it takes no jobs until you do something. Open it to see what.
- **Setting up**: a worker whose [setup](/docs/add-a-worker/#the-setup-checklist) isn't finished, with the step that
  needs you on its line, or **Ready to finish**. It takes no jobs.
- **[Unreachable](#unreachable)**: SSH doesn't connect.
- **[Asleep](#asleep)**: a Fly Sprite with nothing running there.
- **Not checked yet**: its first check since Code Factory started hasn't finished.

![The console's Workers settings: the Mac, a ready Mac mini open with its account, its job and its two numbers, a Linux box that needs you, and an asleep Fly Sprite](../../../assets/shots/workers-settings.png)

Click a line to open the machine's details, and again to close them; one machine is open at a time. A worker being set
up shows its [checklist](/docs/add-a-worker/#the-setup-checklist). Any other worker's details start with its problems, each
once, in a short sentence, with the button that fixes it where there is one. Then come its GitHub login, its accounts and
its jobs, then:

- **Sessions at once** and **Implementers at once**, its [capacity](/docs/add-a-worker/#capacity),
  with one **Save**, which shows once you change either. The **?** beside each says what it means.
- **Wall display**, on a Linux worker of your own, shows what Code Factory is doing on the worker's screen: see [On a worker,
  from Settings](/docs/wall-display/#on-a-worker-from-settings).
- **Check again** runs the readiness check now.
- **Remove**, apart from the rest, takes the worker out, after asking you to confirm. You can add a machine of your own
  again; removing a cloud worker [deletes it](/docs/code-factory-cloud/#add-a-cloud-worker) for good. It is refused while the worker still has live jobs or
  open terminals, naming them: stop or finish the jobs and close the terminals first. It is refused while a job or
  terminal is starting there too: try again in a moment. Removing it with
  the CLI calls off what is only just starting instead. Anything else Code Factory runs there is ended. Neither a job that was stopped,
  failed or merged nor a terminal you closed holds the worker, even if that was while it couldn't be reached: their windows
  there are left as they are, and the job stays in your **Jobs** list. For a worker
  with a wall display the question is a different one: it offers to remove the display first, which it can't do later; **Remove only the worker** leaves the
  display there, and works when the worker can't be reached.

This Mac's details have its jobs and the same two numbers. Leave its **Sessions at once** empty for no cap, which is the
default if you didn't take the [suggested numbers](/docs/add-a-worker/#the-suggested-numbers); its **Implementers at
once** is then 5. Its details also show the numbers suggested for it, and [Test
capacity](/docs/add-a-worker/#test-this-mac). A repo's own sessions at once still caps its jobs across every machine.

## Needs you

Something keeps every job off the worker. Its details name each problem under **Takes no jobs until this is fixed**, such as
**tmux isn't installed**. Above it is the step of the [setup checklist](/docs/add-a-worker/#the-setup-checklist) that
needs you, with a button that opens it.

| What is wrong | How to fix it |
| --- | --- |
| `tmux`, `git`, `gh` or Claude Code isn't installed | [Install the tools](/docs/add-a-worker/#install-the-tools) |
| Node isn't installed where an SSH session finds it, is older than 26.15.1 (**Node is v20.11.1**), or is installed but doesn't run, as Node's arm64 build doesn't without `libatomic1` | [Install it in the **Tools** step](/docs/add-a-worker/#install-the-tools), or [by hand](/docs/add-a-worker/#3-install-the-tools-on-the-worker) |
| gh isn't signed in to GitHub, or its sign-in has expired | **Sign in** beside it: see [GitHub on a worker](/docs/worker-sign-ins/#github-on-a-worker) |
| None of the accounts it needs is signed in with its first-run setup finished | **Sign in** or **First run** beside one of them, which is enough for its repos' jobs: see [Accounts on a worker](/docs/worker-sign-ins/#accounts-on-a-worker) |
| The login Keychain is locked | [Unlock it](#keychain-locked-macos-workers) |
| Code Factory doesn't run on its OS or CPU | Use [another machine](/docs/add-a-worker/#what-a-worker-needs) |

![A worker's details in the console: under Takes no jobs until this is fixed, tmux isn't installed; then as warnings, the work account not signed in, with the repos it holds back, Sign in and Show command, the ci account's unfinished first-run setup with First run and its command shown, and that the client account is signed in to another organization than on the Mac, and the default account's one line](../../../assets/shots/workers-problems.png)

A job that reached a machine without a good enough Node stops with a **NEEDS NODE** line rather than work around it.

### Keychain locked (macOS workers)

On macOS, Claude Code keeps its sign-in in the login Keychain, not in a file. Over SSH that Keychain is often locked,
above all for a user with no one logged in at the screen, and claude then reads as signed out. Code Factory tells the
two apart: when `security show-keychain-info` says the login Keychain is locked, the worker shows **The login
Keychain is locked** in place of a missing sign-in. To fix it, either:

- keep your user logged in at the worker's screen (Fast User Switching keeps the session, and its Keychain, open), or
- unlock the Keychain for SSH sessions, for instance by running `security unlock-keychain ~/Library/Keychains/login.keychain-db`
  in the SSH session before you check again.

Code Factory never asks for, stores or sends your Keychain password.

## Ready, with a warning

A problem marked **Warning** doesn't stop the worker: it stays **Ready** and takes other jobs. The warning names the repos
it holds back, if any:

| Warning | What it holds back | How to fix it |
| --- | --- | --- |
| An account isn't signed in there, such as **work: not signed in, which holds back acme/api**, or hasn't finished its first-run setup | The jobs of that account's repos | [**Sign in**](/docs/worker-sign-ins/#sign-an-account-in) or [**First run**](/docs/worker-sign-ins/#finish-the-first-run-setup) beside it |
| An account is signed in as another login than on this Mac | Auto starts none of that account's jobs there | [**Sign in**](/docs/worker-sign-ins/#use-the-same-login-as-on-this-mac) beside it, as the same login |
| The GitHub sign-in can't push to a repo | That repo's jobs | [Sign in with one that can](/docs/worker-sign-ins/#repos-it-cant-push-to) |
| A repo's tool isn't there, such as **acme/api needs go** | That repo's jobs | [Install it](/docs/where-jobs-run/#tools-a-repo-needs), or take it off the repo's list |
| **acme/api needs docker, and its daemon doesn't answer**: `docker` is there but can't be used | That repo's jobs | Run what the **Tools** step shows: see [Docker on a worker](/docs/where-jobs-run/#docker-on-a-worker) |
| **Go is 1.22.4: the go.mod of acme/api asks for 1.25.3** | Nothing, but that repo's builds may fail | [**Install**](/docs/where-jobs-run/#tools-a-repo-needs) in the **Tools** step |
| The SSH connection uses outdated encryption | Nothing | [Update the SSH server or your settings](#outdated-encryption) |
| **What its jobs do can't be read** | Nothing, but Code Factory may not notice that a job there ended or needs you | [See why](#jobs-that-cant-be-read) |

A Fly Sprite can also have a note that it [can't hold itself awake](/docs/fly-sprites/#a-sprite-stays-awake-while-it-has-jobs).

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

### Jobs that can't be read

Every 2 seconds Code Factory reads what the jobs on a worker do: whether one ended its turn, asks for something or finished.
When the worker answers but those reads keep failing for about 10 seconds, the worker shows **What its jobs do can't be
read**, with the error in the Mac's console. The jobs themselves go on, but their status here may be old. Open a job's terminal to see
where it stands.

Fix what the error names, such as a full disk (`No space left on device`). The warning goes with the first read that works, and
what the jobs did meanwhile is caught up with. If the error isn't about the worker itself,
[update Code Factory](/docs/updating/).

## Unreachable

SSH didn't connect, the key needs a prompt, or the host key isn't the one you confirmed. The worker's details show what ssh
said. Check that the machine is on, and that ssh reaches it from a terminal on this Mac. Code Factory tries it again by
itself, first after a second and then less often, up to every 30 seconds, until it answers.

If ssh said `SSH session rejected:` and a reason, such as `rate_limited`, the worker is on but its SSH side refused the
connection. A hosted machine can limit how many it takes in a short time. Code Factory asks it less often meanwhile, and
the worker shows **Unreachable** until it accepts them again.

### Stopped at its spend limit

A Fly Sprite that has reached its monthly spend limit is stopped by Fly and shows **Unreachable**, with the limit as the
reason. No job starts there, and those it had are [kept](#when-a-worker-cant-be-reached). It can start again next
month. For a Sprite you added yourself, the details quote what Fly says: an admin of its Fly organization can raise or
remove the limit sooner.

Code Factory keeps trying it, so it is ready again by itself once it can start.

### No route to host, but ssh works in a terminal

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

### When a worker can't be reached

A worker can drop off while it has jobs: the network goes, the worker sleeps, or this Mac does. Its jobs are kept, never
failed for it. Their sessions carry on on the worker, and each job:

- shows a **worker unreachable** badge beside **on** and the worker's alias. It isn't in **Needs you**: nothing waits
  on you.
- keeps its slot on the worker and in its repo.

Its open job window says the worker can't be reached, that it is stopped at its spend limit, or that it refused the connection, and why. Once the worker answers, the window connects again on the same screen,
and Code Factory catches up on what the sessions did meanwhile: a turn that ended while the worker was away moves its job on.

You can still **Stop** a job whose worker can't be reached: the job is stopped and its claims are released at once,
and its window on the worker is closed once the worker answers again. If it never will, you can **Remove** the worker.

A worker that was off for long enough may have lost its tmux server (a reboot): its jobs then fail once Code Factory
reaches it again, each saying the tmux server on that worker stopped. As on this Mac, a job that failed only because its
tmux server went doesn't count towards the pause after two failed jobs in a row.

When Code Factory restarts, it goes over the jobs on each worker it can reach, as it does on this Mac: a job whose
window on the worker is gone, or whose session there has ended, fails and its claims are released, and a live one
carries on. The jobs on a worker it can't reach are left as they are, and gone over once the worker answers.

## Asleep

Nothing is wrong: it is a [Fly Sprite](/docs/fly-sprites/) where Code Factory runs nothing: no job, terminal,
install, sign-in, capacity test or change to its wall display. It isn't checked, so it can suspend; it is checked when a job is
about to start on it. Its details keep what its last check found, and **Check again** still checks it at once.

One whose last check found something that stops its jobs shows **Needs you** instead, and takes no jobs until you fix it and
click **Check again**: checking it on a timer would keep it awake.

## Readiness

Code Factory checks each worker when it is added, when you click **Check again**, and every few minutes. A worker that stops
answering a job's commands shows **Unreachable** at once.

`code-factory workers list` and `test` check it too, and print what they find in words of their own:

- **Ready**, followed by the repos that a warning holds back.
- **Not ready**, which the console shows as **Needs you**, with what is missing, such as `gh sign-in` and `node >=26.15.1
  (this is v20.11.1)`. An account's has its folder on the worker and the command that fixes it, such as `ssh -t mini
  'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'`.
- **Unreachable**.
