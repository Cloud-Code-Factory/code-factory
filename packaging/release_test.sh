#!/bin/sh
# Test for make release (make test-packaging). Without the signing environment it fails before building, naming the
# variables it needs. As a dry run (SKIP_NOTARIZE=1, signed ad hoc) it builds a universal Code Factory.app whose
# binary's -version and Info.plist agree with VERSION, with no Resources/plugin and with the Linux builds for workers
# in Resources/workers, and zips it. macOS only; elsewhere
# it skips.
set -eu
if [ "$(uname)" != Darwin ]; then echo "release_test: skipped (not macOS)"; exit 0; fi

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0

# No signing environment: it stops before building anything, and says what to set.
if env -u CODESIGN_IDENTITY -u NOTARY_KEY -u NOTARY_KEY_ID -u NOTARY_ISSUER -u SKIP_NOTARIZE \
	RELEASE_DIR="$tmp/none" "$root/packaging/release.sh" v0.0.0-test >"$tmp/err" 2>&1; then
	echo "release_test: release.sh with no signing environment succeeded"; fail=1
fi
for want in CODESIGN_IDENTITY NOTARY_KEY NOTARY_KEY_ID NOTARY_ISSUER SKIP_NOTARIZE; do
	grep -q "$want" "$tmp/err" || { echo "release_test: the error doesn't name $want:"; cat "$tmp/err"; fail=1; }
done
[ ! -e "$tmp/none" ] || { echo "release_test: it built before checking the environment"; fail=1; }

# A dry run: universal, versioned, no plugin folder, zipped.
env -u CODESIGN_IDENTITY SKIP_NOTARIZE=1 RELEASE_DIR="$tmp/out" "$root/packaging/release.sh" v0.0.0-test >"$tmp/log" 2>&1 ||
	{ echo "release_test: the dry run failed:"; cat "$tmp/log"; exit 1; }
app="$tmp/out/Code Factory.app"
bin="$app/Contents/MacOS/code-factory"
archs=$(lipo -archs "$bin")
case " $archs " in *" x86_64 "*) ;; *) echo "release_test: no x86_64 in $archs"; fail=1 ;; esac
case " $archs " in *" arm64 "*) ;; *) echo "release_test: no arm64 in $archs"; fail=1 ;; esac
got=$("$bin" -version)
[ "$got" = v0.0.0-test ] || { echo "release_test: -version says $got, want v0.0.0-test"; fail=1; }
for key in CFBundleShortVersionString CFBundleVersion; do
	got=$(/usr/libexec/PlistBuddy -c "Print :$key" "$app/Contents/Info.plist")
	[ "$got" = 0.0.0-test ] || { echo "release_test: $key is $got, want 0.0.0-test"; fail=1; }
done
got=$(/usr/libexec/PlistBuddy -c "Print :CFBundleIdentifier" "$app/Contents/Info.plist")
[ "$got" = com.cloud-code-factory.code-factory ] || { echo "release_test: the bundle ID is $got, not the release's"; fail=1; }
[ ! -e "$app/Contents/Resources/plugin" ] || { echo "release_test: the bundle has Resources/plugin"; fail=1; }
for arch in amd64 arm64; do
	w="$app/Contents/Resources/workers/linux-$arch/code-factory"
	[ -x "$w" ] || { echo "release_test: the bundle has no $w"; fail=1; continue; }
	go version -m "$w" | grep -q "GOARCH=$arch" || { echo "release_test: $w isn't built for $arch"; fail=1; }
done
[ -f "$app/Contents/Resources/AppIcon.icns" ] || { echo "release_test: the bundle has no AppIcon.icns"; fail=1; }
codesign --verify --strict "$app" || { echo "release_test: the app's signature doesn't verify"; fail=1; }
zip="$tmp/out/code-factory-0.0.0-test.zip"
if [ -f "$zip" ]; then
	unzip -q "$zip" -d "$tmp/unzipped"
	[ -x "$tmp/unzipped/Code Factory.app/Contents/MacOS/code-factory" ] || { echo "release_test: the zip has no Code Factory.app at its top"; fail=1; }
	[ -x "$tmp/unzipped/Code Factory.app/Contents/Resources/workers/linux-arm64/code-factory" ] || { echo "release_test: the zip's app has no Linux builds"; fail=1; }
else
	echo "release_test: no $zip"; fail=1
fi

[ "$fail" = 0 ] && echo "release_test: ok"
exit "$fail"
