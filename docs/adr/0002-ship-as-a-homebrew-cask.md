# code-factory ships as a Homebrew cask of a notarized app, and brew upgrades it

code-factory is one binary. It runs as a menu bar app inside `Code Factory.app` and as a foreground server from a terminal. So we ship the app, not a bare CLI. A Homebrew cask in the public `Cloud-Code-Factory/homebrew-tap` installs `Code Factory.app` in `/Applications` and links its binary onto PATH as `code-factory`. The source repo stays private. Each release is a zip of the signed, notarized and stapled universal app, attached to a release on the tap repo, so brew can download it without a token.

`make release` and a workflow on each version tag on the default branch build the release. We don't use GoReleaser, because its free edition can't build or notarize a `.app`, and Pro would only save about 50 lines of shell. The scripts work in two phases, so the signing keys need never be beside a build: `make release-build` builds the app unsigned and needs no signing material, and `make release-sign` signs, notarizes, staples and zips a built app, and runs no Go or Node. `make release` runs both. The workflow runs them as two jobs on separate machines: Build has no secret and a read-only token, runs the tests and uploads the unsigned app; Sign names the `release` environment, which a maintainer can put a required reviewer on, and signs and publishes exactly that upload. Sign restores no cache, installs nothing and repeats the tag and branch check itself, because Build has run every dependency's code. The app is signed with BK Software Development LLC's Developer ID and notarized with `notarytool`.

Updates go through brew: `brew upgrade --cask code-factory`, then the app relaunches from `/Applications`. We don't add a self-updater such as Sparkle.

## Consequences

- The plugin is embedded in the binary and written to `<state dir>/plugin/<version>/` on startup, and the app uses it too, so the bundle no longer carries `Resources/plugin`. On startup, older version folders are deleted unless a live job still uses them.
- The version comes from the git tag, through `-ldflags` and `CFBundleShortVersionString`. It shows in `-version`, the page and the menu bar menu.
- The cask depends on `tmux`, `gh` and `node`. Its caveats cover installing Claude Code, the claude.ai sign-in and `gh auth login`.
- Jobs' `launch` and `statusline` commands call the binary inside `/Applications/Code Factory.app`, or the cask's PATH link to it. Brew replaces both in place, so running jobs survive an upgrade.
- `code-factory` in a terminal shares the app's state folder. If a code-factory is already serving, it opens that one's console instead of starting a second server.
- The update check reads the latest release of the tap repo, and the Update action is offered only for a cask install.
- The app also carries the Linux builds (amd64, arm64) of the binary that workers receive, in `Resources/workers/`. They are bundled rather than downloaded from the release: stripped, they add about 10 MB to the zip, and bundling keeps them at the app's version and needs no network, private repo token or cache. A Mac worker gets the universal binary itself.
