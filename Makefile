# code-factory: one Go binary with the page (web/) embedded.
#
# make release (packaging/release.sh; ADR 0002) builds the release's app (make release-build) and signs it (make
# release-sign). They read these from the environment; the build needs only the version, and RELEASE_DIR if it's set:
#   VERSION            the release's tag, such as v1.2.0 (default: git describe); also taken as make release VERSION=...
#   CODESIGN_IDENTITY  the Developer ID Application identity codesign signs with
#   NOTARY_KEY         path to the App Store Connect API key (.p8) notarytool signs in with
#   NOTARY_KEY_ID      that key's ID
#   NOTARY_ISSUER      that key's issuer ID
#   SKIP_NOTARIZE=1    a dry run: not notarized, and signed ad hoc unless CODESIGN_IDENTITY is set
#   RELEASE_DIR        where Code Factory.app and code-factory-<version>.zip go (default: bin/release)
.PHONY: gen test test-go test-web test-plugin test-packaging test-site coverage-web licenses web launch-images site site-shots build workers app install-app \
	release release-build release-sign \
	worker-dev worker-dev-stop

# The version make release was given, in the environment or on the command line, as data: $(value) is the text as it was
# given, where $(VERSION) would have make expand a $(...) in it. Exporting a command-line variable expands it too, for a
# recipe or a $(shell), so this comes before the first of either.
RELEASE_VERSION := $(value VERSION)
ifeq ($(origin VERSION),command line)
override VERSION := $(value VERSION)
endif

# Part of a suite, for the tests an edit affects (CLAUDE.md says which); without these, each target runs everything:
#   make test-go PKG="./internal/jobs ./internal/tmux"   vets and tests these packages only
#   make test-web FILE=Queue                             the typecheck, and the test files with Queue in their name
#   make test-plugin FILE="merge-gate workflows"         likewise, in whichever of its two runners has them
# FILE takes several words, and a path stands for its file name. A package or a word that matches nothing fails, as do
# packages with no tests among them. They are read from the command line only, so one left in the environment can't make
# a full run a partial one, and are data, as VERSION is above: neither make nor the recipe's shell runs a part of one.
TEST_PKG :=
TEST_FILE :=
ifeq ($(origin PKG),command line)
override PKG := $(value PKG)
TEST_PKG := $(PKG)
endif
ifeq ($(origin FILE),command line)
override FILE := $(value FILE)
TEST_FILE := $(FILE)
endif
export TEST_PKG TEST_FILE
# The screenshots make site-shots takes, by name (SHOT=share, several words too), read as FILE is; without it, all.
SHOTS :=
ifeq ($(origin SHOT),command line)
override SHOT := $(value SHOT)
SHOTS := $(SHOT)
endif
export SHOTS
# make test is the full run: narrowed, it would still look like one.
ifneq ($(filter test,$(MAKECMDGOALS)),)
ifneq ($(strip $(TEST_PKG)$(TEST_FILE)),)
$(error make test runs everything: give PKG to make test-go, and FILE to make test-web or make test-plugin)
endif
endif

# Go tests run the real binary against a fake gh (internal/testharness); the page's tests run against a fake API;
# the plugin's tests run with vitest and node --test; the app icon's build and a dry run of the release are tested on
# macOS (they skip elsewhere), and the cask template everywhere (brew style only where brew is); the public site (site/)
# is type-checked, built and tested. The Linux builds workers receive are built everywhere, so a darwin-only import
# fails the test run (in CI they also run). The dependency licence check's code, the issue templates' labels and the tap's
# download log (scripts/download-stats.mjs) are tested with the packaging.
# Not :=, so only make test-go runs go here: make release-sign needs no Go.
# The race detector needs cgo, and a kernel with the address space it is built for, which a Raspberry Pi 5's isn't: there
# every test binary built with it stops at once. So a standard library package's is started first, running none of its
# tests (-count=1: a cached pass may be another kernel's). Only that refusal turns -race off: whatever else is wrong with
# it fails the tests, rather than go unseen in CI.
RACE = $(shell [ "$$(go env CGO_ENABLED 2>/dev/null)" = 1 ] || exit 0; \
	if go test -race -count=1 -run '^$$' errors 2>&1 | grep -q 'ThreadSanitizer: unsupported VMA range'; \
	then echo "the race detector doesn't support this machine's kernel: testing without -race" >&2; else echo -race; fi)
test: test-go test-web test-plugin test-packaging test-site

