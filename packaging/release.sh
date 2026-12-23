#!/bin/sh
# release.sh --check|build|sign VERSION: the release of Code Factory.app (ADR 0002), in two phases, so the signing keys
# need never be beside a build. make release runs the check, builds the page and runs both phases; make release-build
# and make release-sign run one each, on the same machine or on two. VERSION is the git tag, such as v1.2.0.
#
# build makes $RELEASE_DIR/Code Factory.app and needs no signing material: a universal app (arm64 and amd64 joined with
# lipo), with the version in -version and in Info.plist (without the tag's v). The app is unsigned: the bundle has no
# signature, only the ad hoc one Go's linker gives arm64 code. The page must already be built into web/dist (make builds
# it first). The plugin is built into the binary, so the bundle has no Resources/plugin. The Linux builds a worker
# receives (ADR 0007) go in Resources/workers/linux-<arch>/code-factory (packaging/workers.sh), sealed by the signature;
# a Mac worker gets the universal binary itself.
#
# sign takes the app in $RELEASE_DIR, wherever it was built, and builds nothing: it needs only packaging/ and macOS's
# own tools, no Go or Node. It never runs the app. It refuses one whose Info.plist isn't this checkout's at VERSION, or
# whose binaries are missing or not executable. It signs the app in place with the Developer ID identity, hardened
# runtime and a secure timestamp, notarizes it with notarytool, staples the ticket, checks it with spctl, and zips it
# with ditto as code-factory-<version>.zip.
#
# Environment:
#   RELEASE_DIR        where the app and the zip go (default: bin/release)
# and, for sign only:
#   CODESIGN_IDENTITY  the Developer ID Application identity, as codesign names it (in a keychain on the search list)
#   NOTARY_KEY         path to the App Store Connect API key (.p8) notarytool signs in with
#   NOTARY_KEY_ID      that key's ID
#   NOTARY_ISSUER      that key's issuer ID
#   SKIP_NOTARIZE=1    a dry run: no notarization, and signed ad hoc unless CODESIGN_IDENTITY is set
#
# --check only checks the version and sign's environment, so make release fails before building the page when it's
# missing.
set -eu
usage() { echo "usage: release.sh --check|build|sign VERSION" >&2; exit 2; }
[ $# = 2 ] && [ -n "$2" ] || usage
phase=$1
case $phase in --check | build | sign) ;; *) usage ;; esac
version=$2
# The version goes into go's -ldflags, a PlistBuddy command and file names, each of which would read a space, a quote or
# a slash as more than a version. What git describe says of a version tag or a commit always passes.
if [ "$(printf '%s' "$version" | LC_ALL=C tr -dc '0-9A-Za-z.+_-')" != "$version" ] || [ "${version#-}" != "$version" ]; then
	echo "make release: the version may have only letters, digits and . + _ - in it, and not start with -" >&2
	exit 1
fi

root=$(cd "$(dirname "$0")/.." && pwd)
skip=${SKIP_NOTARIZE:-}
identity=${CODESIGN_IDENTITY:-}

if [ "$phase" != build ] && [ "$skip" != 1 ]; then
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
[ "$phase" = --check ] && exit 0

out=${RELEASE_DIR:-$root/bin/release}
plain=${version#v}
app="$out/Code Factory.app"
zip="$out/code-factory-$plain.zip"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM

# The release's Info.plist: packaging/Info.plist at this version.
write_plist() { # DEST
	cp "$root/packaging/Info.plist" "$1"
	/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $plain" -c "Set :CFBundleVersion $plain" "$1"
}

if [ "$phase" = build ]; then
	rm -rf "$app" "$zip"
	mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
	write_plist "$app/Contents/Info.plist"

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
	echo "release: built $app (unsigned)"
	exit 0
fi

# The sign phase. The app may come from another machine, so what gets this identity's signature is checked first.
refuse() { echo "make release: $1" >&2; exit 1; }
rm -f "$zip"
[ -d "$app" ] && [ ! -L "$app" ] || refuse "there is no app to sign at $app; make release-build builds it"
plist="$app/Contents/Info.plist"
for key in CFBundleShortVersionString CFBundleVersion; do
	got=$(/usr/libexec/PlistBuddy -c "Print :$key" "$plist") || refuse "the app has no $key in its Info.plist"
	[ "$got" = "$plain" ] || refuse "the app to sign is version $got ($key), not $plain"
done
write_plist "$tmp/Info.plist"
want=$(plutil -convert xml1 -o - "$tmp/Info.plist")
got=$(plutil -convert xml1 -o - "$plist") || refuse "the app's Info.plist can't be read"
[ "$got" = "$want" ] || refuse "the app's Info.plist isn't the release's (packaging/Info.plist)"
for exe in MacOS/code-factory Resources/workers/linux-amd64/code-factory Resources/workers/linux-arm64/code-factory; do
	[ -f "$app/Contents/$exe" ] && [ -x "$app/Contents/$exe" ] || refuse "the app's $exe is missing or not executable"
done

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
