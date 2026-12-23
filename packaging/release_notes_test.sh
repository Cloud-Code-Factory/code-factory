#!/bin/sh
# Test for release_notes.sh (make test-packaging): the tap release's notes in a temporary repo, with a stand-in gh that
# prints an automatic list and records what it was asked. Then the real notes files: each is named for a plain version and
# not empty.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0
bad() { echo "release_notes_test: $*"; fail=1; }

unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com

repo="$tmp/repo"
files=site/src/content/release-notes
git init -q "$repo"
git -C "$repo" commit -q --allow-empty -m x
for tag in v0.9.0 v0.10.0 v0.11.0-rc.1 v0.11.0; do git -C "$repo" tag "$tag"; done
mkdir -p "$repo/$files" "$tmp/bin"
printf '## New\n- **A thing:** with `code`, $HOME and %%s.\n' >"$repo/$files/v0.11.0.md"
cat >"$tmp/bin/gh" <<'STUB'
#!/bin/sh
echo "$*" >>"$GH_LOG"
[ -z "${GH_FAIL-}" ] || exit 1
echo "## What's Changed"
STUB
chmod +x "$tmp/bin/gh"

notes() { # TAG: its notes in $tmp/notes, what gh was asked in $tmp/gh
	: >"$tmp/gh"
	(cd "$repo" && PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh" GITHUB_REPOSITORY=acme/app "$root/packaging/release_notes.sh" "$1") \
		>"$tmp/notes" 2>"$tmp/log"
}
install_line() { # VERSION
	printf 'Code Factory %s. Install or upgrade with brew install --cask cloud-code-factory/tap/code-factory.\n\n' "$1"
}
same() { # WHAT
	diff "$tmp/want" "$tmp/notes" || bad "$1: wrong notes (above, < is what they should be)"
}

# A plain version: the install line and its file, with no automatic list.
notes v0.11.0 || bad "v0.11.0 failed: $(cat "$tmp/log")"
{ install_line 0.11.0; cat "$repo/$files/v0.11.0.md"; } >"$tmp/want"
same "a plain version"
[ ! -s "$tmp/gh" ] || bad "a plain version asked GitHub for the list: $(cat "$tmp/gh")"
# With no file it fails, rather than publish the install line alone.
if notes v0.10.0; then bad "a plain version with no file passed"; fi

# A pre-release: the install line and the list since the version tag below it.
notes v0.11.0-rc.1 || bad "v0.11.0-rc.1 failed: $(cat "$tmp/log")"
{ install_line 0.11.0-rc.1; echo "## What's Changed"; } >"$tmp/want"
same "a pre-release"
grep -q 'repos/acme/app/releases/generate-notes .*tag_name=v0.11.0-rc.1 .*previous_tag_name=v0.10.0 ' "$tmp/gh" ||
	bad "a pre-release asked GitHub for '$(cat "$tmp/gh")'"
# When GitHub can't generate it, the release still goes out.
GH_FAIL=1 notes v0.11.0-rc.1 || bad "a pre-release failed with the list"
install_line 0.11.0-rc.1 >"$tmp/want"
same "a pre-release without the list"
grep -q '^::warning::' "$tmp/log" || bad "nothing says the list is missing"

for f in "$root/$files"/*; do
	basename "$f" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+\.md$' || bad "$f isn't named for a plain version, such as v1.2.0.md"
	grep -q '[^[:space:]]' "$f" || bad "$f is empty"
done

[ "$fail" = 0 ] && echo "release_notes_test: ok"
exit "$fail"
