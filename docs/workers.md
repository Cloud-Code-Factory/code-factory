# Workers for development

A **worker** is another machine, added by its address and user or named by an alias in `~/.ssh/config`, that runs a job's session ([ADR 0007](adr/0007-workers-over-plain-ssh.md)). Any alias that `ssh <alias>` reaches with a key and no prompt works. To try workers while developing code-factory, use one of these:

- a **Linux worker in a container** on this machine (`make worker-dev`), the everyday one;
- a **macOS worker** as a second user on this Mac;
- a **Fly Sprite**, a remote Linux worker on the Internet.

A worker needs `tmux`, `git`, `gh` signed in and `claude` signed in, with its first-run setup finished, for the account of each repo that may run on workers. An account that isn't ready holds back only its own repos' jobs ([ADR 0018](adr/0018-an-account-holds-back-only-its-own-repos.md)). code-factory copies its own binary, plugin and settings, and for a Claude session the Mac's `mattpocock-skills` plugin, there before each start, so it needs nothing of code-factory's installed.

## A Linux worker in a container

`packaging/worker/` is a Debian image with `sshd`, `tmux`, `git`, `gh`, `node` and `claude`, for a user named `cf`. Node is nodejs.org's official Linux tarball for the image's CPU (amd64 or arm64), pinned by `NODE_VERSION` and its SHA-256s in the Dockerfile, with Debian's `libatomic1`, which the arm64 build needs; `packaging/worker_node_test.sh` checks the pin meets `engines.node` in `plugin/package.json`, the one place the minimum is set. The `stub` build has it too, so the plugin's scripts run in the test worker. Its sshd takes keys only and refuses forwarding of every kind (`AllowTcpForwarding no`), the way Fly Sprites refuse `ssh -R`, so nothing in code-factory can come to rely on it.

You need Docker: Docker Desktop, or [Colima](https://github.com/abiosoft/colima) (`brew install colima docker docker-buildx && colima start`). The image needs BuildKit, which both have.

```sh
make worker-dev
```

builds the image for this machine's CPU (`linux/arm64` on Apple Silicon) with the real `claude` and `gh`, and starts the container `code-factory-worker`. Its sshd listens on `127.0.0.1:2222` and lets in your `~/.ssh/id_ed25519.pub` (or `id_ecdsa.pub`, `id_rsa.pub`). Set `WORKER_PORT` or `WORKER_KEY` to change either:

```sh
make worker-dev WORKER_PORT=2223 WORKER_KEY=~/.ssh/other.pub
```

It then prints the block to add to `~/.ssh/config`:

```
Host cf-linux
  HostName 127.0.0.1
  Port 2222
  User cf
  IdentityFile ~/.ssh/id_ed25519
  IdentitiesOnly yes
  StrictHostKeyChecking accept-new
```

and how to sign in there once:

```sh
docker exec -it -u cf code-factory-worker gh auth login
docker exec -it -u cf code-factory-worker claude auth login
```

That signs in the default account (`~/.claude`). A named account uses the same folder under the worker's home as under this machine's (`workers.AccountFor`): `~/.claude-work` here is `/home/cf/.claude-work` in the container. Sign each one in too, ideally to the same login as here (the readiness check warns when the login differs):

```sh
docker exec -it -u cf -e CLAUDE_CONFIG_DIR=/home/cf/.claude-work code-factory-worker claude auth login
# or, once cf-linux is in ~/.ssh/config:
ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'
```

Then finish claude's first-run setup (theme, login method) for each account: with First run in Settings, or by running `claude` once interactively and typing `/exit`. `claude auth login` leaves that setup undone (no `hasCompletedOnboarding` in the account's `.claude.json`), and until it is done every interactive session in the folder opens on the welcome screen, so a job's prompt never runs. The readiness check reads `~/.claude.json` (the default account) or `<folder>/.claude.json` (a named one) for each signed-in account, without printing it, and reports `claude setup not finished for <account>` with the command, until it is done. Code Factory never writes that file.

```sh
docker exec -it -u cf code-factory-worker claude
docker exec -it -u cf -e CLAUDE_CONFIG_DIR=/home/cf/.claude-work code-factory-worker claude
# or: ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude'
```

