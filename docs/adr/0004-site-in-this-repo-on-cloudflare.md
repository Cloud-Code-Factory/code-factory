# The public site lives in site/ of this repo and deploys to Cloudflare

code-factory needs a public site at `codefactory.cloud` that says what Code Factory is and how to install it. It's a product page and a small docs site, built with Astro and Starlight, and it lives in `site/` in this repo. The repo is private, but only the built site is public. A GitHub Action deploys it to Cloudflare on pushes to `main` that touch `site/`. The bare domain serves it, and `www` redirects there.

The site's pages describe behavior defined here: install steps, requirements, remote access, the queue, jobs, merging and accounts. Keeping them in the same repo lets one PR change the behavior and its page together. CLAUDE.md asks for that, and the Claude review checks it. A Go binary next to a TypeScript site is no reason to split: `web/` is already TypeScript, and this isn't a pnpm or turbo monorepo; `site/` is just one more folder with its own `package.json`.

The docs pages are served under `/docs/`; only Home is at the root, which leaves room there for pages that aren't docs. Home is a product page, not a docs page: a plain Astro page (`site/src/pages/index.astro`) with a design of its own, in one light theme, that shares nothing of Starlight's look and isn't in the docs sidebar. The docs keep Starlight's look and its dark theme. What Home says is in `site/src/home.ts`, which its Markdown copy (`/index.md`) and its line in `llms.txt` read too. Its fonts are served from the site, so a visit sends nothing to a font host. It is still one build, one Worker and one deploy. The docs pages used to be at the root, so the Worker 301-redirects each of those nine addresses, and its Markdown copy, to the new one. `/docs/` itself 302-redirects to Install until an overview page takes its place. `llms.txt`, `robots.txt` and the sitemap stay at the root.

Screenshots of the console come from `make site-shots`: Playwright opens the built `web/` page with `/api` and the terminal WebSocket answered from fixtures in `site/`, so the screenshots don't vary from run to run and nothing private appears in them. The PNGs are committed. CI doesn't regenerate them. The latest version is read in the browser from the public `homebrew-tap` releases, so that label needs no redeploy for a release.

The release notes live with the site, one file per version in `site/src/content/release-notes/`, named for its tag (`v1.2.0.md`). The Release notes page shows them all, newest first, each at the anchor of its tag's name (`/docs/release-notes/#v1.2.0`), which the app links to. The release workflow puts the same file on the tap release, so the two can't drift apart, and a release needs its file (ADR 0002). Merging a notes file deploys the site, so the page can show a version shortly before brew has it, with a changelog link that works only once the tag is pushed; we accept that. The page starts at 0.4.0 and links the tap's releases for older versions.

## Considered options

- **A separate public repo:** anyone could read it and send fixes, but the docs would drift from the code, and it's a second repo to look after.
- **In `homebrew-tap`:** it's already public, but it would mix the site with the cask that brew reads.
- **GitHub Pages:** needs a paid plan on a private repo, and it ties the site to the repo's visibility.
- **The release notes read from the tap's releases when the site builds:** needs a deploy after each release, and the notes would be written after publishing, not reviewed before.
- **The version read when the site builds:** stale after every release unless the release workflow also deploys the site, and then a site problem could fail a release.
