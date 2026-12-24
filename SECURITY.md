# Security

code-factory drives terminals on your Mac and on workers, runs Claude Code sessions with access to your repos, and
can serve its console over the network for remote access. A vulnerability in it can matter, so please report one
privately.

## Reporting a vulnerability

Report it through GitHub's private vulnerability reporting: on this repository's **Security** tab choose **Report a
vulnerability**, or go to
[github.com/Cloud-Code-Factory/code-factory/security/advisories/new](https://github.com/Cloud-Code-Factory/code-factory/security/advisories/new).

**Never report a vulnerability in a public issue, pull request or discussion.**

Say what's affected, how to reproduce it, and what an attacker could do with it. We'll answer, keep you up to date
while we fix it, and credit you in the advisory if you'd like.

## Supported versions

Only the latest release gets security fixes. Upgrade with `brew upgrade --cask cloud-code-factory/tap/code-factory`.

## Scope

In scope:

- **The dispatcher:** how it picks issues to run, the labels and repos it trusts, and what it does with an issue's
  text.
- **The console and its remote access:** the web console, its API and WebSocket terminals, sign-in (tokens and
  passkeys), and serving it beyond this Mac.
- **Workers:** starting and reaching them, and what a job on one can reach.
- **The packaging:** the app, the Homebrew cask, the release builds and their signing.

Out of scope: vulnerabilities in Claude Code, GitHub, `gh`, `tmux` or other tools code-factory runs, which go to
their own maintainers, and what a Claude Code session does with permissions you gave it.
