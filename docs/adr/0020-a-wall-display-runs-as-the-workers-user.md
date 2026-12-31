# A wall display on a worker runs as the worker's own user

> Amends [ADR 0019](0019-tools-are-installed-on-a-worker-on-a-click.md): nothing of Code Factory's was installed on a worker, only tools. Now a wall display's files are, when the operator clicks, and stay until they remove them.
>
> Amends [ADR 0017](0017-a-weaker-token-for-wall-displays.md): the console can put the display token on a worker, and the Mac keeps in memory when each address last read the summary.

A Raspberry Pi with a screen is often a worker already, and showing the wall display there took a script edited by hand. The console now sets it up from its Wall display settings, on Raspberry Pi OS with its labwc desktop. It runs as **the user sessions run as**.

So a session on that worker can read the display token. That is accepted, and said before the click: the token opens one read-only summary and nothing else (ADR 0017). What it adds is the titles of repos not allowed on workers. A user of its own would keep the token from sessions, but it needs root to make, has to be the one logged in to the desktop automatically, and takes a restart: far more than a click should change on a machine whose jobs run meanwhile. The docs keep the steps by hand, with a separate user, for whoever wants that.

- **ADR 0019's rules hold**: the server makes the commands, the page names a plan by its ID, a machine that changed since runs nothing, and only the Mac's console can check, plan, run or see any of it. What the worker says only chooses among commands. No command uses sudo.
- **Sending a replaced link is one click**, the one exception to showing a plan first. It goes only to workers where the operator already saw these commands and ran them, and they are the same but for the Mac's address and the token, which is never shown anyway. It is offered only once the Mac confirmed the new link. The server still makes the commands and checks each worker first, and the page names no worker or command.
- **It checks and changes nothing else.** The desktop, Chromium, the screen, automatic login, blanking, the LAN level and the display token are the operator's. Each one missing is named with its fix, and the LAN level and the token keep their own confirmation (ADR 0006).
- **Only files of its own**: `~/.code-factory/wall-display` (a page, a start script, a browser profile) and one entry in the user's XDG autostart folder. labwc's own `autostart` is the operator's file, and the user's copy replaces the system's, so it is never touched.
- **The token goes over SSH's standard input** into a page that redirects to the display link, private to the user from the moment it exists. The browser is given the page's path, so the token is in no process's arguments; nor is it in the plan, its ID, the output or a log. The page is opened at every start, so a new token replaces the one the browser stored.
- **One at a time**: the start script holds a lock for as long as the browser runs, which is also how the display is found, asked about and closed.
- **The config keeps that a display was set up**, and when the token was made whose link it last got, never the token. That is how the console knows which workers to offer a new link to once it is replaced.
- **When a display last read the summary** is kept by address, in memory. Reading it still starts no work. The address also picks the worker whose CPU and memory the display graphs (ADR 0017).

## Considered options

- **A separate Linux user, set up from the console:** see above.
- **A systemd user service:** it would start before the desktop and need to be told of its Wayland socket. The desktop's own autostart already has both.
- **Give the browser the link itself:** any user of the machine can read a process's arguments.
- **Write the page again only when the token changed, and trust the browser's storage:** a profile that was cleared, or an old token, would leave a dead screen.

## Consequences

- Removing a worker can leave its display behind when the worker can't be reached. The console says so before, and the `workers remove` command says what to delete.
- A replaced display link doesn't reach the screens by itself: the console offers to send it.
- Other desktops and systems are left to the steps by hand.
