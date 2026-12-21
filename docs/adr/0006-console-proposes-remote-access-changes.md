# The console proposes remote access changes, and this machine confirms them

> Partly supersedes [ADR 0003](0003-remote-access-on-its-own-listener.md): the console may now propose changes to remote access, but it still can't apply any change that widens it.

Setting up the Internet level meant editing the config file by hand, so anyone who never opened it couldn't find the level at all. We now put remote access in the console's settings: the level, the Internet hostname, port and certificate, and the live terminal. Only this machine's console can edit them. Saving a change that narrows access, such as turning it off, lowering its level or switching off the live terminal, applies immediately. Any other change becomes a pending remote change, which applies only after this machine confirms it outside the console, in a native dialog from the menu bar app or with the CLI. This is how ADR 0005 handles passkeys, and for the same reason: a compromised tab may ask for more exposure, but can't grant it. The CLI is already trusted and applies its own changes directly.

## Considered options

- **Menu bar setup through a series of native dialogs (osascript):** keeps ADR 0003 as it was, but gives one field per dialog, no checkboxes and no file paths without pickers, and leaves the settings out of sight of the console.
- **The console shows the settings read-only, with a button that opens the menu bar's steps:** safe, but it's two forms for one thing.
- **The console applies changes directly:** rejected for ADR 0003's reason, that a page that could widen its own exposure would turn one compromised tab into an open door.
