# A remote device never names a folder on the Mac, and signs an account in only with the live terminal

> Amends [ADR 0003](0003-remote-access-on-its-own-listener.md): a remote device gets everything but the live terminal, the folders and an account's sign-in without the live terminal.

ADR 0003 gave a remote device everything but the live terminal, so that `remote.allowTerminal` off would keep a stolen remote token or passkey session from running commands on the Mac. It didn't: with the terminal off, a remote device could still add a repo from any folder, change a repo's folder, add an account with any config folder, change an account's config folder, and sign an account in. code-factory runs `git` in a repo's folder and starts jobs with an account's config folder, and a folder's git config and a config folder's Claude settings can both run commands. A sign-in can also switch an account to another Claude login, whose owner then sees that account's sessions through Remote Control.

So, at both levels and whatever `remote.allowTerminal` says:

- **A remote device never names a folder on the Mac.** Adding a repo, changing a repo's folder, adding an account and changing an account's config folder are the Mac's alone: its console and the CLI. The server refuses them from a remote device with the answer its other host-only actions give (403, "only from the Mac"). A repo or account edit that carries the folder, or a repo edit that switches it to or from its own clone, is refused whole, with nothing applied, even when the folder is the one saved, so the page on a remote device shows the folders read-only and never sends them. Every other field of a repo or an account, and removing either, stays a remote device's.
- **A remote device signs an account in only when the live terminal is allowed.** A sign-in is as good as typing into a session: it is refused from a remote device with the live terminal off.

- **An open live terminal lasts only as long as the access that opened it.** A terminal is one long request, so being admitted once isn't enough: each remote terminal keeps how it was admitted (its level, and the remote token or the passkey session), and closes when that ends: a sign-out, a passkey revoked, a session's expiry, the remote token rotated, `remote.allowTerminal` turned off, or its level stopped or changed. Whatever ends the access closes its terminals at once, and each terminal also checks every second, for an expiry or a change another process made (the CLI). The socket and its tmux client go; the window, its session and its job carry on. The Mac's own terminals are never closed this way.

This follows ADR 0006 and ADR 0007: what widens where code-factory runs commands (remote access, a worker, and now a folder or a Claude login) is the Mac's.

## Considered options

- **Fold the folders into the live terminal's switch:** a remote device with the terminal allowed could then name folders. Rejected: the switch is about typing into sessions, and an operator who allows that from a tablet hasn't asked for the tablet to point jobs at new folders. Nothing a remote device needs from day to day names a folder.
- **Refuse only a folder that differs from the saved one:** lets the page send its whole form unchanged, but makes the server compare paths (a `~`, a symlink, a trailing slash) to decide what is safe. Refusing the field outright is one rule with nothing to compare.
