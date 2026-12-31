# code-factory

**The factory floor for Claude Code.** Your GitHub issues, turned into pull requests.

Code Factory is a Mac app for developers who use Claude Code on GitHub repos. It finds the ready work in your repos
(issues and specs you've labelled for an agent), runs each piece in a Claude Code session on a branch of its own, and
shows those sessions in a console in your browser, where you watch them, answer them when they need you, and merge what
they finish. It runs as a menu bar app, `Code Factory.app`, and as `code-factory` in a terminal.

![The Code Factory console: jobs running, one waiting on you, and the queue of ready work](site/src/assets/shots/console-busy.png)

- **Install:** `brew install --cask cloud-code-factory/tap/code-factory` (more [below](#install)).
- **Docs:** [codefactory.cloud/docs](https://codefactory.cloud/docs/).
- **Contributing:** see [CONTRIBUTING.md](CONTRIBUTING.md); report security problems as [SECURITY.md](SECURITY.md) says.
- **Licence:** [FSL-1.1-ALv2](LICENSE), source available: you can read, run, self-host and change it, but not use it to
  build a competing commercial product, and each release becomes Apache-2.0 two years after it ships.

## Install

```sh
brew install --cask cloud-code-factory/tap/code-factory
```

This puts `Code Factory.app` in `/Applications` and links its binary onto your PATH as `code-factory`. Upgrade with `brew upgrade --cask cloud-code-factory/tap/code-factory`.

### Requirements

- macOS 13 (Ventura) or later, on Apple silicon or Intel.
- `tmux`, `gh` and `node`. The cask installs them.
- Claude Code, signed in with a claude.ai account. The cask doesn't install it:

  ```sh
  curl -fsSL https://claude.ai/install.sh | bash
  claude    # sign in
  ```

- GitHub CLI signed in: `gh auth login`.

### First run

Open Code Factory from `/Applications`, and choose **Open console** from its robot in the menu bar (or run `code-factory` in a terminal, which serves the same console). The console starts with the setup wizard: it shows the Claude login it found, then asks for the first repo. After that, a getting-started checklist walks you through starting the first job.

The state, the token and the jobs' files live in `~/.config/code-factory`. `brew uninstall --zap --cask code-factory` removes them too.

## Development

`make test` runs every suite. `make build` writes `bin/code-factory`; `make app` builds `bin/Code Factory Dev.app` for this Mac, with a bundle ID of its own so macOS doesn't confuse it with the installed app, and `make install-app` puts it in `/Applications` as `Code Factory.app`. Releases are built by `make release` (see the top of the `Makefile`), which builds the app and then signs it. The Release workflow does the two in separate jobs: Build holds no secret, runs the tests and builds the app unsigned; Sign, in the `release` environment, signs, notarizes and publishes what Build uploaded. To cut one, first merge its release notes, `site/src/content/release-notes/<tag>.md`, which the `release-notes` skill (`.claude/skills/release-notes`) drafts: a plain version's tag stops the workflow without them, and a pre-release needs none. Then push a tag that is a plain version, optionally with a pre-release part (`v1.2.0`, `v1.2.0-rc.1`), on a commit of `main`; any other `v*` tag stops the workflow before it builds or reads a secret. If the `release` environment has a required reviewer (a repo setting), Sign waits for their approval. A run by hand goes through both jobs and publishes nothing: it signs on a commit of `main` and is a dry run (signed ad hoc, not notarized) anywhere else. The zip is the run's `code-factory-release` artifact. The top of `.github/workflows/release.yml` lists the secrets and what the environment's rules must allow. See [ADR 0002](docs/adr/0002-ship-as-a-homebrew-cask.md).

The public site (`site/`) is deployed with each release, from its tag, so it describes the version brew installs; a push to `main` doesn't deploy it. The Release workflow does it last, for a plain version only, and if that fails the release stands: re-run the failed job, or, if a newer version is out by then, run Deploy site by hand instead, as the re-run would put the older version's site back. To deploy by hand, run the Deploy site workflow (`gh workflow run site.yml`), which takes the latest release's tag, or another ref with `-f ref=<ref>`. To ship a docs-only fix between releases, cut a branch from the latest release's tag, commit the fix there, push it and run the workflow with `-f ref=<branch>`. Put the fix on `main` too, or the next release loses it. See [ADR 0004](docs/adr/0004-site-in-this-repo-on-cloudflare.md).
