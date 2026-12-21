#!/bin/sh
# identity.sh dev|release APP: give a locally built app bundle its bundle ID and name, and sign it ad hoc. A dev build
# (make app) gets its own of each, so macOS never opens it in place of the installed app, and Spotlight tells them
# apart; it also has its own notification permission and login item. make install-app gives the copy it puts in
# /Applications the release's back, as that copy takes the installed app's place. The release's are Info.plist's
# (packaging/Info.plist), which packaging/release.sh uses as they are.
set -eu
[ $# = 2 ] || { echo "usage: identity.sh dev|release APP" >&2; exit 2; }
plist=$(cd "$(dirname "$0")" && pwd)/Info.plist
id=$(/usr/libexec/PlistBuddy -c "Print :CFBundleIdentifier" "$plist")
name=$(/usr/libexec/PlistBuddy -c "Print :CFBundleName" "$plist")
case $1 in
dev) id=$id.dev name="$name Dev" ;;
release) ;;
*) echo "usage: identity.sh dev|release APP" >&2; exit 2 ;;
esac
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $id" -c "Set :CFBundleName $name" \
	-c "Set :CFBundleDisplayName $name" "$2/Contents/Info.plist"
codesign --force --sign - "$2"