A missing sign-in in Settings is one of the worker's problems (`workers.Problem`, a kind and its parts beside the text the CLI prints; the page writes the sentence, `web/src/WorkerProblems.tsx`). Its folder and this command, with claude's path as the check found it (an ssh command's PATH may lack `~/.local/bin`), are behind Show command; an account that is fine has a line with its login. A signed-out account's problem has a Sign in button: `login.Manager` runs `workers.LoginScript` over the worker's connection (`SSH.Cmd`, no tty), the link and code going through the console as for a local sign-in.

An unfinished first-run setup has a First run button: a terminal in the account's row (`GET /api/term/first-run`, `internal/firstrun`), on claude run over the worker's connection with a tty (`workers.FirstRunScript`), in no tmux. It lives as long as the page's socket. Every few seconds code-factory reads the account's `.claude.json` there, and ends the terminal and checks the worker again once claude has marked the setup finished. A watchdog beside claude ends it and removes its folder (`~/.code-factory/first-run/<id>`) when its connection goes, when code-factory asks, or when code-factory hasn't been heard from for a minute.

Check it with `ssh cf-linux 'tmux -V && gh auth status && claude auth status'`.

`cf`'s home is on the volume `code-factory-worker-home`, so the sign-ins, the clones and `claude`'s own updates survive a restart and a rebuild. The host key is on `code-factory-worker-hostkeys`, so ssh sees the same host after a rebuild. `make worker-dev-stop` removes the container and keeps both volumes; `make worker-dev` again picks them up. To start from nothing, remove the volumes too: `docker volume rm code-factory-worker-home code-factory-worker-hostkeys`.

## The worker tests

`internal/testworker` starts the same image built with `CLAUDE=stub`: the test harness's fakes stand in for `claude` (`internal/testharness/fakeclaude`, reporting a sign-in and running a session's hooks with the JSON Claude Code passes them) and `gh` (`internal/testharness/fakegh`, signed in as `worker`). `testworker.Start(t)` builds the image once per test binary, starts a container with a throwaway key and returns a `Worker`: an `Alias` and the SSH `Config` file that reaches it (`ssh -F <Config> <Alias>`). The container goes when the test ends. Each is labelled with the PID of the test binary that started it: an interrupted or terminated binary removes its own before exiting, every binary removes on start those whose binary is gone, and `make test-go` runs `cmd/testworker-sweep` after `go test` for a binary that died on a timeout. Containers of test runs still going, in other worktrees, are kept.

`testworker.StartBare(t)` starts a machine nobody has readied, from the same Dockerfile built with `CLAUDE=bare`: `sshd`, `apt`, `curl` and `sudo`, and no `tmux`, `git`, `gh`, `node`, `claude` or `ps`. Its sudo asks for a password unless `testworker.Passwordless` is given. It is for the tests of installing them ([ADR 0019](adr/0019-tools-are-installed-on-a-worker-on-a-click.md)). `nodejs.org`, `claude.ai`, `cli.github.com` and `download.docker.com` are a stand-in there, `internal/testharness/fakedownloads`, which listens on the machine itself under the real names and has the machine trust its certificates, so a test runs the very commands an operator sees and fetches nothing from the network. Files in `/run/fakedownloads` have it send a Node build with a wrong checksum, hang, or refuse. The distro's packages are empty ones in a repository on the machine's own disk, with no `gh` unless a test adds the repository that has it, and gh's and Docker's own repositories are signed ones (`packaging/worker/bare-packages.sh`), so apt itself is tested. dnf and Homebrew are tested only by their plans. Its `systemctl`, `loginctl` and `modprobe` note what they are asked and do little of it: `systemctl` masks a unit and won't start a masked one (`packaging/worker/stub-systemd.sh`). Its Docker packages are stand-ins, which start their daemons through Debian's own helpers as the real ones do: no test runs a real rootless daemon, Colima, or a reboot, so check those by hand on a real machine when the commands change.

The tests run with `make test-go`. Without Docker (or `ssh`, `ssh-keygen`) they skip; with `CODE_FACTORY_REQUIRE_WORKER` set they fail instead. CI's Test workflow sets it, and its Ubuntu runner has Docker. The first run pulls Debian and installs packages, which takes a minute; Docker's cache makes later runs quick.

