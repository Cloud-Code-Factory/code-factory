#!/bin/sh
# release.sh [--check] VERSION: build the release of Code Factory.app (make release; ADR 0002). VERSION is the git tag,
# such as v1.2.0. It builds a universal app (arm64 and amd64 joined with lipo), with the version in -version and in
# Info.plist (without the tag's v), signs it with the Developer ID identity, hardened runtime and a secure timestamp,
# notarizes it with notarytool, staples the ticket, checks it with spctl, and zips it with ditto as
# code-factory-<version>.zip. The page must already be built into web/dist (make release builds it first).
# The plugin is built into the binary, so the bundle has no Resources/plugin. The Linux builds a worker
# receives (ADR 0007) go in Resources/workers/linux-<arch>/code-factory (packaging/workers.sh), sealed by the signature;
# a Mac worker gets the universal binary itself.
#
# Environment:
#   CODESIGN_IDENTITY  the Developer ID Application identity, as codesign names it (in a keychain on the search list)
#   NOTARY_KEY         path to the App Store Connect API key (.p8) notarytool signs in with
#   NOTARY_KEY_ID      that key's ID
#   NOTARY_ISSUER      that key's issuer ID
#   SKIP_NOTARIZE=1    a dry run: no notarization, and signed ad hoc unless CODESIGN_IDENTITY is set
#   RELEASE_DIR        where the app and the zip go (default: bin/release)
#
# --check only checks the version and the environment, so make release fails before building the page when it's missing.
set -eu
check_only=
[ "${1:-}" = --check ] && { check_only=1; shift; }
[ $# = 1 ] && [ -n "$1" ] || { echo "usage: release.sh [--check] VERSION" >&2; exit 2; }
version=$1
# The version goes into go's -ldflags, a PlistBuddy command and file names, each of which would read a space, a quote or
# a slash as more than a version. What git describe says of a version tag or a commit always passes.
if [ "$(printf '%s' "$version" | LC_ALL=C tr -dc '0-9A-Za-z.+_-')" != "$version" ] || [ "${version#-}" != "$version" ]; then
	echo "make release: the version may have only letters, digits and . + _ - in it, and not start with -" >&2
	exit 1
fi

root=$(cd "$(dirname "$0")/.." && pwd)
skip=${SKIP_NOTARIZE:-}
identity=${CODESIGN_IDENTITY:-}

if [ "$skip" != 1 ]; then
	missing=
	for v in CODESIGN_IDENTITY NOTARY_KEY NOTARY_KEY_ID NOTARY_ISSUER; do
		eval "val=\${$v:-}"
		[ -n "$val" ] || missing="$missing $v"
	done
	if [ -n "$missing" ]; then
		echo "make release: missing$missing." >&2
		echo "It needs CODESIGN_IDENTITY (the Developer ID Application identity), and NOTARY_KEY (the App Store Connect" >&2
		echo "API key's .p8), NOTARY_KEY_ID and NOTARY_ISSUER for notarytool. For a dry run without them, set" >&2
		echo "SKIP_NOTARIZE=1 (signed ad hoc unless CODESIGN_IDENTITY is set, and not notarized)." >&2
		exit 1
	fi
	[ -f "$NOTARY_KEY" ] || { echo "make release: NOTARY_KEY $NOTARY_KEY is not a file" >&2; exit 1; }
fi
[ -n "$check_only" ] && exit 0

out=${RELEASE_DIR:-$root/bin/release}
plain=${version#v}
app="$out/Code Factory.app"
zip="$out/code-factory-$plain.zip"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM

rm -rf "$app" "$zip"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$root/packaging/Info.plist" "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $plain" -c "Set :CFBundleVersion $plain" \
	"$app/Contents/Info.plist"

# Each architecture with cgo (the menu bar), built for the oldest macOS the app runs on (LSMinimumSystemVersion).
min=$(/usr/libexec/PlistBuddy -c "Print :LSMinimumSystemVersion" "$app/Contents/Info.plist")
for arch in arm64 amd64; do
	carch=$arch
	[ "$arch" = amd64 ] && carch=x86_64
	echo "release: building $arch"
	(cd "$root" && CGO_ENABLED=1 GOOS=darwin GOARCH=$arch CC="clang -arch $carch" \
		MACOSX_DEPLOYMENT_TARGET=$min \
		go build -trimpath -ldflags "-X main.version=$version" -o "$tmp/code-factory-$arch" ./cmd/code-factory)
done
lipo -create -output "$app/Contents/MacOS/code-factory" "$tmp/code-factory-arm64" "$tmp/code-factory-amd64"
"$root/packaging/workers.sh" "$app/Contents/Resources" "$version"
"$root/packaging/icns.sh" "$root/packaging/AppIcon.svg" "$app/Contents/Resources/AppIcon.icns"

if [ -n "$identity" ]; then
	echo "release: signing with $identity"
	codesign --force --options runtime --timestamp --sign "$identity" "$app"
else
	echo "release: signing ad hoc (dry run)"
	codesign --force --options runtime --timestamp=none --sign - "$app"
fi
codesign --verify --strict --verbose=2 "$app"

if [ "$skip" = 1 ]; then
	echo "release: not notarized (SKIP_NOTARIZE=1)"
else
	echo "release: notarizing"
	ditto -c -k --keepParent "$app" "$tmp/notarize.zip"
	result=$(xcrun notarytool submit "$tmp/notarize.zip" --key "$NOTARY_KEY" --key-id "$NOTARY_KEY_ID" \
		--issuer "$NOTARY_ISSUER" --wait --output-format json)
	echo "$result"
	status=$(printf '%s' "$result" | plutil -extract status raw -o - -)
	[ "$status" = Accepted ] || { echo "make release: notarization ended $status" >&2; exit 1; }
	xcrun stapler staple "$app"
	spctl -a -vv -t exec "$app"
fi

ditto -c -k --keepParent "$app" "$zip"
echo "release: $zip"
shasum -a 256 "$zip"