# The Go tests run tmux, and a test run from inside a tmux pane (a job's session, yours) inherits TMUX, so a tmux
# command without its own -L would reach that very server: one kill-server there ends every session in it. So the
# tests get no TMUX or TMUX_PANE and a TMUX_TMPDIR of their own, removed afterwards: their default server is an
# empty one of their own. It is their temporary folder too, so the files they leave go with it; its path is short, as a
# socket's path can't be long.
# A job on a cloud worker also has its GitHub access in the environment (internal/machine/grant.go). It would reach the
# tests and the programs they start: git would use the job's credential helper beside a test's own, and a test that expects
# no grant would find the job's. So the tests get no CODE_FACTORY_GRANT and no GIT_CONFIG_COUNT, without which git ignores
# every GIT_CONFIG_KEY_<n> and GIT_CONFIG_VALUE_<n>, outside a job too: git settings in the environment are never the
# tests'. The job's gh shim, in bin beside the grant, leaves their PATH too: with no grant, the code-factory it runs
# doesn't act as gh but starts a Code Factory of its own. With no grant to begin with, PATH is passed on as it is. Only the
# test run loses them: the job keeps its access.
# What a run leaves when it is killed: the consoles and tmux servers of a test binary that is gone, and what runs in
# them, are ended by the binary's own watcher (internal/testwatch), whatever ended the binary, under plain go test too.
# The folder is removed by the EXIT trap, which a SIGKILL skips, and in dash a SIGTERM or SIGHUP too: so each run first
# records itself in its folder and removes the cft.* folders of runs that are gone (testrun-sweep), never one of a run
# still going, in another worktree, or one with no record. The trap removes that record (run) last, so a folder it can't
# remove whole, as a console still ending writes in it, is left to the next run's sweep. Afterwards, testworker-sweep
# removes any worker container a test binary left behind when it died without its cleanup (a timeout), and keeps live
# runs' too. -parallel 8: the tests that start a server (internal/testharness) run in parallel and spend most of their
# time waiting on it, so running more of them than there are CPUs (go test's default) is faster, on CI's 4 CPUs too.
# GO_TEST_LOAD, in the environment or on the command line, sets how much runs at once instead: the Release workflow's
# Mac runner is too slow for this much.
# The packages are PKG's, or all of them. go vet and go test pass a pattern that matches no package and a package with no
# tests, so PKG is checked first.
GO_TEST_LOAD ?= -parallel 8
test-go:
	@set -f; set -- $$TEST_PKG; tests=; \
	for p in "$$@"; do \
		case $$p in -*) echo "not a package: $$p" >&2; exit 1 ;; esac; \
		found=$$(go list -f '{{len .TestGoFiles}}{{len .XTestGoFiles}}' "$$p") || exit 1; \
		[ -n "$$found" ] || { echo "no package matches $$p" >&2; exit 1; }; \
		tests="$$tests$$(echo "$$found" | grep -vx 00)"; \
	done; \
	[ $$# = 0 ] || [ -n "$$tests" ] || { echo "no tests in $$*" >&2; exit 1; }; \
	[ $$# != 0 ] || set -- ./...; \
	d=$$(mktemp -d /tmp/cft.XXXXXX) && trap 'tmux -S "$$d/tmux-$$(id -u)/default" kill-server 2>/dev/null; find "$$d" -mindepth 1 -maxdepth 1 ! -name run -exec rm -rf {} + && rm -rf "$$d"; ! command -v docker >/dev/null || go run ./cmd/testworker-sweep' EXIT && \
	{ go run ./cmd/testrun-sweep "$$d" $$$$ || true; } && \
	race="$(RACE)" && \
	echo "go vet $$* && go test -count=1 $(GO_TEST_LOAD) $$race $$* (TMPDIR and TMUX_TMPDIR=$$d)" && \
	path=$$PATH && \
	if [ -n "$$CODE_FACTORY_GRANT" ]; then path=$$(printf '%s\n' "$$PATH" | tr : '\n' | grep -vxF -e "$${CODE_FACTORY_GRANT%/*}/bin" | paste -s -d : -); fi && \
	env -u TMUX -u TMUX_PANE -u CODE_FACTORY_GRANT -u GIT_CONFIG_COUNT PATH="$$path" TMUX_TMPDIR="$$d" TMPDIR="$$d" race="$$race" sh -c 'go vet "$$@" && go test -count=1 $(GO_TEST_LOAD) $$race "$$@"' sh "$$@"

# The console's API types (ADR 0011): web/src/generated/, generated from the Go types the server sends and decodes
# (each package's api.go) by tygo, a tool in go.mod, as tygo.yaml says. Committed: web's TestGeneratedTypes, in
# make test-go, fails when they are stale.
gen:
	go tool tygo generate

web/node_modules: web/package-lock.json
	cd web && npm ci --no-fund --no-audit && touch node_modules

test-web: web/node_modules
	@set -f; files=; \
	if [ -n "$$TEST_FILE" ]; then files=$$(cd web && ../scripts/test-files.sh src) || exit 1; fi; \
	set -x; cd web && npm run typecheck && npm test $${files:+-- $$files}

plugin/node_modules: plugin/package-lock.json
	cd plugin && npm ci --no-fund --no-audit && touch node_modules

test-plugin: plugin/node_modules
	@set -f; cd plugin || exit 1; \
	if [ -z "$$TEST_FILE" ]; then set -x; npm test; exit; fi; \
	files=$$(../scripts/test-files.sh scripts tests) || exit 1; \
	vitest=$$(echo "$$files" | grep '^scripts/'); node=$$(echo "$$files" | grep '^tests/'); \
	set -x; \
	{ [ -z "$$vitest" ] || npx --no -- vitest run $$vitest; } && { [ -z "$$node" ] || node --test $$node; }

test-packaging:
	scripts/private_names_test.sh
	scripts/issue_links_test.sh
	packaging/icns_test.sh
	packaging/identity_test.sh
	packaging/cask_test.sh
	packaging/release_ref_test.sh
	packaging/release_notes_test.sh
	packaging/release_test.sh
	packaging/workers_test.sh
	packaging/worker_node_test.sh
	node --test packaging/licenses_test.mjs packaging/issue_templates_test.mjs scripts/download_stats_test.mjs

site/node_modules: site/package-lock.json
	cd site && npm ci --no-fund --no-audit && touch node_modules

# The public site (ADR 0004): astro check, then the build (its link validator fails on a broken internal link), then
# vitest against the built HTML in site/dist.
# The build gets a stand-in analytics token (the real one is the Deploy site workflow's), so the tests see the beacon.
test-site: export CF_WEB_ANALYTICS_TOKEN = test-site-analytics-token
test-site: site
	cd site && npm test

# The site, type-checked and built into site/dist; the Deploy site workflow (.github/workflows/site.yml) deploys it.
site: site/node_modules
	cd site && npm run check && npm run build

# The console's screenshots for the site (ADR 0004): the page built (make web) and shot in headless Chromium, with /api
# and the terminal answered from the fixtures in site/shots/ (no server, tmux, gh, Claude or network). Writes
# site/src/assets/shots/<scene>.png, which are committed; CI never runs this. The first run downloads Chromium for
# Playwright. To add a screenshot: a scene in site/shots/scenes.ts, then make site-shots.
# Last, it draws site/public/share.png, the picture a shared link to the site shows, from the committed screenshot of the
# busy console. make site-shots SHOT=share draws it alone, and comes out the same on Linux, where the console's own
# screenshots get other fonts.
# The dependency licence check: the licence of each Go module linked into the binary and each npm production
# dependency of the page and the site, with copyleft and unknown ones flagged for the maintainer (exit 1 when any are).
# It reads the lockfiles and the Go module cache; it's not part of make test, as a flag is the maintainer's to settle.
licenses:
	node packaging/licenses.mjs

site-shots: web site/node_modules
	cd site && npx playwright install chromium && node shots/shoot.ts $$SHOTS

# The launch images an iPhone or iPad shows while the installed console opens (web/splash.ts has their sizes), drawn from
# packaging/AppIcon.svg into web/public/icons/launch-*.png, which are committed; the build and CI never run this. Run it
# when the robot or the list of sizes changes. It draws with the site's sharp.
launch-images: site/node_modules
	node web/launchImages.ts

coverage-web: web/node_modules
	cd web && npm run coverage

# The page, built into web/dist for go:embed.
web: web/node_modules
	cd web && npm run build

# The version, from the git tag: -version, the page and the menu bar menu show it, and the app's Info.plist has it.
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

build: web workers
	go build -ldflags "$(LDFLAGS)" -o bin/code-factory ./cmd/code-factory

# The Linux builds a worker receives (ADR 0007), in bin/workers/linux-<arch>/, beside make build's binary, where it
# finds them (internal/workerbin). A Mac worker gets the running binary itself.
workers:
	packaging/workers.sh bin "$(VERSION)"

# Code Factory Dev.app: the menu bar app (macOS), in bin/. The binary runs in menu bar mode inside it, and writes out the
# plugin built into it as the terminal binary does. It carries the Linux builds workers receive, in
# Resources/workers/ (packaging/workers.sh). Info.plist gets the version, without the tag's v. The icon,
# AppIcon.icns, is rendered from packaging/AppIcon.svg (packaging/icns.sh, which caches the render), before signing.
# It has a bundle ID and name of its own, so macOS never opens it in place of the installed app, and is signed ad hoc,
# which is enough to run it on this Mac (packaging/identity.sh).
APP := bin/Code Factory Dev.app
app: web
	rm -rf "$(APP)"
	mkdir -p "$(APP)/Contents/MacOS" "$(APP)/Contents/Resources"
	cp packaging/Info.plist "$(APP)/Contents/Info.plist"
	/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $(VERSION:v%=%)" \
		-c "Set :CFBundleVersion $(VERSION:v%=%)" "$(APP)/Contents/Info.plist"
	CGO_ENABLED=1 go build -ldflags "$(LDFLAGS)" -o "$(APP)/Contents/MacOS/code-factory" ./cmd/code-factory
	packaging/icns.sh packaging/AppIcon.svg "$(APP)/Contents/Resources/AppIcon.icns"
	packaging/workers.sh "$(APP)/Contents/Resources" "$(VERSION)"
	packaging/identity.sh dev "$(APP)"

# Build the app and put it in /Applications in place of the running copy: quit it, wait for it to exit, swap it, open it.
# The installed copy has the release's bundle ID and name, as it takes the installed app's place.
# A dev build that's running is quit too: it has its own bundle ID, but the same port and config folder. So the check
# covers a copy of either app in any folder.
# The app runs with no arguments, so the check matches that whole command line only: a job's claude names the binary in
# its status line setting, and the status line runs it as `code-factory statusline ...`, and neither is the app.
INSTALLED := /Applications/Code Factory.app
RUNNING_APP := ^/.*/Code Factory( Dev)?\.app/Contents/MacOS/code-factory$$
install-app: app
	-osascript -e 'quit app id "com.cloud-code-factory.code-factory"'
	-osascript -e 'if application id "com.cloud-code-factory.code-factory.dev" is running then quit app id "com.cloud-code-factory.code-factory.dev"'
	@for i in $$(seq 50); do pgrep -qf '$(RUNNING_APP)' || break; sleep 0.2; done
	@! pgrep -fl '$(RUNNING_APP)' >&2 || { echo "Code Factory did not quit; quit the copy above and run make install-app again" >&2; exit 1; }
	rm -rf "$(INSTALLED)"
	cp -R "$(APP)" "$(INSTALLED)"
	packaging/identity.sh release "$(INSTALLED)"
	open "$(INSTALLED)"

# The release (ADR 0002): a universal Code Factory.app, signed with the Developer ID, notarized and stapled, zipped as
# bin/release/code-factory-<version>.zip. The environment is checked before the page is built, so a missing variable
# fails at once. release-build and release-sign are its two phases, for separate machines; the release workflow
# (.github/workflows/release.yml) runs each in a job of its own. The first builds the unsigned app in $RELEASE_DIR and
# needs no signing material; the second signs the app it finds there and needs no Go, Node or dependencies. Give both the
# same VERSION: release-sign refuses an app of another one.
# The recipes read the version from the environment, so their shell never runs a part of it.
release release-build release-sign: export RELEASE_VERSION := $(or $(RELEASE_VERSION),$(VERSION))
release:
	packaging/release.sh --check "$$RELEASE_VERSION"
	$(MAKE) web
	packaging/release.sh build "$$RELEASE_VERSION"
	packaging/release.sh sign "$$RELEASE_VERSION"

release-build: web
	packaging/release.sh build "$$RELEASE_VERSION"

release-sign:
	packaging/release.sh sign "$$RELEASE_VERSION"

# A Linux worker on this machine, for testing workers by hand (docs/workers.md): packaging/worker's image with
# the real claude and gh, built for this machine's CPU, in a container named code-factory-worker whose sshd listens on
# 127.0.0.1:$WORKER_PORT (default 2222) and lets in $WORKER_KEY (default: your ~/.ssh/id_ed25519.pub). Its home and
# host key are on named volumes, so sign-ins, clones and the host key survive a restart. It prints the ~/.ssh/config
# block for the cf-linux alias and how to sign in there once. make worker-dev-stop stops it and keeps the volumes.
worker-dev:
	packaging/worker/dev.sh start

worker-dev-stop:
	packaging/worker/dev.sh stop