Add a worker feature's cases to `internal/testworker`, or call `testworker.Start` from the package under test. Its job
test runs the real code-factory (the test harness) against the container: the readiness check, the clone, the copy of
code-factory's Linux build (`testharness.Options.LinuxBuild`) and plugin, the session in the worker's tmux, and its
Stop hook reaching this machine through the spool.

The server package's worker tests (`internal/server/workerjobs_test.go`) need no Docker: `testharness.Options.FakeWorker`
gives the server a fake `ssh` that runs each command here, in a home of its own and with a tmux server of its own, and
refuses forwarding of any kind. `Server.WorkerDown` makes that ssh stop getting through, as when a worker drops off,
while the worker's sessions and their hooks carry on; the container suite covers the same with `docker pause`.

## What a worker holds, and forwarding

A worker holds each account's Claude sign-in and a GitHub sign-in (gh's), which every job there runs with. The Worker sign-ins and security page on the site (`site/src/content/docs/docs/worker-sign-ins.md`, "What a worker holds") tells operators to scope that gh sign-in to the repos that may run on workers, to keep `ForwardAgent` off for the alias, and that `StrictHostKeyChecking accept-new` trusts the first host key the alias shows. The console's Sign in takes GitHub's one-time code (`workers.GitHubLoginScript`) or a pasted token (`workers.GitHubTokenScript`, on gh's standard input), and the readiness check asks GitHub which repos the sign-in can push to (`internal/workers/push.go`).

code-factory needs no forwarding of any kind (ADR 0007), and its own connections forward nothing, whatever the alias's `~/.ssh/config` entry says: `SSH.args` in `internal/workers/workers.go`, which every connection to a worker goes through (the readiness check, the `ssh -v` that reads what a connection negotiates (`internal/workers/algorithms.go`), `Run`, `Cmd`, a terminal's attach with `-t`), adds `-o ForwardAgent=no -o ForwardX11=no -o ClearAllForwardings=yes`, and options on the command line override the config. `ssh -G` (`SSH.target`) and `ssh -O stop` (`SSH.Close`) reach no worker and don't carry them. The commands code-factory only shows for the operator to run (signing in, finishing claude's first-run setup) are plain `ssh -t <alias> …` and follow the alias.

The test harness's fake ssh refuses forwarding but takes those three options, and the server tests check they are on every call in its `ssh.log`; `internal/workers` checks them in its own fake ssh's calls. `internal/testworker`'s `TestAWorkerWhoseAliasForwardsStillRunsAJob` gives the container's alias `ForwardAgent`, `ForwardX11` and a `RemoteForward` with `ExitOnForwardFailure yes`, which real ssh would fail on, and runs a job there. `testworker.Worker.Command` carries the same options.

## A macOS worker on this Mac

A container can't be a macOS worker. Use a second macOS user instead, reached over Remote Login:

1. In System Settings → Users & Groups, add a standard user, such as `cfworker`.
2. In System Settings → General → Sharing, turn on Remote Login, and allow `cfworker` (or all users).
3. Let your key in: `sudo mkdir -p ~cfworker/.ssh && sudo cp ~/.ssh/id_ed25519.pub ~cfworker/.ssh/authorized_keys && sudo chown -R cfworker:staff ~cfworker/.ssh && sudo chmod 700 ~cfworker/.ssh && sudo chmod 600 ~cfworker/.ssh/authorized_keys`.
4. Add the alias to `~/.ssh/config`:

   ```
   Host cf-mac
     HostName localhost
     User cfworker
     IdentityFile ~/.ssh/id_ed25519
     IdentitiesOnly yes
   ```

