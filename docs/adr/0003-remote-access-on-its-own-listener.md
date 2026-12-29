# Remote access is opt-in, on its own listener, and the console can't turn it on

> Amended by [ADR 0005](0005-passkeys-at-the-internet-level.md): the Internet level signs in with a passkey instead of the remote token, which only the LAN level still takes.
>
> Amended by [ADR 0009](0009-remote-devices-name-no-folders.md): a remote device never names a folder on the Mac (a repo's folder, new or changed, Add account, an account's config folder), and signs an account in, or adds a repo by its GitHub name, only when the live terminal is allowed.
>
> Partly superseded by [ADR 0006](0006-console-proposes-remote-access-changes.md): the console may propose remote access changes, and any change that widens access applies only after this machine confirms it outside the console.
>
> Amended by [ADR 0015](0015-a-local-ca-behind-a-tunnel.md): behind a tunnel, without certificate files, Code Factory signs the Internet level's certificate itself.
>
> Amended by [ADR 0017](0017-a-weaker-token-for-wall-displays.md): the LAN level takes a second, weaker token, which opens the wall display and nothing else.

The plan kept the console on `127.0.0.1` only, because the page drives sessions that can push and merge; the phone gets sessions through Remote Control instead. That left no way to reach the console itself (the queue, Start, Merge, Auto, accounts) from a tablet or another computer short of an SSH tunnel. We now allow remote access, off by default, at two levels: the LAN level (private and link-local peers, plain HTTP) and the Internet level (a router port, any peer, TLS required).

It runs on a second listener with its own guard and its own remote token. The loopback listener and its guard stay exactly as they were, so remote rules never weaken local ones. Only the config file, edited by hand, or the menu bar app can turn it on: the page can edit the config file, so the server refuses any edit from the page that touches remote access, and never hands the page the remote token. A page that could widen its own exposure would turn one compromised tab into an open door. A remote device gets everything but the live terminal unless you allow that too.

With `remote.internet.trustForwardedFor` on, the Internet level's listener binds to loopback only (`127.0.0.1` and `::1`), for a tunnel such as cloudflared on this machine, and takes a request's client address from the last `X-Forwarded-For` entry. The loopback bind is what makes the header safe to trust; the address only feeds the per-address lockout, the sign-in shares and the new-device notice, never admission.

## Considered options

- **Widen the one listener to `0.0.0.0` and tell local from remote by peer:** fewer parts, but local and remote rules would share one guard, and a mistake there exposes the local token.
- **Plain HTTP everywhere:** rejected for the Internet level, where the token and terminal would cross the internet in the clear.
- **A switch in the console:** rejected, as above.
