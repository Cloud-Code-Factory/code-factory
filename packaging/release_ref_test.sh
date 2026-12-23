#!/bin/sh
# Test for what a release may start from (its release notes included) and how its version travels (make test-packaging). packaging/release_ref.sh runs
# in a temporary repo with a clone's remote branches; then make release runs with a stand-in release.sh, to see that a
# version with shell and make characters arrives as it was given, and the real release.sh refuses one it can't use.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0
bad() { echo "release_ref_test: $*"; fail=1; }

# Only the temporary repos, with no config of the user's (a signing key, hooks).
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE MAKEFLAGS MAKEOVERRIDES MFLAGS VERSION RELEASE_VERSION
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com

repo="$tmp/repo"
git init -q "$repo"
g() { git -C "$repo" "$@"; }
commit() { g commit -q --allow-empty -m "$1"; g rev-parse HEAD; }
old=$(commit old)
main=$(commit main)
g update-ref refs/remotes/origin/trunk "$main"
g checkout -q --detach
side=$(commit side)
g update-ref refs/remotes/origin/side "$side"
# Names that would mislead a short ref name: a tag and a local branch called as the default branch is.
g tag origin/trunk "$side"
g update-ref refs/heads/trunk "$side"
g update-ref refs/heads/origin/trunk "$side"

# ref EVENT TYPE NAME COMMIT: run the check as a workflow step would; its status in $status, its outputs in $tmp/output.
ref() {
	g checkout -q --detach "$4"
	: >"$tmp/output"
	status=0
	(cd "$repo" && GITHUB_EVENT_NAME=$1 GITHUB_REF_TYPE=$2 GITHUB_REF_NAME=$3 GITHUB_OUTPUT="$tmp/output" \
		DEFAULT_BRANCH=${default-trunk} "$root/packaging/release_ref.sh") >"$tmp/log" 2>&1 || status=$?
}
passes() { # WANT-on_default, then ref's arguments
	want=$1; shift
	ref "$@"
	[ "$status" = 0 ] || { bad "$* was refused:"; cat "$tmp/log"; }
	grep -qx "on_default=$want" "$tmp/output" || bad "$* gave '$(cat "$tmp/output")', want on_default=$want"
}
# The version the ref just checked is to be built and signed as.
version() { # WANT
	grep -qxF "version=$1" "$tmp/output" || bad "gave '$(cat "$tmp/output")', want version=$1"
}
refused() {
	ref "$@"
	[ "$status" != 0 ] || bad "$* was not refused"
	[ ! -s "$tmp/output" ] || bad "$* was refused with an output: $(cat "$tmp/output")"
	grep -q '^::error::' "$tmp/log" || { bad "$* gave no error annotation:"; cat "$tmp/log"; }
}

# A version tag on the default branch, at its tip or before it. The cask takes every version the check does.
sha=$(printf '%064d' 0)
# Their release notes, untracked, so they're there on each commit the check runs on.
notes="$repo/site/src/content/release-notes"
mkdir -p "$notes"
for v in 1.2.3 0.4.0 10.20.30 9.9.9; do echo '## New' >"$notes/v$v.md"; done
for tag in v1.2.3 v0.4.0 v10.20.30 v1.2.3-rc.1 v1.2.3-beta v1.2.3-beta-2; do
	passes true push tag "$tag" "$main"
	version "$tag"
	"$root/packaging/cask.sh" "${tag#v}" "$sha" >/dev/null || bad "cask.sh refuses $tag"
done
passes true push tag v1.2.3 "$old"
g tag -a -m annotated v9.9.9 "$main"
passes true push tag v9.9.9 v9.9.9
version v9.9.9
# Two tags on one commit: the one that started the run names the version.
passes true push tag v1.2.3 "$main"
version v1.2.3
# From a branch it's git describe's, by version tags only, whatever the build has left in the checkout.
passes true workflow_dispatch branch trunk "$main"
version v9.9.9
passes false workflow_dispatch branch side "$side"
version "v9.9.9-1-g$(g rev-parse --short "$side")"
passes true workflow_dispatch branch trunk "$old"
version "$(g rev-parse --short "$old")"
passes false workflow_dispatch tag v1.2.3 "$side"
version v1.2.3

# A tag that isn't a plain version, pushed or run by hand.
nl='
'
for tag in v v1 v1.2 1.2.3 V1.2.3 vv1.2.3 v1.2.3.4 v1.2.3- v1.2.3-rc..1 v1.2.3+build v1.2.x version release/v1.2.3 \
	v1.2.3/x 'v1.2.3;id' 'v1.2.3-$(id)' 'v1.2.3-`id`' "v1.2.3-'x'" 'v1.2.3-"x"' 'v1.2.3 x' v1.2.3-é \
	"v1.2.3${nl}x" "x${nl}v1.2.3" "v1.2.3$nl" ''; do
	refused push tag "$tag" "$main"
	refused workflow_dispatch tag "$tag" "$main"
done

