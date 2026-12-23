#!/bin/sh
# release_ref.sh: whether the release workflow (.github/workflows/release.yml) may go on from the ref that started it,
# and whether it may sign. The workflow runs it before any step that reads a secret, in the checkout of that ref with the
# whole history (without it, a commit can look as if it isn't on the default branch).
#
#   a tag that isn't v<major>.<minor>.<patch>, optionally with a pre-release part (v1.2.0-rc.1): fails, however started
#   a pushed version tag on a commit of the default branch: on_default=true
#   a pushed version tag on any other commit: fails
#   a pushed tag of a plain version (v1.2.0) with no release notes in the checkout (release_notes.sh), or empty ones: fails;
#   a pre-release tag needs none, nor does a run by hand, which never publishes
#   a run by hand (workflow_dispatch): on_default=true on a commit of the default branch, otherwise false, a dry run
#   anything else: fails
#
# It also says which version this is: the tag's name, or from a branch what git describe says of the commit by its version
# tags. The build and the sign job each run this, so they agree without the sign job taking the build's word for it.
#
# on_default and version go to $GITHUB_OUTPUT, and only when this succeeds. The rest of the environment is the runner's
# (GITHUB_EVENT_NAME, GITHUB_REF_TYPE, GITHUB_REF_NAME) and DEFAULT_BRANCH, the default branch's name.
# Every version it lets through is one cask.sh takes; release_ref_test.sh checks that.
set -eu
# So a range in a pattern is ASCII only.
LC_ALL=C
export LC_ALL

# The tag isn't repeated in a message: it's not known to be safe to print as part of a workflow command.
refuse() { echo "::error::$1"; exit 1; }

version_tag() {
	# grep matches a line at a time, so a name of several lines is refused first.
	case $1 in *'
'*) return 1 ;; esac
	printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
}

if [ "$GITHUB_REF_TYPE" = tag ]; then
	version_tag "$GITHUB_REF_NAME" ||
		refuse "Not a release: the tag isn't a plain version, such as v1.2.0 or v1.2.0-rc.1."
elif [ "$GITHUB_EVENT_NAME" != workflow_dispatch ]; then
	refuse "Not a release: it starts from a version tag, or by hand."
fi

[ -n "${DEFAULT_BRANCH:-}" ] || refuse "DEFAULT_BRANCH isn't set."
# The full ref name, so a tag or a branch with a misleading name is never taken for the default branch.
base=$(git rev-parse --verify --quiet "refs/remotes/origin/$DEFAULT_BRANCH^{commit}") ||
	refuse "The checkout has no origin/$DEFAULT_BRANCH; it needs the whole history (fetch-depth: 0)."

# HEAD is what gets built, and is a commit whether the tag is annotated or not.
status=0
git merge-base --is-ancestor HEAD "$base" || status=$?
case $status in
0) on_default=true ;;
1) on_default=false ;;
*) refuse "Couldn't tell whether this commit is on $DEFAULT_BRANCH." ;;
esac

if [ "$on_default" = false ]; then
	[ "$GITHUB_EVENT_NAME" = workflow_dispatch ] ||
		refuse "Not a release: the tag's commit isn't on $DEFAULT_BRANCH."
	echo "::notice::This commit isn't on $DEFAULT_BRANCH: a dry run (signed ad hoc, not notarized), nothing published."
fi
if [ "$GITHUB_REF_TYPE" = tag ]; then
	version=$GITHUB_REF_NAME
	if [ "$GITHUB_EVENT_NAME" != workflow_dispatch ]; then
		notes=$("$(dirname "$0")/release_notes.sh" --file "$version")
		[ -z "$notes" ] || grep -q '[^[:space:]]' "$notes" 2>/dev/null ||
			refuse "Not a release: its notes are missing or empty. Write $notes on $DEFAULT_BRANCH (the release-notes skill drafts it), then tag again."
	fi
else
	version=$(git describe --tags --match 'v[0-9]*' --always HEAD) || refuse "Couldn't tell this commit's version."
fi
printf 'on_default=%s\nversion=%s\n' "$on_default" "$version" >>"$GITHUB_OUTPUT"
