# A remote device never names a folder on the Mac, and signs an account in or adds a repo only with the live terminal

> Amends [ADR 0003](0003-remote-access-on-its-own-listener.md): a remote device gets everything but the live terminal, the folders, and an account's sign-in and adding a repo without the live terminal.
>
> Amended for adding a repo by its GitHub name (#294): see [the amendment](#amendment-adding-a-repo-by-its-github-name). The rules below are as amended.
>
> Amended for a repo's install commands (#295): they are the Mac's alone too, as they run on workers ([ADR 0019](0019-tools-are-installed-on-a-worker-on-a-click.md)).

ADR 0003 gave a remote device everything but the live terminal, so that `remote.allowTerminal` off would keep a stolen remote token or passkey session from running commands on the Mac. It didn't: with the terminal off, a remote device could still add a repo from any folder, change a repo's folder, add an account with any config folder, change an account's config folder, and sign an account in. code-factory runs `git` in a repo's folder and starts jobs with an account's config folder, and a folder's git config and a config folder's Claude settings can both run commands. A sign-in can also switch an account to another Claude login, whose owner then sees that account's sessions through Remote Control.

So, at every level and whatever `remote.allowTerminal` says:

- **A remote device never names a folder on the Mac.** Adding a repo from a folder, changing a repo's folder, adding an account and changing an account's config folder are the Mac's alone: its console and the CLI. The server refuses them from a remote device with the answer its other host-only actions give (403, "only from the Mac"). A repo or account edit that carries the folder, or a repo edit that switches it to or from its own clone, is refused whole, with nothing applied, even when the folder is the one saved, so the page on a remote device shows the folders read-only and never sends them. Every other field of a repo or an account, and removing either, stays a remote device's, but for a repo's install commands.
- **A remote device never sets an install command.** A repo edit that carries them is refused whole in the same way, even when they are the ones saved. The page there shows them read-only. It can still edit the list of commands the repo's jobs need on a worker, and one taken off it loses its install command.
- **A remote device adds a repo only by its GitHub name, and only when the live terminal is allowed**, and only then sees the list of repos it can add. A request to add one that carries a folder is refused whole, even a blank one or one beside a name, and whatever is allowed, with the same "only from the Mac".
- **A remote device signs an account in only when the live terminal is allowed.** A sign-in is as good as typing into a session: it is refused from a remote device with the live terminal off.

- **An open live terminal lasts only as long as the access that opened it.** A terminal is one long request, so being admitted once isn't enough: each remote terminal keeps how it was admitted (its level, and the remote token or the passkey session), and closes when that ends: a sign-out, a passkey revoked, a session's expiry, the remote token rotated, `remote.allowTerminal` turned off, or its level stopped or changed. Whatever ends the access closes its terminals at once, and each terminal also checks every second, for an expiry or a change another process made (the CLI). The socket and its tmux client go; the window, its session and its job carry on. The Mac's own terminals are never closed this way.

This follows ADR 0006 and ADR 0007: what widens where code-factory runs commands (remote access, a worker, and now a folder or a Claude login) is the Mac's.

## Amendment: adding a repo by its GitHub name

This ADR first kept adding a repo to the Mac altogether, since a repo could only be added from a folder. A repo can now be added by its GitHub name, with a clone Code Factory makes at a place worked out from the name (`~/code-factory/<owner>/<repo>`). Such a request points at nothing on the Mac, and someone whose Mac is one they rarely sit at needs it from the browser they do use. So a remote device may add a repo by name, with these limits:

- **It goes with the live terminal.** Adding a repo decides what code runs on the Mac: its jobs run that repo's scripts, hooks and Claude settings there. That is as good as typing into a session, and a device allowed that could already clone and run anything, so the switch gives away nothing new. With the switch off it would: a stolen token or session could add any repo `gh`'s sign-in can push to and run its code on the Mac.
- **So does the list of repos**, as it names the private repos `gh`'s sign-in can push to.
- **The folder stays the Mac's, terminal or not.** The body decides that, and the remote guard never reads a body, so the guard lets the request through and the handler refuses it: the folder first, then a device without the live terminal. A request without a folder field is the only kind a remote device's page sends.
- **Setup, adding an account and the folder picker stay the Mac's alone.** Setup writes the first config and can name account folders, an account is a config folder, and the picker opens on the Mac's screen.

A device allowed the live terminal can remove a repo that has a folder and add it again by name, which leaves it on its own clone. That names no folder and is no more than its terminal can do, so nothing prevents it; the switch in a repo's settings stays the Mac's, as its way back names a folder.

## Considered options

- **Let any remote device add a repo by name:** the name points at nothing on the Mac. Rejected: what matters is the code that then runs there, and the live terminal's switch is what says whether a device may choose that.
- **A switch of its own for adding repos.** Rejected: a device with the live terminal can do as much without it, so it would only look like a limit.

- **Fold the folders into the live terminal's switch:** a remote device with the terminal allowed could then name folders. Rejected: the switch is about typing into sessions, and an operator who allows that from a tablet hasn't asked for the tablet to point jobs at new folders. Nothing a remote device needs from day to day names a folder, and adding a repo by its GitHub name, which it may need, doesn't.
- **Refuse only a folder that differs from the saved one:** lets the page send its whole form unchanged, but makes the server compare paths (a `~`, a symlink, a trailing slash) to decide what is safe. Refusing the field outright is one rule with nothing to compare.
