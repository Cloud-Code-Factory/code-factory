---
title: Updating and uninstalling
description: How Code Factory tells you about a new release and updates with brew, what happens to running jobs, how to uninstall it, and where it keeps its state.
---

## Updating

Code Factory checks for a new release when it starts and once a day after, using your `gh` sign-in. When one is out,
the console shows a banner at the top: "Code Factory vX.Y.Z is available (you have vA.B.C)", with a **Release notes**
link that opens the new version's entry on the [Release notes](/docs/release-notes/) page. (For a pre-release, which
that page leaves out, it opens the release on GitHub.) A development build (version `dev`) never checks, and if the
check can't reach GitHub (offline, or `gh` not signed in) Code Factory notes it once in its log and shows nothing.

### Update from the console

When Code Factory was installed with brew's cask, the banner has an **Update** button. It runs

```sh
brew update && brew upgrade --cask cloud-code-factory/tap/code-factory
```

for you and shows what brew says. The cask's full name matters: Homebrew loads software from a tap that isn't its own
only once you trust it, and naming Code Factory in full trusts it, and nothing else in the tap. `brew update` comes first so brew sees the new release even when it pulled the tap
only a little earlier; if it fails, the upgrade still runs. If brew finds nothing to upgrade, the banner says the tap
isn't at the new release yet: try again in a few minutes. If brew fails, the banner shows its output, Code Factory keeps running the version
you have, and **Try again** runs it again. If it works, Code Factory restarts on the new version, on the same address,
and the console reloads once it's back:

- The menu bar app quits and opens again from `/Applications`.
- `code-factory` in a terminal starts again in the same terminal, with the same options.

If Code Factory isn't back within two minutes, the console says it can't reach it, as it does whenever Code Factory
is down, and still reloads once it's back.

The button shows only on this Mac's console. A remote device sees the banner and the command, not the button, and whether an
update is running or failed, but not brew's output. A copy
of the app not installed by brew (such as one built from source with `make install-app`) gets the command too, not the
button.

### Update from the menu bar

The menu bar menu has **Check for updates…**, which checks right away. While it checks, the item reads "Checking for
updates…". Then:

- If you're on the latest release, the menu says "Code Factory vX.Y.Z is up to date".
- If a new release is out, **Update to vX.Y.Z** appears. It runs `brew update && brew upgrade --cask cloud-code-factory/tap/code-factory`, as the
  console's **Update** button does, and the menu shows "Updating to vX.Y.Z…". Once brew is done, Code Factory quits
  and opens again from `/Applications` on the new version. If brew fails, the menu shows brew's error, Code Factory
  keeps running the version you have, and **Update to vX.Y.Z** tries again.
- If the check fails (offline, or `gh` not signed in), the menu says why, and nothing else changes.

The daily check updates the menu too: when it finds a new release, **Update to vX.Y.Z** appears without you asking.

A copy of the app not installed by brew's cask shows the new version and the command to run instead, and choosing it
opens the same release notes as the console's link. A development build has **Check for updates… (dev build)**, disabled. If another Code
Factory is already running with the same folder, the menu asks that one to check and to update. If another program (or
a Code Factory too old to prove it uses your folder) has the console's address, the menu says so instead and offers no
console: quit that program, then open Code Factory again.

### Update by hand

Run the same command in a terminal:

```sh
brew update && brew upgrade --cask cloud-code-factory/tap/code-factory
```

(A plain `brew upgrade` updates it too, along with everything else brew installed.)

Brew replaces **Code Factory.app** in `/Applications` while it runs. Then quit Code Factory from its menu bar menu
(**Quit Code Factory**) and open it again, to run the new version. The menu bar menu and the console show the version
you're running.

### Running jobs survive an update

Each job's session runs in tmux, not inside the app, so jobs keep running while brew upgrades the app, and while
Code Factory restarts. The jobs call Code Factory through `/Applications/Code Factory.app` or the `code-factory`
command, and brew replaces both in place, so nothing a running job uses goes missing. When Code Factory starts again,
it finds its running jobs and carries on with them.

### Workers update themselves

You never update a [worker](/docs/workers/) by hand, and brew doesn't touch it. Each time a job starts or a blank terminal
opens on a worker, Code Factory copies over its binary and plugin for the version this Mac runs, and for a Claude session
this Mac's `mattpocock-skills` plugin, if the worker doesn't have them yet, so the first one after an update waits while that copy is made. A worker's jobs that were running
before the update carry on with the version they started on.

## Uninstalling

Quit Code Factory from its menu bar menu, then:

```sh
brew uninstall --cask code-factory
```

This removes the app and the `code-factory` command. If Open at login was on, macOS drops the app from your login
items along with it. It leaves your settings and state, so a later install picks up where you left off. To remove those too:

```sh
brew uninstall --cask --zap code-factory
```

`--zap` removes `~/.config/code-factory`, the Code Factory Cloud token and the relay key with it. It doesn't revoke
the token at Code Factory Cloud or cancel your account: run `code-factory cloud sign-out` before you uninstall to
revoke it, and cancel on your account page.

Stop any running jobs in the console before you uninstall: they run Code Factory's command, which the uninstall
removes. Brew doesn't remove tmux, gh or node, which other tools may use; remove them with `brew uninstall` if you
want them gone.

A [wall display](/docs/remote-access/#on-a-worker-from-settings) set up on a worker stays there, with its autostart entry
and the page that holds the display token. Remove it in **Settings › Workers** before you uninstall.

## Where Code Factory keeps its state

Everything Code Factory keeps is in one folder: `~/.config/code-factory`. The menu bar app and `code-factory` in a
terminal share it.

| In `~/.config/code-factory` | What it is |
| --- | --- |
| `config.json` | Your config: the repos, the accounts and their settings. |
| `state.json` | The jobs, your skips and what the console remembers. |
| `token` | The token in the console's link. |
| `code-factory.log` | The menu bar app's log (**Show log** in its menu opens it). |
| `plugin/` | Code Factory's Claude Code plugin, written out for the version you run. |
| `cloud-token` | This Mac's Code Factory Cloud sign-in, once you [sign in](/docs/remote-access/#signing-in-to-code-factory-cloud). |
| `relay-key.pem`, `relay-cert.pem` | The [Relay level](/docs/remote-access/#the-relay-level)'s key, made on this Mac, and its certificate. |
| `tunnel-ca.pem`, `tunnel-ca-key.pem`, `tunnel-cert.pem`, `tunnel-key.pem` | The local CA and the certificate Code Factory makes for the [Internet level](/docs/remote-access/) behind a tunnel, with their keys. Your tunnel's config names `tunnel-ca.pem`. |

Your repos' checkouts, your Claude Code sign-ins and your GitHub sign-in live outside this folder: uninstalling,
even with `--zap`, leaves them alone.

## Starting fresh

To set Code Factory up again from the beginning:

1. Stop any running jobs in the console: a fresh start forgets them.
2. Quit Code Factory from its menu bar menu.
3. Move `~/.config/code-factory` aside (or delete it):

   ```sh
   mv ~/.config/code-factory ~/.config/code-factory.old
   ```

4. Open Code Factory again. With no config, the console shows the setup wizard, as it did the first time.

If only your config is the problem (Code Factory says the config file failed to load), you don't need to start over:
the console's setup screen offers **Reload**, once you've fixed the file, or **Start fresh**, which runs the setup
wizard and replaces only `config.json`.
