#!/bin/sh
# Test for cask.sh (make test-packaging): it renders the cask template with a version and sha256 into a cask that
# installs the app, links the binary, names the licence in a comment (a cask has no license stanza), and that brew
# style accepts. It refuses a bad sha256 or a tag in place of a version. The brew style check runs where brew is
# installed; elsewhere it's skipped. It names the file without --cask, which Homebrew 7 refuses for a path ("use a
# cask name"); a file under Casks/ gets the cask cops anyway.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0

sha=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
mkdir -p "$tmp/Casks"
cask="$tmp/Casks/code-factory.rb"
"$here/cask.sh" 1.2.3 "$sha" >"$cask"

for want in 'version "1.2.3"' "sha256 \"$sha\"" 'app "Code Factory.app"' \
	'binary "#{appdir}/Code Factory.app/Contents/MacOS/code-factory", target: "code-factory"' \
	'depends_on formula: "tmux"' 'depends_on formula: "gh"' 'depends_on formula: "node"' \
	'zap trash: "~/.config/code-factory"' 'gh auth login' \
	'releases/download/v#{version}/code-factory-#{version}.zip' '# License: FSL-1.1-ALv2'; do
	grep -qF "$want" "$cask" || { echo "cask_test: the cask has no $want"; fail=1; }
done
! grep -q '@[A-Z0-9]*@' "$cask" || { echo "cask_test: a placeholder is left in the cask"; fail=1; }

if "$here/cask.sh" 1.2.3 nothex >/dev/null 2>&1; then echo "cask_test: it took a bad sha256"; fail=1; fi
if "$here/cask.sh" v1.2.3 "$sha" >/dev/null 2>&1; then echo "cask_test: it took a tag (v1.2.3) as the version"; fail=1; fi

if command -v brew >/dev/null 2>&1; then
	brew style "$cask" || { echo "cask_test: brew style rejects the cask"; fail=1; }
else
	echo "cask_test: brew style skipped (no brew)"
fi

[ "$fail" = 0 ] && echo "cask_test: ok"
exit "$fail"
