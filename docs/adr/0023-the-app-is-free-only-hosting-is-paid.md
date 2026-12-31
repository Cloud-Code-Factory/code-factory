# The app is free for good; only what we host is paid

Code Factory has been free from the start, but nothing said that it stays so, or that it is free at work. With Code Factory Cloud coming, a reader has to be able to tell what will be paid, before they build their work around the app. So we promise it, on the pricing page (`/pricing/`), before Code Factory Cloud opens.

- **Everything that runs on the user's machines is free for good**: the queue, jobs, merging, their own workers, wall displays, and remote access at the LAN and Internet levels. That holds for any size of team, at work too, with no account, and for features added to the app later.
- **Only what we host is paid**: the Relay level (ADR [0012](0012-the-relay-level.md)) and cloud workers (ADR [0013](0013-cloud-workers-are-ordinary-workers.md)). What decides is where a thing runs, not how useful it is or who uses it.
- **Prices are stated on the pricing page only.** Every other page links to it, so a price can't differ between two pages.
- **The source stays available, not open source.** The licence (FSL-1.1-ALv2) has one limit, on products that compete with Code Factory commercially, and each release becomes Apache-2.0 two years after it ships.

## Considered options

- **Promise only today's features, or the current releases:** leaves us free to charge for a later feature, but then every new one raises the question of whether it will be paid, and the promise is worth little to someone deciding now.
- **A paid version of the app for teams:** common for developer tools, but it needs accounts and licence checks in an app that has neither, and a line between a team's features and everyone's that would move with each release.

## Consequences

- A feature that runs on the user's machines can't be made paid later. A new paid feature has to be something we host.
- The app never needs an account, or a check of what was paid for, except to use what we host.
