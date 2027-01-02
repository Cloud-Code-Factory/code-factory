---
title: Updating and uninstalling
searchTitle: Update or uninstall Code Factory on a Mac
description: How Code Factory tells you about a new release and updates with brew, what happens to running jobs, how to uninstall it, and where it keeps its state.
---

## Updating

Code Factory checks for a new release when it starts and once a day after. When one is out, the console shows a banner at
the top: "Code Factory vX.Y.Z is available (you have vA.B.C)", with a **Release notes** link that opens the new version's
entry on the [Release notes](/docs/release-notes/) page. (For a pre-release, which that page leaves out, it opens the
release on GitHub.)

The check uses your `gh` sign-in. When it can't reach GitHub (offline, or `gh` not signed in), the console shows nothing,
and the log says so once. A development build (version `dev`) never checks.

### Update from the console

When Code Factory was installed with brew's cask, the banner has an **Update** button. It runs

```sh
brew update && brew upgrade --cask cloud-code-factory/tap/code-factory
```

for you and shows what brew says. Then:

- **If it works,** Code Factory restarts on the new version, on the same address, and the console reloads once it's back.
  The menu bar app quits and opens again from `/Applications`; `code-factory` in a terminal starts again in the same
  terminal, with the same options.
- **If brew finds nothing to upgrade,** the banner says the tap isn't at the new release yet: try again in a few minutes.
- **If brew fails,** the banner shows its output, Code Factory keeps running the version you have, and **Try again** runs
  it again. When brew says the tap is untrusted, see [Install](/docs/install/#if-brew-says-the-tap-is-untrusted).

The button shows only on this Mac's console. A remote device sees the banner, the command, and whether an update is
running or failed, but not brew's output. A copy of the app not installed by brew (such as one built from source with
`make install-app`) gets the command too, not the button.

### Update from the menu bar

The menu bar menu has **Check for updates…**, which checks right away:

- If you're on the latest release, the menu says "Code Factory vX.Y.Z is up to date".
- If a new release is out, **Update to vX.Y.Z** appears. It does what the console's **Update** button does, and the menu
  shows "Updating to vX.Y.Z…" meanwhile. If brew fails, the menu shows brew's error, Code Factory keeps running the
  version you have, and **Update to vX.Y.Z** tries again.
- If the check fails (offline, or `gh` not signed in), the menu says why, and nothing else changes.

The daily check updates the menu too: when it finds a new release, **Update to vX.Y.Z** appears without you asking.

A copy of the app not installed by brew's cask shows the new version and the command to run instead, and choosing it
opens the release notes. A development build has **Check for updates… (dev build)**, disabled.

If another Code Factory is already running with the same folder, the menu asks that one to check and to update. If another
program (or a Code Factory too old to prove it uses your folder) has the console's address, the menu says so instead and
offers no console: quit that program, then open Code Factory again.

### Update by hand

Run the same command in a terminal:

```sh
brew update && brew upgrade --cask cloud-code-factory/tap/code-factory
```

(A plain `brew upgrade` updates it too, along with everything else brew installed.)

Then quit Code Factory from its menu bar menu (**Quit Code Factory**) and open it again, to run the new version. The menu
bar menu shows the version you're running, and so does [the console](/docs/using-the-console/#the-three-tabs).

### Running jobs survive an update

Jobs keep running while brew upgrades the app and while Code Factory restarts, as their sessions
[run in tmux](/docs/concepts/jobs/#sessions), not inside the app. When Code Factory starts again, it finds its running jobs
and carries on with them.

### Workers update themselves

You never update a [worker](/docs/workers/) by hand, and brew doesn't touch it. Code Factory copies
[its own files](/docs/where-jobs-run/#jobs-on-a-worker) there when a job starts or a terminal opens, if the worker doesn't
have this Mac's version yet, so the first one after an update waits while that copy is made. A worker's jobs that were
running before the update carry on with the version they started on.

## Uninstalling

1. Stop any running jobs in the console: they run Code Factory's command, which the uninstall removes.
2. If a worker has a [wall display](/docs/wall-display/#on-a-worker-from-settings) set up, remove the display in
   **Settings › Wall display**. Otherwise it stays there, with its autostart entry and the page that holds the display token.
3. If you will remove your settings and state too, and you use Code Factory Cloud,
   [sign out of it](/docs/code-factory-cloud/#before-you-uninstall) now: that needs the `code-factory` command, which the
   next step removes.
4. Quit Code Factory from its menu bar menu, then:

   ```sh
   brew uninstall --cask code-factory
   ```

This removes the app and the `code-factory` command, and macOS drops the app from your login items. It leaves
[your settings and state](#where-code-factory-keeps-its-state), so a later install picks up where you left off. To remove
those too (the folder `~/.config/code-factory`):

```sh
brew uninstall --cask --zap code-factory
```

Brew doesn't remove tmux, gh or node, which other tools may use; remove them with `brew uninstall` if you want them gone.

## Where Code Factory keeps its state

Everything Code Factory keeps is in one folder: `~/.config/code-factory`. The menu bar app and `code-factory` in a
terminal share it.

| In `~/.config/code-factory` | What it is |
| --- | --- |
| `config.json` | Your config: the repos, the accounts and their settings ([each field](/docs/reference/#the-config-file)). |
| `state.json` | The jobs, your skips and what the console remembers. |
| `token` | The token in the console's link. |
| `remote-addresses.json` | The network addresses already [announced as signed in](/docs/remote-access/#when-a-device-signs-in) at the LAN level. |
| `code-factory.log` | The menu bar app's log (**Show log** in its menu opens it). |
| `plugin/` | Code Factory's Claude Code plugin, written out for the version you run. |
| `cloud-token`, `relay-key.pem`, `relay-cert.pem` | This Mac's sign-in, and its relay key and certificate, for [Code Factory Cloud](/docs/code-factory-cloud/). |
| `cloud_worker_key`, `cloud_worker_key.pub`, `cloud_worker_key-cert`, `cloud_worker_key-cert.pub` | The key this Mac [reaches cloud workers](/docs/code-factory-cloud/#how-code-factory-reaches-a-cloud-worker) with, a link to it, and its certificate, which holds a token that lasts 24 hours. |
| `tunnel-ca.pem`, `tunnel-ca-key.pem`, `tunnel-cert.pem`, `tunnel-key.pem` | The local CA and the certificate Code Factory makes for the Internet level [behind a tunnel](/docs/cloudflare-tunnel/#why-it-works), with their keys. Your tunnel's config names `tunnel-ca.pem`. |

Your repos' checkouts, [the clones Code Factory makes](/docs/reference/#a-repo-with-no-folder) in `~/code-factory`, your
Claude Code sign-ins and your GitHub sign-in live outside this folder: uninstalling, even with `--zap`, leaves them alone.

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
