#!/bin/sh
# icns.sh SVG OUT.icns: render an SVG app icon into an .icns (make app, release.sh). Uses only tools that ship with
# macOS: qlmanage renders the SVG (through WebKit) at each pixel size straight from the vector, so the small sizes stay
# sharp, and iconutil packs the 10 images of an .iconset. The .iconset lives in a temp dir, never the source tree.
# Each qlmanage start puts an icon in the Dock, and make test reaches this twice, so the .icns is cached,
# keyed on the SHA-256 of the SVG and of this script: the same inputs copy the cached .icns and start no qlmanage, in
# any worktree. The cache is $CODE_FACTORY_ICNS_CACHE, by default ~/Library/Caches/code-factory/icns. Entries are
# written to a temp file and renamed, so runs at once never read half an entry, and a failed render writes none.
# CODE_FACTORY_ICNS_FRESH=1 skips the lookup and always renders; the render still refreshes the cache.
set -eu
[ $# = 2 ] || { echo "usage: icns.sh SVG OUT.icns" >&2; exit 2; }
svg=$1 out=$2

cache=${CODE_FACTORY_ICNS_CACHE:-$HOME/Library/Caches/code-factory/icns}
key=$({ shasum -a 256 <"$svg"; shasum -a 256 <"$0"; } | shasum -a 256 | cut -c1-64)
entry=$cache/$key.icns
if [ "${CODE_FACTORY_ICNS_FRESH:-}" != 1 ] && [ -f "$entry" ]; then
	cp "$entry" "$out"
	exit 0
fi

tmp=$(mktemp -d)
part=$cache/.$key.$$.part
trap 'rm -rf "$tmp" "$part"' EXIT
trap 'exit 1' INT TERM
iconset=$tmp/AppIcon.iconset
mkdir "$iconset"

# Each pixel size once; qlmanage writes <name>.svg.png and exits 0 even when it fails, so check for the file.
for px in 16 32 64 128 256 512 1024; do
	mkdir "$tmp/$px"
	qlmanage -t -s "$px" -o "$tmp/$px" "$svg" >/dev/null 2>&1 || true
	png="$tmp/$px/$(basename "$svg").png"
	[ -f "$png" ] || { echo "icns.sh: qlmanage did not render $svg at ${px}px" >&2; exit 1; }
	mv "$png" "$tmp/$px.png"
done

# The .iconset's names: each point size at 1x and 2x.
for pt in 16 32 128 256 512; do
	cp "$tmp/$pt.png" "$iconset/icon_${pt}x${pt}.png"
	cp "$tmp/$((pt * 2)).png" "$iconset/icon_${pt}x${pt}@2x.png"
done
iconutil -c icns -o "$tmp/AppIcon.icns" "$iconset"

# The cache is only a speedup: if it can't be written, the render still succeeds.
if mkdir -p "$cache" 2>/dev/null && cp "$tmp/AppIcon.icns" "$part" 2>/dev/null; then
	mv -f "$part" "$entry" 2>/dev/null || rm -f "$part"
fi
cp "$tmp/AppIcon.icns" "$out"
