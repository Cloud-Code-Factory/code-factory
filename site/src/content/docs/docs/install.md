---
title: Install
description: What Code Factory needs, the one command that installs it, and how to get from there to a running console.
---

Code Factory is a Mac app. Homebrew installs it, along with the command-line tools it runs on.

## Requirements

- **macOS** 13 (Ventura) or later, on Apple silicon or Intel.
- **[Homebrew](https://brew.sh)**, to install and update Code Factory.
- **Claude Code**, signed in with your claude.ai account. Every job runs in a Claude Code session.
- **tmux**, which keeps each job's session running in a window of its own.
- **gh**, the GitHub CLI, signed in with `gh auth login`. Code Factory reads your repos' issues and pull requests through it.
- **node** 26.15.1 or later, which the skills run their scripts with.

### What brew does for you, and what's left to you

The install command brings **tmux**, **gh** and **node** along with it, so you don't install those yourself.
Brew doesn't install Claude Code or sign you in to anything. These steps are yours, before or after the install:

1. Install Claude Code:

   ```sh
   curl -fsSL https://claude.ai/install.sh | bash
   ```

2. Run `claude` once and sign in with your claude.ai account.
3. Sign in to GitHub:

   ```sh
   gh auth login
   ```

Brew prints the same reminders when the install finishes.

## Install Code Factory

```sh
brew install --cask cloud-code-factory/tap/code-factory
```

This puts **Code Factory.app** in `/Applications` and adds a `code-factory` command to your PATH. The app also
carries Code Factory's builds for Linux, for [workers](/docs/workers/) that run Linux, so it is about 10 MB bigger than a Mac
build alone.

## First launch

1. Open **Code Factory** from `/Applications` (or from Spotlight or Launchpad). It runs in the menu bar: there's no
   Dock icon or window.
2. The first time, the console opens in your browser by itself, at an address on this Mac only (`127.0.0.1`). It
   opens like this on each launch until setup is finished; after that, click Code Factory's icon in the menu bar and
   choose **Open console** to get back to it.
3. The console shows the **setup wizard**. Its first step reminds you that Code Factory lives in the menu bar (top
   right of the screen), and shows the Claude login it found (with **Sign in** if it isn't signed in); the next asks
   for your first repo. That last step also has **Open Code Factory at login**, checked to start with: leave it on,
   and Code Factory opens by itself when you log in, so jobs carry on after a restart. **Finish setup** saves your
   config and sets Open at login as the box says.

If you used Code Factory before this option existed, the app asks you once instead, in a dialog when it starts:
**Open at login** or **Not now**. Either way it doesn't ask again. To change it later, use **Open at login** in the
menu bar menu (its checkmark shows whether it's on), or **System Settings › General › Login Items**. If macOS wants
you to approve it, the menu item says so and opens Login Items for you.

You can also run `code-factory` in a terminal instead of the menu bar app: it prints the console's link to open, and
shares the app's settings and jobs. Run one or the other, not both. Only the app offers Open at login: the
`code-factory` command never registers itself to start at login.

## Next: the getting-started guide

After **Finish setup**, the console opens its **getting-started guide**. Follow it from there: it checks what each
repo still needs, live, and walks you through the workflow up to turning on Auto. You can come back to it any time
from the **Guide** link at the top of the console.

To open the console from a phone, a tablet or another computer, on your network or from anywhere (through your
router, or through Code Factory's relay with [the Relay level](/docs/remote-access/#the-relay-level), which isn't available
yet), see [Remote access](/docs/remote-access/).

To keep Code Factory current, or to remove it, see [Updating and uninstalling](/docs/updating/).
