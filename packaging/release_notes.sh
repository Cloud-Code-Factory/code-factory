#!/bin/sh
# release_notes.sh: a release's notes, for the release workflow (.github/workflows/release.yml), which takes only tags
# release_ref.sh let through.
#
#   release_notes.sh <tag>         prints the tap release's notes: the install line, then
#                                    for a plain version (v1.2.0), its file, as it is;
#                                    for a pre-release (v1.2.0-rc.1), GitHub's list of the pull requests merged since the
#                                    v* tag before it, or nothing when GitHub can't generate it
#   release_notes.sh --file <tag>  prints where the tag's file is, from the repo's root; nothing for a pre-release
#
# The files are the site's (ADR 0004), so its Release notes page and the tap release say the same. The list needs gh with a
# token that may write to $GITHUB_REPOSITORY, and the repo's tags. Run it from the repo's root.
set -eu

notes_file() {
	case $1 in
	*-*) ;;
	*) echo "site/src/content/release-notes/$1.md" ;;
	esac
}

if [ "$1" = --file ]; then
	notes_file "$2"
	exit
fi

tag=$1
printf 'Code Factory %s. Install or upgrade with brew install --cask cloud-code-factory/tap/code-factory.\n\n' "${tag#v}"
notes=$(notes_file "$tag")
if [ -n "$notes" ]; then
	cat "$notes"
	exit
fi
set -- -f tag_name="$tag"
# The v* tag just below this one by version, not by history: a re-tag can share a commit with the one before. The first
# tag has none below it, and GitHub then covers the whole history. The suffix setting puts v1.2.0-rc.1 below v1.2.0.
prev=$(git -c versionsort.suffix=- tag --list 'v*' --sort=-v:refname | awk -v tag="$tag" 'found { print; exit } $0 "" == tag "" { found = 1 }')
[ -z "$prev" ] || set -- "$@" -f previous_tag_name="$prev"
if body=$(gh api "repos/$GITHUB_REPOSITORY/releases/generate-notes" "$@" --jq .body); then
	printf '%s\n' "$body"
else
	echo "::warning::Couldn't generate the release notes; the release has the install line only." >&2
fi