5. Make sure `tmux`, `git`, `gh` and `claude` are on the PATH of a command run over ssh, which reads only `~/.zshenv`: for Homebrew's, add `eval "$(/opt/homebrew/bin/brew shellenv)"` to `cfworker`'s `~/.zshenv`, and install `claude` as `cfworker` (its installer puts it in `~/.local/bin`; add `export PATH="$HOME/.local/bin:$PATH"` to `~/.zshenv` too). Check with `ssh cf-mac 'tmux -V && gh --version && claude --version'`, then sign in as `cfworker`: `ssh -t cf-mac gh auth login` and `ssh -t cf-mac claude auth login`, and for each named account `ssh -t cf-mac 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'` (its folder under `cfworker`'s home). Then finish each account's first-run setup: `ssh -t cf-mac claude` and `ssh -t cf-mac 'CLAUDE_CONFIG_DIR=~/.claude-work claude'`, go through it and `/exit` (else the check says `claude setup not finished`).

**Don't use your own user as a worker** (`ssh localhost`). It would share your tmux server and its `code-factory` session, the loopback and your sign-ins with this machine's code-factory, so worker bugs (a window in the wrong tmux, a hook reaching the local server, a missing sign-in) would pass unseen. A second user has its own home, tmux server, Keychain, clones and sign-ins.

`claude` keeps its sign-in in the login Keychain, which an ssh session may not be able to unlock. Check that the sign-in is seen over ssh: `ssh cf-mac 'claude auth status'`. If it says you're signed out, sign in again from that ssh session.

To drop the shared connection code-factory keeps to the worker, `ssh -O exit cf-mac`; to stop the worker altogether, turn off Remote Login.

## A Fly Sprite as a remote Linux worker

A [Fly Sprite](https://sprites.dev) is a Linux sandbox on the Internet that you reach over SSH. CI doesn't use Sprites; they are for trying a remote worker by hand.

1. Put the organization on Sprites 2, and create the Sprite with flyctl's `fly sprites` (the old `sprite` CLI doesn't work on Sprites 2):

   ```sh
   fly sprites create NAME -o ORG --max-cpus 4 --max-ram-gb 8 --idle-timeout 1h --skip-console
   ```

   On a Sprites 1 organization, SSH accepts the key and then closes every session with no message, and the `--max-*` and `--idle-timeout` flags are ignored. `fly sprites ssh-keys list -o ORG` refuses on Sprites 1. To turn Sprites 2 on: the Fly.io dashboard, the organization's **Sandboxes** section, **Turn on Sprites 2** (org admins only; Fly's docs say the org's Settings page, which doesn't have it). Sprites made before stay on Sprites 1: destroy and recreate them.
