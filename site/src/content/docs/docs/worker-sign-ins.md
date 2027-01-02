---
title: Worker sign-ins and security
searchTitle: "Code Factory worker security: GitHub and Claude sign-ins"
description: A worker's GitHub and Claude sign-ins, how to limit what they can reach with a fine-grained token, and what anyone who gets into the worker could use.
---

A [worker](/docs/workers/) is signed in to GitHub and to Claude on its own, and the jobs there run with those sign-ins. You
make both from the worker's details in **Settings › Workers**. [What a worker holds](#what-a-worker-holds) says what to
think about before you trust a machine with them.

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

The [readiness check](/docs/worker-troubleshooting/#readiness) asks GitHub whether the worker's sign-in can push to each repo that may run on workers.
One it can't push to is a **warning** that names the repo, such as **The GitHub sign-in can't push to acme/api: none of its
jobs run here**, with the same **Sign in** button. It holds back that repo's jobs on that worker, and nothing else: the
worker takes the other repos' jobs, and terminals still open there.

When GitHub doesn't answer, or doesn't say, nothing is held back. GitHub also doesn't say what a fine-grained token itself
may do in a repo, only what its owner may. So a token with **Contents** set to **Read-only**, or one that leaves out a
public repo you can push to, isn't noticed: a job finds out when it pushes.

## Accounts on a worker

A repo's **Account** picks its account, and each account is a Claude Code config folder. A job on a worker runs on
that account's config folder **on the worker**: the same folder under the worker's home as under this Mac's, so an
account at `~/.claude-work` on this Mac is `~/.claude-work` on the worker, and the default account is `~/.claude`. A
folder outside your home is the same full path there. Nothing is copied: each folder is signed in on the worker on its
own, apart from this Mac's and every other worker's.

A worker needs only the accounts of the repos that [may run on
workers](/docs/where-jobs-run/#never-use-workers). An account that is signed out there, or whose first-run
setup isn't finished, holds back only its own repos' jobs: the worker takes the others, and the account's
[problem](/docs/worker-troubleshooting/#ready-with-a-warning) names the repos it holds back. With no usable account among those it needs, the
worker [takes no jobs](/docs/worker-troubleshooting/#needs-you). With no repo allowed on workers it needs no account, and its details say that
no repo may run there. Moving a repo to another account, or allowing it on workers, changes what each worker needs at
once, with no restart.

Open a worker in **Settings › Workers** to see each account it needs, as its last check found it. An account that is
fine takes one line, with the login it is signed in as. One that isn't is among the worker's problems, with **Sign in** or
**First run**, and **Show command** beside it: the account's folder on the worker and the command that does the same by
hand, with claude's path on the worker as the check found it, and a **Copy** button. An account that hasn't been looked at
there yet says **not checked yet**: a worker that is awake is checked within seconds, and an asleep [Fly Sprite](/docs/fly-sprites/)
isn't woken for it, but at the next job's start or **Check again**.

### Sign an account in

1. Click **Sign in** beside the account. Code Factory runs `claude auth login` on the worker, over its SSH connection,
   for that account's folder there (made if it is missing). A new tab opens, blank for the few seconds until the worker
   has its sign-in link, then goes to the claude.ai sign-in page. If your browser blocks the tab, open the page with the
   link in the console.
2. Sign in there to the [same login as on this Mac](#use-the-same-login-as-on-this-mac). claude.ai shows a code.
3. Copy all of the code, including the `#` in the middle, paste it in the **Code** box and click **Send code**. The
   console doesn't send one that is only part of it, and says so. The worker is checked again at once, and shows what it still
   lacks: after a first sign-in, that is the account's [first-run setup](#finish-the-first-run-setup).

**Cancel sign-in** stops it, on the worker too. If SSH can't reach the worker, the sign-in fails with what ssh said. A
worker whose [Keychain is locked](/docs/worker-troubleshooting/#keychain-locked-macos-workers) shows no **Sign in**: unlock it first. A remote
device shows **Sign in** only when the live terminal is allowed for other devices (see [remote
access](/docs/remote-access/#what-a-remote-device-can-and-cant-do)); otherwise the problem says to sign in on this Mac.
It is never shown a login or a command.

### Finish the first-run setup

Signing a folder in leaves Claude Code's first-run setup (the theme, then the login method) undone. Until it is done,
every Claude Code session in the folder opens on the welcome screen, so a job's prompt never runs, and the worker reports
that **Claude's first-run setup isn't finished**. Code Factory only reads whether it is, in the account's `.claude.json`
(`~/.claude.json` for the default account, `.claude.json` in a named account's folder): it never finishes the setup for you.

Click **First run** in the worker's details. A terminal opens in the account's row, running `claude` on the worker with that
account's folder. Go through the setup there: once claude has written that it is finished, the terminal closes by itself and
the worker is checked again.

![The first-run setup in the console: a terminal in the ci account's row, showing Claude Code's theme picker on the worker, with Close terminal under it](../../../assets/shots/workers-first-run.png)

The terminal belongs to no repo: it isn't in the **Windows** list, and doesn't keep the worker from being removed. **Close
terminal**, or closing Settings, ends claude on the worker, as does Code Factory quitting, and so does a lost connection,
within about a minute. The empty folder it ran in goes with it. You can open it again: the setup then starts from the
beginning. Only this Mac's console has **First run**: a remote device sees what is unfinished, and that you finish it from
here.

### Use the same login as on this Mac

Sign each folder in to the **same login** as on this Mac. A job's usage counts toward the login it runs as, so an
account signed in as another login on the worker would spend that login's usage, not the one its [usage
cap](/docs/concepts/accounts-and-usage/#usage-and-the-usage-cap) watches.

The readiness check compares each account's login on the worker (its email and organization, from `claude auth status
--json`) with this Mac's, and shows a **warning** when they differ, with only the part that does: **work: signed in to
Acme, the Mac uses Globex** when the email is the same. Until they match, Code Factory leaves that account's usage on the
worker out of its usage figures, and Auto starts none of that account's jobs on the worker. The worker still takes jobs of
repos on its other accounts, and **Start** by hand can still pick it. **Sign in** beside the warning signs the account in
again, as the same login.

### Sign in by hand

Sign in the default account with `claude auth login` over `ssh -t`, and a named one with its folder set. Code Factory
searches [some extra folders](/docs/add-a-worker/#what-a-worker-needs) for the tools itself, but a command you run over ssh
doesn't, so give claude's full path: an SSH session's `PATH` often leaves out `~/.local/bin`, where claude's installer puts
it. These commands name an alias from your `~/.ssh/config`; for a worker added [by its address](/docs/add-a-worker/), start
them with `ssh -F ~/.config/code-factory/ssh_config`, as those the console shows do.

```sh
ssh -t mini '~/.local/bin/claude auth login'                                  # the default account, ~/.claude
ssh -t mini 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login' # the work account
```

Then run `claude` once for each account, finish the setup, and type `/exit`:

```sh
ssh -t mini '~/.local/bin/claude'                                  # the default account
ssh -t mini 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude' # the work account
```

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
