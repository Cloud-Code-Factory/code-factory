#!/bin/sh
# Test for identity.sh (make test-packaging): a dev build gets a bundle ID and name of its own, make install-app's copy
# gets the release's back, both are signed with the ID they have, and both keep the local network prompt's text. macOS only; elsewhere it skips.
set -eu
if [ "$(uname)" != Darwin ]; then echo "identity_test: skipped (not macOS)"; exit 0; fi

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0

app="$tmp/Test.app"
mkdir -p "$app/Contents/MacOS"
cp "$root/packaging/Info.plist" "$app/Contents/Info.plist"
cp /usr/bin/true "$app/Contents/MacOS/code-factory"

# check KIND ID NAME: identity.sh KIND gives the app that ID and name, and signs it.
check() {
	"$root/packaging/identity.sh" "$1" "$app" 2>"$tmp/err" ||
		{ echo "identity_test: $1 failed:"; cat "$tmp/err"; fail=1; return; }
	for want in "CFBundleIdentifier=$2" "CFBundleName=$3" "CFBundleDisplayName=$3"; do
		got=$(/usr/libexec/PlistBuddy -c "Print :${want%%=*}" "$app/Contents/Info.plist")
		[ "$got" = "${want#*=}" ] || { echo "identity_test: $1: ${want%%=*} is $got, want ${want#*=}"; fail=1; }
	done
	got=$(/usr/libexec/PlistBuddy -c "Print :NSLocalNetworkUsageDescription" "$app/Contents/Info.plist" 2>/dev/null) || got=""
	[ -n "$got" ] || { echo "identity_test: $1: no NSLocalNetworkUsageDescription"; fail=1; }
	codesign --verify --strict "$app" || { echo "identity_test: $1: the signature doesn't verify"; fail=1; }
	codesign -dv "$app" 2>&1 | grep -qx "Identifier=$2" || { echo "identity_test: $1: not signed as $2"; fail=1; }
}
check dev com.cloud-code-factory.code-factory.dev "Code Factory Dev"
check release com.cloud-code-factory.code-factory "Code Factory"

[ "$fail" = 0 ] && echo "identity_test: ok"
exit "$fail"
