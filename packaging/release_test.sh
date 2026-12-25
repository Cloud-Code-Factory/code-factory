#!/bin/sh
# Test for the release's two phases (make test-packaging). Without the signing environment the check and the sign phase
# fail at once, naming the variables they need. The build phase needs none of it, and leaves an unsigned universal
# Code Factory.app whose binary's -version and Info.plist agree with VERSION, with no Resources/plugin and with the Linux
# builds for workers in Resources/workers. The sign phase runs as a dry run (SKIP_NOTARIZE=1, signed ad hoc), as another
# machine would: on the app moved to another folder, from a checkout with only the Makefile and packaging/, with a go and
# a node that fail. It signs and zips that app, and refuses one that isn't the release it was asked for. macOS only;
# elsewhere it skips.
set -eu
if [ "$(uname)" != Darwin ]; then echo "release_test: skipped (not macOS)"; exit 0; fi

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0

bad() { echo "release_test: $*"; fail=1; }
unset VERSION RELEASE_VERSION RELEASE_DIR MAKEFLAGS MAKEOVERRIDES MFLAGS
unset CODESIGN_IDENTITY NOTARY_KEY NOTARY_KEY_ID NOTARY_ISSUER SKIP_NOTARIZE

# No signing environment: the check make release starts with stops, and so does the sign phase, saying what to set.
for phase in --check sign; do
	if RELEASE_DIR="$tmp/none" "$root/packaging/release.sh" "$phase" v0.0.0-test >"$tmp/err" 2>&1; then
		bad "release.sh $phase with no signing environment succeeded"
	fi
	for want in CODESIGN_IDENTITY NOTARY_KEY NOTARY_KEY_ID NOTARY_ISSUER SKIP_NOTARIZE; do
		grep -q "$want" "$tmp/err" || { bad "release.sh $phase's error doesn't name $want:"; cat "$tmp/err"; }
	done
	[ ! -e "$tmp/none" ] || bad "release.sh $phase wrote something before checking the environment"
done

# The build phase, with no signing environment: universal, versioned, no plugin folder, not signed, not zipped.
RELEASE_DIR="$tmp/built" "$root/packaging/release.sh" build v0.0.0-test >"$tmp/log" 2>&1 ||
	{ echo "release_test: the build phase failed:"; cat "$tmp/log"; exit 1; }
[ "$(ls "$tmp/built")" = "Code Factory.app" ] || bad "the build phase left more than the app: $(ls "$tmp/built")"
# Go's linker signs the arm64 code ad hoc, which it needs to run at all; unsigned means the bundle has no signature.
built="$tmp/built/Code Factory.app"
[ ! -e "$built/Contents/_CodeSignature" ] || bad "the build phase signed the app"
if codesign --verify --strict "$built" 2>/dev/null; then bad "the built app's signature verifies, before signing"; fi

# The sign phase's checkout, and the tools it must not run.
co="$tmp/checkout"
mkdir -p "$co" "$tmp/bin" "$tmp/out"
cp "$root/Makefile" "$co/Makefile"
cp -R "$root/packaging" "$co/packaging"
for tool in go gofmt node npm npx; do
	printf '#!/bin/sh\necho "%s $*" >>"%s"\nexit 1\n' "$tool" "$tmp/ran" >"$tmp/bin/$tool"
	chmod +x "$tmp/bin/$tool"
done
sign() { # VERSION
	(cd "$co" && PATH="$tmp/bin:$PATH" SKIP_NOTARIZE=1 RELEASE_DIR="$tmp/out" VERSION=$1 make release-sign) >"$tmp/log" 2>&1
}
mv "$built" "$tmp/out/"

# It signs only the app it was asked for: one that is there, of that version, and with the release's Info.plist.
refused() { # VERSION WHY WORD
	if sign "$1"; then bad "the sign phase took $2"; fi
	grep -q "make release: .*$3" "$tmp/log" || { bad "the sign phase doesn't say what is wrong with $2:"; cat "$tmp/log"; }
	[ ! -e "$tmp/out/Code Factory.app/Contents/_CodeSignature" ] || bad "the sign phase signed $2"
	[ -z "$(ls "$tmp/out" | grep zip)" ] || bad "the sign phase zipped $2"
}
app="$tmp/out/Code Factory.app"
refused v0.0.1-test "an app of another version" 0.0.0-test
mv "$app" "$tmp/away"
refused v0.0.0-test "a folder with no app" "no app"
ln -s "$tmp/away" "$app"
refused v0.0.0-test "a link to an app" "no app"
rm "$app"
mv "$tmp/away" "$app"
cp "$app/Contents/Info.plist" "$tmp/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier com.example.other" "$app/Contents/Info.plist"
refused v0.0.0-test "an app with another bundle ID" Info.plist
cp "$tmp/Info.plist" "$app/Contents/Info.plist"
# An artifact upload that drops the modes would leave an app that can't start.
for exe in MacOS/code-factory Resources/workers/linux-arm64/code-factory; do
	chmod -x "$app/Contents/$exe"
	refused v0.0.0-test "an app whose $exe isn't executable" "$exe"
	chmod +x "$app/Contents/$exe"
done

sign v0.0.0-test || { echo "release_test: the sign phase failed:"; cat "$tmp/log"; exit 1; }
[ ! -e "$tmp/ran" ] || { bad "the sign phase ran a build tool:"; cat "$tmp/ran"; }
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
got=$(/usr/libexec/PlistBuddy -c "Print :NSLocalNetworkUsageDescription" "$app/Contents/Info.plist" 2>/dev/null) || got=""
[ -n "$got" ] || { echo "release_test: no NSLocalNetworkUsageDescription, which macOS's local network prompt shows"; fail=1; }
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