# A commit off the default branch: a pushed tag stops, a run by hand is a dry run.
refused push tag v1.2.3 "$side"
passes false workflow_dispatch branch side "$side"
passes false workflow_dispatch tag v1.2.3 "$side"
# By hand on the default branch, whatever ref names the commit; a branch named like a tag is still a branch.
passes true workflow_dispatch branch trunk "$main"
passes true workflow_dispatch tag v1.2.3 "$main"
passes true workflow_dispatch branch 'odd;name' "$old"
# Any event but a run by hand needs a version tag.
refused push branch trunk "$main"
refused push branch v1.2.3 "$main"
refused schedule branch trunk "$main"
# A pushed plain version needs its release notes, and says which file is missing. A pre-release and a run by hand don't.
needs_notes() { # WHAT
	refused push tag v1.3.0 "$main"
	grep -qF 'site/src/content/release-notes/v1.3.0.md' "$tmp/log" || { bad "$1: the error doesn't name the file:"; cat "$tmp/log"; }
	passes true push tag v1.3.0-rc.1 "$main"
	passes true workflow_dispatch tag v1.3.0 "$main"
	passes true workflow_dispatch branch trunk "$main"
}
needs_notes "no notes"
: >"$notes/v1.3.0.md"
needs_notes "empty notes"
printf ' \n\t\n' >"$notes/v1.3.0.md"
needs_notes "blank notes"
echo '## Fixed' >"$notes/v1.3.0.md"
passes true push tag v1.3.0 "$main"

# A default branch that isn't there, or isn't named, is an error, never "off the default branch".
default=gone refused workflow_dispatch branch trunk "$main"
default='' refused workflow_dispatch branch trunk "$main"

# make release, and each phase's own target, hands release.sh the version as it is: neither make nor the recipe's shell evaluates it.
mk="$tmp/make"
mkdir -p "$mk/packaging" "$mk/web" "$mk/bin"
cp "$root/Makefile" "$mk/Makefile"
touch "$mk/web/package-lock.json"
printf '#!/bin/sh\nexit 0\n' >"$mk/bin/npm"
cat >"$mk/packaging/release.sh" <<'STUB'
#!/bin/sh
for a; do printf '<%s>' "$a"; done >>args
STUB
chmod +x "$mk/bin/npm" "$mk/packaging/release.sh"
made() { # LABEL VERSION [TARGET]
	target=${3:-release}
	case $target in
	release) want="<--check><$2><build><$2><sign><$2>" ;;
	*) want="<${target#release-}><$2>" ;;
	esac
	[ "$(cat "$mk/args")" = "$want" ] || bad "make $target ($1) gave release.sh '$(cat "$mk/args")', want '$want'"
	[ ! -e "$mk/ran" ] || { bad "make $target ($1) ran part of the version $2"; rm -f "$mk/ran"; }
}
for v in v1.2.3 'v1-$(touch ran)' 'v1-$(shell touch ran)' 'v1-`touch ran`' 'v1";touch ran;"' "v1';touch ran;'" \
	'v1-$$HOME-$HOME-${HOME}' 'v1;touch ran' 'v1#x' 'v1\x' 'a, b) c'; do
	for target in release release-build release-sign; do
		rm -f "$mk/args"
		(cd "$mk" && PATH="$mk/bin:$PATH" VERSION=$v make "$target") >"$tmp/log" 2>&1 || { bad "make $target failed:"; cat "$tmp/log"; }
		made "from the environment" "$v" "$target"
		rm -f "$mk/args"
		(cd "$mk" && PATH="$mk/bin:$PATH" make "$target" VERSION="$v") >"$tmp/log" 2>&1 || { bad "make $target failed:"; cat "$tmp/log"; }
		made "from the command line" "$v" "$target"
	done
done
# With no version it's git describe's, and a tag's name is data there too.
git init -q "$mk"
printf '*\n' >"$mk/.git/info/exclude"
git -C "$mk" commit -q --allow-empty -m x
git -C "$mk" tag 'v1-$(touch${IFS}ran)-`id`'
rm -f "$mk/args"
(cd "$mk" && PATH="$mk/bin:$PATH" make release) >"$tmp/log" 2>&1 || { bad "make release failed:"; cat "$tmp/log"; }
made "from git describe" 'v1-$(touch${IFS}ran)-`id`'

# release.sh refuses a version its tools would read as more than a version (go's -ldflags, PlistBuddy, a path), first.
for v in 'v1 -extld=x' "v1'x" 'v1"x' 'v1;x' 'v1$x' 'v1`x`' ../v1 v1/x -v1 "v1$nl" "v1${nl}x" 'v1\x' v1é; do
	if SKIP_NOTARIZE=1 "$root/packaging/release.sh" --check "$v" >"$tmp/log" 2>&1; then bad "release.sh took version '$v'"; fi
	grep -q 'version' "$tmp/log" || bad "release.sh doesn't say what is wrong with '$v'"
done
for v in v1.2.3 v1.2.3-rc.1 v1.2.3-4-gabc1234-dirty abc1234 dev; do
	SKIP_NOTARIZE=1 "$root/packaging/release.sh" --check "$v" || bad "release.sh refused version $v"
done

[ "$fail" = 0 ] && echo "release_ref_test: ok"
exit "$fail"
