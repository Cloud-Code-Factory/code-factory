---
title: Fly Sprites
searchTitle: Use a Fly Sprite as a Code Factory worker
description: Use a Fly Sprite, a hosted sandbox that sleeps when it has no jobs, as a worker, with its setup step by step and how it stays awake while jobs run.
---

A Fly Sprite is a hosted sandbox that can be a [worker](/docs/workers/) like any machine you reach over SSH. It suspends
itself when nothing has been connected to it for its idle timeout (`auto_idle`), and wakes when
SSH connects. When the worker's SSH host is a Sprite (`sprites.dev`), Code Factory lets it sleep: while Code Factory runs nothing there,
it shows [**Asleep**](/docs/worker-troubleshooting/#asleep) and gets no checks or readings, and its shared SSH connection is closed once the last thing running there ends. The
next job's start checks it first, which wakes it; that can take a few seconds. While it isn't asleep it is checked like any
worker.

Keep the Sprite's idle suspend on (`auto_idle`, with `--idle-timeout 1h` as in step 2 of [its setup](#set-up-a-sprite-as-a-worker)), so it sleeps once its
jobs are done.

A Sprite that reaches its monthly spend limit is stopped by Fly: see [Stopped at its spend
limit](/docs/worker-troubleshooting/#stopped-at-its-spend-limit).

## Set up a Sprite as a worker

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
   [Accounts on a worker](/docs/worker-sign-ins/#accounts-on-a-worker)):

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
Sprite that file is Fly's own guidance, which jobs don't need. To load it anyway,
[import it](/docs/concepts/accounts-and-usage/#your-claudemd-on-a-named-account) on the Sprite:
`ssh cf-sprite 'echo "@~/.claude/CLAUDE.md" >> ~/.claude-work/CLAUDE.md'`.

## A Sprite stays awake while it has jobs

A job's session doesn't count as a connection, so on its own a Sprite would suspend once this Mac had been asleep for
its idle timeout, and its jobs would pause until Code Factory connected again. So while a Sprite has jobs, it holds
itself awake with `fly sprites keep-awake`, and its jobs keep running while this Mac sleeps, overnight included:

- When a job starts on a Sprite, Code Factory starts a small loop there, in a tmux session of its own
  (`code-factory-hold`). While any job's window is running, it holds the Sprite awake for an hour at a time and renews
  the hold every 20 minutes. Once no job is left, it releases the hold and ends, and the Sprite sleeps at its idle
  timeout as before.
- The loop needs `fly` on the Sprite (step 9 of [its setup](#set-up-a-sprite-as-a-worker)) and a Sprites API token there. The first job's start puts one in
  `~/.code-factory/sprite-token` on the Sprite, readable only by the Sprite's user: a token `fly` on this Mac mints
  from your login (`fly tokens create sprites`), limited to that one Sprite and named `code-factory-<sprite>` in your
  organization's Sprites tokens. Only when `fly` here can't mint one is `SPRITE_TOKEN`, if Code Factory runs with it
  set, copied there instead: jobs on the Sprite can read that file, so prefer the `fly` login over an
  organization-wide token. The token never goes in a log or the console. When the Sprites API refuses three holds in a row (you
  revoked the token, or it expired), `fly` here mints the Sprite a new one, while its jobs run, and the loop takes it within
  a minute. If that fails, or the new token is refused too, Code Factory tries again after 2 minutes, then waits twice as
  long each time, up to an hour. `SPRITE_TOKEN` isn't copied again, as it may be the token refused.

When the Sprite can't hold itself awake, the worker's details have a note saying so: it stays ready and takes jobs, but a
job there pauses once this Mac has been asleep for the Sprite's idle timeout, and carries on when it wakes. The note
shows when `fly` isn't on the Sprite, when the alias's user isn't `NAME--default--ORG`, when the Sprite has no token
yet and this Mac can't give it one (`fly` isn't signed in here: run `fly auth login`, and no `SPRITE_TOKEN`), or while its
token is refused and no new one works. Fix
that, then click **Check again**. For a refused token, that has the Sprite given a new one at once if jobs run there, and the
note goes once it has worked for a few minutes.