2. Add the alias to `~/.ssh/config`, with the Sprite's name and the organization's slug as `fly` prints it ("in organization …"), which can differ from the name `fly orgs list` shows (such as `personal`):

   ```
   Host cf-sprite
     HostName sprites.dev
     User NAME--default--ORG
     IdentityFile ~/.ssh/id_ed25519
     IdentitiesOnly yes
     StrictHostKeyChecking accept-new
   ```

   (or use `ssh NAME--default--ORG@sprites.dev` directly, and name that in the alias). `StrictHostKeyChecking accept-new` is needed when the first connection comes from a non-interactive shell (code-factory's `BatchMode=yes`); without it, that fails with `Host key verification failed`.
3. Approve the key once, in a terminal: the first `ssh cf-sprite` says `first-time key: run "ssh ORG@sprites.dev" once to approve this key`. Running that prints a code and a URL; enter the code in the browser. This is once per organization, not per Sprite. After that it connects with no prompt.
4. Install Node, then sign in. The Sprites 2 default image already has `tmux`, `git`, `gh` and `claude`. Check `ssh cf-sprite node --version`: the readiness check wants `engines.node` from `plugin/package.json` (26.15.1 or later) and says `node >=26.15.1` until it is there. If it is missing or older, unpack nodejs.org's Linux tarball into `~/.local`, which needs no sudo: `ssh cf-sprite 'mkdir -p ~/.local && curl -fsSL https://nodejs.org/dist/v26.15.1/node-v26.15.1-linux-x64.tar.xz | tar -xJ -C ~/.local --strip-components=1'` (an arm64 machine takes `linux-arm64` and needs `libatomic1`). Install the commands any repo lists under **Commands its jobs need on a worker** (such as `go`, `make`) the same way: that setting only checks for them and installs nothing, and a Sprite lacking one runs none of that repo's jobs. If `ssh cf-sprite gh --version` shows an old distro build (Ubuntu 24.04 ships 2.45), install `gh` from GitHub's apt repository instead: `ssh cf-sprite 'sudo mkdir -p -m 755 /etc/apt/keyrings && curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg | sudo tee /etc/apt/keyrings/githubcli-archive-keyring.gpg >/dev/null && sudo chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" | sudo tee /etc/apt/sources.list.d/github-cli.list >/dev/null && sudo apt-get update && sudo apt-get install -y gh'`. In a terminal: `ssh -t cf-sprite gh auth login` (GitHub.com, HTTPS, web browser; open https://github.com/login/device on this machine and wait for "Logged in as …"), then `ssh -t cf-sprite claude auth login`, and for each named account `ssh -t cf-sprite 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'`. Then run `claude` once interactively for each account (`ssh -t cf-sprite 'CLAUDE_CONFIG_DIR=~/.claude-work claude'`): pick a theme, sign in again if it asks, `/exit`. Do the same for the default account (`ssh -t cf-sprite claude`). `claude auth login` alone leaves first-run setup unfinished: the readiness check then says `claude setup not finished for the <name> account`, and the worker gets no jobs. The image sets the git author to `Sprite <noreply@sprites.dev>`; set your own with `git config --global` if jobs' commits should carry it.
5. Keep `auto_idle` on, with an `--idle-timeout` (step 1 sets 1h). code-factory lets a Sprite with no jobs sleep: it shows Asleep, gets no checks, use or memory-pressure readings, and its shared connection is closed (`ssh -O stop`) once its last job ends, so it suspends at its idle timeout. One whose last check found it not ready gets no jobs and no checks until **Check again** in Settings › Workers checks it again: a periodic check would keep it awake. A job's start checks it first, which wakes it. A job's tmux session doesn't count as a connection, so while this machine sleeps a job keeps running for about the idle timeout after code-factory's last connection, then pauses until code-factory reconnects; set the timeout to cover this machine sleeping. That pause now happens only when the Sprite can't hold itself awake (step 6).
6. Install `fly` on the Sprite (`ssh cf-sprite 'curl -fsSL https://fly.io/install.sh | sh'`, which puts it in `~/.fly/bin`) and sign in to `fly` on this machine. While a Sprite has jobs it holds itself awake: each job's start, beside the start itself, bumps `~/.code-factory/keep-awake.gen` and starts a loop in the tmux session `code-factory-hold` if none runs (a running loop that sees the bump holds at once, and one that was releasing holds again rather than end) on the jobs' tmux server there (`internal/workers/hold.go`), which runs `fly sprites keep-awake NAME --for 1h` every 20 minutes while a job window is live (not the `home` window, a dead pane or a blank terminal) and `--release` once none is, then ends; its log is `~/.code-factory/keep-awake.log`. Its token is `~/.code-factory/sprite-token` (mode 600), put there by the first job's start: `fly tokens create sprites --org ORG --sprite NAME --name code-factory-NAME` from this machine's login, or, only when that fails, `SPRITE_TOKEN` from code-factory's environment (jobs on the Sprite can read the file, so the narrowed token comes first). Three holds in a row that fail (a minute apart) leave `~/.code-factory/keep-awake.refused`: the token then doesn't count (readiness and the next start treat the Sprite as having none, so the start mints a new one), and the next hold that takes removes it. A running job needs no other start: the read of a worker's jobs every 2 seconds looks for that file too, and has a new token put there and the loop's generation bumped (`internal/workers/holdrenew.go`). When none can be given, or the new one is refused too, it tries again after 2 minutes, then twice as long each time, up to an hour, and the readiness note shows until a token works. With no `fly` on the Sprite, none is minted. After a refused hold `SPRITE_TOKEN` isn't used again (it may be the token refused): only a `fly` login here replaces it, and without one the readiness note shows. When the Sprite can't hold itself awake (no `fly` there, a user that isn't `NAME--default--ORG`, or no token there and neither `SPRITE_TOKEN` nor a `fly` login here), its readiness has a note, not a missing item.

Sprites refuse `ssh -R`, which is why a worker's hooks go to a spool file on the worker rather than back over a tunnel (ADR 0007).
