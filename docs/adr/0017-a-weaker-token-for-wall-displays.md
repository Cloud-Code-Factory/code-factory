# The LAN level takes a second, weaker token, for wall displays

> Amends [ADR 0003](0003-remote-access-on-its-own-listener.md): the remote token was the LAN level's only sign-in, and opened everything a remote device gets.
>
> Amended by [ADR 0020](0020-a-wall-display-runs-as-the-workers-user.md): the Mac's console can put the display token on a worker, and keeps in memory when each address last read the summary.
>
> Amended since: the address a display asks from picks the worker it graphs, and reading the summary reads the Mac's own CPU and memory (below).
>
> Amended since: the summary says whether to be dimmed (below).
>
> Amended since: the address a display asks from also picks its colours (below).
>
> Amended since: the summary has each cloud worker's usage this month (below).

An always-on screen (a Raspberry Pi on the wall, say) should show what Code Factory is doing. With the remote token it could, but a browser nobody watches would then hold a token that starts jobs, merges and, with the live terminal allowed, runs commands on the Mac. So a **wall display** has a token of its own, the **display token**, which opens one read-only answer, `GET /api/display`, and no other route.

- **The route's rule says who may read it** (`internal/server/routes.go`): only that route's rule takes the display token, and it takes no other. On any other route the display token is refused, whatever `remote.allowTerminal` says, without counting as a wrong token. Its sign-in doesn't mark the address as seen, so a console's first sign-in from there still posts the notice.
- **The LAN level only.** The Internet and Relay levels sign in with a passkey (ADR 0005), and a token that lasts for good has no place there.
- **One token for every display, and none until it is made.** Making or replacing it widens access, so it waits as the pending remote change until the Mac confirms it (ADR 0006). Revoking it applies at once. It is a file beside the remote token's, and the two end apart.
- **Its answer is made for it**, not cut down from the console's state: it carries only what the page shows, so a field added to the console never reaches a screen on the wall. Titles do show, private repos' included: the confirmation and the docs say so, and that the LAN level is plain HTTP.
- **Cloud workers' usage shows too**: what each has used this month, in dollars, to anyone who can see the screen, and on the network as the titles do. The console's state has it as well, so every remote device sees it, at every level. The account's total, its spend cap and its page stay on the Mac's console. There is no setting to leave it out.
- **Reading it starts no work**: a display asks every few seconds, for months, so it shows what Code Factory already knows and reads nothing from GitHub, tmux, Code Factory Cloud or a worker. Cloud workers' usage is read in the background, about every five minutes, and an answer has what was last read. The one thing read for an answer is the Mac's own CPU and memory: a local read, with no process listing, by a sampler apart from the console's, so a display's polls change none of its figures.
- **The address a display asks from picks the worker it graphs.** The Mac compares it with the addresses its workers have, learned with their figures in the background. On a match with exactly one worker the answer has that worker's CPU and memory over the last 30 minutes, kept in memory; with none, or more than one, it has no graph, never a guess. The address opens nothing: every machine's current figures are in every answer, and no address is. So displays set up from the console or by hand need nothing new, and share one token still.
- **The same address picks its colours.** A wall display set up on a worker from the console can be light, dark, or as its device is. The choice is kept with the worker in the config and goes in the summary, as being dimmed does, so changing it runs nothing on the worker and is in no link or file there. Where the address matches no such worker, or more than one, the answer has no choice in it, which isn't the same as matching the device: the page keeps the last one it was given, in its browser too. It gives no access, so the Mac's console sets it with no confirmation, and nothing else can.
- **The Mac says when to be dimmed.** In night hours the answer says so once there has been no activity for a while, so all displays change together, and one with only the first rows of each list needn't work it out. When there last was activity is kept as jobs and terminals change, so reading the summary still starts no work. Night hours aren't in the config's remote block: they give no access, so the Mac's console sets them with no confirmation.

## Considered options

- **The remote token with a read-only page:** the page would be harmless and the token on it wouldn't.
- **A token per display, with names:** lets one be revoked alone, but adds a list to manage for screens that all show the same thing.
- **A listener or a switch of its own:** another port and another thing to turn on, for what the LAN level already limits to the local network.
