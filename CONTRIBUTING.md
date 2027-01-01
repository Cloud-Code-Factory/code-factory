# Contributing to code-factory

Thanks for wanting to help. This page says how to build and test code-factory, how issues move from a report to work,
and what you agree to when you send a contribution.

## Build and test

You need macOS, Go (the version in `go.mod`), Node.js, `tmux` and `gh`. Docker is optional: the worker tests skip
without it.

- `make test` runs every suite. Its parts, which the `Test` workflow runs as parallel checks on every pull request:
  - `make test-go`: `go vet` and the Go tests, including end-to-end tests that run the real binary against a fake GitHub and `gh`
    and a real `tmux`.
  - `make test-web`, `make test-plugin` and `make test-site`: the web console, the Claude Code plugin and the public
    site.
  - `make test-packaging`: the app icon, the Homebrew cask, a dry run of the release, the Linux worker builds, the
    dependency licence check's own tests and the issue templates.
- After an edit, run only the tests it affects: `make test-go PKG=./internal/jobs`, `make test-web FILE=Queue` or
  `make test-plugin FILE=merge-gate`. Each option takes several, in quotes. The Running tests section of
  [`CLAUDE.md`](CLAUDE.md#running-tests) says how to choose them. Don't run a bare `go test` inside tmux: only
  `make test-go` keeps the tests away from your own tmux server.
- `make build` writes `bin/code-factory`; `make app` builds `bin/Code Factory Dev.app` for this Mac.
- `make gen` regenerates the console's TypeScript types from the Go API types; `make test-go` fails when they're
  stale.
- `make licenses` lists the licence of every dependency that ships, and flags copyleft or unknown ones (see
  [Licence](#licence)).

The Makefile installs each project's npm dependencies when a target needs them.

## Issues and labels

1. A new issue is filed through a template, which labels it `needs-triage`. Nothing runs on an issue with that label.
2. A maintainer triages it: asks for more with `needs-info`, closes it with `wontfix`, or writes it up and labels it
   `ready-for-agent` (an agent can build it) or `ready-for-human` (a person should). One that is written up but
   has to wait for something else first gets `waiting`.
3. Only maintainers set those labels. code-factory itself dispatches `ready-for-agent` issues to Claude Code
   sessions, so an issue's text alone never starts any work.

If you'd like to build something, say so on its issue before you start, so nobody does it twice. A pull request for an
issue that hasn't been triaged may wait until it is.

## Pull requests

- Keep a pull request to one change, and say in its description what changed for the user and how you tested it
  (the template asks). End it with `Closes #<issue>`.
- `make test` passes: run it once, before you open the pull request. Add tests for what you change.
- **Site docs:** the public site's pages (Home, whose words are in `site/src/home.ts` and layout in
  `site/src/pages/index.astro`, Pricing, whose words are in `site/src/pricing.ts`, and the docs pages in `site/src/content/docs/docs/`) describe what users see, so a
  pull request that changes what users see updates the matching page in the same pull request. The Site docs section of
  [`CLAUDE.md`](CLAUDE.md#site-docs) lists what each page covers, those about workers included. Revise what the page
  says rather than only adding to it, and keep each fact in one place, with links to it from other pages. Internal
  refactors, tests, CI and developer tooling leave the site alone. Don't add release notes: a maintainer has them
  drafted before each release. When the console's look changes, run `make site-shots` and commit the new screenshots. A
  merged change goes live with the next release, not at once (the README's Development section says how a maintainer
  ships a docs-only fix sooner).
- Domain words are in [`GLOSSARY.md`](GLOSSARY.md) and decisions in [`docs/adr/`](docs/adr/); follow them, or
  propose a change to them in the same pull request.

## Licence

code-factory is licensed under the [Functional Source License, Version 1.1, ALv2 Future License](LICENSE)
(FSL-1.1-ALv2, which fsl.software first called FSL-1.1-Apache-2.0): you may use, change and share it for any purpose
except a competing commercial product or service, and each release also becomes available under the Apache License
2.0 two years after it's published.

A dependency that ships with code-factory needs a licence compatible with that. `make licenses` reports the licences
of the Go modules in the binary and the npm production dependencies of the console and the site, and flags copyleft
(GPL, LGPL, AGPL) and unknown ones. A pull request that adds a flagged dependency says so, for the maintainer to
decide.

## Contributor licence agreement

By sending a contribution (a pull request, a patch, or code in an issue), you agree to the following, for that
contribution and anything you send later:

1. You wrote the contribution, or otherwise have the right to submit it under these terms, and to the best of your
   knowledge it doesn't infringe anyone else's rights. If your employer has rights to what you create, it has allowed
   you to send it.
2. You keep the copyright in your contribution. You grant the maintainer of code-factory, and whoever the project
   passes to, a perpetual, worldwide, non-exclusive, royalty-free, irrevocable licence to use, copy, modify,
   distribute and sublicense it, and to license it under any terms, including terms other than code-factory's licence
   at the time you sent it. This is what lets the project change its licence later.
3. You grant the same people a licence under any patents of yours that your contribution would necessarily infringe,
   on the same terms.
4. The contribution is given as is, without warranties, and you don't have to support it.

If you can't agree to this, please don't send code; an issue describing the change is just as welcome.
