---
title: Reference
searchTitle: Code Factory commands, flags, config file and repo settings
description: Every code-factory command and flag, each field of the config file and each of a repo's settings, with its default and where it is in Settings.
---

Look up a command, a flag or a setting here. You need none of it to use Code Factory: the console's **Settings** (the gear
at the top right) covers most of it, and the tables say where. The other pages explain what each thing is for.

## Startup flags

`code-factory` with no command starts Code Factory in a terminal
[instead of the menu bar app](/docs/install/#first-launch), and prints the console's link. These flags are for that: the
app opens without any. One dash or two is the same, here and on every command.

| Flag | Default | What it does |
| --- | --- | --- |
| `-dir <folder>` | `~/.config/code-factory` | The folder for [everything Code Factory keeps](/docs/updating/#where-code-factory-keeps-its-state). |
| `-config <file>` | `config.json` in `-dir` | The [config file](#the-config-file). |
| `-listen <address:port>` | `127.0.0.1:7390` | Where this Mac's own console listens. Only a loopback address is accepted: other devices come in through [remote access](/docs/remote-access/). |
| `-remote-bind <address>` | Every interface | The address remote access listens on when it's on, without a port. Behind a [tunnel on this Mac](/docs/cloudflare-tunnel/), the Internet level ignores it and listens on this Mac only. |
| `-refresh <time>` | `3m` | How often the queues and open pull requests are read from GitHub, such as `90s` or `10m`. |
| `-tmux-socket <name>` | `auto` | The tmux server jobs on this Mac run on. `auto` is one of their own, `tmux -L code-factory`, unless jobs from an older version still run on the default server. `default` is your default server, and any other name is `tmux -L <name>`. |
| `-ssh <program>` | `ssh` | The SSH program that reaches [workers](/docs/workers/). |
| `-ssh-config <file>` | `~/.ssh/config` | Your SSH config, which Code Factory's own config for workers includes. |
| `-worker-path <folders>` | The usual ones | What goes in front of a worker's `PATH` for Code Factory's commands there, separated by colons. It replaces the usual ones, `~/.local/bin`, `~/bin`, `/usr/local/bin` and Homebrew's, so list those you still need. Write the worker's home folder as `$HOME`, not `~`, and put it all in single quotes: `'$HOME/tools/bin:$HOME/.local/bin:/usr/local/bin'`. |
| `-menubar` | Off | Run as the menu bar app, on macOS. |
| `-version` | | Print the version and exit. |

`code-factory -h` lists a few more, which are only for Code Factory's own tests and development.

## Commands

A command does what the console on this Mac does, from a terminal. A running Code Factory takes its change in within
seconds. `code-factory remote` or `code-factory workers` alone prints its usage.

### Flags for every command

| Flag | Default | What it does |
| --- | --- | --- |
| `-dir <folder>` | `~/.config/code-factory` | Code Factory's folder. Give it if you start Code Factory with another one. |
| `-config <file>` | `config.json` in `-dir` | The config file. |

### code-factory remote

[Remote access](/docs/remote-access/) and its passkeys. Changes made here apply directly, with nothing to confirm.

| Command | What it does |
| --- | --- |
| `code-factory remote status` | Say which level is on. |
| `code-factory remote setup --hostname <name>` | Set up the Internet level, with the flags below. What you leave out stays as it is. The first setup turns on LAN + Internet. |
| `code-factory remote terminal on\|off` | Let other devices use the live terminal, or not. |
| `code-factory remote confirm` | Show the change waiting from the console, and apply it after a `y`. |
| `code-factory remote rotate` | Make a new remote token, which [signs out](/docs/remote-access/#signing-every-device-out) every device that used the old one. |
| `code-factory remote enroll` | Print an enrollment link and its QR code, for one device to [add a passkey](/docs/remote-access/#adding-a-passkey). It needs the Internet level on. |
| `code-factory remote passkeys` | List the passkeys, waiting ones too, with their IDs. |
| `code-factory remote approve <id>` | Let a waiting passkey sign in. Check first that its ID is the one the device shows. |
| `code-factory remote deny <id>` | Discard a waiting passkey. |
| `code-factory remote revoke <id>` | Remove a passkey and end its sessions. |
| `code-factory remote relay on\|off` | Turn the [Relay level](/docs/code-factory-cloud/#the-relay-level) on or off. |

`remote setup` takes these flags:

| Flag | At first | What it sets |
| --- | --- | --- |
| `--hostname <name>` | | The public name devices open. Always needed. |
| `--port <port>` | 443 | The port devices open. |
| `--listen-port <port>` | The same as `--port` | The port this Mac listens on, when the router forwards to another one. `0` goes back to the same port. Behind a tunnel it must be 1024 or above, and is 8443 when left out with a public port below that. |
| `--tunnel on\|off` | `off` | Whether a [tunnel on this Mac](/docs/cloudflare-tunnel/) brings the traffic. |
| `--cert <file>` | | Your own certificate, with `--key`. |
| `--key <file>` | | The certificate's key. |
| `--auto-cert` | | Go back from your own files to the automatic certificate: Let's Encrypt's, or behind a tunnel one Code Factory makes. |
| `--lets-encrypt` | | The same, but refused behind a tunnel. |

Give only one of `--auto-cert`, `--lets-encrypt`, or `--cert` with `--key`.

### code-factory workers

[Workers](/docs/workers/), as in **Settings › Workers**.

| Command | What it does |
| --- | --- |
| `code-factory workers list` | List the workers, each checked now, and this Mac's own numbers. |
| `code-factory workers add <alias>` | Add a worker by its `Host` in `~/.ssh/config`, and check it. It takes `-sessions` and `-implementers`: a number left out is [suggested](/docs/add-a-worker/#the-suggested-numbers) from its memory and CPUs. |
| `code-factory workers test <alias>` | Check whether a worker is [ready](/docs/worker-troubleshooting/#readiness). The exit code is 1 when it isn't. |
| `code-factory workers set <alias>` | Change a worker's `-sessions`, `-implementers` or both. |
| `code-factory workers remove <alias>` | Remove a worker. It is refused while the worker has live jobs or open terminals. |
| `code-factory workers machine` | Change this Mac's own `-sessions`, `-implementers` or both. |

| Flag | What it does |
| --- | --- |
| `-sessions <n>` | [Sessions at once](/docs/where-jobs-run/#slots-on-each-machine) on the machine, across every repo: 1 or more. For this Mac, `0` is no cap. |
| `-implementers <n>` | Implementers at once in each job there: 1 to 10, or `0` for the default, 5. |
| `-ssh <program>` | As the [startup flag](#startup-flags). Give it if you start Code Factory with it. |
| `-ssh-config <file>` | The same. |
| `-worker-path <folders>` | The same. |

### code-factory cloud

This Mac's sign-in to [Code Factory Cloud](/docs/code-factory-cloud/).

| Command | What it does |
| --- | --- |
| `code-factory cloud sign-in` | Sign this Mac in, with a code to enter on GitHub. |
| `code-factory cloud status` | Show the account, and what it includes. |
| `code-factory cloud sign-out` | Sign this Mac out. |

## The config file

`~/.config/code-factory/config.json` holds your repos, accounts, workers and remote access. The setup wizard writes it, and
so does each change in **Settings**. You can edit it by hand:

- **Repos, accounts, `claude`, the defaults and `skipCloseTerminalConfirm`**: quit Code Factory first, and open it again after. It reads them
  only as it starts, and a change in the console meanwhile would write over yours.
- **`workers`, `remote` and this Mac's own numbers**: a running Code Factory takes these in within seconds.

A field you leave out gets its default, and one Code Factory doesn't know is dropped at the next save. If the file has a
mistake when Code Factory starts, nothing runs and the console says what is wrong: fix it and click **Reload**.

```json
{
  "claude": "~/.local/bin/claude",
  "accounts": [{ "name": "work", "configDir": "~/.claude-work" }],
  "repos": [
    { "name": "acme/shop", "folder": "~/code/shop", "account": "work", "sessionsAtOnce": 2 }
  ]
}
```

In the tables, **Off** is `false` in the file and on is `true`. A dot is a field inside another, and `[]` is each entry of a list: `repos[].labels.ready` is `ready`, in
`labels`, in an entry of `repos`.

### General

| Field | In Settings | Default | What it is |
| --- | --- | --- | --- |
| `claude` | Not there | `claude` | The Claude Code program jobs run: a path, or a name on your `PATH`. |
| `defaultModel` | **Repos › Default model** | `opus` | The [model](/docs/concepts/jobs/#which-model-a-session-runs-on) sessions start on in every repo without its own: `opus` or `sonnet`. |
| `skipCloseTerminalConfirm` | Not there: **Don't show this again** in the dialog | Off: it asks | [Close a terminal](/docs/concepts/terminals/#closing-a-terminal) without asking first, on every device. |
| `defaultAccountUsageCap` | **Accounts › Usage cap**, on the default account | `70` | The default account's [usage cap](/docs/concepts/accounts-and-usage/#usage-and-the-usage-cap), 1 to 100 percent. |
| `machineSessionsAtOnce` | **Workers › The Mac › Sessions at once** | `0`, no cap | How many jobs hold a [slot on this Mac](/docs/where-jobs-run/#slots-on-each-machine) at once, across every repo. The setup wizard suggests a number. |
| `machineImplementersAtOnce` | **Workers › The Mac › Implementers at once** | `5` | How many implementer subagents a job on this Mac runs together, 1 to 10. The setup wizard suggests a number. |
| `nightHours.from` | **Wall display › Night hours › From** | None: off | When [night hours](/docs/wall-display/#dimming-it-at-night) start, in which wall displays dim: a time such as `"22:00"`, by this Mac's clock. |
| `nightHours.to` | **Wall display › Night hours › To** | None: off | When they end, such as `"07:00"`: needed with `from`, and a different time. |
| `wallDisplayTheme` | **Wall display › Light or dark** | None: each matches its device | Whether every [wall display](/docs/wall-display/#light-or-dark) is `light` or `dark`. |

### Accounts

`accounts` lists the [named accounts](/docs/concepts/accounts-and-usage/#accounts). The default account isn't in it. All of
these are in **Settings › Accounts**.

| Field | In Settings | Default | What it is |
| --- | --- | --- | --- |
| `accounts[].name` | **Name** | None: needed | Up to 40 letters, digits, `-` and `_`, but not `default`. |
| `accounts[].configDir` | **Config folder** | None: needed | The account's Claude config folder, such as `~/.claude-work`. It can't be `~/.claude`, or another account's. |
| `accounts[].usageCap` | **Usage cap** | `70` | As `defaultAccountUsageCap`, for this account. |

### Workers

`workers` lists your [workers](/docs/workers/). Add them in the console or with `code-factory workers add`, which also check
the machine, rather than here.

| Field | In Settings | Default | What it is |
| --- | --- | --- | --- |
| `workers[].alias` | **Name** or **SSH alias**, in **Workers › Add a machine** | None: needed | The worker's name: its `Host` in `~/.ssh/config`, unless it has an `address`. |
| `workers[].sessionsAtOnce` | **Sessions at once**, in the worker's details | None: needed | How many jobs hold a slot there at once, across every repo: 1 or more. |
| `workers[].implementersAtOnce` | **Implementers at once**, in the worker's details | `5` | How many implementer subagents a job there runs together, 1 to 10. |
| `workers[].address.host` | **Address**, in **Workers › Add a machine** | None | The host name or IP address of a worker added by its address. |
| `workers[].address.user` | **User**, there too | None | The user to sign in as. |
| `workers[].address.port` | **Port**, there too | 22 | Its SSH port. |
| `workers[].address.hostKey` | Confirmed as you add it | None | The host key you confirmed, the only one it may answer with. |

Code Factory keeps these for itself. Leave them as they are:

| Field | What it is |
| --- | --- |
| `workers[].settingUp` | The worker's setup isn't finished, so it takes no jobs until you click **Finish**. |
| `workers[].suggestNumbers` | Its numbers are to be set at the first check that reads its memory and CPUs. |
| `workers[].added` | When it was added. |
| `workers[].numbersChanged` | When its numbers last changed. |
| `workers[].wallDisplay.link` | When the display link was made that its [wall display](/docs/wall-display/#on-a-worker-from-settings) last got. |
| `workers[].cloud` | How a [cloud worker](/docs/code-factory-cloud/#cloud-workers) is reached. |

### Remote access

`remote` is [remote access](/docs/remote-access/). All of these are in **Settings › Remote access**, but for the LAN
level's port.

| Field | In Settings | Default | What it is |
| --- | --- | --- | --- |
| `remote.lan.enabled` | **On this network** | Off | The LAN level. |
| `remote.lan.port` | Not there | `7391` | The LAN level's port. |
| `remote.internet.enabled` | **Your own hostname** | Off | The Internet level. |
| `remote.internet.hostname` | **Hostname** | None | The public name devices open. |
| `remote.internet.port` | **Advanced › Port** | `443` | The port devices open. |
| `remote.internet.listenPort` | **Advanced › Port on the Mac** | The same as `port` | The port this Mac listens on. |
| `remote.internet.certFile` | **Advanced › Certificate file** | None: an automatic certificate | Your own certificate, by its path on this Mac. |
| `remote.internet.keyFile` | **Advanced › Key file** | None | The certificate's key. |
| `remote.internet.trustForwardedFor` | **Reaches the Mac through** | Off, **Router** | On is **Tunnel**: a [tunnel on this Mac](/docs/cloudflare-tunnel/) brings the traffic. |
| `remote.allowTerminal` | **Allow the live terminal from other devices** | Off | Whether other devices can use the live terminal, and [what goes with it](/docs/remote-access/#what-a-remote-device-can-and-cant-do): signing an account in and adding a repo. |
| `remote.relay.enabled` | **Relay** | Off | The [Relay level](/docs/code-factory-cloud/#the-relay-level). |
| `remote.relay.cloudAddress` | Not there | `https://app.codefactory.cloud` | The address of [Code Factory Cloud](/docs/code-factory-cloud/). It is for Code Factory's own development: leave it out. |

## A repo's settings

Open a repo's settings with the gear by its name, or in **Settings › Repos**. In the config file they are the repo's entry in
`repos`. **Add repo** asks for the first few; the rest start at their defaults.

| Field | In the repo's settings | Default | What it is |
| --- | --- | --- | --- |
| `repos[].name` | Not there: given in **Add repo**, or read from the folder | None: needed | The repo on GitHub, as `owner/name`. |
| `repos[].folder` | **Folder**, or **Clone** without one | Left out: Code Factory's own clone | Its checkout on this Mac, or nothing for [a clone Code Factory makes](#a-repo-with-no-folder). |
| `repos[].sessionsAtOnce` | **Sessions at once** | `1` | How many of its jobs hold a [slot](/docs/concepts/jobs/#slots-how-many-run-at-once) at once, on every machine together. |
| `repos[].issuesPerGroup` | **Issues per group** | `5` | How many of the oldest ready issues an [issue group](/docs/concepts/queue/#issue-groups) starts from, 1 to 10. |
| `repos[].account` | **Account**, once you have more than one | Empty: the default account | The [account](/docs/concepts/accounts-and-usage/#which-account-a-job-runs-on) its jobs run on. |
| `repos[].onlyAssignedToMe` | **Only assigned to me** | Off | Pick only issues and specs assigned to the GitHub user signed in to `gh`. **Start triage** [assigns that user](/docs/concepts/terminals/#triage-terminals) an issue that has no assignee. |
| `repos[].autoRunsOn` | **Where jobs run**, once you have a worker | `["mac"]` | [The kinds of machine Auto starts its jobs on](/docs/where-jobs-run/#which-jobs-run-on-a-worker), in the order it tries them: a list of `mac` (**The Mac**), `my-workers` (**My workers**) and `cloud-workers` ([**Cloud workers**](/docs/code-factory-cloud/#cloud-workers)), such as `["my-workers", "mac"]`. A kind left out is off. At least one, and none twice. It replaces `whereJobsRun`, which is read only when this is missing. |
| `repos[].neverUseWorkers` | **Never use workers**, once you have a worker | `true`, or `false` when `autoRunsOn` has workers | [Keep everything of the repo's off workers](/docs/where-jobs-run/#never-use-workers), what you start by hand too. It can't be on unless `autoRunsOn` is `["mac"]`. |
| `repos[].workerTools` | **Commands its jobs need on a worker**, once you have a worker | None | [Commands a worker must have](/docs/where-jobs-run/#tools-a-repo-needs) to run its jobs, such as `["go", "make"]`. |
| `repos[].workerToolInstalls` | **Install commands**, under that list | None | [Your own command](/docs/where-jobs-run/#your-own-install-commands) that installs one of `workerTools` on a worker, by its name, such as `{"just": "brew install just"}`. Plain text, shown on devices with remote access: put no secret in it. |
| `repos[].labels.ready` | **Ready label** | `ready-for-agent` | The [label](/docs/prepare-your-work/) on issues that are ready to build. |
| `repos[].labels.inProgress` | **In-progress label** | `in-progress` | The label Code Factory puts on what it is building. |
| `repos[].labels.triage` | **Triage label** | `needs-triage` | The label on issues waiting for [triage](/docs/concepts/queue/#the-triage-queue). |
| `repos[].labels.human` | **Human label** | `ready-for-human` | The label on issues [a person has to do](/docs/concepts/queue/#human-and-waiting-issues). No job starts on one. It can't be the ready, in-progress or waiting label. |
| `repos[].labels.waiting` | **Waiting label** | `waiting` | The label on issues that [wait for something outside the repo's issues](/docs/concepts/queue/#human-and-waiting-issues). No job starts on one. It can't be the ready, in-progress or human label. |
| `repos[].skipLabels` | **Skip labels** | None | Labels that [keep an issue out](/docs/concepts/queue/#what-keeps-an-issue-out) of the queue, such as `["blocked"]`. |
| `repos[].merge` | **Merge** | `ask` | `ask` waits for your **Merge** click, and `auto` merges once the gate passes ([Ask or Auto](/docs/concepts/merging/#ask-or-auto)). |
| `repos[].model` | **Model** | Empty: **Default** | `opus` or `sonnet` for this repo, instead of `defaultModel`. |

A repo's **Auto** switch is on its card, not in its settings or the config file. It is off when you add a repo.

### A repo with no folder

A repo [added by its GitHub name](/docs/prepare-your-work/#add-a-repo) has no `folder` in the config file, and you can leave
it out by hand too. The repo then runs on this Mac from a clone of its own, at `~/code-factory/<owner>/<repo>`. The first
job or terminal that starts on this Mac makes the clone, so that start takes longer: its button and the repo's card say it
is cloning. Others started there meanwhile wait for the same clone. A repo whose work all runs on workers never gets one
here.

- The clone fetches and pushes over HTTPS with `gh`'s sign-in, so it needs no SSH key. That is set in the clone alone: your
  own git settings stay as they are.
- A checkout of the same repo that is already there is used as it is. If anything else is there, starts are refused with its
  path, and it is left alone.
- If the clone fails, or takes more than an hour, a job fails with what `gh` and git said or that the time was up, and a
  terminal doesn't open. The next start tries again.
- Quitting Code Factory stops a clone under way, and the starts that wait for it. The next start makes it again.
- You can delete the clone when nothing in it is unsaved or unpushed: the next start makes it again. Removing the repo from
  Code Factory leaves the clone on disk.

### Switch between a folder and a clone

On this Mac, open the repo's settings and change **Use a folder I already have**:

- **Untick it** to go from your folder to Code Factory's own clone. **Clone** shows where that is.
- **Tick it** to go back, and give the **Folder**: a checkout of the same repo.

Then click **Save**. The next job or terminal that starts on this Mac uses the new place, and makes the clone if there is
none. Running jobs and open terminals stay where they started, and are cleaned up there. The switch deletes nothing: your
folder, or the clone, stays on disk.
